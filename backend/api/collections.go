package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
)

type collectionError = apiError

func collectionBody(r *http.Request, v any) error {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || (mediaType != "application/json" && !(strings.HasPrefix(mediaType, "application/") && strings.HasSuffix(mediaType, "+json"))) {
		return collectionError{415, "Expected request with Content-Type: application/json"}
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return err
	}
	body = bytes.TrimSpace(body)
	if !json.Valid(body) {
		return bad("送信データを読み取れません")
	}
	if body[0] != '{' || json.Unmarshal(body, v) != nil {
		return collectionError{422, "送信データの項目を確認してください"}
	}
	return nil
}

type collectionJSON = map[string]any

func (s *Server) registerCollections(m *http.ServeMux) {
	route(m, "GET /api/albums", 200, s.listAlbums)
	route(m, "POST /api/albums", 201, s.createAlbum)
	route(m, "GET /api/albums/{id}", 200, s.getAlbum)
	route(m, "PATCH /api/albums/{id}", 200, s.updateAlbum)
	route(m, "DELETE /api/albums/{id}", 204, s.deleteAlbum)
	route(m, "PUT /api/albums/{id}/artworks", 200, s.updateAlbumArtworks)
	route(m, "GET /api/recollections", 200, s.recollections)
	route(m, "GET /api/recollections/digest", 200, s.digest)
	route(m, "GET /api/recollections/miniature", 200, s.miniature)
	route(m, "GET /api/recollections/theater", 200, s.theater)
	route(m, "POST /api/artworks/memo-draft", 200, s.draftUpload)
	route(m, "POST /api/artworks/{id}/memo-draft", 200, s.draftSaved)
}
func collectionSeconds(ms int) string { return fmt.Sprintf("約%d秒", (ms+999)/1000) }
