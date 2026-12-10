package api

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"memoria/atelier"
	"memoria/media"
)

func TestStartupRepairsLocalModels(t *testing.T) {
	dsn := os.Getenv("MEMORIA_COLLECTION_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set MEMORIA_COLLECTION_TEST_DATABASE_URL to exercise PostgreSQL")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, err = db.Exec("CREATE TEMP TABLE artworks(id uuid primary key,model_kind text, image_file text,model_file text,model_width float8,model_height float8,model_depth float8,updated_at timestamptz DEFAULT NOW(),created_at timestamptz DEFAULT NOW())")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, sub := range []string{"images", "thumbs", "models"} {
		if err := os.Mkdir(filepath.Join(dir, sub), 0755); err != nil {
			t.Fatal(err)
		}
	}
	const source = "../static/atelier"
	items, err := atelier.Catalog(source)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) == 0 {
		t.Skip("optional atelier data not installed")
	}
	item := items[0]
	id := item.ID()
	photo, model := id+"-seed.jpg", id+"-seed.glb"
	_, err = db.Exec("INSERT INTO artworks(id,model_kind,image_file,model_file) VALUES ($1,'custom',$2,$3)", id, photo, model)
	if err != nil {
		t.Fatal(err)
	}
	s := Server{DB: db, MediaDir: dir}
	ctx := context.Background()
	if err := s.repairSeedFiles(ctx, source, item, photo, "user-thumb.jpg", model); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"images/" + photo, "models/" + model} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "thumbs/user-thumb.jpg")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("repair wrote over user thumbnail")
	}
	var width float64
	if err := db.QueryRow("SELECT model_width FROM artworks WHERE id=$1", id).Scan(&width); err != nil || width <= 0 {
		t.Fatal("model size missing", err)
	}
	_, err = db.Exec("UPDATE artworks SET model_kind='frame' WHERE id=$1", id)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.prepareModels(ctx); err != nil {
		t.Fatal(err)
	}
	var replacement string
	if err := db.QueryRow("SELECT model_file FROM artworks WHERE id=$1", id).Scan(&replacement); err != nil {
		t.Fatal(err)
	}
	if replacement == model {
		t.Fatal("old frame still selected")
	}
	b, err := os.ReadFile(filepath.Join(dir, "models", replacement))
	if err != nil || media.Generator(b) != media.OakFrameGenerator {
		t.Fatal("new frame invalid", err)
	}
	if _, err = os.Stat(filepath.Join(dir, "models", model)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("replaced model retained")
	}
	if err := s.prepareModels(ctx); err != nil {
		t.Fatal(err)
	}
	var after string
	if err := db.QueryRow("SELECT model_file FROM artworks WHERE id=$1", id).Scan(&after); err != nil || after != replacement {
		t.Fatal("second startup changed frame", after, err)
	}
}
