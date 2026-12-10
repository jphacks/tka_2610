package api

import (
	"bytes"
	"crypto/sha512"
	"database/sql"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"memoria/migrations"
)

// Each run owns a schema, so it can exercise startup and restart on a real database.
func TestArtworkJourney(t *testing.T) {
	dsn := os.Getenv("MEMORIA_COLLECTION_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set MEMORIA_COLLECTION_TEST_DATABASE_URL to exercise PostgreSQL")
	}
	admin, e := sql.Open("pgx", dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer admin.Close()
	schema := "museum_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, e = admin.Exec("CREATE SCHEMA " + schema); e != nil {
		t.Fatal(e)
	}
	defer func() {
		if _, e := admin.Exec("DROP SCHEMA " + schema + " CASCADE"); e != nil {
			t.Error(e)
		}
	}()
	config, e := pgx.ParseConfig(dsn)
	if e != nil {
		t.Fatal(e)
	}
	config.RuntimeParams["search_path"] = schema
	db := stdlib.OpenDB(*config)
	defer db.Close()
	ctx := t.Context()
	if e = migrations.Apply(ctx, db); e != nil {
		t.Fatal(e)
	}
	// Simulate an original SQLx migration run on a checkout with CRLF line endings.
	script, e := os.ReadFile("../migrations/001_init.sql")
	if e != nil {
		t.Fatal(e)
	}
	sum := sha512.Sum384(bytes.ReplaceAll(bytes.ReplaceAll(script, []byte("\r\n"), []byte("\n")), []byte("\n"), []byte("\r\n")))
	if _, e = db.Exec("UPDATE _sqlx_migrations SET checksum=$1 WHERE version=1", sum[:]); e != nil {
		t.Fatal(e)
	}
	if e = migrations.Apply(ctx, db); e != nil {
		t.Fatal(e)
	}
	dir := t.TempDir()
	static := t.TempDir()
	for _, d := range []string{"images", "models", "thumbs", "memories"} {
		if e = os.Mkdir(filepath.Join(dir, d), 0755); e != nil {
			t.Fatal(e)
		}
	}
	s := Server{DB: db, MediaDir: dir}
	if e = s.StartNative(ctx, static); e != nil {
		t.Fatal(e)
	}
	handler := s.Handler()
	call := func(method, path, ct string, body io.Reader, status int) []byte {
		t.Helper()
		r := httptest.NewRequest(method, path, body)
		r.Header.Set("Content-Type", ct)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s returned %d: %s", method, path, w.Code, w.Body.String())
		}
		return w.Body.Bytes()
	}
	form := func(fields map[string]string, withPhoto bool) (string, io.Reader) {
		t.Helper()
		b := new(bytes.Buffer)
		m := multipart.NewWriter(b)
		for k, v := range fields {
			if e = m.WriteField(k, v); e != nil {
				t.Fatal(e)
			}
		}
		if withPhoto {
			p, e := m.CreateFormFile("image", "drawing.png")
			if e != nil {
				t.Fatal(e)
			}
			im := image.NewNRGBA(image.Rect(0, 0, 16, 24))
			im.Set(1, 2, color.NRGBA{255, 0, 0, 255})
			if e = png.Encode(p, im); e != nil {
				t.Fatal(e)
			}
		}
		if e = m.Close(); e != nil {
			t.Fatal(e)
		}
		return m.FormDataContentType(), b
	}
	ct, body := form(map[string]string{"title": "雨の日", "made_on": "2025-07-09"}, true)
	var a Artwork
	if e = json.Unmarshal(call("POST", "/api/artworks", ct, body, 201), &a); e != nil {
		t.Fatal(e)
	}
	if !a.Displayed || a.RoomID == nil || a.AgeAtMade != 4 || a.ModelKind != "frame" || a.ModelSize == nil {
		t.Fatalf("registered artwork: %+v", a)
	}
	path := "/api/artworks/" + strings.ToUpper(a.ID)
	for _, p := range []string{a.ImageURL, a.ThumbURL, a.ModelURL} {
		if f, e := os.Stat(filepath.Join(dir, strings.TrimPrefix(p, "/media/"))); e != nil || f.Size() == 0 {
			t.Fatalf("missing media %s: %v", p, e)
		}
	}
	// A photo made one year earlier must move between age rooms and retain its media.
	ct, body = form(map[string]string{"made_on": "2024-07-09"}, false)
	var moved Artwork
	if e = json.Unmarshal(call("PATCH", path, ct, body, 200), &moved); e != nil {
		t.Fatal(e)
	}
	if moved.AgeAtMade != 3 || !moved.Displayed || moved.RoomID == nil || *moved.RoomID == *a.RoomID || moved.ModelURL != a.ModelURL {
		t.Fatalf("incorrect relocation: %+v", moved)
	}
	layoutPath := "/api/home/layout?room=" + *moved.RoomID
	var layout savedRoom
	if e = json.Unmarshal(call("GET", layoutPath, "", nil, 200), &layout); e != nil {
		t.Fatal(e)
	}
	if layout.Layout.Artwork(a.ID) == nil {
		t.Fatal("missing artwork in saved layout")
	}
	invalid := layout.Layout
	invalid.Objects = append(invalid.Objects, *layout.Layout.Artwork(a.ID))
	raw, _ := json.Marshal(object{"layout": invalid})
	call("PUT", layoutPath, "application/json", bytes.NewReader(raw), 400)
	before := call("GET", layoutPath, "", nil, 200)
	var all savedRoom
	if e = json.Unmarshal(call("GET", "/api/ages/all/0/layout", "", nil, 200), &all); e != nil {
		t.Fatal(e)
	}
	all.Layout.RemoveArtwork(a.ID)
	raw, _ = json.Marshal(object{"layout": all.Layout})
	call("PUT", "/api/ages/all/0/layout", "application/json", bytes.NewReader(raw), 200)
	if e = os.Mkdir(filepath.Join(static, "atelier"), 0755); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(static, "atelier", "catalog.json"), []byte("["), 0600); e != nil {
		t.Fatal(e)
	}
	if e = s.StartNative(ctx, static); e != nil {
		t.Fatal(e)
	}
	handler = s.Handler()
	if !bytes.Equal(before, call("GET", layoutPath, "", nil, 200)) {
		t.Fatal("restart changed the valid saved room")
	}
	if e = json.Unmarshal(call("GET", "/api/ages/all/0/layout", "", nil, 200), &all); e != nil || all.Layout.Artwork(a.ID) != nil {
		t.Fatal("hidden artwork reappeared after restart")
	}
	call("POST", "/api/ages/all/0/artworks/"+a.ID, "", nil, 200)
	call("DELETE", path+"/display", "", nil, 200)
	call("POST", path+"/display", "application/json", strings.NewReader("{}"), 200)
	call("DELETE", path, "", nil, 204)
	call("GET", path, "", nil, 404)
	for _, p := range []string{a.ImageURL, a.ThumbURL, a.ModelURL} {
		if _, e := os.Stat(filepath.Join(dir, strings.TrimPrefix(p, "/media/"))); !os.IsNotExist(e) {
			t.Errorf("deleted media %s: %v", p, e)
		}
	}
	var total int
	if e = db.QueryRow("SELECT COUNT(*) FROM _sqlx_migrations").Scan(&total); e != nil || total != 17 {
		t.Fatalf("migration history: %d %v", total, e)
	}
	if _, e = db.Exec("UPDATE _sqlx_migrations SET checksum='changed' WHERE version=1"); e != nil {
		t.Fatal(e)
	}
	if e = migrations.Apply(ctx, db); e == nil {
		t.Fatal("accepted modified historical migration")
	}
}
