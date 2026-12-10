// Package media processes uploaded photos and exhibition models.
package media

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"math"
	"runtime"

	_ "golang.org/x/image/bmp"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// ProcessedPhoto contains the Web display image and its square thumbnail.
type ProcessedPhoto struct {
	DisplayJPEG, ThumbJPEG []byte
	Width, Height          int
}

// ProcessedImage also includes a texture for the model and the thumbnail background color.
type ProcessedImage struct {
	DisplayJPEG, ThumbJPEG, TextureJPEG []byte
	DisplayWidth, DisplayHeight         int
	Tint                                string
}

// Decode composites transparency over white and applies the camera orientation.
func Decode(data []byte) (*image.RGBA, error) {
	return decodePhoto(data, 0)
}

func decodePhoto(data []byte, longest int) (*image.RGBA, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		if errors.Is(err, image.ErrFormat) {
			return nil, errors.New("対応していない画像形式です (JPEG / PNG / WebP を選んでください)")
		}
		return nil, fmt.Errorf("画像を読み込めません: %w", err)
	}
	// Bound the decoded allocation, as image::ImageReader does.
	if cfg.Width <= 0 || cfg.Height <= 0 || uint64(cfg.Width)*uint64(cfg.Height) > 512*1024*1024/4 {
		return nil, errors.New("画像を読み込めません: 画像が大きすぎます")
	}
	w, h := cfg.Width, cfg.Height
	if longest > 0 && min(w, h) < 16 {
		return nil, errors.New("画像が小さすぎます")
	}
	bounds := image.Rect(0, 0, w, h)
	if longest > 0 && max(w, h) > 2048 && runtime.GOOS == "js" {
		// Reclaim the previous upload before allocating a camera-sized decoder buffer.
		runtime.GC()
	}
	var src image.Image
	var offset image.Point
	if format == "webp" && len(data) >= 30 && string(data[12:16]) == "VP8X" && data[20]&2 != 0 {
		src, offset, err = firstWebPFrame(data, bounds)
	} else {
		src, _, err = image.Decode(bytes.NewReader(data))
		if err == nil {
			offset = src.Bounds().Min
		}
	}
	if err != nil {
		return nil, fmt.Errorf("画像を読み込めません: %w", err)
	}
	if longest > 0 && max(w, h) > longest {
		ratio := float64(longest) / float64(max(w, h))
		nw, nh := max(1, int(math.Round(float64(w)*ratio))), max(1, int(math.Round(float64(h)*ratio)))
		dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
		// Resize the original decoder's YCbCr, NRGBA or grayscale pixels before
		// allocating an RGB canvas or applying EXIF. Camera-sized inputs would
		// otherwise need two extra full-resolution buffers.
		draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src)
		dest := dst.Bounds()
		if offset != (image.Point{}) || src.Bounds().Size() != bounds.Size() {
			dest = image.Rect(int(math.Round(float64(offset.X)*ratio)), int(math.Round(float64(offset.Y)*ratio)), int(math.Round(float64(offset.X+src.Bounds().Dx())*ratio)), int(math.Round(float64(offset.Y+src.Bounds().Dy())*ratio)))
		}
		xdraw.ApproxBiLinear.Scale(dst, dest, src, src.Bounds(), draw.Over, nil)
		return orient(dst, exifOrientation(data)), nil
	}
	rgba := image.NewRGBA(bounds)
	draw.Draw(rgba, rgba.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(rgba, image.Rectangle{Min: offset, Max: offset.Add(src.Bounds().Size())}, src, src.Bounds().Min, draw.Over)
	return orient(rgba, exifOrientation(data)), nil
}
func orient(rgba *image.RGBA, orientation int) *image.RGBA {
	w, h := rgba.Bounds().Dx(), rgba.Bounds().Dy()
	if orientation < 2 || orientation > 8 {
		return rgba
	}
	dstBounds := rgba.Bounds()
	if orientation >= 5 {
		dstBounds = image.Rect(0, 0, h, w)
	}
	dst := image.NewRGBA(dstBounds)
	for y := range h {
		for x := range w {
			var dx, dy int
			switch orientation {
			case 2:
				dx, dy = w-1-x, y
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dx, dy = x, h-1-y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			dst.SetRGBA(dx, dy, rgba.RGBAAt(x, y))
		}
	}
	return dst
}

func fit(src *image.RGBA, longest int) *image.RGBA {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	if max(w, h) <= longest {
		return src
	}
	ratio := float64(longest) / float64(max(w, h))
	return resize(src, max(1, int(math.Round(float64(w)*ratio))), max(1, int(math.Round(float64(h)*ratio))))
}

func resize(src *image.RGBA, w, h int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	if runtime.GOOS == "js" {
		// The kernel scaler allocates a rows-by-output-width temporary of float64 RGBA.
		xdraw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	} else {
		xdraw.BiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	}
	return dst
}

func thumbnail(src *image.RGBA) *image.RGBA {
	// Clip in source coordinates so very wide images never allocate an oversized intermediate.
	b := src.Bounds()
	side := min(b.Dx(), b.Dy())
	x, y := b.Min.X+(b.Dx()-side)/2, b.Min.Y+(b.Dy()-side)/2
	return resize(src.SubImage(image.Rect(x, y, x+side, y+side)).(*image.RGBA), 400, 400)
}

func encodeJPEG(src image.Image, quality int) ([]byte, error) {
	var buf bytes.Buffer
	err := jpeg.Encode(&buf, src, &jpeg.Options{Quality: quality})
	return buf.Bytes(), err
}

func pastel(src *image.RGBA) string {
	var sum [3]int64
	for y := range src.Bounds().Dy() {
		for x := range src.Bounds().Dx() {
			p := src.RGBAAt(x, y)
			sum[0] += int64(p.R)
			sum[1] += int64(p.G)
			sum[2] += int64(p.B)
		}
	}
	n := int64(src.Bounds().Dx() * src.Bounds().Dy())
	mix := func(i int, cream int64) int64 { return (sum[i]/n)*45/100 + cream*55/100 }
	return fmt.Sprintf("#%02x%02x%02x", mix(0, 251), mix(1, 244), mix(2, 236))
}

func processPhoto(data []byte) (ProcessedPhoto, *image.RGBA, *image.RGBA, error) {
	longest := 0
	if runtime.GOOS == "js" {
		longest = 1600
	}
	src, err := decodePhoto(data, longest)
	if err != nil {
		return ProcessedPhoto{}, nil, nil, err
	}
	if longest == 0 && min(src.Bounds().Dx(), src.Bounds().Dy()) < 16 {
		return ProcessedPhoto{}, nil, nil, errors.New("画像が小さすぎます")
	}
	display := fit(src, 1600)
	thumb := thumbnail(display)
	fullJPEG, err := encodeJPEG(display, 86)
	if err != nil {
		return ProcessedPhoto{}, nil, nil, err
	}
	thumbJPEG, err := encodeJPEG(thumb, 80)
	return ProcessedPhoto{fullJPEG, thumbJPEG, display.Bounds().Dx(), display.Bounds().Dy()}, display, thumb, err
}

// ProcessPhoto prepares an uploaded memory photo.
func ProcessPhoto(data []byte) (ProcessedPhoto, error) {
	p, _, _, err := processPhoto(data)
	return p, err
}

// Process prepares the images for a newly registered artwork.
func Process(data []byte) (ProcessedImage, error) {
	p, display, thumb, err := processPhoto(data)
	if err != nil {
		return ProcessedImage{}, err
	}
	tex, err := encodeJPEG(fit(display, 1024), 85)
	return ProcessedImage{p.DisplayJPEG, p.ThumbJPEG, tex, p.Width, p.Height, pastel(thumb)}, err
}

// TextureFromDisplay recreates the model texture following a category change.
func TextureFromDisplay(data []byte) ([]byte, int, int, error) {
	img, err := Decode(data)
	if err != nil {
		return nil, 0, 0, err
	}
	tex, err := encodeJPEG(fit(img, 1024), 85)
	return tex, img.Bounds().Dx(), img.Bounds().Dy(), err
}
