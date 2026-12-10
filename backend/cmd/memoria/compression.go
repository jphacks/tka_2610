package main

import (
	"compress/gzip"
	"io"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

// The API emits JSON. Buffer at most 31 bytes to keep short responses in plain
// text and stream the rest through gzip without buffering a complete gallery.
const minGzipBytes = 32

var encodingWeight = regexp.MustCompile(`(?i)^q=(?:0(?:\.[0-9]{0,3})?|1(?:\.0{0,3})?)$`)

func acceptsGzip(values []string) bool {
	gzipQ, identityQ := 0.0, 0.0
	for _, value := range values {
		for _, part := range strings.Split(value, ",") {
			token, weight, hasWeight := strings.Cut(part, ";")
			q := 1.0
			if hasWeight {
				weight = strings.TrimSpace(weight)
				if !encodingWeight.MatchString(weight) {
					continue
				}
				q, _ = strconv.ParseFloat(weight[2:], 64)
			}
			switch strings.ToLower(strings.TrimSpace(token)) {
			case "gzip", "x-gzip":
				gzipQ = max(gzipQ, q)
			case "identity":
				identityQ = max(identityQ, q)
			}
		}
	}
	return gzipQ > 0 && gzipQ >= identityQ
}

type gzipResponse struct {
	http.ResponseWriter
	code    int
	allow   bool
	head    bool
	started bool
	small   []byte
	zipped  *gzip.Writer
}

func (w *gzipResponse) WriteHeader(code int) {
	if code < 200 {
		w.ResponseWriter.WriteHeader(code)
		return
	}
	if w.code == 0 {
		w.code = code
	}
}
func (w *gzipResponse) start(size int) {
	if w.code == 0 {
		w.code = http.StatusOK
	}
	h := w.Header()
	eligible := size >= minGzipBytes && w.code != http.StatusNoContent && w.code != http.StatusNotModified && w.code != http.StatusPartialContent && h.Get("Content-Encoding") == "" && h.Get("Content-Range") == ""
	if eligible {
		varies := false
		for _, line := range h.Values("Vary") {
			for _, v := range strings.Split(line, ",") {
				if strings.EqualFold(strings.TrimSpace(v), "Accept-Encoding") || strings.TrimSpace(v) == "*" {
					varies = true
				}
			}
		}
		if !varies {
			h.Add("Vary", "Accept-Encoding")
		}
		if w.allow {
			h.Del("Content-Length")
			h.Del("Accept-Ranges")
			h.Set("Content-Encoding", "gzip")
			if !w.head {
				w.zipped = gzip.NewWriter(w.ResponseWriter)
			}
		}
	}
	w.ResponseWriter.WriteHeader(w.code)
	w.started = true
}
func (w *gzipResponse) output() io.Writer {
	if w.head {
		return io.Discard
	}
	if w.zipped != nil {
		return w.zipped
	}
	return w.ResponseWriter
}
func (w *gzipResponse) Write(data []byte) (int, error) {
	if !w.started {
		size := len(w.small) + len(data)
		if size < minGzipBytes {
			w.small = append(w.small, data...)
			return len(data), nil
		}
		w.start(size)
		if len(w.small) > 0 {
			if _, err := w.output().Write(w.small); err != nil {
				return 0, err
			}
			w.small = nil
		}
	}
	return w.output().Write(data)
}
func (w *gzipResponse) finish() error {
	if !w.started {
		w.start(len(w.small))
		if len(w.small) > 0 {
			_, err := w.output().Write(w.small)
			return err
		}
	}
	if w.zipped != nil {
		return w.zipped.Close()
	}
	return nil
}
func compressAPI(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "" {
			next.ServeHTTP(w, r)
			return
		}
		response := gzipResponse{ResponseWriter: w, head: r.Method == http.MethodHead, allow: acceptsGzip(r.Header.Values("Accept-Encoding"))}
		next.ServeHTTP(&response, r)
		if err := response.finish(); err != nil {
			log.Printf("write API response: %v", err)
		}
	})
}
