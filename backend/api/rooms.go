package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"io"
	"math"
	"memoria/home"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type savedRoom struct {
	Room      home.RoomInfo `json:"room"`
	Layout    home.Layout   `json:"layout"`
	UpdatedAt time.Time     `json:"updated_at"`
	dirty     bool
}

func (room savedRoom) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Room    home.RoomInfo `json:"room"`
		Layout  home.Layout   `json:"layout"`
		Updated apiTimestamp  `json:"updated_at"`
	}{room.Room, room.Layout, apiTimestamp(room.UpdatedAt)})
}

type roomArt struct {
	id, title  string
	age        int
	size       *home.ArtSize
	room, slot *string
}
type inventory struct {
	ordered []roomArt
	lookup  map[string]roomArt
	sizes   home.Sizes
}

func birthday(ctx context.Context, q queryer) (time.Time, error) {
	var b readDate
	err := q.QueryRowContext(ctx, "SELECT child_birthday FROM museum_settings WHERE id=1").Scan(&b)
	return b.Time, err
}
func inspectArt(ctx context.Context, q queryer, order string) (inventory, error) {
	inv := inventory{lookup: map[string]roomArt{}, sizes: home.Sizes{}}
	b, err := birthday(ctx, q)
	if err != nil {
		return inv, err
	}
	rows, err := q.QueryContext(ctx, "SELECT id,title,made_on,age,model_width,model_height,model_depth,model_kind,house_room_id,slot_id FROM artworks ORDER BY "+order)
	if err != nil {
		return inv, err
	}
	defer rows.Close()
	for rows.Next() {
		var a roomArt
		var d readDate
		var manual *int
		var w, h, z *float64
		var kind string
		if err := rows.Scan(&a.id, &a.title, &d, &manual, &w, &h, &z, &kind, &a.room, &a.slot); err != nil {
			return inv, err
		}
		if w != nil && h != nil && z != nil && *w > 0 && *h > 0 && *z > 0 && !math.IsInf(*w+*h+*z, 0) {
			a.size = &home.ArtSize{Size: [3]float64{*w, *h, *z}, Custom: kind == "custom", Frame: kind == "frame"}
			inv.sizes[a.id] = *a.size
		}
		if !b.IsZero() {
			a.age = collectionAge(b, d.Time)
		} else if manual != nil {
			a.age = max(0, min(120, *manual))
		}
		inv.lookup[a.id] = a
		inv.ordered = append(inv.ordered, a)
	}
	return inv, rows.Err()
}
func readRooms(ctx context.Context, q queryer, inv inventory) ([]savedRoom, error) {
	rows, err := q.QueryContext(ctx, "SELECT id,age,floor,layout,updated_at,schema_version FROM house_rooms ORDER BY age,floor")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	rooms := []savedRoom{}
	for rows.Next() {
		var room savedRoom
		var raw []byte
		var updated readDate
		var version int
		if err := rows.Scan(&room.Room.ID, &room.Room.Age, &room.Room.Floor, &raw, &updated, &version); err != nil {
			return nil, err
		}
		room.Room.Name = collectionRoom(room.Room.Age, room.Room.Floor)
		room.UpdatedAt = updated.Time
		var header struct {
			SchemaVersion int
			Objects       []json.RawMessage
		}
		if err := json.Unmarshal(raw, &header); err != nil {
			return nil, err
		}
		if version > home.SchemaVersion || header.SchemaVersion > home.SchemaVersion {
			return nil, fmt.Errorf("room %s uses a newer layout", room.Room.ID)
		}
		room.Layout, err = home.ParseLayout(raw)
		if err != nil || home.CheckPlacement(room.Layout, inv.sizes) != nil {
			room.Layout, _, err = home.RepairLayout(raw, inv.sizes)
			if err != nil {
				return nil, fmt.Errorf("room %s: %w", room.Room.ID, err)
			}
			room.dirty = true
		}
		room.dirty = room.dirty || header.SchemaVersion != home.SchemaVersion || version != home.SchemaVersion || len(header.Objects) != len(room.Layout.Objects)
		rooms = append(rooms, room)
	}
	return rooms, rows.Err()
}
func (s *Server) rooms(ctx context.Context, q queryer) ([]savedRoom, error) {
	v, e := inspectArt(ctx, q, "created_at,id")
	if e != nil {
		return nil, e
	}
	return readRooms(ctx, q, v)
}
func (s *Server) resolveRoom(ctx context.Context, q queryer, id string) (savedRoom, error) {
	rooms, e := s.rooms(ctx, q)
	if e != nil {
		return savedRoom{}, e
	}
	if id != "" {
		parsed, e := uuid.Parse(id)
		if e != nil {
			return savedRoom{}, bad("room の形式が正しくありません")
		}
		id = parsed.String()
		for _, r := range rooms {
			if r.Room.ID == id {
				return r, nil
			}
		}
		return savedRoom{}, missing("そのおへやはありません")
	}
	b, e := birthday(ctx, q)
	if e != nil {
		return savedRoom{}, e
	}
	if len(rooms) == 0 {
		return savedRoom{}, missing("そのおへやはありません")
	}
	age := -1
	if !b.IsZero() {
		age = collectionAge(b, s.collectionToday())
	}
	best := rooms[0]
	for _, r := range rooms {
		if r.Room.Age == age {
			return r, nil
		}
		if r.Room.Floor < best.Room.Floor || (r.Room.Floor == best.Room.Floor && r.UpdatedAt.After(best.UpdatedAt)) {
			best = r
		}
	}
	return best, nil
}
func insertRoom(ctx context.Context, q queryer, age int, l home.Layout) (savedRoom, error) {
	var r savedRoom
	r.Room.ID = uuid.NewString()
	r.Room.Age = age
	data, e := json.Marshal(l)
	if e != nil {
		return r, e
	}
	var floor int
	if e = q.QueryRowContext(ctx, "SELECT COALESCE(MAX(floor)+1,0) FROM house_rooms WHERE age=$1", age).Scan(&floor); e != nil {
		return r, e
	}
	if floor >= 10 {
		return r, bad(fmt.Sprintf("%d さいのおへやは 10 個までです", age))
	}
	r.Room.Floor = floor
	r.Room.Name = collectionRoom(age, floor)
	r.Layout = l
	var d readDate
	e = q.QueryRowContext(ctx, "INSERT INTO house_rooms(id,age,floor,layout,schema_version) VALUES($1,$2,$3,$4,$5) RETURNING updated_at", r.Room.ID, age, floor, string(data), home.SchemaVersion).Scan(&d)
	r.UpdatedAt = d.Time
	return r, e
}
func (s *Server) saveRoom(ctx context.Context, q queryer, r *savedRoom, inv inventory) error {
	raw, err := json.Marshal(r.Layout)
	if err != nil {
		return err
	}
	l, err := home.ParseLayout(raw)
	if err != nil {
		return bad(err.Error())
	}
	slots := map[string]string{}
	for _, o := range l.Objects {
		if o.Kind != "artwork" {
			continue
		}
		a, ok := inv.lookup[o.ArtworkID]
		if !ok {
			return bad("配置に、登録されていない作品が含まれています")
		}
		if a.age != r.Room.Age {
			return bad(fmt.Sprintf("「%s」は %d さいのときの作品なので、%s には飾れません", a.title, a.age, r.Room.Name))
		}
		slots[o.ArtworkID] = o.ID
	}
	if e := home.CheckPlacement(l, inv.sizes); e != nil {
		return bad(e.Error())
	}
	now := s.nowSQL()
	for _, a := range inv.ordered {
		desired, in := slots[a.id]
		if a.room != nil && *a.room == r.Room.ID && !in {
			if _, err = q.ExecContext(ctx, "UPDATE artworks SET slot_id=NULL,house_room_id=NULL,displayed_at=NULL,updated_at="+now+" WHERE id=$1 AND house_room_id=$2", a.id, r.Room.ID); err != nil {
				return err
			}
		}
		if in && a.slot != nil && *a.slot != desired {
			if _, err = q.ExecContext(ctx, "UPDATE artworks SET slot_id=NULL WHERE id=$1", a.id); err != nil {
				return err
			}
		}
	}
	for id, slot := range slots {
		if _, err = q.ExecContext(ctx, "UPDATE artworks SET slot_id=$2,house_room_id=$3,displayed_at=COALESCE(displayed_at,"+now+"),updated_at="+now+" WHERE id=$1 AND (slot_id IS DISTINCT FROM $2 OR house_room_id IS DISTINCT FROM $3)", id, slot, r.Room.ID); err != nil {
			return err
		}
	}
	r.Layout = l
	raw, err = json.Marshal(l)
	if err != nil {
		return err
	}
	var d readDate
	err = q.QueryRowContext(ctx, "UPDATE house_rooms SET layout=$2,schema_version=$3,updated_at="+now+" WHERE id=$1 RETURNING updated_at", r.Room.ID, string(raw), home.SchemaVersion).Scan(&d)
	r.UpdatedAt = d.Time
	return err
}
func (s *Server) detach(ctx context.Context, q queryer, id, roomID string) error {
	inv, e := inspectArt(ctx, q, "created_at,id")
	if e != nil {
		return e
	}
	rooms, e := readRooms(ctx, q, inv)
	if e != nil {
		return e
	}
	for _, r := range rooms {
		if r.Room.ID == roomID {
			r.Layout.RemoveArtwork(id)
			return s.saveRoom(ctx, q, &r, inv)
		}
	}
	return missing("そのおへやはありません")
}
func (s *Server) place(ctx context.Context, q queryer, inv inventory, a roomArt, seed bool) error {
	rooms, e := readRooms(ctx, q, inv)
	if e != nil {
		return e
	}
	rooms = slices.DeleteFunc(rooms, func(r savedRoom) bool { return r.Room.Age != a.age })
	if len(rooms) == 0 {
		r, e := insertRoom(ctx, q, a.age, home.DefaultLayout())
		if e != nil {
			return e
		}
		rooms = append(rooms, r)
	}
	for _, r := range rooms {
		if r.Layout.Artwork(a.id) != nil {
			return nil
		}
		if len(r.Layout.Objects) >= home.MaxObjects {
			continue
		}
		if o := home.PickPlace(r.Layout, inv.sizes, a.id, a.size); o != nil {
			r.Layout.Objects = append(r.Layout.Objects, *o)
			return s.saveRoom(ctx, q, &r, inv)
		}
	}
	if seed {
		if len(rooms) < 10 {
			l := home.DefaultLayout()
			if o := home.PickPlace(l, inv.sizes, a.id, a.size); o != nil {
				r, e := insertRoom(ctx, q, a.age, l)
				if e != nil {
					return e
				}
				r.Layout.Objects = append(l.Objects, *o)
				return s.saveRoom(ctx, q, &r, inv)
			}
		}
		return nil
	}
	for _, r := range rooms {
		if extra := home.PlaceOnNewFurniture(r.Layout, inv.sizes, a.id, a.size); len(extra) > 0 {
			r.Layout.Objects = append(r.Layout.Objects, extra...)
			return s.saveRoom(ctx, q, &r, inv)
		}
	}
	return conflict(fmt.Sprintf("%d さいのおへやは、家具を足す場所も無いほどいっぱいです。「おへやを足す」でおへやを増やしてください", a.age))
}
func (s *Server) displayAutomatic(ctx context.Context, id string) error {
	return s.transact(ctx, func(q queryer) error {
		inv, e := inspectArt(ctx, q, "created_at,id")
		if e != nil {
			return e
		}
		a, ok := inv.lookup[id]
		if !ok {
			return missing("作品が見つかりません")
		}
		if a.room != nil {
			return nil
		}
		return s.place(ctx, q, inv, a, false)
	})
}
func (s *Server) registerRooms(m *http.ServeMux) {
	s.registerViews(m)
	route(m, "GET /api/settings", 200, s.settings)
	route(m, "PUT /api/settings", 200, s.settings)
	route(m, "POST /api/ages/{age}/rooms", 201, s.changeRooms)
	route(m, "DELETE /api/rooms/{id}", 204, s.changeRooms)
	route(m, "GET /api/home/layout", 200, s.layout)
	route(m, "PUT /api/home/layout", 200, s.layout)
	route(m, "POST /api/artworks/{id}/display", 200, s.display)
	route(m, "DELETE /api/artworks/{id}/display", 200, s.display)
	route(m, "GET /api/ages/all/{floor}/layout", 200, s.allLayout)
	route(m, "PUT /api/ages/all/{floor}/layout", 200, s.allLayout)
	route(m, "POST /api/ages/all/{floor}/artworks/{id}", 200, s.allLayout)
}
func (s *Server) layout(r *http.Request) (any, error) {
	ctx := r.Context()
	id := r.URL.Query().Get("room")
	if r.Method == "GET" {
		return s.resolveRoom(ctx, s.DB, id)
	}
	var b struct{ Layout json.RawMessage }
	if e := jsonBody(r, &b); e != nil {
		return nil, e
	}
	l, e := home.ParseLayout(b.Layout)
	if e != nil {
		return nil, bad(e.Error())
	}
	var room savedRoom
	e = s.transact(ctx, func(q queryer) error {
		var e error
		room, e = s.resolveRoom(ctx, q, id)
		if e != nil {
			return e
		}
		inv, e := inspectArt(ctx, q, "created_at,id")
		if e != nil {
			return e
		}
		room.Layout = l
		return s.saveRoom(ctx, q, &room, inv)
	})
	return room, e
}
func (s *Server) settings(r *http.Request) (any, error) {
	ctx := r.Context()
	if r.Method == "PUT" {
		var b struct {
			Museum   *string `json:"museum_name"`
			Owner    *string `json:"owner_name"`
			Birthday *string `json:"child_birthday"`
		}
		if e := jsonBody(r, &b); e != nil {
			return nil, e
		}
		clean := func(v *string) string {
			if v == nil {
				return ""
			}
			return strings.TrimSpace(*v)
		}
		name, owner := clean(b.Museum), clean(b.Owner)
		if name == "" || utf8.RuneCountInString(name) > 30 {
			return nil, bad("memoriaの名前は1〜30文字で入力してください")
		}
		if owner == "" || utf8.RuneCountInString(owner) > 30 {
			return nil, bad("名前は1〜30文字で入力してください")
		}
		if b.Birthday != nil {
			d, e := time.Parse(time.DateOnly, *b.Birthday)
			if e != nil || d.Year() < 1900 || d.After(s.collectionToday()) {
				return nil, bad("生年月日の日付が正しくありません")
			}
		}
		if e := s.transact(ctx, func(q queryer) error {
			old, e := birthday(ctx, q)
			if e != nil {
				return e
			}
			if _, e = q.ExecContext(ctx, "UPDATE museum_settings SET museum_name=$1,owner_name=$2,child_birthday=COALESCE($3,child_birthday),updated_at="+s.nowSQL()+" WHERE id=1", name, owner, b.Birthday); e != nil {
				return e
			}
			if b.Birthday != nil && old.Format(time.DateOnly) != *b.Birthday {
				return s.reconcile(ctx, q)
			}
			return nil
		}); e != nil {
			return nil, e
		}
	}
	var name, owner string
	var b readDate
	e := s.DB.QueryRowContext(ctx, "SELECT museum_name,owner_name,child_birthday FROM museum_settings WHERE id=1").Scan(&name, &owner, &b)
	var date *string
	if !b.IsZero() {
		v := b.Format(time.DateOnly)
		date = &v
	}
	return object{"museum_name": name, "owner_name": owner, "child_birthday": date}, e
}
func (s *Server) changeRooms(r *http.Request) (any, error) {
	ctx := r.Context()
	var result any
	e := s.transact(ctx, func(q queryer) error {
		if r.Method == "POST" {
			age, e := strconv.Atoi(r.PathValue("age"))
			if e != nil {
				return bad("年齢が正しくありません")
			}
			b, e := birthday(ctx, q)
			if e != nil {
				return e
			}
			if age < 0 || age > 120 || (!b.IsZero() && age > collectionAge(b, s.collectionToday())) {
				return bad(fmt.Sprintf("%dさい のおへやは作れません", age))
			}
			room, e := insertRoom(ctx, q, age, home.DefaultLayout())
			result = room.Room
			return e
		}
		room, e := s.resolveRoom(ctx, q, r.PathValue("id"))
		if e != nil {
			return e
		}
		var top, count int
		e = q.QueryRowContext(ctx, "SELECT MAX(floor),(SELECT COUNT(*) FROM artworks WHERE house_room_id=$2) FROM house_rooms WHERE age=$1", room.Room.Age, room.Room.ID).Scan(&top, &count)
		if e != nil {
			return e
		}
		if top != room.Room.Floor {
			return bad("消せるのは、いちばん上のおへやだけです")
		}
		if count > 0 {
			return conflict("作品を飾っているおへやは消せません。先に作品を外してください")
		}
		_, e = q.ExecContext(ctx, "DELETE FROM house_rooms WHERE id=$1", room.Room.ID)
		return e
	})
	return result, e
}
func (s *Server) display(r *http.Request) (any, error) {
	ctx := r.Context()
	id := r.PathValue("id")
	var b struct {
		Room     string `json:"room_id"`
		Parent   string `json:"parent_id"`
		Surface  string
		Position []float64
		Rotation float64 `json:"rotation_y"`
	}
	if r.Method == "POST" {
		data, e := io.ReadAll(r.Body)
		if e != nil {
			return nil, e
		}
		if len(data) > 0 {
			if e = json.Unmarshal(data, &b); e != nil {
				return nil, bad(e.Error())
			}
		}
	}
	if b.Room == home.HubID {
		b.Room = ""
	}
	if b.Room != "" {
		u, e := uuid.Parse(b.Room)
		if e != nil {
			return nil, bad(fmt.Sprintf("おへや「%s」はありません", b.Room))
		}
		b.Room = u.String()
	}
	e := s.transact(ctx, func(q queryer) error {
		inv, e := inspectArt(ctx, q, "created_at,id")
		if e != nil {
			return e
		}
		a, ok := inv.lookup[id]
		if !ok {
			return missing("作品が見つかりません")
		}
		if r.Method == "DELETE" {
			if a.room != nil {
				return s.detach(ctx, q, id, *a.room)
			}
			_, e := q.ExecContext(ctx, "UPDATE artworks SET slot_id=NULL,displayed_at=NULL,updated_at="+s.nowSQL()+" WHERE id=$1 AND slot_id IS NOT NULL", id)
			return e
		}
		manual := b.Position != nil || b.Parent != ""
		if a.room != nil && !manual && (b.Room == "" || b.Room == *a.room) {
			return nil
		}
		if b.Room == "" && manual {
			if a.room == nil {
				return bad("置き場所を指定するときは、おへや (room_id) も指定してください")
			}
			b.Room = *a.room
		}
		if b.Room == "" {
			return s.place(ctx, q, inv, a, false)
		}
		target, e := s.resolveRoom(ctx, q, b.Room)
		if e != nil {
			return e
		}
		if target.Room.Age != a.age {
			return bad(fmt.Sprintf("「%s」は %d さいのときの作品なので、%s には飾れません", a.title, a.age, target.Room.Name))
		}
		if a.room != nil && *a.room != b.Room {
			if e = s.detach(ctx, q, id, *a.room); e != nil {
				return e
			}
		}
		if b.Parent != "" {
			parent := target.Layout.Furniture(b.Parent)
			if parent == nil {
				return bad("その家具には作品を置けません")
			}
			asset := home.GetAsset(parent.AssetID)
			if asset == nil || len(asset.Surfaces) == 0 {
				return bad("その家具には作品を置けません")
			}
			if asset.Surface(b.Surface) == nil {
				return bad("その家具にはその置き場所がありません")
			}
		} else if b.Surface != "" {
			return bad("surface は parent_id と一緒に指定してください")
		}
		target.Layout.RemoveArtwork(id)
		objID := home.NewObjectID("art")
		if a.slot != nil {
			objID = *a.slot
		}
		var extra []home.Object
		if b.Position != nil {
			if len(b.Position) != 3 {
				return bad("position が正しくありません")
			}
			o := home.Object{ID: objID, Kind: "artwork", ArtworkID: id, ParentID: b.Parent, Surface: b.Surface, Position: [3]float64(b.Position), RotationY: b.Rotation}
			if b.Parent == "" {
				o.RoomID = home.HubID
			}
			extra = []home.Object{o}
		} else if b.Parent != "" {
			if p := home.PickPlace(target.Layout, inv.sizes, id, a.size, b.Parent); p != nil {
				extra = []home.Object{*p}
			}
		} else {
			extra = home.PlaceOrFurnish(target.Layout, inv.sizes, id, a.size)
		}
		if len(extra) == 0 {
			return conflict(target.Room.Name + " に飾る場所がいっぱいです。模様替えで棚や机を足してください")
		}
		extra[len(extra)-1].ID = objID
		target.Layout.Objects = append(target.Layout.Objects, extra...)
		return s.saveRoom(ctx, q, &target, inv)
	})
	if e != nil {
		return nil, e
	}
	return s.oneArt(ctx, id)
}
func (s *Server) reconcileRooms(ctx context.Context) error {
	return s.transact(ctx, func(q queryer) error { return s.reconcile(ctx, q) })
}
func (s *Server) reconcile(ctx context.Context, q queryer) error {
	inv, e := inspectArt(ctx, q, "displayed_at ASC NULLS LAST,created_at,id")
	if e != nil {
		return e
	}
	rooms, e := readRooms(ctx, q, inv)
	if e != nil {
		return e
	}
	ages := map[int]bool{}
	for _, r := range rooms {
		ages[r.Room.Age] = true
	}
	for _, a := range inv.ordered {
		if a.slot != nil && !ages[a.age] {
			r, e := insertRoom(ctx, q, a.age, home.DefaultLayout())
			if e != nil {
				return e
			}
			rooms = append(rooms, r)
			ages[a.age] = true
		}
	}
	placed := map[string]bool{}
	for i := range rooms {
		r := &rooms[i]
		r.Layout.Objects = slices.DeleteFunc(r.Layout.Objects, func(o home.Object) bool {
			if o.Kind != "artwork" {
				return false
			}
			a, ok := inv.lookup[o.ArtworkID]
			if !ok || a.age != r.Room.Age || placed[a.id] {
				r.dirty = true
				return true
			}
			placed[a.id] = true
			if a.slot == nil || *a.slot != o.ID || a.room == nil || *a.room != r.Room.ID {
				r.dirty = true
			}
			return false
		})
	}
	for _, a := range inv.ordered {
		if a.slot == nil || placed[a.id] {
			continue
		}
		for i := range rooms {
			r := &rooms[i]
			if r.Room.Age != a.age || len(r.Layout.Objects) >= home.MaxObjects {
				continue
			}
			if o := home.PickPlace(r.Layout, inv.sizes, a.id, a.size); o != nil {
				r.Layout.Objects = append(r.Layout.Objects, *o)
				r.dirty = true
				placed[a.id] = true
				break
			}
		}
	}
	for i := range rooms {
		if rooms[i].dirty {
			if e = s.saveRoom(ctx, q, &rooms[i], inv); e != nil {
				return e
			}
		}
	}
	for _, a := range inv.ordered {
		if !placed[a.id] && (a.slot != nil || a.room != nil) {
			if _, e = q.ExecContext(ctx, "UPDATE artworks SET slot_id=NULL,house_room_id=NULL,displayed_at=NULL,updated_at="+s.nowSQL()+" WHERE id=$1", a.id); e != nil {
				return e
			}
		}
	}
	return nil
}
func (s *Server) ensureRooms(ctx context.Context) error {
	return s.transact(ctx, func(q queryer) error {
		var count int
		if e := q.QueryRowContext(ctx, "SELECT COUNT(*) FROM house_rooms").Scan(&count); e != nil {
			return e
		}
		if count == 0 {
			inv, e := inspectArt(ctx, q, "created_at,id")
			if e != nil {
				return e
			}
			b, e := birthday(ctx, q)
			if e != nil {
				return e
			}
			age := 0
			if !b.IsZero() {
				age = collectionAge(b, s.collectionToday())
			}
			l := home.DefaultLayout()
			if !s.SQLite {
				var raw []byte
				e = q.QueryRowContext(ctx, "SELECT layout FROM home_layout WHERE id=1").Scan(&raw)
				if e != nil && !errors.Is(e, sql.ErrNoRows) {
					return e
				}
				if e == nil {
					l, _, e = home.RepairLayout(raw, inv.sizes)
					if e != nil {
						return e
					}
				}
			}
			ageSet := map[int]bool{age: true}
			for _, o := range l.Objects {
				if a, ok := inv.lookup[o.ArtworkID]; ok {
					ageSet[a.age] = true
				}
			}
			for age := range ageSet {
				roomLayout := l
				roomLayout.Objects = slices.DeleteFunc(slices.Clone(l.Objects), func(o home.Object) bool {
					a, ok := inv.lookup[o.ArtworkID]
					return o.Kind == "artwork" && (!ok || a.age != age)
				})
				if _, e = insertRoom(ctx, q, age, roomLayout); e != nil {
					return e
				}
			}
		}
		return s.reconcile(ctx, q)
	})
}
