package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"memoria/media"
)

type memoryFormat struct {
	kind, ext, mime   string
	mimes, extensions []string
}

var memoryFormats = []memoryFormat{
	{"photo", "jpg", "image/jpeg", []string{"image/jpeg", "image/png", "image/webp", "image/gif"}, []string{"jpg", "jpeg", "png", "webp", "gif"}},
	{"video", "mp4", "video/mp4", []string{"video/mp4"}, []string{"mp4", "m4v"}},
	{"video", "mov", "video/quicktime", []string{"video/quicktime"}, []string{"mov"}},
	{"video", "webm", "video/webm", []string{"video/webm"}, []string{"webm"}},
	{"audio", "m4a", "audio/mp4", []string{"audio/mp4", "audio/x-m4a", "audio/m4a"}, []string{"m4a"}},
	{"audio", "aac", "audio/aac", []string{"audio/aac"}, []string{"aac"}},
	{"audio", "mp3", "audio/mpeg", []string{"audio/mpeg"}, []string{"mp3"}},
	{"audio", "weba", "audio/webm", []string{"audio/webm"}, nil},
	{"audio", "ogg", "audio/ogg", []string{"audio/ogg"}, []string{"ogg", "oga", "opus"}},
	{"audio", "wav", "audio/wav", []string{"audio/wav", "audio/x-wav", "audio/wave"}, []string{"wav"}},
}

func identifyMemory(contentType, fileName string) (memoryFormat, error) {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(fileName), "."))
	mime, _, _ := strings.Cut(contentType, ";")
	mime = strings.ToLower(strings.TrimSpace(mime))
	var byType, byExt *memoryFormat
	for i := range memoryFormats {
		f := &memoryFormats[i]
		if slices.Contains(f.mimes, mime) {
			byType = f
		}
		if slices.Contains(f.extensions, ext) {
			byExt = f
		}
	}
	if byType != nil && byExt != nil && byType.kind != byExt.kind {
		ambiguous := (ext == "webm" || ext == "mp4") && byType.kind != "photo" && byExt.kind != "photo"
		if !ambiguous {
			return memoryFormat{}, bad("ファイルの種類と拡張子が合いません")
		}
	}
	if byType != nil {
		return *byType, nil
	}
	if byExt != nil {
		return *byExt, nil
	}
	return memoryFormat{}, bad("写真 (JPEG・PNG・WebP)、動画 (MP4・MOV・WebM)、声 (M4A・MP3・WebM・OGG・WAV) を送ってください")
}
func cleanCaption(value string) (string, error) {
	value = strings.TrimSpace(value)
	if !utf8.ValidString(value) {
		return "", bad("ひとことが正しくありません")
	}
	if utf8.RuneCountInString(value) > 80 {
		return "", bad("ひとことは 80 文字までにしてください")
	}
	return value, nil
}
func memoryMeasure(value, label string, max float64) (*int, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	n, err := strconv.ParseFloat(value, 64)
	if err != nil || math.IsNaN(n) || n < 0 || n > max {
		return nil, bad(label + "の値が正しくありません")
	}
	rounded := int(math.Round(n))
	return &rounded, nil
}

func (s *Server) registerMemories(m *http.ServeMux) {
	route(m, "POST /api/artworks/{id}/memories", 201, s.uploadMemory)
	route(m, "PATCH /api/artworks/{id}/memories/{memory}", 200, s.patchMemory)
	route(m, "DELETE /api/artworks/{id}/memories/{memory}", 204, s.deleteMemory)
}

func memoryCapacity(ctx context.Context, q queryer, artwork string) error {
	var exists bool
	var count int
	err := q.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM artworks WHERE id=$1), (SELECT COUNT(*) FROM artwork_memories WHERE artwork_id=$1)", artwork).Scan(&exists, &count)
	if err != nil {
		return err
	}
	if !exists {
		return missing("作品が見つかりません")
	}
	if count >= 30 {
		return conflict("おもいでは 1 つの作品に 30 個までです")
	}
	return nil
}

