package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"memoria/media"
)

func (s *Server) registerArtworks(m *http.ServeMux) {
	route(m, "GET /api/artworks", 200, s.listArt)
	route(m, "GET /api/artworks/{id}", 200, s.detailArt)
	route(m, "POST /api/artworks", 201, s.writeArt)
	route(m, "PATCH /api/artworks/{id}", 200, s.writeArt)
	route(m, "DELETE /api/artworks/{id}", 204, s.deleteArt)
	route(m, "PUT /api/artworks/{id}/favorite", 200, s.favoriteArt)
}
func (s *Server) oneArt(ctx context.Context, id string) (Artwork, error) {
	if _, err := uuid.Parse(id); err != nil {
		return Artwork{}, bad("作品の ID が正しくありません")
	}
	rows, err := s.readArtworks(ctx, "WHERE id=$1", id)
	if err != nil {
		return Artwork{}, err
	}
	if len(rows) == 0 {
		return Artwork{}, missing("作品が見つかりません")
	}
	return rows[0], nil
}
func (s *Server) listArt(r *http.Request) (any, error) {
	vals := r.URL.Query()
	conds := []string{"TRUE"}
	args := []any{}
	add := func(pattern string, v any) {
		args = append(args, v)
		conds = append(conds, fmt.Sprintf(pattern, len(args)))
	}
	if c := vals.Get("category"); collectionCategories[c] != "" {
		add("category=$%d", c)
	}
	album := vals.Get("album")
	if vals.Has("album") && album != "favorites" {
		id, err := uuid.Parse(album)
		if err != nil {
			return nil, missing("アルバムが見つかりません")
		}
		add("id IN (SELECT artwork_id FROM album_artworks WHERE album_id=$%d)", id.String())
	}
	if vals.Has("favorite") {
		f := vals.Get("favorite")
		if f != "true" && f != "false" {
			return nil, bad("favorite が正しくありません")
		}
		add("favorite=$%d", f == "true")
	} else if album == "favorites" {
		add("favorite=$%d", true)
	}
	order := "created_at DESC"
	switch vals.Get("sort") {
	case "made":
		order = "made_on DESC, created_at DESC"
	case "made_asc":
		order = "made_on ASC, created_at ASC"
	}
	limit := int64(200)
	if vals.Has("limit") {
		v, e := strconv.ParseInt(vals.Get("limit"), 10, 64)
		if e != nil {
			return nil, bad("limit が正しくありません")
		}
		limit = max(1, min(v, 500))
	}
	items, err := s.readArtworks(r.Context(), "WHERE "+strings.Join(conds, " AND ")+" ORDER BY "+order+fmt.Sprintf(" LIMIT %d", limit), args...)
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	rows, err := s.DB.QueryContext(r.Context(), "SELECT category,COUNT(*) FROM artworks GROUP BY category")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	total := 0
	for rows.Next() {
		var cat string
		var n int
		if err := rows.Scan(&cat, &n); err != nil {
			return nil, err
		}
		counts[cat] = n
		total += n
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	categories := []object{{"id": "all", "label": "すべて", "count": total}}
	for _, cat := range []string{"drawing", "craft", "photo", "other"} {
		categories = append(categories, object{"id": cat, "label": collectionCategories[cat], "count": counts[cat]})
	}
	return object{"items": items, "total": total, "categories": categories}, nil
}
func (s *Server) detailArt(r *http.Request) (any, error) {
	ctx := r.Context()
	a, err := s.oneArt(ctx, r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	distance := "ABS(made_on-CAST($4 AS DATE))"
	if s.SQLite {
		distance = "ABS(julianday(made_on)-julianday($4))"
	}
	related, err := s.readArtworks(ctx, "WHERE id<>$1 ORDER BY (category=$2) DESC,(child_name=$3) DESC,"+distance+" LIMIT 6", a.ID, a.Category, a.ChildName, a.MadeOn)
	if err != nil {
		return nil, err
	}
	mem, err := s.readMemories(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	entries := mem[a.ID]
	if entries == nil {
		entries = []Memory{}
	}
	return object{"artwork": a, "related": related, "memories": entries}, nil
}
func (s *Server) favoriteArt(r *http.Request) (any, error) {
	var body struct {
		Favorite *bool `json:"favorite"`
	}
	if err := jsonBody(r, &body); err != nil {
		return nil, err
	}
	if body.Favorite == nil {
		return nil, bad("favorite が必要です")
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return nil, bad("作品の ID が正しくありません")
	}
	if _, err = s.DB.ExecContext(r.Context(), "UPDATE artworks SET favorite=$2 WHERE id=$1", id.String(), *body.Favorite); err != nil {
		return nil, err
	}
	return s.oneArt(r.Context(), id.String())
}

type artForm struct {
	fields       map[string]string
	photo, model []byte
}

func readForm(r *http.Request) (artForm, error) {
	f := artForm{fields: map[string]string{}}
	mr, err := r.MultipartReader()
	if err != nil {
		return f, bad("写真を含むフォームを送ってください")
	}
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			return f, nil
		}
		if err != nil {
			return f, err
		}
		b, err := io.ReadAll(p)
		if err != nil {
			return f, err
		}
		switch p.FormName() {
		case "image":
			if len(b) > 0 {
				f.photo = b
			}
		case "model":
			if len(b) > 0 {
				f.model = b
			}
		case "title", "child_name", "memo", "made_on", "age", "category":
			f.fields[p.FormName()] = strings.TrimSpace(string(b))
		}
	}
}
func (s *Server) writeArt(r *http.Request) (any, error) {
	ctx := r.Context()
	f, err := readForm(r)
	if err != nil {
		return nil, err
	}
	create := r.Method == "POST"
	id := r.PathValue("id")
	a := Artwork{Category: "drawing", MadeOn: s.collectionToday().Format(time.DateOnly)}
	if create {
		id = uuid.NewString()
	} else {
		a, err = s.oneArt(ctx, id)
		if err != nil {
			return nil, err
		}
	}
	old := a
	for _, v := range []struct {
		key, label string
		max        int
		dst        *string
	}{{"title", "作品のタイトル", 40, &a.Title}, {"child_name", "つくった人", 30, &a.ChildName}, {"memo", "メモ", 500, &a.Memo}} {
		if text, ok := f.fields[v.key]; ok {
			if utf8.RuneCountInString(text) > v.max {
				return nil, bad(fmt.Sprintf("%sは%d文字以内で入力してください", v.label, v.max))
			}
			*v.dst = text
		}
	}
	if a.Title == "" {
		return nil, bad("作品のタイトルを入力してください")
	}
	if c, ok := f.fields["category"]; ok && !(create && c == "") {
		if collectionCategories[c] == "" {
			return nil, bad("作品の種類が正しくありません")
		}
		a.Category = c
	}
	if v, ok := f.fields["age"]; ok {
		a.Age = nil
		if v != "" {
			n, e := strconv.Atoi(v)
			if e != nil {
				return nil, bad("年齢は数字で入力してください")
			}
			if n < 0 || n > 120 {
				return nil, bad("年齢は0〜120で入力してください")
			}
			a.Age = &n
		}
	}
	if v, ok := f.fields["made_on"]; ok {
		if v == "" {
			v = s.collectionToday().Format(time.DateOnly)
		}
		d, e := time.Parse(time.DateOnly, v)
		if e != nil {
			return nil, bad("作成年月日の形式が正しくありません")
		}
		if d.After(s.collectionToday().AddDate(0, 0, 1)) {
			return nil, bad("作成年月日に未来の日付は指定できません")
		}
		a.MadeOn = v
	}
	if create && f.photo == nil {
		return nil, bad("写真を撮るか選んでください")
	}
	if f.model != nil {
		if err := media.ValidateGLB(f.model); err != nil {
			return nil, bad(err.Error())
		}
	}
	tag := id + "-" + uuid.NewString()[:8]
	newFiles := []mediaFile{}
	oldFiles := []string{}
	var texture []byte
	if f.photo != nil {
		p, e := media.Process(f.photo)
		if e != nil {
			return nil, bad(e.Error())
		}
		a.ImageWidth = p.DisplayWidth
		a.ImageHeight = p.DisplayHeight
		a.Tint = p.Tint
		texture = p.TextureJPEG
		a.ImageURL = "/media/images/" + tag + ".jpg"
		a.ThumbURL = "/media/thumbs/" + tag + ".jpg"
		newFiles = append(newFiles, mediaFile{"images/" + tag + ".jpg", p.DisplayJPEG}, mediaFile{"thumbs/" + tag + ".jpg", p.ThumbJPEG})
		oldFiles = append(oldFiles, old.ImageURL, old.ThumbURL)
	}
	model := f.model
	if model != nil {
		a.ModelKind = "custom"
	} else if a.ModelKind != "custom" && (create || f.photo != nil || a.Category != old.Category) {
		if texture == nil {
			stored, e := s.readMedia(ctx, strings.TrimPrefix(old.ImageURL, "/media/"))
			if e != nil {
				return nil, e
			}
			texture, _, _, e = media.TextureFromDisplay(stored)
			if e != nil {
				return nil, e
			}
		}
		a.ModelKind = media.StyleForCategory(a.Category)
		model, err = media.BuildArtworkGLB(texture, a.ImageWidth, a.ImageHeight, a.ModelKind)
		if err != nil {
			return nil, err
		}
	}
	if model != nil {
		a.ModelURL = "/media/models/" + tag + ".glb"
		newFiles = append(newFiles, mediaFile{"models/" + tag + ".glb", model})
		oldFiles = append(oldFiles, old.ModelURL)
		a.ModelSize = nil
		if size, e := media.MeasureGLB(model); e == nil {
			a.ModelSize = &size
		}
	}
	if err = s.writeMedia(ctx, newFiles); err != nil {
		return nil, err
	}
	args := []any{id, a.Title, a.ChildName, a.Age, a.MadeOn, a.Memo, a.Category, path.Base(a.ImageURL), path.Base(a.ThumbURL), path.Base(a.ModelURL), a.ModelKind, a.ImageWidth, a.ImageHeight, a.Tint, nil, nil, nil}
	if a.ModelSize != nil {
		for i, v := range a.ModelSize {
			args[14+i] = v
		}
	}
	err = s.transact(ctx, func(q queryer) error {
		if create {
			cols, vals := "", ""
			if s.SQLite {
				n, e := nextCatalog(ctx, q)
				if e != nil {
					return e
				}
				args = append(args, n)
				cols = ",catalog_no"
				vals = ",$18"
			}
			_, err := q.ExecContext(ctx, "INSERT INTO artworks(id,title,child_name,age,made_on,memo,category,image_file,thumb_file,model_file,model_kind,image_width,image_height,tint,model_width,model_height,model_depth"+cols+") VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17"+vals+")", args...)
			return err
		}
		var version readDate
		if e := q.QueryRowContext(ctx, "SELECT updated_at FROM artworks WHERE id=$1", id).Scan(&version); e != nil {
			return e
		}
		if !version.Equal(old.UpdatedAt) {
			return conflict("作品が更新されました。開き直してください")
		}
		_, err := q.ExecContext(ctx, "UPDATE artworks SET title=$2,child_name=$3,age=$4,made_on=$5,memo=$6,category=$7,image_file=$8,thumb_file=$9,model_file=$10,model_kind=$11,image_width=$12,image_height=$13,tint=$14,model_width=$15,model_height=$16,model_depth=$17,updated_at="+s.nowSQL()+" WHERE id=$1", args...)
		return err
	})
	if err != nil {
		s.discard(ctx, newFiles)
		return nil, err
	}
	for _, name := range oldFiles {
		if name != "" {
			s.removeFile(ctx, strings.TrimPrefix(name, "/media/"))
		}
	}
	if create {
		if err = s.displayAutomatic(ctx, id); err != nil {
			log.Printf("saved %s without automatic display: %v", id, err)
		}
	} else if old.RoomID != nil && (old.MadeOn != a.MadeOn || (old.Age == nil) != (a.Age == nil) || (a.Age != nil && old.Age != nil && *old.Age != *a.Age)) {
		if err = s.reconcileRooms(ctx); err != nil {
			return nil, err
		}
	}
	return s.oneArt(ctx, id)
}
func (s *Server) nowSQL() string {
	if s.SQLite {
		return "strftime('%Y-%m-%dT%H:%M:%fZ','now')"
	}
	return "CURRENT_TIMESTAMP"
}
func nextCatalog(ctx context.Context, q queryer) (int64, error) {
	var n int64
	err := q.QueryRowContext(ctx, "INSERT INTO meta(key,value) VALUES ('catalog_no',(SELECT COALESCE(MAX(catalog_no),0)+1 FROM artworks)) ON CONFLICT(key) DO UPDATE SET value=CAST(value AS INTEGER)+1 RETURNING CAST(value AS INTEGER)").Scan(&n)
	return n, err
}
func (s *Server) deleteArt(r *http.Request) (any, error) {
	ctx := r.Context()
	id := r.PathValue("id")
	if _, e := uuid.Parse(id); e != nil {
		return nil, bad("作品の ID が正しくありません")
	}
	var paths []string
	err := s.transact(ctx, func(q queryer) error {
		var image, thumb, model string
		var room *string
		e := q.QueryRowContext(ctx, "SELECT image_file,thumb_file,model_file,house_room_id FROM artworks WHERE id=$1", id).Scan(&image, &thumb, &model, &room)
		if errors.Is(e, sql.ErrNoRows) {
			return missing("作品が見つかりません")
		}
		if e != nil {
			return e
		}
		paths = []string{"images/" + image, "thumbs/" + thumb, "models/" + model}
		rows, e := q.QueryContext(ctx, "SELECT file,thumb_file FROM artwork_memories WHERE artwork_id=$1", id)
		if e != nil {
			return e
		}
		for rows.Next() {
			var file string
			var thumb *string
			if e = rows.Scan(&file, &thumb); e != nil {
				rows.Close()
				return e
			}
			paths = append(paths, "memories/"+file)
			if thumb != nil {
				paths = append(paths, "memories/"+*thumb)
			}
		}
		rows.Close()
		if e = rows.Err(); e != nil {
			return e
		}
		if room != nil {
			if e = s.detach(ctx, q, id, *room); e != nil {
				return e
			}
		}
		_, e = q.ExecContext(ctx, "DELETE FROM artworks WHERE id=$1", id)
		return e
	})
	if err == nil {
		for _, p := range paths {
			s.removeFile(ctx, p)
		}
	}
	return nil, err
}
