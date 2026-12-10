package media

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestPhotoProducts(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 2400, 1200))
	img.SetNRGBA(0, 0, color.NRGBA{0, 0, 0, 128})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	photo, err := Process(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		data []byte
		w, h int
	}{{photo.DisplayJPEG, 1600, 800}, {photo.ThumbJPEG, 400, 400}, {photo.TextureJPEG, 1024, 512}} {
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(tc.data))
		if err != nil || cfg.Width != tc.w || cfg.Height != tc.h {
			t.Fatalf("expected %dx%d; got %v, %v", tc.w, tc.h, cfg, err)
		}
	}
	if photo.DisplayWidth != 1600 || photo.DisplayHeight != 800 || photo.Tint != "#fcf8f3" {
		t.Errorf("unexpected display metadata %d %d %s", photo.DisplayWidth, photo.DisplayHeight, photo.Tint)
	}
	for _, b := range [][]byte{nil, []byte("invalid")} {
		if _, err := Process(b); err == nil {
			t.Fatal("accepted invalid image")
		}
	}
}

func TestCameraOrientation(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 32, 64))
	for y := range 64 {
		for x := range 32 {
			c := color.RGBA{0, 0, 180, 255}
			if y < 32 {
				c = color.RGBA{220, 0, 0, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	original, err := encodeJPEG(img, 90)
	if err != nil {
		t.Fatal(err)
	}
	tag := []byte{'E', 'x', 'i', 'f', 0, 0, 'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0, 0x12, 1, 3, 0, 1, 0, 0, 0, 6, 0, 0, 0, 0, 0, 0, 0}
	data := append([]byte{255, 216, 255, 225}, binary.BigEndian.AppendUint16(nil, uint16(len(tag)+2))...)
	data = append(data, tag...)
	data = append(data, original[2:]...)
	src, err := Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	if src.Bounds().Dx() != 64 || src.Bounds().Dy() != 32 || src.RGBAAt(1, 1).B < 150 || src.RGBAAt(62, 1).R < 190 {
		t.Fatalf("bad EXIF rotation, %v", src.Bounds())
	}
}

func TestGeneratedModels(t *testing.T) {
	type form struct {
		style          string
		w, h           int
		expected       [3]float64
		photoW, photoH int
	}
	for _, tc := range []form{
		{"frame", 800, 600, [3]float64{.348, .248, .022}, 800, 533},
		{"stand", 800, 600, [3]float64{1.16, .845, .44}, 800, 600},
		{"stand", 300, 900, [3]float64{.56, 1.095, .44}, 300, 900},
	} {
		photo, err := encodeJPEG(image.NewRGBA(image.Rect(0, 0, tc.w, tc.h)), 80)
		if err != nil {
			t.Fatal(err)
		}
		data, err := BuildArtworkGLB(photo, tc.w, tc.h, tc.style)
		if err != nil {
			t.Fatal(err)
		}
		size, err := MeasureGLB(data)
		if err != nil {
			t.Fatal(err)
		}
		for i, v := range tc.expected {
			if math.Abs(size[i]-v) > 1e-5 {
				t.Fatalf("%s size= %v want %v", tc.style, size, tc.expected)
			}
		}
		if tc.style == "frame" && Generator(data) != OakFrameGenerator {
			t.Fatal("frame generator tag lost")
		}
		chunk, err := jsonChunk(data)
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Images      []struct{ BufferView int }
			BufferViews []struct{ ByteOffset, ByteLength int }
			Buffers     []struct{ ByteLength int }
		}
		if err := json.Unmarshal(chunk, &doc); err != nil {
			t.Fatal(err)
		}
		bin := data[20+len(chunk)+8:]
		if len(bin) != doc.Buffers[0].ByteLength || int(binary.LittleEndian.Uint32(data[8:])) != len(data) {
			t.Fatal("invalid GLB byte lengths")
		}
		for _, v := range doc.BufferViews {
			if v.ByteOffset%4 != 0 || v.ByteOffset+v.ByteLength > len(bin) {
				t.Fatal("invalid buffer view")
			}
		}
		v := doc.BufferViews[doc.Images[len(doc.Images)-1].BufferView]
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(bin[v.ByteOffset : v.ByteOffset+v.ByteLength]))
		if err != nil || cfg.Width != tc.photoW || cfg.Height != tc.photoH {
			t.Fatalf("embedded photo %v %v", cfg, err)
		}
	}
}

func TestMeasureAtelier(t *testing.T) {
	dir := "../static/atelier"
	b, err := os.ReadFile(filepath.Join(dir, "catalog.json"))
	if os.IsNotExist(err) {
		t.Skip("optional atelier assets not installed")
	}
	if err != nil {
		t.Fatal(err)
	}
	var items []struct {
		Model            string
		DimensionsMeters [3]float64
	}
	if err := json.Unmarshal(b, &items); err != nil {
		t.Fatal(err)
	}
	if len(items) == 0 {
		t.Fatal("empty catalog")
	}
	for _, item := range items {
		b, err := os.ReadFile(filepath.Join(dir, item.Model))
		if err != nil {
			t.Fatal(err)
		}
		size, err := MeasureGLB(b)
		if err != nil {
			t.Fatal(err)
		}
		for i, x := range size {
			if math.Abs(x-item.DimensionsMeters[i]) > .001 {
				t.Fatalf("%s: %v want %v", item.Model, size, item.DimensionsMeters)
			}
		}
	}
}

// Two opaque red frames move across a 32 x 16 transparent canvas.
func TestAnimatedWebPUsesFirstFrame(t *testing.T) {
	b, err := base64.StdEncoding.DecodeString("UklGRoQAAABXRUJQVlA4WAoAAAACAAAAHwAADwAAQU5JTQYAAAD/////AABBTk1GKAAAAAAAAAAAAA8AAA8AAGQAAAJWUDhMDwAAAC8PwAMABxD9j/4HIqL/AQBBTk1GKAAAAAgAAAAAAA8AAA8AAGQAAAJWUDhMDwAAAC8PwAMABxD9j/4HIqL/AQA=")
	if err != nil {
		t.Fatal(err)
	}
	img, err := Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds() != image.Rect(0, 0, 32, 16) || img.RGBAAt(3, 2) != (color.RGBA{255, 0, 0, 255}) || img.RGBAAt(29, 2) != (color.RGBA{255, 255, 255, 255}) {
		t.Fatalf("first frame canvas: %v", img.Bounds())
	}
}

func TestDisplayResizeBeforeCameraOrientation(t *testing.T) {
	// Left half is red; a clockwise camera rotation must put it at the top.
	img := image.NewNRGBA(image.Rect(0, 0, 128, 64))
	for y := range 64 {
		for x := range 128 {
			if x < 64 {
				img.SetNRGBA(x, y, color.NRGBA{255, 0, 0, 255})
			} else {
				img.SetNRGBA(x, y, color.NRGBA{0, 0, 255, 255})
			}
		}
	}
	tiff := []byte{'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0, 0x12, 1, 3, 0, 1, 0, 0, 0, 6, 0, 0, 0, 0, 0, 0, 0}
	for _, format := range []string{"jpeg", "png"} {
		var raw bytes.Buffer
		var src []byte
		if format == "jpeg" {
			if err := jpeg.Encode(&raw, img, nil); err != nil {
				t.Fatal(err)
			}
			app := append([]byte("Exif\x00\x00"), tiff...)
			src = append([]byte{255, 216, 255, 225}, binary.BigEndian.AppendUint16(nil, uint16(len(app)+2))...)
			src = append(src, app...)
			src = append(src, raw.Bytes()[2:]...)
		} else {
			if err := png.Encode(&raw, img); err != nil {
				t.Fatal(err)
			}
			const afterIHDR = 33
			tag := append([]byte("eXIf"), tiff...)
			src = append(src, raw.Bytes()[:afterIHDR]...)
			src = binary.BigEndian.AppendUint32(src, uint32(len(tiff)))
			src = append(src, tag...)
			src = binary.BigEndian.AppendUint32(src, crc32.ChecksumIEEE(tag))
			src = append(src, raw.Bytes()[afterIHDR:]...)
		}
		got, err := decodePhoto(src, 32)
		if err != nil {
			t.Fatal(format, err)
		}
		if got.Bounds() != image.Rect(0, 0, 16, 32) || got.RGBAAt(8, 4).R < 230 || got.RGBAAt(8, 28).B < 230 {
			t.Errorf("%s: orientation or resize incorrect: %v", format, got.Bounds())
		}
	}
}
