package home

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"iter"
	"maps"
	"math"
	"slices"
	"sort"
	"strings"
)

// NewObjectID generates a short placement identifier separate from the artwork UUID.
func NewObjectID(prefix string) string {
	var b [4]byte
	rand.Read(b[:])
	return prefix + "-" + hex.EncodeToString(b[:])
}
func grid(s Surface) (int, int) {
	f := ArtFit(s)
	if f[0] <= 0 || f[2] <= 0 {
		return 0, 0
	}
	return int(math.Floor(s.Size[0]/f[0] + 1e-9)), int(math.Floor(s.Size[1]/f[2] + 1e-9))
}
func cellCenters(s Surface) iter.Seq[[3]float64] {
	return func(yield func([3]float64) bool) {
		cols, rows := grid(s)
		f := ArtFit(s)
		for j := range rows {
			for i := range cols {
				if !yield([3]float64{(float64(i) - float64(cols-1)/2) * f[0], 0, (float64(rows-1)/2 - float64(j)) * f[2]}) {
					return
				}
			}
		}
	}
}

// Capacity counts display cells on all furniture surfaces of the floor.
func Capacity(l Layout) int {
	total := 0
	for _, o := range l.Objects {
		if a := catalog[o.AssetID]; o.Kind == "furniture" && o.RoomID == HubID && a != nil {
			for _, s := range a.Surfaces {
				c, r := grid(s)
				total += c * r
			}
		}
	}
	return total
}

var supportOrder = strings.Fields("home_display_shelf home_console home_craft_desk home_coffee_table plinth_low plinth_ivory plinth_slim home_bookshelf bench_oak home_stool wall_floating_shelf_french_oak wall_picture_ledge_french_oak wall_cabinet_french_oak")

// Spot identifies a free position on a furniture surface.
type Spot struct {
	ParentID, Surface string
	Position          [3]float64
}

// ArtworkOn creates a placement for the given artwork on a selected spot.
func ArtworkOn(id string, s Spot) Object {
	return Object{Kind: "artwork", ID: NewObjectID("art"), ArtworkID: id, ParentID: s.ParentID, Surface: s.Surface, Position: s.Position}
}

// PickSpot searches support surfaces in display order for an available cell.
func PickSpot(l Layout, sizes Sizes, size *ArtSize, preferRoom, preferParent string) *Spot {
	var supports []Object
	for _, o := range l.Objects {
		if o.Kind == "furniture" && (preferRoom == "" || o.RoomID == preferRoom) {
			if a := catalog[o.AssetID]; a != nil && len(a.Surfaces) > 0 {
				supports = append(supports, o)
			}
		}
	}
	rank := func(o Object) int {
		if o.ID == preferParent {
			return -1
		}
		if i := slices.Index(supportOrder, o.AssetID); i >= 0 {
			return i
		}
		return len(supportOrder)
	}
	sort.SliceStable(supports, func(i, j int) bool { return rank(supports[i]) < rank(supports[j]) })
	for _, f := range supports {
		for _, s := range catalog[f.AssetID].Surfaces {
			fit := ArtFit(s)
			surf := s.ID
			if surf == "top" {
				surf = ""
			}
			var children []rect
			for _, o := range l.Objects {
				if o.Kind == "artwork" && o.ParentID == f.ID && o.Surface == surf {
					children = append(children, artRect(o, fit, sizes))
				}
			}
			d := PlacedSize(size, fit, 0)
			for p := range cellCenters(s) {
				r := footprint(p[0], p[2], d[0], d[2], 0)
				blocked := slices.ContainsFunc(children, r.overlaps)
				if !blocked {
					return &Spot{f.ID, surf, p}
				}
			}
		}
	}
	return nil
}

// PickPlace tries wall space for a frame, then searches available furniture surfaces.
func PickPlace(l Layout, sizes Sizes, id string, size *ArtSize, preferred ...string) *Object {
	p := ""
	if len(preferred) > 0 {
		p = preferred[0]
	}
	if p == "" && size != nil && size.Frame {
		if o := pickWall(l, sizes, id, *size); o != nil {
			return o
		}
	}
	s := PickSpot(l, sizes, size, "", p)
	if s == nil {
		return nil
	}
	o := ArtworkOn(id, *s)
	return &o
}

var faces = []float64{0, math.Pi / 2, -math.Pi / 2, math.Pi}

