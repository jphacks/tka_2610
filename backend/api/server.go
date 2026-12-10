// Package api serves memoria's HTTP API on PostgreSQL and Durable Object SQLite.
package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
)

type queryer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// Server holds the services and model URLs for a single museum.
type Server struct {
	DB                  *sql.DB
	SQLite              bool
	MediaDir, GeminiKey string
	GeminiModel         *string
	MuseumURL, WalkURL  *string
	RoomURLs            map[string]string
	// Atomic runs a synchronous group of SQLite statements in a Durable Object transaction.
	Atomic    func(func() error) error
	ReadAsset func(context.Context, string) ([]byte, error)
}

func (s *Server) transact(ctx context.Context, run func(queryer) error) error {
	if s.Atomic != nil {
		return s.Atomic(func() error { return run(s.DB) })
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if !s.SQLite {
		if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", int64(0x6f6d6f6964650001)); err != nil {
			return err
		}
	}
	if err = run(tx); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Server) readMedia(ctx context.Context, name string) ([]byte, error) {
	if !filepath.IsLocal(name) || path.Clean(name) != name {
		return nil, os.ErrInvalid
	}
	if !s.SQLite {
		return os.ReadFile(filepath.Join(s.MediaDir, name))
	}
	if strings.Contains(path.Base(name), "-seed.") && s.ReadAsset != nil {
		return s.ReadAsset(ctx, "/media/"+name)
	}
	rows, err := s.DB.QueryContext(ctx, "SELECT c.data FROM media_chunks c JOIN media_files f ON f.path=c.path WHERE f.path=$1 AND f.size>=0 ORDER BY c.idx", name)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var data []byte
	for rows.Next() {
		var b []byte
		if err = rows.Scan(&b); err != nil {
			return nil, err
		}
		data = append(data, b...)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if data == nil {
		return nil, os.ErrNotExist
	}
	return data, nil
}

type apiError struct {
	status  int
	message string
}

func (e apiError) Error() string { return e.message }
func bad(msg string) error       { return apiError{400, msg} }
func missing(msg string) error   { return apiError{404, msg} }
func conflict(msg string) error  { return apiError{409, msg} }

type object = map[string]any
type endpoint func(*http.Request) (any, error)

func route(m *http.ServeMux, pattern string, status int, fn endpoint) {
	m.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		limit := int64(40 << 20)
		if strings.HasSuffix(pattern, "/memories") {
			limit = 110 << 20
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		var result any
		var err error
		if id := r.PathValue("id"); id != "" && !strings.HasPrefix(r.URL.Path, "/api/albums/") {
			parsed, e := uuid.Parse(id)
			if e != nil {
				err = bad("ID の形式が正しくありません")
			} else {
				r.SetPathValue("id", parsed.String())
			}
		}
		if err == nil {
			result, err = fn(r)
		}
		code := status
		if err != nil {
			code = 500
			message := "サーバーでエラーが発生しました"
			var known apiError
			var tooLarge *http.MaxBytesError
			switch {
			case errors.As(err, &known):
				code = known.status
				message = known.message
			case errors.As(err, &tooLarge):
				code = 413
				message = "送信データが大きすぎます"
			default:
				log.Printf("%s %s: %v", r.Method, r.URL.Path, err)
			}
			result = object{"error": message}
		}
		if code == 204 {
			w.WriteHeader(code)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		if err := json.NewEncoder(w).Encode(result); err != nil {
			log.Print(err)
		}
	})
}
func jsonBody(r *http.Request, target any) error {
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(target); err != nil {
		return bad("JSON の形式が正しくありません")
	}
	if dec.Decode(new(any)) != io.EOF {
		return bad("JSON の形式が正しくありません")
	}
	return nil
}

// Handler returns the API routes for this museum.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") })
	s.registerCollections(mux)
	s.registerArtworks(mux)
	s.registerRooms(mux)
	s.registerMemories(mux)

	return mux
}
