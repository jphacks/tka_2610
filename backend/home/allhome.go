package home

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
)

// Art pairs a registered artwork ID with its optional model measurements.
type Art struct {
	ID   string
	Size *ArtSize
}

// AllHome preserves all-age floors and the artworks explicitly removed from display.
type AllHome struct {
	Floors []Layout `json:"floors"`
	Hidden []string `json:"hidden"`
}

// RoomInfo identifies a single age and floor in the room APIs.
type RoomInfo struct {
	ID    string `json:"id"`
	Age   int    `json:"age"`
	Floor int    `json:"floor"`
	Name  string `json:"name"`
}

// AllRoomInfo derives a stable UUID and name for an all-age floor.
func AllRoomInfo(floor int) RoomInfo {
	id := uuid.NewSHA1(uuid.NameSpaceURL, []byte(fmt.Sprintf("memoria:all-ages:%d", floor))).String()
	name := "すべてのおへや"
	if floor != 0 {
		name = fmt.Sprintf("すべてのおへや %d", floor+1)
	}
	return RoomInfo{id, -1, floor, name}
}
func artSizes(arts []Art) Sizes {
	m := Sizes{}
	for _, a := range arts {
		if a.Size != nil {
			m[a.ID] = *a.Size
		}
	}
	return m
}
func placeAll(l Layout, sizes Sizes, a Art) []Object {
	objects := PlaceOrFurnish(l, sizes, a.ID, a.Size)
	suffix := strings.ReplaceAll(a.ID, "-", "")
	var old string
	for i := range objects {
		o := &objects[i]
		if o.Kind == "furniture" {
			old = o.ID
			o.ID = "all-f-" + suffix
		} else {
			o.ID = "all-a-" + suffix
			if old != "" && o.ParentID == old {
				o.ParentID = "all-f-" + suffix
			}
		}
	}
	return objects
}

// Reconcile retains edits and places newly registered artworks in the lowest available floor.
func (h *AllHome) Reconcile(arts []Art) error {
	existing := map[string]bool{}
	for _, a := range arts {
		existing[a.ID] = true
	}
	sizes := artSizes(arts)
	placed := map[string]bool{}
	// Build each replacement before exposing it so a failed repair preserves the saved house.
	floors := make([]Layout, 0, len(h.Floors))
	for _, old := range h.Floors {
		l := old
		l.Objects = make([]Object, 0, len(old.Objects))
		for _, o := range old.Objects {
			if o.Kind != "artwork" || existing[o.ArtworkID] {
				l.Objects = append(l.Objects, o)
			}
		}
		raw, err := json.Marshal(l)
		if err != nil {
			return err
		}
		l, err = ParseLayout(raw)
		if err != nil {
			return err
		}
		if CheckPlacement(l, sizes) != nil {
			l, _, err = RepairLayout(raw, sizes)
			if err != nil {
				return err
			}
		}
		for _, o := range l.Objects {
			if o.Kind == "artwork" {
				if placed[o.ArtworkID] {
					return fmt.Errorf("同じ作品が複数のおへやに飾られています")
				}
				placed[o.ArtworkID] = true
			}
		}
		floors = append(floors, l)
	}
	hidden := []string{}
	for _, id := range h.Hidden {
		if existing[id] && !placed[id] {
			hidden = append(hidden, id)
		}
	}
	slices.Sort(hidden)
	hidden = slices.Compact(hidden)
	if len(floors) == 0 {
		floors = append(floors, DefaultLayout())
	}
	for _, a := range arts {
		if placed[a.ID] || slices.Contains(hidden, a.ID) {
			continue
		}
		added := false
		for i, l := range floors {
			if objs := placeAll(l, sizes, a); len(objs) > 0 {
				floors[i].Objects = append(l.Objects, objs...)
				added = true
				break
			}
		}
		if !added {
			l := DefaultLayout()
			objs := placeAll(l, sizes, a)
			if len(objs) == 0 {
				return fmt.Errorf("作品 %s を空のおへやにも置けませんでした", a.ID)
			}
			l.Objects = append(l.Objects, objs...)
			floors = append(floors, l)
		}
		placed[a.ID] = true
	}
	h.Floors, h.Hidden = floors, hidden
	return nil
}

// SaveFloor updates one floor and records which artworks the user removed.
func (h *AllHome) SaveFloor(floor int, l Layout, arts []Art) error {
	if floor < 0 || floor >= len(h.Floors) {
		return fmt.Errorf("そのおへやはありません")
	}
	existing := map[string]bool{}
	for _, a := range arts {
		existing[a.ID] = true
	}
	after := map[string]bool{}
	for _, o := range l.Objects {
		if o.Kind == "artwork" {
			if !existing[o.ArtworkID] {
				return fmt.Errorf("配置に、登録されていない作品が含まれています")
			}
			after[o.ArtworkID] = true
		}
	}
	for i, f := range h.Floors {
		if i != floor {
			for _, o := range f.Objects {
				if o.Kind == "artwork" && after[o.ArtworkID] {
					return fmt.Errorf("別の「すべてのおへや」に飾られている作品が含まれています")
				}
			}
		}
	}
	if e := CheckPlacement(l, artSizes(arts)); e != nil {
		return e
	}
	hidden := []string{}
	for _, id := range h.Hidden {
		if !after[id] {
			hidden = append(hidden, id)
		}
	}
	for _, o := range h.Floors[floor].Objects {
		if o.Kind == "artwork" && !after[o.ArtworkID] {
			hidden = append(hidden, o.ArtworkID)
		}
	}
	slices.Sort(hidden)
	h.Hidden = slices.Compact(hidden)
	h.Floors[floor] = l
	return nil
}

// Display redisplays a hidden artwork on the requested floor when enough space is available.
func (h *AllHome) Display(floor int, id string, arts []Art) (bool, error) {
	idx := slices.IndexFunc(arts, func(a Art) bool { return a.ID == id })
	if idx < 0 {
		return false, fmt.Errorf("作品が見つかりません")
	}
	if floor < 0 || floor >= len(h.Floors) {
		return false, fmt.Errorf("そのおへやはありません")
	}
	l := h.Floors[floor]
	if l.Artwork(id) != nil {
		return true, nil
	}
	for _, f := range h.Floors {
		if f.Artwork(id) != nil {
			return false, fmt.Errorf("別の「すべてのおへや」に飾られています")
		}
	}
	objs := placeAll(l, artSizes(arts), arts[idx])
	if len(objs) == 0 {
		return false, nil
	}
	if err := h.SaveFloor(floor, withObjects(l, objs...), arts); err != nil {
		return false, err
	}
	return true, nil
}