func alongWall(face int, off, along float64) (float64, float64) {
	switch face {
	case 0:
		return along, wallBounds.z1 + off
	case 1:
		return wallBounds.x1 + off, along
	case 2:
		return wallBounds.x2 - off, along
	default:
		return along, wallBounds.z2 - off
	}
}
func offsets(limit, step float64) iter.Seq[float64] {
	return func(yield func(float64) bool) {
		for i := 0; ; i++ {
			v := float64((i+1)/2) * step
			if v > limit+1e-9 {
				return
			}
			if i%2 == 0 {
				v = -v
			}
			if !yield(v) {
				return
			}
		}
	}
}
func withSize(sizes Sizes, id string, s *ArtSize) Sizes {
	if s == nil {
		return sizes
	}
	m := maps.Clone(sizes)
	if m == nil {
		m = Sizes{}
	}
	m[id] = *s
	return m
}
func withObjects(l Layout, objects ...Object) Layout {
	l.Objects = append(slices.Clip(l.Objects), objects...)
	return l
}
func pickWall(l Layout, sizes Sizes, id string, size ArtSize) *Object {
	sizes = withSize(sizes, id, &size)
	var blockers []occupied
	for _, o := range l.Objects {
		if a := catalog[o.AssetID]; o.Kind == "furniture" && a != nil && a.Placement != "wall" && a.Layer != "floor_decor" {
			p, _ := bounds(o, sizes)
			blockers = append(blockers, p)
		}
	}
	for _, center := range []float64{1.6, 2.75} {
		for face, rot := range faces {
			d := PlacedSize(&size, wallArtFit, rot)
			w, h := d[0], d[1]
			y := max(center-h/2, .3)
			for along := range offsets(hubSide/2-.3-w/2, w+.3) {
				x, z := alongWall(face, d[2]/2, along)
				vx, vz := alongWall(face, .4, along)
				view := footprint(vx, vz, w, .8, rot)
				if slices.ContainsFunc(blockers, func(o occupied) bool { return o.hi > y+tolerance && o.rect.overlaps(view) }) {
					continue
				}
				o := Object{Kind: "artwork", ID: NewObjectID("art"), ArtworkID: id, RoomID: HubID, Placement: "wall", Position: [3]float64{x, y, z}, RotationY: rot}
				if CheckPlacement(withObjects(l, o), sizes) == nil {
					return &o
				}
			}
		}
	}
	return nil
}

type furnishRng uint64

func newRng(id string) furnishRng {
	b, e := hex.DecodeString(strings.ReplaceAll(id, "-", ""))
	if e != nil || len(b) != 16 {
		return 0
	}
	return furnishRng(binary.BigEndian.Uint64(b[:8]) ^ binary.BigEndian.Uint64(b[8:]))
}
func (r *furnishRng) next() uint64 {
	*r += 0x9e3779b97f4a7c15
	z := uint64(*r)
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}
func shuffle[T any](r *furnishRng, list []T) {
	for i := len(list) - 1; i > 0; i-- {
		j := int(r.next() % uint64(i+1))
		list[i], list[j] = list[j], list[i]
	}
}
func roundMM(v float64) float64 { return math.Round(v*1000)/1000 + 0.0 }
func frontZone(o Object, a *Asset) rect {
	d := a.Dimensions
	s, c := math.Sincos(o.RotationY)
	reach := (d[2] + .7) / 2
	return footprint(o.Position[0]+reach*s, o.Position[2]+reach*c, d[0], .7, o.RotationY)
}
func reachOut(r rect, rot float64) rect {
	s, c := math.Sincos(rot)
	if s > .5 {
		r.x2 += .8
	} else if s < -.5 {
		r.x1 -= .8
	}
	if c > .5 {
		r.z2 += .8
	} else if c < -.5 {
		r.z1 -= .8
	}
	return r
}

type obstacle struct {
	occupied
	floor       bool
	front, view *rect
}

func obstacles(l Layout, sizes Sizes) []obstacle {
	var out []obstacle
	for _, o := range l.Objects {
		if o.ParentID != "" {
			continue
		}
		p, e := bounds(o, sizes)
		if e != nil || p.decor {
			continue
		}
		v := obstacle{occupied: p, floor: !p.wall}
		if p.floorFurniture() {
			r := frontZone(o, catalog[o.AssetID])
			v.front = &r
		}
		if o.Placement == "wall" {
			r := reachOut(p.rect, o.RotationY)
			v.view = &r
		}
		out = append(out, v)
	}
	return out
}
func (p occupied) floorFurniture() bool { return !p.wall && p.o.Kind == "furniture" }
func (p obstacle) tooClose(r rect, lo, hi float64) bool {
	return r.expand(.1).overlaps(p.rect) && lo-.1 < p.hi-tolerance && hi+.1 > p.lo+tolerance
}
func freshID(l Layout, prefix string) string {
	for {
		id := NewObjectID(prefix)
		if !slices.ContainsFunc(l.Objects, func(o Object) bool { return o.ID == id }) {
			return id
		}
	}
}
func furnishSpot(a *Asset, size *ArtSize) *Spot {
	usual := 0.
	if size != nil {
		usual = DisplayScale(*size, [3]float64{.56, .62, .56}, 0)
		if size.Custom {
			usual = min(1, usual)
		}
	}
	for _, s := range a.Surfaces {
		if size != nil && DisplayScale(*size, ArtFit(s), 0) < usual*.75-1e-9 {
			continue
		}
		for p := range cellCenters(s) {
			surf := s.ID
			if surf == "top" {
				surf = ""
			}
			return &Spot{Surface: surf, Position: p}
		}
	}
	return nil
}

