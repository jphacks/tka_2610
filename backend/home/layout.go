// Package home validates, positions and displays objects in a museum room.
package home

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"

	assets "memoria/static"
)

// SchemaVersion identifies the layout format with a single living room.
const SchemaVersion = 5

// KitVersion identifies the furniture kit used by newly saved layouts.
const KitVersion = "1.1.0-home"

// HubID is the living room identifier used in the house definition and floor placements.
const HubID = "hub"

// MaxObjects limits the total number of furniture items and artworks on one floor.
const MaxObjects = 120

// HubName is the living room name shown by the API.
const HubName = "中央のリビング"

// Layout stores the room finishes and placed objects on one floor.
type Layout struct {
	SchemaVersion int      `json:"schemaVersion"`
	KitVersion    string   `json:"kitVersion"`
	Rooms         Rooms    `json:"rooms"`
	Objects       []Object `json:"objects"`
}

// Rooms contains the finish settings keyed by room identifier.
type Rooms struct {
	Hub Room `json:"hub"`
}

// Room describes the size and finishes of a room in the saved layout.
type Room struct {
	Enabled bool   `json:"enabled"`
	Width   int    `json:"width"`
	Depth   int    `json:"depth"`
	Wall    string `json:"wall"`
	Floor   string `json:"floor"`
}

// Object stores either a furniture placement or an artwork placement, selected by Kind.
type Object struct {
	Kind      string     `json:"kind"`
	ID        string     `json:"id"`
	AssetID   string     `json:"assetId,omitempty"`
	ArtworkID string     `json:"artworkId,omitempty"`
	ParentID  string     `json:"parentId,omitempty"`
	RoomID    string     `json:"roomId,omitempty"`
	Surface   string     `json:"surface,omitempty"`
	Placement string     `json:"placement,omitempty"`
	Position  [3]float64 `json:"position"`
	RotationY float64    `json:"rotationY"`
}

// ArtSize records a measured model and the scaling and mounting rules for its type.
type ArtSize struct {
	Size          [3]float64
	Custom, Frame bool
}

// Sizes maps artwork IDs to available model measurements in metres.
type Sizes map[string]ArtSize

// Asset describes one model from the shared house kit.
type Asset struct {
	ID          string      `json:"id"`
	NameJa      string      `json:"nameJa"`
	Category    string      `json:"category"`
	Dimensions  [3]float64  `json:"dimensionsMeters"`
	Placement   string      `json:"placement"`
	MountHeight *float64    `json:"mountHeight"`
	TopAnchor   *[3]float64 `json:"topAnchor"`
	Layer       string      `json:"layer"`
	Surfaces    []Surface   `json:"surfaces"`
}

// Surface describes a furniture support surface in coordinates relative to the furniture.
type Surface struct {
	ID        string     `json:"id"`
	Anchor    [3]float64 `json:"anchor"`
	Size      [2]float64 `json:"size"`
	Clearance *float64   `json:"clearance"`
}

var catalog = func() map[string]*Asset {
	var c struct{ Assets []Asset }
	if err := json.Unmarshal([]byte(assets.CatalogJSON), &c); err != nil {
		panic(err)
	}
	m := map[string]*Asset{}
	for i := range c.Assets {
		a := &c.Assets[i]
		if len(a.Surfaces) == 0 && a.TopAnchor != nil {
			a.Surfaces = []Surface{{ID: "top", Anchor: *a.TopAnchor, Size: [2]float64{a.Dimensions[0] - .06, a.Dimensions[2] - .06}}}
		}
		m[a.ID] = a
	}
	return m
}()

// GetAsset returns the read-only catalog entry for an asset, or nil for an unknown ID.
func GetAsset(id string) *Asset { return catalog[id] }

// Surface returns a support surface by ID, using the top when the ID is empty.
func (a *Asset) Surface(id string) *Surface {
	if id == "" {
		id = "top"
	}
	for i := range a.Surfaces {
		if a.Surfaces[i].ID == id {
			return &a.Surfaces[i]
		}
	}
	return nil
}

