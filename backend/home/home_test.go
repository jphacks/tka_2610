package home

import (
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

var updatePlacement = flag.Bool("update-placement", false, "write current Go results to the shared placement cases")

func TestPlacementFixtures(t *testing.T) {
	file := "../src/testdata/placement-cases.json"
	if path := os.Getenv("PLACEMENT_CASES"); path != "" {
		file = path
	}
	data, e := os.ReadFile(file)
	if e != nil {
		t.Fatal(e)
	}
	var f struct {
		Targets map[string][2]float64
		Layouts map[string]Layout
		Arts    map[string]struct {
			ID            string `json:"artwork_id"`
			Size          *[3]float64
			Custom, Frame bool
		}
		Cases []struct {
			Art, Layout, Room, Surface, Target string
			Position                           [2]float64
			Rotation                           float64
			Scale                              *float64
			OK                                 bool
		}
		Extra []struct {
			Layout, ID string
			Objects    []Object
			Candidate  Object
			OK         bool
		}
	}
	if e = json.Unmarshal(data, &f); e != nil {
		t.Fatal(e)
	}
	if len(f.Cases) == 0 || len(f.Extra) == 0 {
		t.Fatal("empty placement fixtures")
	}
	sizes := Sizes{}
	for _, a := range f.Arts {
		if a.Size != nil {
			sizes[a.ID] = ArtSize{*a.Size, a.Custom, a.Frame}
		}
	}
	var golden map[string]json.RawMessage
	var cases, extra []map[string]any
	if *updatePlacement {
		if e := json.Unmarshal(data, &golden); e != nil {
			t.Fatal(e)
		}
		if e := json.Unmarshal(golden["cases"], &cases); e != nil {
			t.Fatal(e)
		}
		if e := json.Unmarshal(golden["extra"], &extra); e != nil {
			t.Fatal(e)
		}
	}
	for i, c := range f.Cases {
		art := f.Arts[c.Art]
		o := Object{Kind: "artwork", ID: "cand", ArtworkID: art.ID, Position: [3]float64{c.Position[0], 0, c.Position[1]}, RotationY: c.Rotation}
		fit := floorArtFit
		bounds := roomBounds
		if c.Surface == "floor" {
			o.RoomID = c.Room
			if o.RoomID == "" {
				o.RoomID = "hub"
			}
		} else {
			assetID, surfaceID, _ := strings.Cut(c.Surface, "/")
			o.ParentID = "f-" + assetID
			if surfaceID != "top" {
				o.Surface = surfaceID
			}
			surface := GetAsset(assetID).Surface(surfaceID)
			fit = ArtFit(*surface)
			bounds = footprint(0, 0, surface.Size[0], surface.Size[1], 0)
		}
		var size *ArtSize
		if value, ok := sizes[o.ArtworkID]; ok {
			size = &value
		}
		target, ok := f.Targets[c.Target]
		if !ok {
			t.Fatalf("unknown target %q", c.Target)
		}
		dims := PlacedSize(size, fit, c.Rotation)
		frame := footprint(0, 0, dims[0], dims[2], c.Rotation)
		clamp := func(v, lo, hi float64) float64 {
			if lo > hi {
				return (lo + hi) / 2
			}
			return max(lo, min(hi, v))
		}
		pos := [2]float64{clamp(target[0], bounds.x1-frame.x1, bounds.x2-frame.x2), clamp(target[1], bounds.z1-frame.z1, bounds.z2-frame.z2)}
		o.Position = [3]float64{pos[0], 0, pos[1]}
		var scale *float64
		if size != nil {
			v := DisplayScale(*size, fit, c.Rotation)
			scale = &v
		}
		err := CheckPlacement(withObjects(f.Layouts[c.Layout], o), sizes)
		if *updatePlacement {
			cases[i]["ok"] = err == nil
			cases[i]["position"] = pos
			cases[i]["scale"] = scale
			continue
		}
		if math.Abs(pos[0]-c.Position[0]) > 1e-9 || math.Abs(pos[1]-c.Position[1]) > 1e-9 {
			t.Fatalf("case %d position %v want %v", i, pos, c.Position)
		}
		if (scale == nil) != (c.Scale == nil) || (scale != nil && math.Abs(*scale-*c.Scale) > 1e-6) {
			t.Fatalf("case %d scale mismatch", i)
		}
		if (err == nil) != c.OK {
			t.Fatalf("case %d got %v want ok=%v", i, err, c.OK)
		}
	}
	for i, c := range f.Extra {
		l := withObjects(f.Layouts[c.Layout], c.Objects...)
		l = withObjects(l, c.Candidate)
		e := CheckPlacement(l, sizes)
		if *updatePlacement {
			extra[i]["ok"] = e == nil
			continue
		}
		if (e == nil) != c.OK {
			t.Errorf("%s: got %v want ok=%v", c.ID, e, c.OK)
		}
	}
	if *updatePlacement {
		for key, value := range map[string]any{"cases": cases, "extra": extra, "generated_by": "go test ./home -run TestPlacementFixtures -update-placement"} {
			raw, e := json.Marshal(value)
			if e != nil {
				t.Fatal(e)
			}
			golden[key] = raw
		}
		raw, e := json.MarshalIndent(golden, "", "  ")
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(file, append(raw, '\n'), 0644); e != nil {
			t.Fatal(e)
		}
	}
}

func TestAllHomeAcrossFloors(t *testing.T) {
	arts := make([]Art, 150)
	for i := range arts {
		arts[i].ID = fmt.Sprintf("00000000-0000-0000-0000-%012x", i+1)
	}
	var h AllHome
	if e := h.Reconcile(arts); e != nil {
		t.Fatal(e)
	}
	if len(h.Floors) < 2 {
		t.Fatalf("only %d floors", len(h.Floors))
	}
	seen := map[string]bool{}
	for _, l := range h.Floors {
		if e := CheckPlacement(l, nil); e != nil {
			t.Fatal(e)
		}
		if len(l.Objects) > 120 {
			t.Fatal("floor object limit exceeded")
		}
		for _, o := range l.Objects {
			if o.Kind == "artwork" {
				if seen[o.ArtworkID] {
					t.Fatal("duplicate", o)
				}
				seen[o.ArtworkID] = true
			}
		}
	}
	if len(seen) != 150 {
		t.Fatalf("%d arts", len(seen))
	}
	before, e := json.Marshal(h)
	if e != nil {
		t.Fatal(e)
	}
	var again AllHome
	if e := again.Reconcile(arts); e != nil {
		t.Fatal(e)
	}
	after, _ := json.Marshal(again)
	if string(before) != string(after) {
		t.Fatal("packing is not deterministic")
	}
	lower := h.Floors[0]
	lower.Objects = slices.Clone(lower.Objects)
	lower.RemoveArtwork(arts[0].ID)
	lower.Rooms.Hub.Wall = "oak"
	if e := h.SaveFloor(0, lower, arts); e != nil {
		t.Fatal(e)
	}
	if e := h.Reconcile(arts); e != nil {
		t.Fatal(e)
	}
	if !slices.Contains(h.Hidden, arts[0].ID) || h.Floors[0].Artwork(arts[0].ID) != nil || h.Floors[0].Rooms.Hub.Wall != "oak" {
		t.Fatal("reconcile lost saved layout")
	}
	ok, e := h.Display(0, arts[0].ID, arts)
	if !ok || e != nil {
		t.Fatalf("redisplay: %v %v", ok, e)
	}
}
func TestLegacyLayout(t *testing.T) {
	b, e := os.ReadFile("../src/testdata/default-layout-v3.json")
	if e != nil {
		t.Fatal(e)
	}
	l, e := ParseLayout(b)
	if e != nil {
		t.Fatal(e)
	}
	if e = CheckPlacement(l, nil); e != nil {
		t.Fatal(e)
	}
	if l.SchemaVersion != 5 || l.Rooms.Hub.Width != 10 {
		t.Fatal(l.Rooms)
	}
	if c := Capacity(DefaultLayout()); c != 17 {
		t.Fatalf("capacity = %d", c)
	}
	raw, _ := json.Marshal(l)
	restored, e := ParseLayout(raw)
	if e != nil || !reflect.DeepEqual(l, restored) {
		t.Fatal("round trip", e)
	}
}