type pose struct{ x, z, rot float64 }

func interiorPlaces(a *Asset, rng *furnishRng) []pose {
	var out []pose
	d := a.Dimensions
	for _, rot := range faces[:3] {
		w, dep := d[0], d[2]
		if rot != 0 {
			w, dep = dep, w
		}
		nx, nz := int(math.Floor((roomBounds.x2-w/2)*4+1e-9)), int(math.Floor((roomBounds.z2-dep/2)*4+1e-9))
		for j := -nz; j <= nz; j++ {
			for i := -nx; i <= nx; i++ {
				out = append(out, pose{float64(i) / 4, float64(j) / 4, rot})
			}
		}
	}
	shuffle(rng, out)
	return out
}

// PlaceOnNewFurniture finds space for furniture and the artwork it will support, preserving walking clearance.
func PlaceOnNewFurniture(l Layout, sizes Sizes, id string, size *ArtSize) []Object {
	if len(l.Objects)+2 > MaxObjects || l.Artwork(id) != nil {
		return nil
	}
	obs := obstacles(l, sizes)
	sizes = withSize(sizes, id, size)
	fid, aid := freshID(l, "home"), freshID(l, "art")
	try := func(a *Asset, s Spot, p pose, y float64, stage string) []Object {
		f := Object{Kind: "furniture", ID: fid, AssetID: a.ID, RoomID: HubID, Position: [3]float64{p.x, y, p.z}, RotationY: p.rot}
		r := f.furnitureRect(a)
		reach := a.reach()
		if stage == "wall" {
			if !r.inside(wallBounds) {
				return nil
			}
		} else if !r.inside(roomBounds) || r.overlaps(rect{-.9, .9, 1.6, 3.9}) {
			return nil
		}
		aisle := frontZone(f, a)
		if stage == "interior" {
			aisle = r.expand(.7)
		}
		for _, o := range obs {
			if o.tooClose(r, y, y+reach) {
				return nil
			}
			if stage != "wall" && ((o.floor && aisle.overlaps(o.rect)) || (o.front != nil && r.overlaps(*o.front)) || (o.view != nil && reach > o.lo+tolerance && r.overlaps(*o.view))) {
				return nil
			}
		}
		art := Object{Kind: "artwork", ID: aid, ArtworkID: id, ParentID: fid, Surface: s.Surface, Position: s.Position}
		if CheckPlacement(withObjects(l, f, art), sizes) != nil {
			return nil
		}
		return []Object{f, art}
	}
	along := func(a *Asset, s Spot, y float64, wall bool) []Object {
		off := wallMargin + a.Dimensions[2]/2
		limit := roomBounds.x2 - a.Dimensions[0]/2
		stage := "edge"
		if wall {
			off = 0
			limit = hubSide/2 - a.Dimensions[0]/2
			stage = "wall"
		}
		for face, rot := range faces {
			for v := range offsets(limit, .05) {
				x, z := alongWall(face, off, roundMM(v))
				if pair := try(a, s, pose{roundMM(x), roundMM(z), rot}, y, stage); pair != nil {
					return pair
				}
			}
		}
		return nil
	}
	for _, id := range strings.Fields("home_console home_bookshelf home_display_shelf plinth_ivory plinth_slim") {
		a := catalog[id]
		if spot := furnishSpot(a, size); spot != nil {
			if pair := along(a, *spot, 0, false); pair != nil {
				return pair
			}
		}
	}
	rng := newRng(id)
	for _, g := range []string{"plinth_low", "home_coffee_table", "plinth_ivory plinth_slim home_stool"} {
		ids := strings.Fields(g)
		shuffle(&rng, ids)
		for _, id := range ids {
			a := catalog[id]
			spot := furnishSpot(a, size)
			if spot == nil {
				continue
			}
			for _, p := range interiorPlaces(a, &rng) {
				if pair := try(a, *spot, p, 0, "interior"); pair != nil {
					return pair
				}
			}
		}
	}
	for _, id := range strings.Fields("wall_floating_shelf_french_oak wall_picture_ledge_french_oak wall_cabinet_french_oak") {
		a := catalog[id]
		spot := furnishSpot(a, size)
		if spot == nil {
			continue
		}
		start := .3
		if a.MountHeight != nil {
			start = max(start, *a.MountHeight)
		}
		for k := 0; ; k++ {
			y := roundMM(start + float64(k)*.1)
			if y > 3.2-a.reach()+1e-9 {
				break
			}
			if pair := along(a, *spot, y, true); pair != nil {
				return pair
			}
		}
	}
	return nil
}

// PlaceOrFurnish returns the objects to add to the existing floor, or nil when no space remains.
func PlaceOrFurnish(l Layout, sizes Sizes, id string, size *ArtSize) []Object {
	if len(l.Objects) < MaxObjects {
		if o := PickPlace(l, sizes, id, size); o != nil {
			return []Object{*o}
		}
	}
	return PlaceOnNewFurniture(l, sizes, id, size)
}