// Furniture finds a furniture placement by its object ID.
func (l Layout) Furniture(id string) *Object {
	for i := range l.Objects {
		o := &l.Objects[i]
		if o.Kind == "furniture" && o.ID == id {
			return o
		}
	}
	return nil
}

// Artwork finds the placement for a registered artwork ID.
func (l Layout) Artwork(id string) *Object {
	for i := range l.Objects {
		o := &l.Objects[i]
		if o.Kind == "artwork" && o.ArtworkID == id {
			return o
		}
	}
	return nil
}

// RemoveArtwork removes a placement and reports whether it was present.
func (l *Layout) RemoveArtwork(id string) bool {
	before := len(l.Objects)
	l.Objects = slices.DeleteFunc(l.Objects, func(o Object) bool { return o.Kind == "artwork" && o.ArtworkID == id })
	return before != len(l.Objects)
}
func (o Object) label() string {
	if o.Kind == "furniture" {
		if a := catalog[o.AssetID]; a != nil {
			return a.NameJa + " (" + o.ID + ")"
		}
	}
	return "作品 (" + o.ID + ")"
}

// DefaultLayout returns an independent copy of the furnished starting floor.
func DefaultLayout() Layout {
	l, e := ParseLayout([]byte(assets.DefaultLayoutJSON))
	if e != nil {
		panic(e)
	}
	return l
}

var validID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)

func canonicalUUID(value string) (string, bool) {
	// uuid.Parse accepts arbitrary surrounding characters for 38-byte strings.
	if len(value) == 38 && (value[0] != '{' || value[37] != '}') {
		return "", false
	}
	id, err := uuid.Parse(value)
	if err != nil {
		return "", false
	}
	return id.String(), true
}

type fields map[string]json.RawMessage

func (f fields) str(k string) string   { var s string; _ = json.Unmarshal(f[k], &s); return s }
func (f fields) present(k string) bool { v := f[k]; return len(v) > 0 && string(v) != "null" }

type rawLayout struct {
	version int
	rooms   Rooms
	items   []json.RawMessage
}

