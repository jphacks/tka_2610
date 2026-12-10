package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

type collectionAlbum struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Count     int     `json:"count"`
	CoverURL  *string `json:"cover_url"`
	CoverTint *string `json:"cover_tint"`
	BuiltIn   bool    `json:"built_in"`
	Contains  *bool   `json:"contains,omitempty"`
}

var albumMissing = collectionError{404, "アルバムが見つかりません"}

const albumCover = " FROM album_artworks x JOIN artworks w ON w.id=x.artwork_id WHERE x.album_id=a.id ORDER BY w.made_on DESC,w.created_at DESC,w.id DESC LIMIT 1"
const favoriteCover = " FROM artworks WHERE favorite ORDER BY made_on DESC,created_at DESC,id DESC LIMIT 1"

func scanAlbum(row interface{ Scan(...any) error }, contains bool) (collectionAlbum, error) {
	var a collectionAlbum
	var member bool
	err := row.Scan(&a.ID, &a.Name, &a.Count, &a.CoverURL, &a.CoverTint, &member)
	if a.CoverURL != nil {
		*a.CoverURL = "/media/thumbs/" + *a.CoverURL
	}
	if contains {
		a.Contains = &member
	}
	a.BuiltIn = a.ID == "favorites"
	return a, err
}
func (s *Server) loadAlbums(ctx context.Context, only string, art *string) ([]collectionAlbum, error) {
	result := []collectionAlbum{}
	if only == "" || only == "favorites" {
		row := s.DB.QueryRowContext(ctx, "SELECT 'favorites','お気に入り',(SELECT COUNT(*) FROM artworks WHERE favorite),(SELECT thumb_file"+favoriteCover+"),(SELECT tint"+favoriteCover+"),EXISTS(SELECT 1 FROM artworks WHERE id=$1 AND favorite)", art)
		a, e := scanAlbum(row, art != nil)
		if e != nil {
			return nil, e
		}
		result = append(result, a)
	}
	if only == "favorites" {
		return result, nil
	}
	q := "SELECT a.id,a.name,(SELECT COUNT(*) FROM album_artworks x WHERE x.album_id=a.id),(SELECT w.thumb_file" + albumCover + "),(SELECT w.tint" + albumCover + "),EXISTS(SELECT 1 FROM album_artworks x WHERE x.album_id=a.id AND x.artwork_id=$1) FROM albums a"
	args := []any{art}
	if only != "" {
		q += " WHERE a.id=$2"
		args = append(args, only)
	}
	rows, e := s.DB.QueryContext(ctx, q+" ORDER BY a.created_at DESC", args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	for rows.Next() {
		a, e := scanAlbum(rows, art != nil)
		if e != nil {
			return nil, e
		}
		result = append(result, a)
	}
	return result, rows.Err()
}
func (s *Server) listAlbums(r *http.Request) (any, error) {
	var art *string
	if r.URL.Query().Has("artwork") {
		id, err := uuid.Parse(r.URL.Query().Get("artwork"))
		if err != nil {
			return nil, collectionError{400, "作品の指定を確認してください"}
		}
		v := id.String()
		art = &v
	}
	items, err := s.loadAlbums(r.Context(), "", art)
	return collectionJSON{"items": items}, err
}
func albumID(r *http.Request) (string, error) {
	id := r.PathValue("id")
	if id == "favorites" {
		return id, nil
	}
	val, e := uuid.Parse(id)
	if e != nil {
		return "", albumMissing
	}
	return val.String(), nil
}
func (s *Server) oneAlbum(ctx context.Context, id string) (any, error) {
	a, e := s.loadAlbums(ctx, id, nil)
	if e != nil {
		return nil, e
	}
	if len(a) == 0 {
		return nil, albumMissing
	}
	return a[0], nil
}
func (s *Server) getAlbum(r *http.Request) (any, error) {
	id, e := albumID(r)
	if e != nil {
		return nil, e
	}
	return s.oneAlbum(r.Context(), id)
}

type albumIDs []uuid.UUID

func (ids *albumIDs) UnmarshalJSON(b []byte) error {
	var values []string
	if err := json.Unmarshal(b, &values); err != nil {
		return err
	}
	if values == nil {
		return errors.New("expected a list of artwork ids")
	}
	for _, v := range values {
		id, e := uuid.Parse(v)
		if e != nil {
			return e
		}
		*ids = append(*ids, id)
	}
	return nil
}

type albumBody struct {
	Name     *string  `json:"name"`
	Artworks albumIDs `json:"artwork_ids"`
}

func parseAlbumBody(r *http.Request) (albumBody, error) {
	var b albumBody
	if r.Method == http.MethodPatch {
		var rename struct {
			Name *string `json:"name"`
		}
		if e := collectionBody(r, &rename); e != nil {
			return b, e
		}
		b.Name = rename.Name
	} else if e := collectionBody(r, &b); e != nil {
		return b, e
	}
	if b.Name == nil {
		return b, collectionError{422, "アルバムの名前を入力してください"}
	}
	*b.Name = strings.TrimSpace(*b.Name)
	if *b.Name == "" || utf8.RuneCountInString(*b.Name) > 30 {
		return b, bad("アルバムの名前は1〜30文字で入力してください")
	}
	return b, nil
}

func (s *Server) createAlbum(r *http.Request) (any, error) {
	b, e := parseAlbumBody(r)
	if e != nil {
		return nil, e
	}
	id := uuid.NewString()
	ctx := r.Context()
	e = s.transact(ctx, func(tx queryer) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO albums(id,name) VALUES($1,$2)", id, *b.Name)
		if err == nil {
			err = albumSetMembership(ctx, tx, id, b.Artworks, true)
		}
		return err
	})
	if e != nil {
		return nil, e
	}
	return s.oneAlbum(ctx, id)
}
func albumTouched(result sql.Result, e error) error {
	if e != nil {
		return e
	}
	n, e := result.RowsAffected()
	if e == nil && n == 0 {
		return albumMissing
	}
	return e
}
func (s *Server) updateAlbum(r *http.Request) (any, error) {
	id, e := albumID(r)
	if e != nil {
		return nil, e
	}
	if id == "favorites" {
		return nil, collectionError{400, "お気に入りの名前は変えられません"}
	}
	b, e := parseAlbumBody(r)
	if e != nil {
		return nil, e
	}
	e = albumTouched(s.DB.ExecContext(r.Context(), "UPDATE albums SET name=$1,updated_at="+s.nowSQL()+" WHERE id=$2", *b.Name, id))
	if e != nil {
		return nil, e
	}
	return s.oneAlbum(r.Context(), id)
}
func (s *Server) deleteAlbum(r *http.Request) (any, error) {
	id, e := albumID(r)
	if e != nil {
		return nil, e
	}
	if id == "favorites" {
		return nil, collectionError{400, "お気に入りは消せません"}
	}
	return nil, albumTouched(s.DB.ExecContext(r.Context(), "DELETE FROM albums WHERE id=$1", id))
}
func albumSetMembership(ctx context.Context, tx queryer, album string, ids []uuid.UUID, add bool) error {
	for _, id := range ids {
		var e error
		switch {
		case album == "favorites":
			_, e = tx.ExecContext(ctx, "UPDATE artworks SET favorite=$1 WHERE id=$2 AND favorite<>$1", add, id.String())
		case add:
			_, e = tx.ExecContext(ctx, "INSERT INTO album_artworks(album_id,artwork_id) SELECT $1,id FROM artworks WHERE id=$2 ON CONFLICT DO NOTHING", album, id.String())
		default:
			_, e = tx.ExecContext(ctx, "DELETE FROM album_artworks WHERE album_id=$1 AND artwork_id=$2", album, id.String())
		}
		if e != nil {
			return e
		}
	}
	return nil
}
func (s *Server) updateAlbumArtworks(r *http.Request) (any, error) {
	id, e := albumID(r)
	if e != nil {
		return nil, e
	}
	var b struct{ Add, Remove albumIDs }
	if e = collectionBody(r, &b); e != nil {
		return nil, e
	}
	// Applying additions last preserves the documented precedence for duplicate ids.
	ctx := r.Context()
	e = s.transact(ctx, func(tx queryer) error {
		if id != "favorites" {
			if e := albumTouched(tx.ExecContext(ctx, "UPDATE albums SET updated_at="+s.nowSQL()+" WHERE id=$1", id)); e != nil {
				return e
			}
		}
		added := make(map[uuid.UUID]bool, len(b.Add))
		for _, v := range b.Add {
			added[v] = true
		}
		remove := b.Remove[:0]
		for _, v := range b.Remove {
			if !added[v] {
				remove = append(remove, v)
			}
		}
		if e := albumSetMembership(ctx, tx, id, remove, false); e != nil {
			return e
		}
		return albumSetMembership(ctx, tx, id, b.Add, true)
	})
	if e != nil {
		return nil, e
	}
	return s.oneAlbum(ctx, id)
}
