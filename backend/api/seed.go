package api

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"log"
	"os"
	"path/filepath"

	"github.com/google/uuid"
	"memoria/atelier"
	"memoria/media"
)

// SeedItem describes one bundled artwork in the Worker and native seed catalogs.
type SeedItem = atelier.SeedItem

type storedModel struct {
	id, image, model, kind string
	missingSize            bool
}

func (s *Server) prepareModels(ctx context.Context) error {
	rows, err := s.DB.QueryContext(ctx, "SELECT id,image_file,model_file,model_kind,model_width IS NULL FROM artworks WHERE model_kind='frame' OR model_width IS NULL ORDER BY created_at")
	if err != nil {
		return err
	}
	var models []storedModel
	for rows.Next() {
		var m storedModel
		if err = rows.Scan(&m.id, &m.image, &m.model, &m.kind, &m.missingSize); err != nil {
			rows.Close()
			return err
		}
		models = append(models, m)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, m := range models {
		b, err := s.readMedia(ctx, "models/"+m.model)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				log.Printf("read %s: %v", m.model, err)
			}
			continue
		}
		if m.kind == "frame" && media.Generator(b) != media.OakFrameGenerator {
			upgraded, err := s.upgradeStoredFrame(ctx, m)
			if err != nil {
				return err
			}
			if upgraded {
				continue
			}
		}
		if m.missingSize {
			if err := s.recordMissingSize(ctx, m.id, m.model, b); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Server) recordMissingSize(ctx context.Context, id, name string, data []byte) error {
	size, err := media.MeasureGLB(data)
	if err != nil {
		log.Printf("measure %s: %v", name, err)
		return nil
	}
	_, err = s.DB.ExecContext(ctx, "UPDATE artworks SET model_width=$3,model_height=$4,model_depth=$5 WHERE id=$1 AND model_file=$2 AND model_width IS NULL", id, name, size[0], size[1], size[2])
	return err
}

func (s *Server) upgradeStoredFrame(ctx context.Context, m storedModel) (bool, error) {
	display, err := s.readMedia(ctx, "images/"+m.image)
	if err != nil {
		log.Printf("skip frame %s: %v", m.id, err)
		return false, nil
	}
	tex, w, h, err := media.TextureFromDisplay(display)
	if err != nil {
		log.Printf("skip frame %s: %v", m.id, err)
		return false, nil
	}
	model, err := media.BuildArtworkGLB(tex, w, h, "frame")
	if err != nil {
		return false, err
	}
	size, err := media.MeasureGLB(model)
	if err != nil {
		return false, err
	}
	name := m.id + "-" + uuid.NewString()[:8] + ".glb"
	if _, err = s.saveFile(ctx, "models/"+name, bytes.NewReader(model), int64(len(model))); err != nil {
		return false, err
	}
	res, err := s.DB.ExecContext(ctx, "UPDATE artworks SET model_file=$3,model_width=$4,model_height=$5,model_depth=$6,updated_at="+s.nowSQL()+" WHERE id=$1 AND model_file=$2", m.id, m.model, name, size[0], size[1], size[2])
	if err != nil {
		s.removeFile(context.WithoutCancel(ctx), "models/"+name)
		return false, err
	}
	changed, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	if changed == 1 {
		s.removeFile(ctx, "models/"+m.model)
		return true, nil
	}
	s.removeFile(ctx, "models/"+name)
	return false, nil
}

func (s *Server) seedNative(ctx context.Context, staticDir string) error {
	dir := filepath.Join(staticDir, "atelier")
	items, err := atelier.Catalog(dir)
	if err != nil {
		return err
	}
	var fresh []SeedItem
	for _, it := range items {
		id := it.ID()
		var image, thumb, model string
		var date readDate
		err = s.DB.QueryRowContext(ctx, "SELECT image_file,thumb_file,model_file,made_on FROM artworks WHERE id=$1", id).Scan(&image, &thumb, &model, &date)
		if errors.Is(err, sql.ErrNoRows) {
			seed, files, err := it.Prepare(dir)
			if err != nil {
				return err
			}
			for name, b := range files {
				if _, err := s.saveFile(ctx, name, bytes.NewReader(b), int64(len(b))); err != nil {
					return err
				}
			}
			fresh = append(fresh, seed)
			continue
		}
		if err != nil {
			return err
		}
		if err := s.repairSeedFiles(ctx, dir, it, image, thumb, model); err != nil {
			return err
		}
		if date.Format("2006-01-02") == "2026-10-14" && it.MadeOn != "2026-10-14" {
			if _, err := s.DB.ExecContext(ctx, "UPDATE artworks SET made_on=$2,updated_at="+s.nowSQL()+" WHERE id=$1 AND made_on='2026-10-14'", id, it.MadeOn); err != nil {
				return err
			}
		}
	}
	if len(fresh) == 0 {
		return nil
	}
	return s.seedItems(ctx, fresh)
}

func (s *Server) repairSeedFiles(ctx context.Context, dir string, item atelier.Item, image, thumb, model string) error {
	id := item.ID()
	seedImage, seedModel := id+"-seed.jpg", id+"-seed.glb"
	missingFile := func(kind, name, expected string) bool {
		if name != expected {
			return false
		}
		_, err := os.Stat(filepath.Join(s.MediaDir, kind, name))
		return errors.Is(err, os.ErrNotExist)
	}
	needImage, needThumb := missingFile("images", image, seedImage), missingFile("thumbs", thumb, seedImage)
	if needImage || needThumb {
		p, err := item.Image(dir)
		if err != nil {
			return err
		}
		if needImage {
			if _, err := s.saveFile(ctx, "images/"+image, bytes.NewReader(p.DisplayJPEG), int64(len(p.DisplayJPEG))); err != nil {
				return err
			}
		}
		if needThumb {
			if _, err := s.saveFile(ctx, "thumbs/"+thumb, bytes.NewReader(p.ThumbJPEG), int64(len(p.ThumbJPEG))); err != nil {
				return err
			}
		}
	}
	if missingFile("models", model, seedModel) {
		b, err := item.ModelBytes(dir)
		if err != nil {
			return err
		}
		if _, err := s.saveFile(ctx, "models/"+model, bytes.NewReader(b), int64(len(b))); err != nil {
			return err
		}
		return s.recordMissingSize(ctx, id, model, b)
	}
	return nil
}