type uploadedMemory struct {
	format                  memoryFormat
	file                    string
	thumb                   *string
	bytes                   int64
	duration, width, height *int
	caption                 string
}

func (s *Server) storeMemory(ctx context.Context, id string, p *multipart.Part, u *uploadedMemory) error {
	format, err := identifyMemory(p.Header.Get("Content-Type"), p.FileName())
	if err != nil {
		return err
	}
	limit := int64(20 << 20)
	label := "写真"
	if format.kind == "audio" {
		label = "声"
	}
	if format.kind == "video" {
		limit = 100 << 20
		label = "動画"
	}
	tooLarge := apiError{413, fmt.Sprintf("%sは %d MB までにしてください", label, limit>>20)}
	tag := id + "-" + uuid.NewString()[:8]
	file := tag + "." + format.ext
	if format.kind == "photo" {
		b, err := io.ReadAll(io.LimitReader(p, limit+1))
		if err != nil {
			return err
		}
		if int64(len(b)) > limit {
			return tooLarge
		}
		if len(b) == 0 {
			return bad("ファイルが空です")
		}
		img, err := media.ProcessPhoto(b)
		if err != nil {
			return bad("写真を読み込めません: " + err.Error())
		}
		thumb := tag + "-thumb.jpg"
		if err := s.writeMedia(ctx, []mediaFile{{"memories/" + file, img.DisplayJPEG}, {"memories/" + thumb, img.ThumbJPEG}}); err != nil {
			return err
		}
		u.thumb = &thumb
		u.bytes = int64(len(img.DisplayJPEG))
		u.width = &img.Width
		u.height = &img.Height
	} else {
		n, err := s.saveFile(ctx, "memories/"+file, p, limit)
		if err != nil {
			var api apiError
			if errors.As(err, &api) && api.status == 413 {
				return tooLarge
			}
			return err
		}
		if n == 0 {
			s.removeFile(context.WithoutCancel(ctx), "memories/"+file)
			return bad("ファイルが空です")
		}
		u.bytes = n
	}
	u.format = format
	u.file = file
	return nil
}

const memoryColumns = "id,artwork_id,kind,file,thumb_file,mime,bytes,duration_ms,width,height,caption,created_at"

func (s *Server) memoryResult(ctx context.Context, q queryer, art string, query string, args ...any) (Memory, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return Memory{}, err
	}
	defer rows.Close()
	out := make(map[string][]Memory)
	if err := s.scanCollectionMemories(rows, out); err != nil {
		return Memory{}, err
	}
	if len(out[art]) != 1 {
		return Memory{}, missing("おもいでが見つかりません")
	}
	return out[art][0], nil
}

