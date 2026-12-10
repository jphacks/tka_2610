package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"io"

	"golang.org/x/image/webp"
)

// The WebP still decoder does not read ANMF chunks. Treat an animation like a
// GIF: decode its first frame and composite it at its offset on the canvas.
func firstWebPFrame(data []byte, canvas image.Rectangle) (image.Image, image.Point, error) {
	for p := 12; p+8 <= len(data); {
		n := uint64(binary.LittleEndian.Uint32(data[p+4:]))
		if n > uint64(len(data)-p-8) {
			break
		}
		if string(data[p:p+4]) == "ANMF" {
			content := data[p+8 : p+8+int(n)]
			if len(content) < 24 {
				break
			}
			u24 := func(b []byte) int { return int(b[0]) | int(b[1])<<8 | int(b[2])<<16 }
			pos := image.Pt(2*u24(content), 2*u24(content[3:]))
			w, h := 1+u24(content[6:]), 1+u24(content[9:])
			if !image.Rect(pos.X, pos.Y, pos.X+w, pos.Y+h).In(canvas) {
				break
			}
			// Supply the extended header as well, since lossy frames can carry a separate ALPH chunk.
			header := []byte("RIFF\x00\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00")
			payload := content[16:]
			if string(payload[:4]) == "ALPH" {
				header[20] = 0x10
			}
			copy(header[24:30], content[6:12])
			binary.LittleEndian.PutUint32(header[4:8], uint32(len(header)+len(payload)-8))
			img, err := webp.Decode(io.MultiReader(bytes.NewReader(header), bytes.NewReader(payload)))
			if err != nil {
				return nil, image.Point{}, err
			}
			if img.Bounds().Dx() != w || img.Bounds().Dy() != h {
				break
			}
			return img, pos, nil
		}
		p += 8 + int(n+n%2)
	}
	return nil, image.Point{}, errors.New("WebP のフレームを読み込めません")
}
