package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"reflect"
	"strconv"
	"time"

	"memoria/home"
)

func (s *Server) seedItems(ctx context.Context, items []SeedItem) error {
	return s.transact(ctx, func(q queryer) error {
		added := []string{}
		for _, item := range items {
			var exists bool
			e := q.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM artworks WHERE id=$1)", item.ID).Scan(&exists)
			if e != nil {
				return e
			}
			if exists {
				continue
			}
			args := []any{item.ID, item.Title, item.MadeOn, item.Memo, item.ImageFile, item.ModelFile, item.ImageWidth, item.ImageHeight, item.Tint, nil, nil, nil}
			if item.Size != nil {
				for i, v := range item.Size {
					args[9+i] = v
				}
			}
			// PostgreSQL's CURRENT_TIMESTAMP is fixed for the entire transaction. Keep
			// catalog insertion order visible to the collection's "recent" sort.
			keys, vals := ",created_at,updated_at", ",statement_timestamp(),statement_timestamp()"
			if s.SQLite {
				n, e := nextCatalog(ctx, q)
				if e != nil {
					return e
				}
				keys = ",catalog_no"
				vals = ",$13"
				args = append(args, n)
			}
			_, e = q.ExecContext(ctx, "INSERT INTO artworks(id,title,child_name,made_on,memo,category,image_file,thumb_file,model_file,model_kind,image_width,image_height,tint,model_width,model_height,model_depth"+keys+") VALUES($1,$2,'アトリエ',$3,$4,'craft',$5,$5,$6,'custom',$7,$8,$9,$10,$11,$12"+vals+")", args...)
			if e != nil {
				return e
			}
			added = append(added, item.ID)
		}
		for _, id := range added {
			inv, e := inspectArt(ctx, q, "created_at,id")
			if e != nil {
				return e
			}
			if e = s.place(ctx, q, inv, inv.lookup[id], true); e != nil {
				return e
			}
		}
		return nil
	})
}

// StartCloud initializes the house after the host has applied its SQLite schema.
func (s *Server) StartCloud(ctx context.Context, seedJSON []byte) error {
	if e := s.ensureRooms(ctx); e != nil {
		return e
	}
	var items []SeedItem
	if e := json.Unmarshal(seedJSON, &items); e != nil {
		return e
	}
	if err := s.seedItems(ctx, items); err != nil {
		log.Printf("seed samples: %v", err)
	}
	return nil
}

// StartNative prepares the PostgreSQL museum and its media directory before serving.
func (s *Server) StartNative(ctx context.Context, staticDir string) error {
	if e := s.prepareModels(ctx); e != nil {
		log.Printf("prepare models: %v", e)
	}
	if e := s.ensureRooms(ctx); e != nil {
		return e
	}
	if e := s.seedNative(ctx, staticDir); e != nil {
		log.Printf("seed samples: %v", e)
	}
	if e := s.cleanupOrphans(ctx); e != nil {
		log.Printf("clean media: %v", e)
	}
	return nil
}

type allSnapshot struct {
	home      home.AllHome
	updatedAt time.Time
	artworks  []displayArt
}

// editAll takes one snapshot of the displayed models, their dimensions and the saved floors.
func (s *Server) editAll(ctx context.Context, edit func(*home.AllHome, []home.Art) error) (snapshot allSnapshot, err error) {
	err = s.transact(ctx, func(q queryer) error {
		rows, e := displayRows(ctx, q, nil)
		if e != nil {
			return e
		}
		snapshot.artworks = rows
		arts := make([]home.Art, 0, len(rows))
		for _, row := range rows {
			art := home.Art{ID: row.ID}
			if row.ModelSize != nil {
				art.Size = &home.ArtSize{Size: *row.ModelSize, Custom: row.ModelKind == "custom", Frame: row.ModelKind == "frame"}
			}
			arts = append(arts, art)
		}
		var raw []byte
		var t readDate
		e = q.QueryRowContext(ctx, "SELECT state,updated_at FROM all_home_layout WHERE id=1").Scan(&raw, &t)
		if e != nil && !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		if raw != nil {
			if e = json.Unmarshal(raw, &snapshot.home); e != nil {
				return e
			}
		}
		if e = snapshot.home.Reconcile(arts); e != nil {
			return e
		}
		if edit != nil {
			if e = edit(&snapshot.home, arts); e != nil {
				return e
			}
		}
		data, e := json.Marshal(snapshot.home)
		if e != nil {
			return e
		}
		var old, next any
		if raw != nil && json.Unmarshal(raw, &old) == nil && json.Unmarshal(data, &next) == nil && reflect.DeepEqual(old, next) {
			snapshot.updatedAt = t.Time
			return nil
		}
		e = q.QueryRowContext(ctx, "INSERT INTO all_home_layout(id,state) VALUES(1,$1) ON CONFLICT(id) DO UPDATE SET state=excluded.state,updated_at="+s.nowSQL()+" RETURNING updated_at", string(data)).Scan(&t)
		snapshot.updatedAt = t.Time
		return e
	})
	return
}
func (s *Server) allLayout(r *http.Request) (any, error) {
	floor, e := strconv.Atoi(r.PathValue("floor"))
	if e != nil || floor < 0 {
		return nil, bad("階の指定が正しくありません")
	}
	var l home.Layout
	if r.Method == "PUT" {
		var v struct{ Layout json.RawMessage }
		if e = jsonBody(r, &v); e != nil {
			return nil, e
		}
		l, e = home.ParseLayout(v.Layout)
		if e != nil {
			return nil, bad(e.Error())
		}
	}
	snapshot, e := s.editAll(r.Context(), func(h *home.AllHome, arts []home.Art) error {
		if floor >= len(h.Floors) {
			return missing("そのおへやはありません")
		}
		switch r.Method {
		case "PUT":
			if e := h.SaveFloor(floor, l, arts); e != nil {
				return bad(e.Error())
			}
		case "POST":
			id := r.PathValue("id")
			found := false
			for _, a := range arts {
				if a.ID == id {
					found = true
					break
				}
			}
			if !found {
				return missing("作品が見つかりません")
			}
			ok, e := h.Display(floor, id, arts)
			if e != nil {
				return bad(e.Error())
			}
			if !ok {
				return conflict("このおへやはいっぱいで飾れません。家具や作品の配置を変えてください")
			}
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	return savedRoom{Room: home.AllRoomInfo(floor), Layout: snapshot.home.Floors[floor], UpdatedAt: snapshot.updatedAt}, nil
}
