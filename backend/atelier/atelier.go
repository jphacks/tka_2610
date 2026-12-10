// Package atelier reads the bundled sample artworks for local and Worker installations.
package atelier

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"memoria/media"
)

// Item describes source files and metadata for an artwork in the atelier catalog.
type Item struct {
	AssetID string `json:"assetId"`
	Title   string `json:"titleJa"`
	Memo    string `json:"memo"`
	MadeOn  string `json:"madeOn"`
	Model   string `json:"model"`
	Photo   string `json:"photo"`
}

// SeedItem contains the fields persisted for a new sample artwork.
type SeedItem struct {
	ID          string      `json:"id"`
	Title       string      `json:"title"`
	Memo        string      `json:"memo"`
	MadeOn      string      `json:"made_on"`
	ImageFile   string      `json:"image_file"`
	ModelFile   string      `json:"model_file"`
	ImageWidth  int         `json:"image_width"`
	ImageHeight int         `json:"image_height"`
	Tint        string      `json:"tint"`
	Size        *[3]float64 `json:"size"`
}

// Catalog loads the optional catalog and checks its dates.
func Catalog(dir string) ([]Item, error) {
	b, err := os.ReadFile(filepath.Join(dir, "catalog.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var items []Item
	if err := json.Unmarshal(b, &items); err != nil {
		return nil, err
	}
	for _, item := range items {
		if _, err := time.Parse(time.DateOnly, item.MadeOn); err != nil {
			return nil, fmt.Errorf("%s: %w", item.AssetID, err)
		}
	}
	return items, nil
}

// ID is stable across versions and installations.
func (item Item) ID() string {
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte("memory-museum/atelier/"+item.AssetID)).String()
}

// Image loads a sample and prepares its JPEGs.
func (item Item) Image(dir string) (media.ProcessedImage, error) {
	b, err := os.ReadFile(filepath.Join(dir, item.Photo))
	if err != nil {
		return media.ProcessedImage{}, err
	}
	return media.Process(b)
}

// ModelBytes validates the sample model before copying it to media storage.
func (item Item) ModelBytes(dir string) ([]byte, error) {
	b, err := os.ReadFile(filepath.Join(dir, item.Model))
	if err != nil {
		return nil, err
	}
	return b, media.ValidateGLB(b)
}

// Prepare builds a seed row and the files that its URLs refer to.
func (item Item) Prepare(dir string) (SeedItem, map[string][]byte, error) {
	p, err := item.Image(dir)
	if err != nil {
		return SeedItem{}, nil, err
	}
	model, err := item.ModelBytes(dir)
	if err != nil {
		return SeedItem{}, nil, err
	}
	id := item.ID()
	s := SeedItem{ID: id, Title: item.Title, Memo: item.Memo, MadeOn: item.MadeOn, ImageFile: id + "-seed.jpg", ModelFile: id + "-seed.glb", ImageWidth: p.DisplayWidth, ImageHeight: p.DisplayHeight, Tint: p.Tint}
	if size, err := media.MeasureGLB(model); err == nil {
		s.Size = &size
	}
	return s, map[string][]byte{"images/" + s.ImageFile: p.DisplayJPEG, "thumbs/" + s.ImageFile: p.ThumbJPEG, "models/" + s.ModelFile: model}, nil
}
