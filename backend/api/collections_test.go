package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func TestRecollectionDatesAndTheaterTiming(t *testing.T) {
	day := func(s string) time.Time {
		v, e := time.Parse(time.DateOnly, s)
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	birth := day("2020-02-29")
	if collectionAge(birth, day("2021-02-28")) != 0 || collectionAge(birth, day("2021-03-01")) != 1 || collectionMonths(day("2023-01-31"), day("2023-03-01")) != 1 {
		t.Fatal("birthday boundary changed")
	}
	works := []Artwork{{MadeOn: "2026-11-01"}, {MadeOn: "2025-11-30"}, {MadeOn: "2025-10-20"}, {MadeOn: "2024-11-15"}}
	title, selected := momentWorks(works, day("2026-11-03"))
	if title != "これまでの11月" || len(selected) != 2 || selected[0].MadeOn != "2025-11-30" || selected[1].MadeOn != "2024-11-15" {
		t.Fatalf("recollections: %s %#v", title, selected)
	}
	dates := []Artwork{{MadeOn: "2023-02-27"}, {MadeOn: "2023-02-28"}, {MadeOn: "2024-02-29"}}
	chosen := digestWorks(dates, day("2024-02-29"), true)
	if len(chosen) != 2 || chosen[0].MadeOn != "2023-02-28" {
		t.Fatalf("leap-year digest %#v", chosen)
	}
	lines := splitTheaterMemo("「すごいでしょ！」って見せてくれた。\n次は青。")
	if !slices.Equal(lines, []string{"「すごいでしょ！」って見せてくれた。", "次は青。"}) {
		t.Fatal(lines)
	}
	duration := 30000
	scene, end := theaterScene(Artwork{}, []Memory{{Kind: "video", DurationMS: &duration}, {Kind: "photo"}, {Kind: "photo"}}, 0)
	if end != 9800 || scene["arrive_ms"] != 2000 || scene["hold_ms"] != 7800 {
		t.Fatalf("timeline %#v", scene)
	}
	slots := scene["media"].([]collectionJSON)
	if slots[0]["play_ms"] != 3400 || slots[1]["side"] != "right" || slots[2]["show_ms"] != 3900 {
		t.Fatal(slots)
	}
}

func TestCollectionRequestErrors(t *testing.T) {
	m := http.NewServeMux()
	new(Server).registerCollections(m)
	for _, tt := range []struct {
		method, path string
		code         int
	}{
		{"GET", "/api/recollections?age=-1", 400}, {"GET", "/api/recollections/digest?category=other-item", 400}, {"GET", "/api/recollections/miniature?scope=", 400}, {"GET", "/api/recollections/theater?from=2025-12-15&to=2020-10-01", 400}, {"POST", "/api/artworks/memo-draft", 503}, {"DELETE", "/api/albums/favorites", 400}, {"GET", "/api/albums/bogus", 404},
	} {
		w := httptest.NewRecorder()
		m.ServeHTTP(w, httptest.NewRequest(tt.method, tt.path, nil))
		if w.Code != tt.code || !json.Valid(w.Body.Bytes()) {
			t.Errorf("%s %s: %d %s", tt.method, tt.path, w.Code, w.Body)
		}
	}
}

type memoTransport func(*http.Request) (*http.Response, error)

func (f memoTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestAlbumRequestShape(t *testing.T) {
	m := http.NewServeMux()
	new(Server).registerCollections(m)
	for _, tt := range []struct {
		body, mime string
		status     int
	}{
		{`{"name":123}`, "application/vnd.memoria+json", 422},
		{`{"name":"空","artwork_ids":null}`, "application/json", 422},
		{`{"name":"空","artwork_ids":[null]}`, "application/json", 422},
		{`null`, "application/json", 422},
		{`{"name":"絵"`, "application/json", 400},
		{`{}`, "application/json-unknown", 415},
	} {
		r := httptest.NewRequest("POST", "/api/albums", strings.NewReader(tt.body))
		r.Header.Set("Content-Type", tt.mime)
		w := httptest.NewRecorder()
		m.ServeHTTP(w, r)
		if w.Code != tt.status {
			t.Errorf("%s %s: %d %s", tt.mime, tt.body, w.Code, w.Body)
		}
	}
}

func TestMemoUploadsAndDeletesLargeSource(t *testing.T) {
	calls := []string{}
	m := memoSource{ctx: context.Background(), key: "test", bytes: 8 << 20}
	m.http = &http.Client{Transport: memoTransport(func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		var body string
		h := http.Header{}
		switch r.URL.Path {
		case "/upload/v1beta/files":
			if r.Header.Get("x-goog-api-key") != "test" || r.Header.Get("X-Goog-Upload-Header-Content-Type") != "audio/m4a" {
				t.Fatal(r.Header)
			}
			h.Set("X-Goog-Upload-URL", geminiOrigin+"/session")
		case "/session":
			d, e := io.ReadAll(r.Body)
			if e != nil || !bytes.Equal(d, []byte{0, 1, 2}) {
				t.Fatal(d, e)
			}
			body = `{"file":{"name":"files/a","state":"ACTIVE","uri":"https://example.invalid/file"}}`
		case "/v1beta/files/a":
			if r.Method != "DELETE" {
				t.Fatal(r.Method)
			}
		default:
			t.Fatal(r.URL)
		}
		return &http.Response{StatusCode: 200, Header: h, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	out, e := m.input([]byte{0, 1, 2}, "audio/mp4")
	if e != nil {
		t.Fatal(e)
	}
	want := collectionJSON{"fileUri": "https://example.invalid/file", "mimeType": "audio/m4a"}
	got, _ := json.Marshal(out["fileData"])
	expect, _ := json.Marshal(want)
	if !bytes.Equal(got, expect) {
		t.Fatalf("file data %s", got)
	}
	m.cleanup()
	if !slices.Equal(calls, []string{"POST /upload/v1beta/files", "POST /session", "DELETE /v1beta/files/a"}) {
		t.Fatal(calls)
	}
}

func TestAlbumsPostgres(t *testing.T) {
	dsn := os.Getenv("MEMORIA_COLLECTION_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set MEMORIA_COLLECTION_TEST_DATABASE_URL to exercise PostgreSQL")
	}
	db, e := sql.Open("pgx", dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, e = db.Exec(`CREATE TEMP TABLE albums(id uuid primary key,name text,created_at timestamptz DEFAULT now(),updated_at timestamptz DEFAULT now());
 CREATE TEMP TABLE artworks(id uuid primary key,favorite boolean DEFAULT false,thumb_file text,tint text,made_on date,created_at timestamptz DEFAULT now());
 CREATE TEMP TABLE album_artworks(album_id uuid REFERENCES albums ON DELETE CASCADE,artwork_id uuid REFERENCES artworks ON DELETE CASCADE,PRIMARY KEY(album_id,artwork_id));
 INSERT INTO artworks(id,thumb_file,tint,made_on) VALUES('00000000-0000-4000-8000-000000000001','work.jpg','#abc','2024-06-01')`)
	if e != nil {
		t.Fatal(e)
	}
	const art = "00000000-0000-4000-8000-000000000001"
	m := http.NewServeMux()
	s := Server{DB: db}
	s.registerCollections(m)
	request := func(method, path, body string, status int) []byte {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		m.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
		}
		return w.Body.Bytes()
	}
	raw := request("POST", "/api/albums", `{"name":"  絵  ","artwork_ids":["`+art+`"]}`, 201)
	var a collectionAlbum
	if e = json.Unmarshal(raw, &a); e != nil || a.Name != "絵" || a.Count != 1 || a.CoverURL == nil || *a.CoverURL != "/media/thumbs/work.jpg" {
		t.Fatal(string(raw))
	}
	raw = request("PUT", "/api/albums/favorites/artworks", `{"add":["`+art+`"],"remove":["`+art+`"]}`, 200)
	if !bytes.Contains(raw, []byte(`"count":1`)) {
		t.Fatal(string(raw))
	}
	raw = request("GET", "/api/albums?artwork="+art, "", 200)
	if bytes.Count(raw, []byte(`"contains":true`)) != 2 {
		t.Fatal(string(raw))
	}
	request("PATCH", "/api/albums/"+a.ID, `{"name":"空"}`, 200)
	request("DELETE", "/api/albums/"+a.ID, "", 204)
	request("GET", "/api/albums/"+a.ID, "", 404)
	var n int
	if e = db.QueryRow("SELECT COUNT(*) FROM artworks WHERE favorite").Scan(&n); e != nil || n != 1 {
		t.Fatal(n, e)
	}
}