func (s *Server) uploadMemory(r *http.Request) (any, error) {
	ctx := r.Context()
	art, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return nil, bad("作品の ID が正しくありません")
	}
	if err := memoryCapacity(ctx, s.DB, art.String()); err != nil {
		return nil, err
	}
	reader, err := r.MultipartReader()
	if err != nil {
		return nil, bad("フォームの形式が正しくありません")
	}
	id := uuid.NewString()
	u := uploadedMemory{}
	saved := false
	defer func() {
		if !saved && u.file != "" {
			s.removeFile(context.WithoutCancel(ctx), "memories/"+u.file)
			if u.thumb != nil {
				s.removeFile(context.WithoutCancel(ctx), "memories/"+*u.thumb)
			}
		}
	}()
	var width, height *int
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, memoryFormError(err)
		}
		name := part.FormName()
		switch name {
		case "file":
			if u.file == "" {
				if err = s.storeMemory(ctx, id, part, &u); err != nil {
					return nil, err
				}
			}
		case "caption", "duration_ms", "width", "height":
			b, err := io.ReadAll(part)
			if err != nil {
				return nil, memoryFormError(err)
			}
			switch name {
			case "caption":
				u.caption, err = cleanCaption(string(b))
			case "duration_ms":
				u.duration, err = memoryMeasure(string(b), "長さ", 86400000)
			case "width":
				width, err = memoryMeasure(string(b), "幅", 20000)
			case "height":
				height, err = memoryMeasure(string(b), "高さ", 20000)
			}
			if err != nil {
				return nil, err
			}
		}
		if err = part.Close(); err != nil {
			return nil, memoryFormError(err)
		}
	}
	if u.file == "" {
		return nil, bad("ファイルを選んでください")
	}
	switch u.format.kind {
	case "photo":
		u.duration = nil
	case "video":
		u.width = width
		u.height = height
	}
	var result Memory
	err = s.transact(ctx, func(q queryer) error {
		if err := memoryCapacity(ctx, q, art.String()); err != nil {
			return err
		}
		var err error
		result, err = s.memoryResult(ctx, q, art.String(), "INSERT INTO artwork_memories(id,artwork_id,kind,file,thumb_file,mime,bytes,duration_ms,width,height,caption) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING "+memoryColumns, id, art.String(), u.format.kind, u.file, u.thumb, u.format.mime, u.bytes, u.duration, u.width, u.height, u.caption)
		return err
	})
	saved = err == nil
	return result, err
}

func memoryFormError(err error) error {
	var large *http.MaxBytesError
	if errors.As(err, &large) {
		return err
	}
	return bad("フォームの形式が正しくありません")
}

func memoryIDs(r *http.Request) (string, string, error) {
	a, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return "", "", bad("作品の ID が正しくありません")
	}
	m, err := uuid.Parse(r.PathValue("memory"))
	if err != nil {
		return "", "", bad("おもいでの ID が正しくありません")
	}
	return a.String(), m.String(), nil
}
func (s *Server) patchMemory(r *http.Request) (any, error) {
	a, m, err := memoryIDs(r)
	if err != nil {
		return nil, err
	}
	var body struct{ Caption *string }
	if err := jsonBody(r, &body); err != nil {
		return nil, err
	}
	if body.Caption == nil {
		return nil, bad("ひとことを指定してください")
	}
	caption, err := cleanCaption(*body.Caption)
	if err != nil {
		return nil, err
	}
	return s.memoryResult(r.Context(), s.DB, a, "UPDATE artwork_memories SET caption=$3 WHERE id=$1 AND artwork_id=$2 RETURNING "+memoryColumns, m, a, caption)
}
func (s *Server) deleteMemory(r *http.Request) (any, error) {
	a, m, err := memoryIDs(r)
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	var file string
	var thumb *string
	err = s.DB.QueryRowContext(ctx, "DELETE FROM artwork_memories WHERE id=$1 AND artwork_id=$2 RETURNING file,thumb_file", m, a).Scan(&file, &thumb)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, missing("おもいでが見つかりません")
	}
	if err != nil {
		return nil, err
	}
	s.removeFile(context.WithoutCancel(ctx), "memories/"+file)
	if thumb != nil {
		s.removeFile(context.WithoutCancel(ctx), "memories/"+*thumb)
	}
	return nil, nil
}

func (s *Server) cleanupOrphans(ctx context.Context) error {
	rows, err := s.DB.QueryContext(ctx, "SELECT file FROM artwork_memories UNION SELECT thumb_file FROM artwork_memories WHERE thumb_file IS NOT NULL")
	if err != nil {
		return err
	}
	known := map[string]bool{}
	for rows.Next() {
		var f string
		if err := rows.Scan(&f); err != nil {
			rows.Close()
			return err
		}
		known[f] = true
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	entries, err := os.ReadDir(filepath.Join(s.MediaDir, "memories"))
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.Type().IsRegular() && !known[entry.Name()] {
			s.removeFile(ctx, "memories/"+entry.Name())
		}
	}
	return nil
}
