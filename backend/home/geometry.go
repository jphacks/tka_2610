package home

import (
	"fmt"
	"math"
)

const tolerance = .002
const wallHeight = 4.2

var floorArtFit = [3]float64{.8, 1, .8}
var wallArtFit = [3]float64{.9, .9, .9}

// The occupied floor leaves a twelve-centimetre margin inside the square living room.
const hubSide = 10
const wallMargin = 0.12

var wallBounds = footprint(0, 0, hubSide, hubSide, 0)
var roomBounds = wallBounds.expand(-wallMargin)

type rect struct{ x1, x2, z1, z2 float64 }

func (r rect) overlaps(q rect) bool {
	return r.x1 < q.x2-tolerance && r.x2 > q.x1+tolerance && r.z1 < q.z2-tolerance && r.z2 > q.z1+tolerance
}
func (r rect) inside(q rect) bool {
	return r.x1 >= q.x1-tolerance && r.x2 <= q.x2+tolerance && r.z1 >= q.z1-tolerance && r.z2 <= q.z2+tolerance
}
func (r rect) expand(m float64) rect { return rect{r.x1 - m, r.x2 + m, r.z1 - m, r.z2 + m} }
func footprint(x, z, w, d, rot float64) rect {
	s, c := math.Sincos(rot)
	s, c = math.Abs(s), math.Abs(c)
	hx, hz := (w*c+d*s)/2, (w*s+d*c)/2
	return rect{x - hx, x + hx, z - hz, z + hz}
}

// WrapAngle normalizes a yaw in radians to the interval (-π, π].
func WrapAngle(a float64) float64 {
	if a > -math.Pi && a <= math.Pi {
		return a
	}
	r := math.Mod(a, 2*math.Pi)
	if r <= -math.Pi {
		return r + 2*math.Pi
	}
	if r > math.Pi {
		return r - 2*math.Pi
	}
	return r
}

// ArtFit calculates the display envelope from the surface size and shelf clearance.
func ArtFit(s Surface) [3]float64 {
	side := func(v float64) float64 { return min(.56, v/max(1, math.Floor(v/.5+1e-9))) }
	h := .62
	if s.Clearance != nil {
		h = min(h, *s.Clearance-.04)
	}
	return [3]float64{side(s.Size[0]), h, side(s.Size[1])}
}

// DisplayScale fits the rotated model into its envelope while preserving its proportions.
func DisplayScale(a ArtSize, fit [3]float64, rot float64) float64 {
	s, c := math.Sincos(rot)
	s, c = math.Abs(s), math.Abs(c)
	w, h, d := a.Size[0], a.Size[1], a.Size[2]
	scale := min(fit[0]/(w*c+d*s), fit[1]/h, fit[2]/(w*s+d*c))
	if a.Custom {
		return max(min(scale, 1), scale*.6)
	}
	return scale
}

// PlacedSize returns the scaled dimensions before rotation, or the envelope when measurements are missing.
func PlacedSize(a *ArtSize, fit [3]float64, rot float64) [3]float64 {
	if a == nil {
		return fit
	}
	scale := DisplayScale(*a, fit, rot)
	return [3]float64{a.Size[0] * scale, a.Size[1] * scale, a.Size[2] * scale}
}
func (a *Asset) reach() float64 {
	h := a.Dimensions[1]
	for _, s := range a.Surfaces {
		h = max(h, s.Anchor[1]+ArtFit(s)[1])
	}
	return h
}
func (o Object) furnitureRect(a *Asset) rect {
	d := a.Dimensions
	x, z := o.Position[0], o.Position[2]
	if a.Placement == "wall" {
		s, c := math.Sincos(o.RotationY)
		x += d[2] / 2 * s
		z += d[2] / 2 * c
	}
	return footprint(x, z, d[0], d[2], o.RotationY)
}
func artRect(o Object, fit [3]float64, sizes Sizes) rect {
	d := fit
	if size, ok := sizes[o.ArtworkID]; ok {
		d = PlacedSize(&size, fit, o.RotationY)
	}
	return footprint(o.Position[0], o.Position[2], d[0], d[2], o.RotationY)
}
func (o Object) againstWall(r rect) bool {
	q := math.Round(o.RotationY / (math.Pi / 2))
	if math.Abs(o.RotationY-q*(math.Pi/2)) > 1e-6 {
		return false
	}
	if o.Kind == "furniture" {
		r = rect{o.Position[0], o.Position[0], o.Position[2], o.Position[2]}
	}
	gaps := [4]float64{r.z1 - wallBounds.z1, r.x1 - wallBounds.x1, r.z2 - wallBounds.z2, r.x2 - wallBounds.x2}
	return math.Abs(gaps[(int(q)%4+4)%4]) <= tolerance
}

type occupied struct {
	o           Object
	rect        rect
	lo, hi      float64
	wall, decor bool
}