func readLayout(data []byte) (rawLayout, error) {
	var r rawLayout
	var root fields
	if json.Unmarshal(data, &root) != nil || root == nil {
		return r, fmt.Errorf("配置データの形式が正しくありません")
	}
	if json.Unmarshal(root["schemaVersion"], &r.version) != nil || r.version < 1 || r.version > 5 {
		return r, fmt.Errorf("配置データの版 (schemaVersion) は 1〜5 にしてください")
	}
	var rooms fields
	if json.Unmarshal(root["rooms"], &rooms) != nil || rooms == nil {
		return r, fmt.Errorf("配置データに rooms がありません")
	}
	if r.version >= 5 {
		for id := range rooms {
			if id != HubID {
				return r, fmt.Errorf("部屋「%s」はありません (rooms は hub だけ)", id)
			}
		}
	}
	var hub fields
	if json.Unmarshal(rooms[HubID], &hub) != nil || hub == nil {
		return r, fmt.Errorf("部屋 hub がありません")
	}
	var enabled *bool
	if json.Unmarshal(hub["enabled"], &enabled) != nil || enabled == nil {
		return r, fmt.Errorf("部屋 hub の enabled がありません")
	}
	expected := hubSide
	if r.version <= 3 {
		expected = 8
	}
	for _, key := range []string{"width", "depth"} {
		var n int
		if json.Unmarshal(hub[key], &n) != nil || n < 4 || n > 12 {
			return r, fmt.Errorf("部屋 hub の大きさは 4〜12 の整数にしてください")
		}
		if n != expected {
			return r, fmt.Errorf("部屋の大きさは変えられません (%s は %d × %d m)", HubName, expected, expected)
		}
	}
	wall, floor := hub.str("wall"), hub.str("floor")
	if !slices.Contains(strings.Fields("plaster oak brick limestone nordic_chalk sage_limewash mushroom_limewash warm_cream soft_brick"), wall) || !slices.Contains(strings.Fields("oak limestone white_oak pale_ash warm_walnut carrara_marble nero_marble"), floor) {
		return r, fmt.Errorf("部屋 hub の壁紙か床材の名前が正しくありません")
	}
	r.rooms = Rooms{Room{true, hubSide, hubSide, wall, floor}}
	var list []json.RawMessage
	if json.Unmarshal(root["objects"], &list) != nil || list == nil {
		return r, fmt.Errorf("配置データに objects がありません")
	}
	dropped := map[string]bool{}
	legacy := func(s string) bool { return s == "left" || s == "right" || s == "front" }
	if r.version <= 4 {
		for _, v := range list {
			var o fields
			_ = json.Unmarshal(v, &o)
			if o.str("kind") != "artwork" && legacy(o.str("roomId")) && o.present("id") {
				dropped[o.str("id")] = true
			}
		}
	}
	for _, v := range list {
		var o fields
		_ = json.Unmarshal(v, &o)
		if r.version <= 4 && (dropped[o.str("parentId")] || (o["parentId"] == nil && legacy(o.str("roomId")))) {
			continue
		}
		if (r.version == 1 || o.str("kind") != "artwork") && slices.Contains([]string{"home_sofa", "home_rug", "home_floor_lamp", "plant"}, o.str("assetId")) {
			continue
		}
		r.items = append(r.items, v)
	}
	return r, nil
}
func parseObject(data []byte, version int) (Object, error) {
	var o Object
	var f fields
	if json.Unmarshal(data, &f) != nil || f == nil {
		return o, fmt.Errorf("形式が正しくありません")
	}
	if json.Unmarshal(f["id"], &o.ID) != nil || !f.present("id") {
		return o, fmt.Errorf("id がありません")
	}
	if !validID.MatchString(o.ID) {
		return o, fmt.Errorf("id「%s」は 1〜40 文字の英数字・-・_ にしてください", o.ID)
	}
	var pos []*float64
	if json.Unmarshal(f["position"], &pos) != nil || len(pos) != 3 {
		return o, fmt.Errorf("position は ±15 m 以内の数 3 つにしてください")
	}
	for i, v := range pos {
		if v == nil || math.Abs(*v) > 15 {
			return o, fmt.Errorf("position は ±15 m 以内の数 3 つにしてください")
		}
		o.Position[i] = *v
	}
	if !f.present("rotationY") || json.Unmarshal(f["rotationY"], &o.RotationY) != nil {
		return o, fmt.Errorf("rotationY が正しくありません")
	}
	o.RotationY = WrapAngle(o.RotationY)
	if version == 1 || !f.present("kind") || json.Unmarshal(f["kind"], &o.Kind) != nil {
		o.Kind = "furniture"
	}
	switch o.Kind {
	case "furniture":
		o.AssetID = f.str("assetId")
		a := catalog[o.AssetID]
		if a == nil || a.Category != "furniture" {
			return o, fmt.Errorf("家具「%s」はありません", o.AssetID)
		}
		if a.Placement != "wall" {
			o.Position[1] = 0
		}
		if !f.present("roomId") || json.Unmarshal(f["roomId"], &o.RoomID) != nil {
			return o, fmt.Errorf("roomId がありません")
		}
	case "artwork":
		var ok bool
		o.ArtworkID, ok = canonicalUUID(f.str("artworkId"))
		if !ok {
			return o, fmt.Errorf("作品の artworkId が正しくありません")
		}
		if f.present("parentId") {
			o.ParentID = f.str("parentId")
			if !validID.MatchString(o.ParentID) {
				return o, fmt.Errorf("作品の parentId が正しくありません")
			}
		}
		if o.ParentID == "" {
			o.RoomID = HubID
			if f.present("roomId") {
				var id string
				if json.Unmarshal(f["roomId"], &id) == nil {
					o.RoomID = id
				}
			}
		}
		if f.present("placement") {
			o.Placement = f.str("placement")
			if o.Placement != "wall" || o.ParentID != "" {
				return o, fmt.Errorf("作品の placement は、壁に掛けるときだけ \"wall\" にしてください")
			}
		} else {
			o.Position[1] = 0
		}
		if f.present("surface") {
			o.Surface = f.str("surface")
			if o.ParentID == "" || !validID.MatchString(o.Surface) {
				return o, fmt.Errorf("作品の surface が正しくありません")
			}
			if o.Surface == "top" {
				o.Surface = ""
			}
		}
	default:
		return o, fmt.Errorf("kind「%s」には対応していません", o.Kind)
	}
	if o.ParentID == "" && o.RoomID != HubID {
		return o, fmt.Errorf("部屋「%s」はありません (roomId は hub のどれか)", o.RoomID)
	}
	if version <= 3 && o.ParentID == "" {
		d := floorArtFit
		if o.Kind == "furniture" {
			d = catalog[o.AssetID].Dimensions
		}
		r := footprint(o.Position[0], o.Position[2], d[0], d[2], o.RotationY)
		shift := func(lo, hi float64) float64 {
			a, b := lo+4 <= .6, 4-hi <= .6
			if a && !b {
				return -(hubSide - 8.0) / 2
			}
			if b && !a {
				return (hubSide - 8.0) / 2
			}
			return 0
		}
		o.Position[0] += shift(r.x1, r.x2)
		o.Position[2] += shift(r.z1, r.z2)
	}
	return o, nil
}

