package main

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func TestNativeAPICompression(t *testing.T) {
	for _, tc := range []struct {
		name, accept                              string
		size                                      int
		status                                    int
		preEncoded, rangeHeader, compressed, vary bool
	}{
		{"default identity", "", 100, 200, false, false, false, true},
		{"gzip", "br, gzip", 100, 200, false, false, true, true},
		{"prioritize identity", "gzip;q=0.7, identity", 100, 200, false, false, false, true},
		{"gzip casing and parameters", "X-Gzip; Q=0.3", 32, 200, false, false, true, true},
		{"gzip forbidden", "br;q=1, gzip;q=0", 100, 200, false, false, false, true},
		{"invalid quality", "gzip;q=1.5", 100, 200, false, false, false, true},
		{"below threshold", "gzip", 31, 200, false, false, false, false},
		{"already encoded", "gzip", 100, 200, true, false, false, false},
		{"range", "gzip", 100, 206, false, true, false, false},
		{"no content", "gzip", 0, 204, false, false, false, false},
		{"not modified", "gzip", 0, 304, false, false, false, false},
		{"error message", "gzip", 100, 400, false, false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			payload := strings.Repeat("x", tc.size)
			h := compressAPI(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Vary", "Origin")
				w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
				if tc.preEncoded {
					w.Header().Set("Content-Encoding", "br")
				}
				if tc.rangeHeader {
					w.Header().Set("Content-Range", "bytes 0-99/200")
				}
				w.WriteHeader(tc.status)
				for i := 0; i < len(payload); i += 7 {
					_, _ = io.WriteString(w, payload[i:min(i+7, len(payload))])
				}
			}))
			r := httptest.NewRequest("GET", "/api/artworks", nil)
			r.Header.Set("Accept-Encoding", tc.accept)
			if tc.rangeHeader {
				r.Header.Set("Range", "bytes=0-99")
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			res := w.Result()
			defer res.Body.Close()
			if res.StatusCode != tc.status {
				t.Fatalf("status=%d", res.StatusCode)
			}
			if (res.Header.Get("Content-Encoding") == "gzip") != tc.compressed {
				t.Fatalf("encoding %s", res.Header)
			}
			vary := strings.Join(res.Header.Values("Vary"), ",")
			if !strings.Contains(vary, "Origin") || strings.Contains(vary, "Accept-Encoding") != tc.vary {
				t.Fatalf("vary=%s", vary)
			}
			var body io.Reader = res.Body
			if tc.compressed {
				if res.Header.Get("Content-Length") != "" {
					t.Fatal("retained uncompressed length")
				}
				gz, e := gzip.NewReader(body)
				if e != nil {
					t.Fatal(e)
				}
				defer gz.Close()
				body = gz
			}
			b, e := io.ReadAll(body)
			if e != nil || string(b) != payload {
				t.Fatalf("body=%q err=%v", b, e)
			}
		})
	}
}

func TestGzipHeadAdvertisesGetEncoding(t *testing.T) {
	h := compressAPI(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, strings.Repeat("x", 40)) }))
	req := httptest.NewRequest("HEAD", "/api/artworks", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Body.Len() != 0 || rr.Header().Get("Content-Encoding") != "gzip" || rr.Header().Get("Vary") != "Accept-Encoding" {
		t.Fatal(rr.Header(), rr.Body.Len())
	}
}
