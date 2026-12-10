package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMemoryUploadLifecycle(t *testing.T) {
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
	const art = "00000000-0000-4000-8000-000000000001"
	_, err = db.Exec("CREATE TEMP TABLE artworks(id uuid PRIMARY KEY); INSERT INTO artworks VALUES ('" + art + "'); CREATE TEMP TABLE artwork_memories(id uuid PRIMARY KEY, artwork_id uuid REFERENCES artworks,kind text,file text,thumb_file text,mime text,bytes bigint,duration_ms integer,width integer,height integer,caption text,created_at timestamptz DEFAULT NOW())")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "memories"), 0755); err != nil {
		t.Fatal(err)
	}
	s := Server{DB: db, MediaDir: dir}
	m := http.NewServeMux()
	s.registerMemories(m)
	const url = "/api/artworks/" + art + "/memories"
	send := func(r *http.Request, status int) Memory {
		t.Helper()
		rr := httptest.NewRecorder()
		m.ServeHTTP(rr, r)
		if rr.Code != status {
			t.Fatalf("%s %s = %d: %s", r.Method, r.URL, rr.Code, rr.Body)
		}
		var result Memory
		if status == 201 || status == 200 {
			if err := json.Unmarshal(rr.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
		}
		return result
	}
	upload := func(name, mime string, payload []byte, fields map[string]string, status int) Memory {
		t.Helper()
		var b bytes.Buffer
		mw := multipart.NewWriter(&b)
		header := textproto.MIMEHeader{"Content-Disposition": {`form-data; name="file"; filename="` + name + `"`}, "Content-Type": {mime}}
		p, err := mw.CreatePart(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = p.Write(payload); err != nil {
			t.Fatal(err)
		}
		for field, value := range fields {
			if err = mw.WriteField(field, value); err != nil {
				t.Fatal(err)
			}
		}
		if err := mw.Close(); err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", url, &b)
		r.Header.Set("Content-Type", mw.FormDataContentType())
		return send(r, status)
	}
	clip := bytes.Repeat([]byte{0xab, 0xcd, 0xef}, 450000)
	audio := upload("memo.webm", "audio/webm;codecs=opus", clip, map[string]string{"duration_ms": "65000.4", "width": "100", "caption": "  声  "}, 201)
	if audio.Kind != "audio" || audio.Caption != "声" || audio.Bytes != int64(len(clip)) || audio.Width != nil || audio.DurationLabel == nil || *audio.DurationLabel != "1:05" {
		t.Fatalf("voice metadata %+v", audio)
	}
	file := func(url string) string { return filepath.Join(dir, strings.TrimPrefix(url, "/media/")) }
	got, err := os.ReadFile(file(audio.URL))
	if err != nil || !bytes.Equal(clip, got) {
		t.Fatalf("uploaded clip: %v", err)
	}
	var p bytes.Buffer
	if err := png.Encode(&p, image.NewRGBA(image.Rect(0, 0, 100, 50))); err != nil {
		t.Fatal(err)
	}
	photo := upload("image.png", "image/png", p.Bytes(), map[string]string{"width": "20000", "duration_ms": "5"}, 201)
	if photo.ThumbURL == nil || photo.DurationMS != nil || photo.Width == nil || *photo.Width != 100 || photo.Height == nil || *photo.Height != 50 || photo.Mime != "image/jpeg" {
		t.Fatalf("photo metadata %+v", photo)
	}
	var filesBefore, filesAfter []os.DirEntry
	filesBefore, _ = os.ReadDir(filepath.Join(dir, "memories"))
	upload("memo.mp4", "video/mp4", clip, map[string]string{"caption": strings.Repeat("あ", 81)}, 400)
	upload("clip.mp4", "image/png", p.Bytes(), nil, 400)
	filesAfter, _ = os.ReadDir(filepath.Join(dir, "memories"))
	if len(filesBefore) != len(filesAfter) {
		t.Fatal("rejected uploads left a file")
	}
	patch := httptest.NewRequest("PATCH", url+"/"+audio.ID, strings.NewReader(`{"caption":" 編集 "}`))
	patch.Header.Set("Content-Type", "application/json")
	if mem := send(patch, 200); mem.Caption != "編集" {
		t.Fatal(mem)
	}
	send(httptest.NewRequest("DELETE", url+"/"+photo.ID, nil), 204)
	for _, name := range []string{photo.URL, *photo.ThumbURL} {
		if _, err := os.Stat(file(name)); !os.IsNotExist(err) {
			t.Fatal("deleted photo retained", name, err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "memories", "orphan"), clip[:128], 0644); err != nil {
		t.Fatal(err)
	}
	if err := s.cleanupOrphans(context.Background()); err != nil {
		t.Fatal(err)
	}
	filesAfter, _ = os.ReadDir(filepath.Join(dir, "memories"))
	if len(filesAfter) != 1 || filesAfter[0].Name() != filepath.Base(audio.URL) {
		t.Fatal("orphan cleanup removed a referenced clip")
	}
}