// ParseLayout normalizes saved or incoming layouts, including legacy versions, before spatial validation.
func ParseLayout(raw []byte) (Layout, error) {
	r, err := readLayout(raw)
	if err != nil {
		return Layout{}, err
	}
	if len(r.items) > MaxObjects {
		return Layout{}, fmt.Errorf("置けるのは 120 個までです")
	}
	l := Layout{SchemaVersion, KitVersion, r.rooms, make([]Object, 0, len(r.items))}
	for i, v := range r.items {
		o, e := parseObject(v, r.version)
		if e != nil {
			return Layout{}, fmt.Errorf("%d 番目の物: %w", i+1, e)
		}
		l.Objects = append(l.Objects, o)
	}
	return l, nil
}

// RepairLayout preserves valid furniture and removes individually invalid artworks while retaining object order.
func RepairLayout(raw []byte, sizes Sizes) (Layout, []string, error) {
	r, e := readLayout(raw)
	if e != nil {
		return Layout{}, nil, e
	}
	l := Layout{SchemaVersion, KitVersion, r.rooms, []Object{}}
	var dropped []string
	type indexed struct {
		index int
		o     Object
	}
	var order []indexed
	for i, v := range r.items {
		var f fields
		_ = json.Unmarshal(v, &f)
		if r.version != 1 && f.str("kind") == "artwork" {
			continue
		}
		o, e := parseObject(v, r.version)
		if e != nil {
			return Layout{}, nil, e
		}
		l.Objects = append(l.Objects, o)
		order = append(order, indexed{i, o})
	}
	if len(l.Objects) > MaxObjects {
		return Layout{}, nil, fmt.Errorf("置けるのは 120 個までです")
	}
	if e = CheckPlacement(l, nil); e != nil {
		return Layout{}, nil, e
	}
	for i, v := range r.items {
		var f fields
		_ = json.Unmarshal(v, &f)
		if r.version == 1 || f.str("kind") != "artwork" {
			continue
		}
		o, e := parseObject(v, r.version)
		if e == nil && len(l.Objects) < MaxObjects {
			l.Objects = append(l.Objects, o)
			if CheckPlacement(l, sizes) == nil {
				order = append(order, indexed{i, o})
				continue
			}
			l.Objects = l.Objects[:len(l.Objects)-1]
		}
		id := f.str("id")
		if id == "" {
			id = "?"
		}
		dropped = append(dropped, id)
	}
	slices.SortFunc(order, func(a, b indexed) int { return a.index - b.index })
	for i, v := range order {
		l.Objects[i] = v.o
	}
	return l, dropped, nil
}