func bounds(o Object, sizes Sizes) (occupied, error) {
	p := occupied{o: o}
	if o.Kind == "furniture" {
		a := catalog[o.AssetID]
		if a == nil {
			return p, fmt.Errorf("家具「%s」はありません", o.AssetID)
		}
		p.wall = a.Placement == "wall"
		p.decor = a.Layer == "floor_decor"
		p.rect = o.furnitureRect(a)
		if p.wall {
			p.lo = o.Position[1]
		}
		p.hi = p.lo + a.reach()
	} else if o.Placement == "wall" {
		s, ok := sizes[o.ArtworkID]
		if !ok || !s.Frame {
			return p, fmt.Errorf("%s は壁に掛けられません (壁に掛けられるのは写真の額縁だけです)", o.label())
		}
		p.wall = true
		p.lo = o.Position[1]
		p.hi = p.lo + PlacedSize(&s, wallArtFit, o.RotationY)[1]
		p.rect = artRect(o, wallArtFit, sizes)
	} else {
		p.rect = artRect(o, floorArtFit, sizes)
		p.hi = floorArtFit[1]
	}
	return p, nil
}

// CheckPlacement validates object references, room limits and overlaps using known model dimensions.
func CheckPlacement(l Layout, sizes Sizes) error {
	ids, arts := map[string]bool{}, map[string]bool{}
	for _, o := range l.Objects {
		if ids[o.ID] {
			return fmt.Errorf("id「%s」が重複しています", o.ID)
		}
		ids[o.ID] = true
		if o.Kind == "artwork" {
			if arts[o.ArtworkID] {
				return fmt.Errorf("同じ作品が 2 か所に置かれています")
			}
			arts[o.ArtworkID] = true
		}
	}
	var placed []occupied
	for _, o := range l.Objects {
		if o.ParentID != "" {
			continue
		}
		p, e := bounds(o, sizes)
		if e != nil {
			return e
		}
		if o.RoomID != HubID && !(o.Kind == "artwork" && o.RoomID == "") {
			return fmt.Errorf("%s の部屋がありません", o.label())
		}
		placed = append(placed, p)
	}
	for i, p := range placed {
		if p.wall {
			if !p.o.againstWall(p.rect) {
				return fmt.Errorf("%s は %s の壁に背中を付けて掛けてください", p.o.label(), HubName)
			}
			if !p.rect.inside(wallBounds) {
				return fmt.Errorf("%s が %s の壁からはみ出しています", p.o.label(), HubName)
			}
			if p.lo < .3-tolerance || p.hi > wallHeight+tolerance {
				return fmt.Errorf("%s の高さは %.2f〜%.2f m にしてください", p.o.label(), .3, wallHeight-(p.hi-p.lo))
			}
		} else if !p.rect.inside(roomBounds) {
			return fmt.Errorf("%s が %s の壁に近すぎます (壁から 12 cm 空けてください)", p.o.label(), HubName)
		}
		if !p.decor {
			for _, q := range placed[i+1:] {
				if !q.decor && p.rect.overlaps(q.rect) && p.lo < q.hi-tolerance && p.hi > q.lo+tolerance {
					return fmt.Errorf("%s と %s が重なっています", p.o.label(), q.o.label())
				}
			}
		}
	}
	onTop := map[[2]string][]occupied{}
	for _, o := range l.Objects {
		if o.ParentID == "" {
			continue
		}
		f := l.Furniture(o.ParentID)
		if f == nil {
			return fmt.Errorf("%s の置き場所「%s」がありません (作品は家具の上にだけ置けます)", o.label(), o.ParentID)
		}
		a := catalog[f.AssetID]
		if a == nil || len(a.Surfaces) == 0 {
			return fmt.Errorf("%s の上には作品を置けません", f.label())
		}
		s := a.Surface(o.Surface)
		if s == nil {
			return fmt.Errorf("%s には「%s」という置き場所がありません", a.NameJa, o.Surface)
		}
		r := artRect(o, ArtFit(*s), sizes)
		if !r.inside(footprint(0, 0, s.Size[0], s.Size[1], 0)) {
			return fmt.Errorf("%s が %s の置き場所からはみ出しています", o.label(), a.NameJa)
		}
		key := [2]string{o.ParentID, s.ID}
		for _, q := range onTop[key] {
			if r.overlaps(q.rect) {
				return fmt.Errorf("%s と %s が重なっています", o.label(), q.o.label())
			}
		}
		onTop[key] = append(onTop[key], occupied{o: o, rect: r})
	}
	return nil
}

// WorldOf converts a placement on a rotated support to room coordinates and yaw.
func WorldOf(l Layout, o Object) ([3]float64, float64, bool) {
	if o.ParentID == "" {
		return o.Position, o.RotationY, (o.Kind == "artwork" && o.RoomID == "") || o.RoomID == HubID
	}
	p := l.Furniture(o.ParentID)
	if p == nil || p.RoomID != HubID {
		return [3]float64{}, 0, false
	}
	a := catalog[p.AssetID]
	if a == nil {
		return [3]float64{}, 0, false
	}
	surface := a.Surface(o.Surface)
	if surface == nil {
		return [3]float64{}, 0, false
	}
	ax, h, az := surface.Anchor[0], surface.Anchor[1], surface.Anchor[2]
	x, z := ax+o.Position[0], az+o.Position[2]
	s, c := math.Sincos(p.RotationY)
	return [3]float64{p.Position[0] + x*c + z*s, p.Position[1] + h, p.Position[2] - x*s + z*c}, p.RotationY + o.RotationY, true
}
