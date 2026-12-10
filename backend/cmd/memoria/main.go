// Command memoria serves the web museum using PostgreSQL and a local media directory.
package main

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/joho/godotenv"
	"memoria/api"
	"memoria/migrations"
)

func env(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return fallback
}
func model(src, dir, prefix string) (*string, error) {
	if src == "" {
		return nil, nil
	}
	f, err := os.Open(src)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sum := sha256.New()
	if _, err = io.Copy(sum, f); err != nil {
		return nil, err
	}
	file := fmt.Sprintf("%s-%x.glb", prefix, sum.Sum(nil)[:6])
	target := filepath.Join(dir, file)
	for _, ext := range []string{"", ".gz"} {
		if _, err = os.Stat(target + ext); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		if _, err = f.Seek(0, 0); err != nil {
			return nil, err
		}
		err = func() error {
			tmp, e := os.CreateTemp(dir, ".model-*")
			if e != nil {
				return e
			}
			defer os.Remove(tmp.Name())
			defer tmp.Close()
			if ext == ".gz" {
				out, e := gzip.NewWriterLevel(tmp, 7)
				if e != nil {
					return e
				}
				if _, e = io.Copy(out, f); e != nil {
					return e
				}
				if e = out.Close(); e != nil {
					return e
				}
			} else if _, e = io.Copy(tmp, f); e != nil {
				return e
			}
			if e = tmp.Close(); e != nil {
				return e
			}
			return os.Rename(tmp.Name(), target+ext)
		}()
		if err != nil {
			return nil, err
		}
	}
	url := "/media/museum/" + file
	return &url, nil
}
func assets(root, prefix, cache string, compressed bool) http.Handler {
	fs := http.FileServer(http.Dir(root))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, prefix)
		if !filepath.IsLocal(filepath.FromSlash(name)) {
			http.NotFound(w, r)
			return
		}
		target := filepath.Join(root, filepath.FromSlash(name))
		info, e := os.Stat(target)
		if e != nil || info.IsDir() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", cache)
		if compressed && r.Header.Get("Range") == "" {
			w.Header().Add("Vary", "Accept-Encoding")
			for _, v := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
				if strings.TrimSpace(v) == "gzip" {
					if gz, e := os.Open(target + ".gz"); e == nil {
						defer gz.Close()
						w.Header().Set("Content-Type", mime.TypeByExtension(filepath.Ext(name)))
						w.Header().Set("Content-Encoding", "gzip")
						http.ServeContent(w, r, name, info.ModTime(), gz)
						return
					}
					break
				}
			}
		}
		http.StripPrefix(prefix, fs).ServeHTTP(w, r)
	})
}
func run(ctx context.Context) error {
	// Support running from the repository root or from backend as documented.
	base := "."
	if _, e := os.Stat("backend/go.mod"); e == nil {
		base = "backend"
	}
	base, e := filepath.Abs(base)
	if e != nil {
		return e
	}
	_ = godotenv.Load(".env")
	_ = godotenv.Load(filepath.Join(base, ".env"))
	_ = godotenv.Load(filepath.Join(base, "..", ".env"))
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		return errors.New("DATABASE_URL is required")
	}
	db, e := sql.Open("pgx", url)
	if e != nil {
		return e
	}
	defer db.Close()
	db.SetMaxOpenConns(10)
	if e = migrations.Apply(ctx, db); e != nil {
		return e
	}
	static := env("STATIC_DIR", filepath.Join(base, "static"))
	data := env("MEDIA_DIR", filepath.Join(base, "data", "media"))
	dist := env("WEB_DIST", filepath.Join(base, "..", "web", "dist"))
	for _, dir := range []string{"images", "thumbs", "models", "museum", "memories"} {
		if e = os.MkdirAll(filepath.Join(data, dir), 0755); e != nil {
			return e
		}
	}
	s := &api.Server{DB: db, MediaDir: data, GeminiKey: os.Getenv("GEMINI_API_KEY"), RoomURLs: map[string]string{}}
	if m, ok := os.LookupEnv("GEMINI_MEMO_MODEL"); ok {
		s.GeminiModel = &m
	}
	models := filepath.Join(static, "models")
	out := filepath.Join(data, "museum")
	if s.MuseumURL, e = model(env("MUSEUM_MODEL_PATH", filepath.Join(models, "home-empty.glb")), out, "museum"); e != nil {
		return e
	}
	if s.WalkURL, e = model(os.Getenv("WALK_MODEL_PATH"), out, "walk"); e != nil {
		return e
	}
	hub, e := model(filepath.Join(env("HOME_ROOM_MODELS_DIR", filepath.Join(models, "rooms")), "hub.glb"), out, "room-hub")
	if e != nil {
		return e
	}
	if hub != nil {
		s.RoomURLs["hub"] = *hub
	}
	if e = s.StartNative(ctx, static); e != nil {
		return e
	}
	_ = mime.AddExtensionType(".glb", "model/gltf-binary")
	mux := http.NewServeMux()
	apiHandler := s.Handler()
	mux.Handle("/api/", compressAPI(apiHandler))
	mux.Handle("/healthz", apiHandler)
	const immutable = "public, max-age=31536000, immutable"
	const day = "public, max-age=86400"
	mux.Handle("GET /media/", assets(data, "/media/", immutable, true))
	mux.Handle("GET /home-assets/", assets(filepath.Join(static, "home"), "/home-assets/", day, false))
	mux.Handle("GET /stage-assets/", assets(filepath.Join(static, "stage"), "/stage-assets/", day, false))
	mux.Handle("GET /assets/", assets(filepath.Join(dist, "assets"), "/assets/", immutable, false))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" && r.Method != "HEAD" {
			w.Header().Set("Allow", "GET, HEAD")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/")
		if filepath.IsLocal(name) {
			p := filepath.Join(dist, name)
			if info, e := os.Stat(p); e == nil && !info.IsDir() {
				http.ServeFile(w, r, p)
				return
			}
		}
		p := filepath.Join(dist, "index.html")
		if _, e := os.Stat(p); e != nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			io.WriteString(w, "<h1>Memory Museum</h1><p>Web 画面が未ビルドです。web で npm run build を実行してください。</p>")
			return
		}
		http.ServeFile(w, r, p)
	})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		if r.Method == http.MethodOptions {
			w.Header().Set("Access-Control-Allow-Methods", "*")
			w.Header().Set("Access-Control-Allow-Headers", "*")
			w.WriteHeader(204)
			return
		}
		mux.ServeHTTP(w, r)
	})
	srv := http.Server{Addr: ":" + env("PORT", "8080"), Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	log.Printf("memoria listening on %s", srv.Addr)
	e = srv.ListenAndServe()
	if errors.Is(e, http.ErrServerClosed) {
		return nil
	}
	return e
}
func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if e := run(ctx); e != nil {
		log.Fatal(e)
	}
}
