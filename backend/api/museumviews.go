package api

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"
	"memoria/home"
)

func (s *Server) registerViews(m *http.ServeMux) {
	route(m, "GET /api/museum", 200, s.museumOverview)
	route(m, "GET /api/ages", 200, s.agesOverview)
	route(m, "GET /api/ages/all", 200, s.allStack)
	route(m, "GET /api/ages/all/{floor}", 200, s.allRoomOverview)
	route(m, "GET /api/ages/{age}", 200, s.ageStack)
}

type displayArt struct {
	ID           string       `json:"id"`
	Title        string       `json:"title"`
	ThumbURL     string       `json:"thumb_url"`
	ModelURL     string       `json:"model_url"`
	Tint         string       `json:"tint"`
	ModelKind    string       `json:"model_kind"`
	ModelSize    *[3]float64  `json:"model_size"`
	MemoryCounts MemoryCounts `json:"memory_counts"`
}

func displayRows(ctx context.Context, db queryer, room *string) ([]displayArt, error) {
	query := `SELECT id,title,thumb_file,model_file,tint,model_kind,model_width,model_height,model_depth,
 (SELECT COUNT(*) FROM artwork_memories m WHERE m.artwork_id=artworks.id AND m.kind='photo'),
 (SELECT COUNT(*) FROM artwork_memories m WHERE m.artwork_id=artworks.id AND m.kind='video'),
 (SELECT COUNT(*) FROM artwork_memories m WHERE m.artwork_id=artworks.id AND m.kind='audio') FROM artworks`
	var args []any
	if room == nil {
		query += " ORDER BY created_at,id"
	} else {
		query += " WHERE slot_id IS NOT NULL AND house_room_id=$1 ORDER BY displayed_at ASC"
		args = []any{*room}
	}
	rows, e := db.QueryContext(ctx, query, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	arts := []displayArt{}
	for rows.Next() {
		var a displayArt
		var thumb, model string
		var w, h, d *float64
		e = rows.Scan(&a.ID, &a.Title, &thumb, &model, &a.Tint, &a.ModelKind, &w, &h, &d, &a.MemoryCounts.Photo, &a.MemoryCounts.Video, &a.MemoryCounts.Audio)
		if e != nil {
			return nil, e
		}
		a.ThumbURL = "/media/thumbs/" + thumb
		a.ModelURL = "/media/models/" + model
		if w != nil && h != nil && d != nil && *w > 0 && *h > 0 && *d > 0 && !math.IsInf(*w, 0) && !math.IsInf(*h, 0) && !math.IsInf(*d, 0) {
			a.ModelSize = &[3]float64{*w, *h, *d}
		}
		arts = append(arts, a)
	}
	return arts, rows.Err()
}

type slotView struct {
	ID          string     `json:"id"`
	Position    [3]float32 `json:"position"`
	Yaw         float32    `json:"yaw"`
	Floor       string     `json:"floor"`
	RoomID      string     `json:"room_id"`
	InMainModel bool       `json:"in_main_model"`
	Fit         [3]float32 `json:"fit"`
	Scale       *float32   `json:"scale"`
	ParentID    *string    `json:"parent_id"`
	Surface     *string    `json:"surface"`
	Artwork     displayArt `json:"artwork"`
}

func slotViews(l home.Layout, arts []displayArt) []slotView {
	byID := make(map[string]displayArt, len(arts))
	for _, a := range arts {
		byID[a.ID] = a
	}
	slots := []slotView{}
	for _, o := range l.Objects {
		if o.Kind != "artwork" {
			continue
		}
		art, ok := byID[o.ArtworkID]
		if !ok {
			continue
		}
		p, yaw, ok := home.WorldOf(l, o)
		if !ok {
			continue
		}
		fit, ok := home.FitFor(l, o)
		if !ok {
			continue
		}
		slot := slotView{ID: o.ID, Yaw: float32(home.WrapAngle(yaw) * 180 / math.Pi), Floor: "1F", RoomID: home.HubID, InMainModel: true, Artwork: art}
		for i := range 3 {
			slot.Position[i] = float32(p[i])
			slot.Fit[i] = float32(fit[i])
		}
		if art.ModelSize != nil {
			scale := float32(home.DisplayScale(home.ArtSize{Size: *art.ModelSize, Custom: art.ModelKind == "custom", Frame: art.ModelKind == "frame"}, fit, o.RotationY))
			slot.Scale = &scale
		}
		if o.ParentID != "" {
			slot.ParentID = &o.ParentID
			surface := o.Surface
			if surface == "" {
				surface = "top"
			}
			slot.Surface = &surface
		}
		slots = append(slots, slot)
	}
	return slots
}
func (s *Server) museumView(ctx context.Context, room home.RoomInfo, l home.Layout, arts []displayArt, total int) (object, error) {
	var name, owner string
	if e := s.DB.QueryRowContext(ctx, "SELECT museum_name,owner_name FROM museum_settings WHERE id=1").Scan(&name, &owner); e != nil {
		return nil, e
	}
	slots := slotViews(l, arts)
	capacity := home.Capacity(l)
	shown := map[string]bool{}
	for _, slot := range slots {
		shown[slot.Artwork.ID] = true
	}
	thumbs := []string{}
	var tint *string
	for _, a := range slices.Backward(arts) {
		if shown[a.ID] {
			if tint == nil {
				tint = &a.Tint
			}
			thumbs = append(thumbs, a.ThumbURL)
			if len(thumbs) == 3 {
				break
			}
		}
	}
	roomView := object{
		"id": home.HubID, "name": home.HubName, "description": "家族の作品を飾るリビング",
		"annex": false, "capacity": capacity, "count": len(shown),
		"floors": []string{"1F"}, "thumbs": thumbs, "tint": tint,
	}
	d := s.collectionToday()
	week := [7]string{"日", "月", "火", "水", "木", "金", "土"}
	return object{
		"room": room, "today_label": fmt.Sprintf("%d月%d日 %s曜日", d.Month(), d.Day(), week[d.Weekday()]),
		"name": name, "owner_name": owner, "model_url": s.MuseumURL, "walk_model_url": s.WalkURL,
		"total_artworks": total, "displayed_count": len(slots), "capacity": capacity,
		"house": home.HouseView(s.RoomURLs), "floors": []object{{"id": "1F", "label": "1F", "hide_prefixes": []string{}}},
		"rooms": []object{roomView}, "slots": slots, "hidden_node_prefixes": []string{}, "layout": l, "catalog": home.CatalogView,
	}, nil
}
func (s *Server) museumOverview(r *http.Request) (any, error) {
	ctx := r.Context()
	roomID := r.URL.Query().Get("room")
	if r.URL.Query().Has("room") {
		u, e := uuid.Parse(roomID)
		if e != nil {
			return nil, bad("room の形式が正しくありません")
		}
		roomID = u.String()
	}
	saved, e := s.resolveRoom(ctx, s.DB, roomID)
	if e != nil {
		return nil, e
	}
	arts, e := displayRows(ctx, s.DB, &saved.Room.ID)
	if e != nil {
		return nil, e
	}
	var total int
	if e = s.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM artworks").Scan(&total); e != nil {
		return nil, e
	}
	return s.museumView(ctx, saved.Room, saved.Layout, arts, total)
}
func (s *Server) allRoomOverview(r *http.Request) (any, error) {
	floor, e := strconv.ParseUint(r.PathValue("floor"), 10, 31)
	if e != nil {
		return nil, bad("階の番号が正しくありません")
	}
	ctx := r.Context()
	snapshot, e := s.editAll(ctx, nil)
	if e != nil {
		return nil, e
	}
	if int(floor) >= len(snapshot.home.Floors) {
		return nil, missing("そのおへやはありません")
	}
	arts := snapshot.artworks
	return s.museumView(ctx, home.AllRoomInfo(int(floor)), snapshot.home.Floors[floor], arts, len(arts))
}
func stackRoom(room home.RoomInfo, l home.Layout, arts []displayArt) object {
	slots := slotViews(l, arts)
	return object{"room": room, "count": len(slots), "capacity": home.Capacity(l), "layout": l, "slots": slots}
}
func (s *Server) stack(age *int, label string, rooms []object) object {
	return object{"age": age, "label": label, "house": home.HouseView(s.RoomURLs), "catalog": home.CatalogView, "rooms": rooms}
}
func (s *Server) allStack(r *http.Request) (any, error) {
	ctx := r.Context()
	snapshot, e := s.editAll(ctx, nil)
	if e != nil {
		return nil, e
	}
	arts := snapshot.artworks
	rooms := make([]object, 0, len(snapshot.home.Floors))
	for i, l := range snapshot.home.Floors {
		rooms = append(rooms, stackRoom(home.AllRoomInfo(i), l, arts))
	}
	return s.stack(nil, "すべて", rooms), nil
}
func (s *Server) ageStack(r *http.Request) (any, error) {
	n, e := strconv.ParseInt(r.PathValue("age"), 10, 16)
	if e != nil {
		return nil, bad("年齢の形式が正しくありません")
	}
	age := int(n)
	ctx := r.Context()
	saved, e := s.rooms(ctx, s.DB)
	if e != nil {
		return nil, e
	}
	rooms := []object{}
	for _, v := range saved {
		if v.Room.Age != age {
			continue
		}
		arts, e := displayRows(ctx, s.DB, &v.Room.ID)
		if e != nil {
			return nil, e
		}
		rooms = append(rooms, stackRoom(v.Room, v.Layout, arts))
	}
	return s.stack(&age, fmt.Sprintf("%dさい", age), rooms), nil
}
func (s *Server) agesOverview(r *http.Request) (any, error) {
	ctx := r.Context()
	var name string
	var b readDate
	if e := s.DB.QueryRowContext(ctx, "SELECT museum_name,child_birthday FROM museum_settings WHERE id=1").Scan(&name, &b); e != nil {
		return nil, e
	}
	type roomSummary struct {
		home.RoomInfo
		Count    int      `json:"count"`
		Capacity int      `json:"capacity"`
		Thumbs   []string `json:"thumbs"`
		Tint     *string  `json:"tint"`
	}
	type ageSummary struct {
		Age            int            `json:"age"`
		Label          string         `json:"label"`
		ArtworkCount   int            `json:"artwork_count"`
		DisplayedCount int            `json:"displayed_count"`
		Rooms          []*roomSummary `json:"rooms"`
	}
	byAge := map[int]*ageSummary{}
	at := func(age int) *ageSummary {
		if byAge[age] == nil {
			byAge[age] = &ageSummary{Age: age, Label: fmt.Sprintf("%dさい", age), Rooms: []*roomSummary{}}
		}
		return byAge[age]
	}
	var current *int
	var birthday *string
	if !b.Time.IsZero() {
		n := collectionAge(b.Time, s.collectionToday())
		current = &n
		at(n)
		d := b.Format(time.DateOnly)
		birthday = &d
	}
	saved, e := s.rooms(ctx, s.DB)
	if e != nil {
		return nil, e
	}
	roomByID := map[string]*roomSummary{}
	for _, v := range saved {
		summary := &roomSummary{RoomInfo: v.Room, Capacity: home.Capacity(v.Layout), Thumbs: []string{}}
		a := at(v.Room.Age)
		a.Rooms = append(a.Rooms, summary)
		roomByID[v.Room.ID] = summary
	}
	rows, e := s.DB.QueryContext(ctx, "SELECT made_on,age,house_room_id,thumb_file,tint FROM artworks ORDER BY displayed_at ASC NULLS FIRST, created_at ASC")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	total := 0
	for rows.Next() {
		var made readDate
		var manual *int
		var id *string
		var thumb, tint string
		if e = rows.Scan(&made, &manual, &id, &thumb, &tint); e != nil {
			return nil, e
		}
		age := 0
		if !b.IsZero() {
			age = collectionAge(b.Time, made.Time)
		} else if manual != nil {
			age = max(0, min(120, *manual))
		}
		a := at(age)
		a.ArtworkCount++
		total++
		if id != nil {
			a.DisplayedCount++
			if room := roomByID[*id]; room != nil {
				room.Count++
				room.Tint = &tint
				room.Thumbs = append([]string{"/media/thumbs/" + thumb}, room.Thumbs[:min(2, len(room.Thumbs))]...)
			}
		}
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	ages := make([]*ageSummary, 0, len(byAge))
	for _, a := range byAge {
		ages = append(ages, a)
	}
	slices.SortFunc(ages, func(a, b *ageSummary) int { return a.Age - b.Age })
	return object{"name": name, "child_birthday": birthday, "current_age": current, "total_artworks": total, "ages": ages}, nil
}
