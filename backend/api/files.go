package api

import (
	"bytes"
	"context"
	"errors"

	"io"
	"log"

	"os"
	"path"
	"path/filepath"
	"strings"
)

type mediaFile struct {
	name string
	data []byte
}

func mediaPathOK(name string) bool {
	dir, file, ok := strings.Cut(name, "/")
	if !ok || file == "" || strings.ContainsAny(file, "/\\") || file == "." || file == ".." {
		return false
	}
	switch dir {
	case "models", "images", "thumbs", "memories":
		return true
	}
	return false
}

// Worker MIME types must not depend on the host operating system's MIME database.
func mediaType(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".glb":
		return "model/gltf-binary"
	case ".mp4", ".m4v":
		return "video/mp4"
	case ".mov":
		return "video/quicktime"
	case ".webm":
		return "video/webm"
	case ".weba":
		return "audio/webm"
	case ".m4a":
		return "audio/mp4"
	case ".mp3":
		return "audio/mpeg"
	case ".wav":
		return "audio/wav"
	case ".ogg", ".oga":
		return "audio/ogg"
	case ".aac":
		return "audio/aac"
	default:
		return "application/octet-stream"
	}
}
func (s *Server) saveFile(ctx context.Context, name string, r io.Reader, limit int64) (int64, error) {
	if !mediaPathOK(name) {
		return 0, os.ErrInvalid
	}
	if !s.SQLite {
		target := filepath.Join(s.MediaDir, filepath.FromSlash(name))
		f, err := os.CreateTemp(filepath.Dir(target), ".upload-*")
		if err != nil {
			return 0, err
		}
		defer os.Remove(f.Name())
		n, err := io.Copy(f, io.LimitReader(r, limit+1))
		closeErr := f.Close()
		if err != nil {
			return 0, err
		}
		if closeErr != nil {
			return 0, closeErr
		}
		if n > limit {
			return 0, apiError{413, "ファイルが大きすぎます"}
		}
		return n, os.Rename(f.Name(), target)
	}
	const chunk = 1 << 20
	if _, err := s.DB.ExecContext(ctx, "INSERT INTO media_files(path,mime,size,chunk_size) VALUES ($1,$2,-1,$3)", name, mediaType(name), chunk); err != nil {
		return 0, err
	}
	var n int64
	err := func() error {
		buf := make([]byte, chunk)
		for idx := 0; ; idx++ {
			k, readErr := io.ReadFull(r, buf)
			if readErr != nil && !errors.Is(readErr, io.ErrUnexpectedEOF) && !errors.Is(readErr, io.EOF) {
				return readErr
			}
			if k > 0 {
				n += int64(k)
				if n > limit {
					return apiError{413, "ファイルが大きすぎます"}
				}
				if _, err := s.DB.ExecContext(ctx, "INSERT INTO media_chunks(path,idx,data) VALUES ($1,$2,$3)", name, idx, buf[:k]); err != nil {
					return err
				}
			}
			if readErr != nil {
				break
			}
		}
		_, err := s.DB.ExecContext(ctx, "UPDATE media_files SET size=$2 WHERE path=$1", name, n)
		return err
	}()
	if err != nil {
		s.removeFile(context.WithoutCancel(ctx), name)
	}
	return n, err
}
func (s *Server) removeFile(ctx context.Context, name string) {
	if !mediaPathOK(name) {
		return
	}
	var err error
	if s.SQLite {
		_, err = s.DB.ExecContext(ctx, "DELETE FROM media_files WHERE path=$1", name)
	} else {
		err = os.Remove(filepath.Join(s.MediaDir, name))
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("remove media %q: %v", name, err)
	}
}
func (s *Server) writeMedia(ctx context.Context, files []mediaFile) error {
	for i, f := range files {
		if _, err := s.saveFile(ctx, f.name, bytes.NewReader(f.data), int64(len(f.data))); err != nil {
			s.discard(ctx, files[:i])
			return err
		}
	}
	return nil
}
func (s *Server) discard(ctx context.Context, files []mediaFile) {
	for _, f := range files {
		s.removeFile(context.WithoutCancel(ctx), f.name)
	}
}
