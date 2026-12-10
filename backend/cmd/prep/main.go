// Command prep builds static Worker assets and seed metadata.
package main

import (
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"memoria/atelier"
)

//go:embed headers
var headers []byte

func write(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0644)
}

func writeJSON(path string, value any) error {
	b, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return write(path, b)
}

func museumModel(src, public, name string) (*string, error) {
	b, err := os.ReadFile(src)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	hash := sha256.Sum256(b)
	url := fmt.Sprintf("/media/museum/%s-%x.glb", name, hash[:6])
	return &url, write(filepath.Join(public, url), b)
}

func prepare(root string) error {
	cf := filepath.Join(root, "cloudflare")
	static := filepath.Join(root, "backend", "static")
	web := filepath.Join(root, "web", "dist")
	if _, err := os.Stat(filepath.Join(web, "index.html")); err != nil {
		return fmt.Errorf("web/dist を先にビルドしてください: %w", err)
	}
	stage, err := os.MkdirTemp(cf, ".prep-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	public := filepath.Join(stage, "public")
	for _, pair := range [][2]string{{web, public}, {filepath.Join(static, "home"), filepath.Join(public, "home-assets")}, {filepath.Join(static, "stage"), filepath.Join(public, "stage-assets")}} {
		if err := os.CopyFS(pair[1], os.DirFS(pair[0])); err != nil {
			return err
		}
	}
	if err := write(filepath.Join(public, "_headers"), headers); err != nil {
		return err
	}
	museum, err := museumModel(filepath.Join(static, "models", "home-empty.glb"), public, "museum")
	if err != nil {
		return err
	}
	rooms := map[string]string{}
	entries, err := os.ReadDir(filepath.Join(static, "models", "rooms"))
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) == ".glb" {
			id := strings.TrimSuffix(entry.Name(), ".glb")
			url, err := museumModel(filepath.Join(static, "models", "rooms", entry.Name()), public, "room-"+id)
			if err != nil {
				return err
			}
			if url != nil {
				rooms[id] = *url
			}
		}
	}
	dir := filepath.Join(static, "atelier")
	items, err := atelier.Catalog(dir)
	if err != nil {
		return err
	}
	seeds := make([]atelier.SeedItem, 0, len(items))
	for _, item := range items {
		seed, files, err := item.Prepare(dir)
		if err != nil {
			return fmt.Errorf("%s: %w", item.AssetID, err)
		}
		for path, data := range files {
			if err := write(filepath.Join(public, "media", path), data); err != nil {
				return err
			}
		}
		seeds = append(seeds, seed)
	}
	if err := writeJSON(filepath.Join(stage, "generated", "museum.json"), map[string]any{"museum_model_url": museum, "rooms": rooms}); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(stage, "generated", "seed.json"), seeds); err != nil {
		return err
	}
	// Replace generated files after every input and image has been processed successfully.
	if err := os.RemoveAll(filepath.Join(cf, "public")); err != nil {
		return err
	}
	if err := os.Rename(public, filepath.Join(cf, "public")); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(cf, "generated"), 0755); err != nil {
		return err
	}
	for _, name := range []string{"museum.json", "seed.json"} {
		if err := os.Rename(filepath.Join(stage, "generated", name), filepath.Join(cf, "generated", name)); err != nil {
			return err
		}
	}
	fmt.Printf("[Seed] %d artworks\n", len(seeds))
	return nil
}

func main() {
	if err := prepare(".."); err != nil {
		log.Fatal(err)
	}
}
