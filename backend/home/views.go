package home

import (
	"encoding/json"
	assets "memoria/static"
)

// HouseView reports the living room geometry and available model URL to the Web client.
func HouseView(urls map[string]string) map[string]any {
	var url *string
	if u, ok := urls[HubID]; ok {
		url = &u
	}
	room := map[string]any{
		"id": HubID, "name": HubName, "origin": [2]float64{0, 0}, "size": [2]float64{hubSide, hubSide},
		"model_url": url, "doors": []string{}, "cutaway": []string{"south", "east"},
	}
	return map[string]any{"wall_thickness": .24, "rooms": []map[string]any{room}}
}

// CatalogView exposes the shared read-only furniture, surface and material catalog to the Web client.
var CatalogView = func() map[string]any {
	var raw struct {
		KitVersion string `json:"kitVersion"`
		Assets     []struct{ ID, Name string }
		Themes     []struct {
			ID    string `json:"id"`
			Name  string `json:"name"`
			Wall  string `json:"wall"`
			Floor string `json:"floor"`
		}
		Materials map[string]struct {
			Tile        [2]float64 `json:"tileMeters"`
			BaseColor   string     `json:"baseColor"`
			Normal, Orm string
		}
	}
	if err := json.Unmarshal([]byte(assets.CatalogJSON), &raw); err != nil {
		panic(err)
	}
	items := make([]map[string]any, 0, len(raw.Assets))
	for _, item := range raw.Assets {
		a := GetAsset(item.ID)
		surfaceViews := make([]map[string]any, 0, len(a.Surfaces))
		for _, s := range a.Surfaces {
			surfaceViews = append(surfaceViews, map[string]any{"id": s.ID, "anchor": s.Anchor, "size": s.Size, "art_fit": ArtFit(s)})
		}
		var layer *string
		if a.Layer != "" {
			layer = &a.Layer
		}
		placement := a.Placement
		if placement == "" {
			placement = "floor"
		}
		items = append(items, map[string]any{
			"id": a.ID, "name": item.Name, "name_ja": a.NameJa,
			"file_url": "/home-assets/modules/" + a.ID + ".glb", "thumb_url": "/home-assets/thumbs/" + a.ID + ".webp",
			"category": a.Category, "placement": placement, "mount_height": a.MountHeight,
			"dimensions_meters": a.Dimensions, "top_anchor": a.TopAnchor, "layer": layer, "support": len(a.Surfaces) > 0,
			"surfaces": surfaceViews,
		})
	}
	mats := map[string]any{}
	for id, m := range raw.Materials {
		mats[id] = map[string]any{"tile_meters": m.Tile, "base_url": "/home-assets/textures/" + m.BaseColor, "normal_url": "/home-assets/textures/" + m.Normal, "orm_url": "/home-assets/textures/" + m.Orm}
	}
	return map[string]any{"kit_version": raw.KitVersion, "assets": items, "themes": raw.Themes, "materials": mats}
}()

// FitFor finds the display envelope for an artwork on a support, wall or floor.
func FitFor(l Layout, o Object) ([3]float64, bool) {
	if o.ParentID == "" {
		if o.Placement == "wall" {
			return wallArtFit, true
		}
		return floorArtFit, true
	}
	f := l.Furniture(o.ParentID)
	if f == nil {
		return [3]float64{}, false
	}
	a := GetAsset(f.AssetID)
	if a == nil {
		return [3]float64{}, false
	}
	surface := a.Surface(o.Surface)
	if surface == nil {
		return [3]float64{}, false
	}
	return ArtFit(*surface), true
}
