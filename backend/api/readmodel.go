package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"
)

type Artwork struct {
	CatalogNo     int64        `json:"catalog_no"`
	CatalogLabel  string       `json:"catalog_label"`
	ID            string       `json:"id"`
	Title         string       `json:"title"`
	ChildName     string       `json:"child_name"`
	Age           *int         `json:"age"`
	AgeLabel      string       `json:"age_label"`
	AgeAtMade     int          `json:"age_at_made"`
	AuthorLabel   string       `json:"author_label"`
	MadeOn        string       `json:"made_on"`
	DateShort     string       `json:"date_short"`
	DateLong      string       `json:"date_long"`
	AgeMonthLabel *string      `json:"age_month_label"`
	MonthKey      string       `json:"month_key"`
	MonthLabel    string       `json:"month_label"`
	Memo          string       `json:"memo"`
	Category      string       `json:"category"`
	CategoryLabel string       `json:"category_label"`
	ImageURL      string       `json:"image_url"`
	ThumbURL      string       `json:"thumb_url"`
	ModelURL      string       `json:"model_url"`
	ModelKind     string       `json:"model_kind"`
	ModelSize     *[3]float64  `json:"model_size"`
	ImageWidth    int          `json:"image_width"`
	ImageHeight   int          `json:"image_height"`
	Tint          string       `json:"tint"`
	Favorite      bool         `json:"favorite"`
	Displayed     bool         `json:"displayed"`
	SlotID        *string      `json:"slot_id"`
	RoomID        *string      `json:"room_id"`
	RoomName      *string      `json:"room_name"`
	Floor         *string      `json:"floor"`
	MemoryCounts  MemoryCounts `json:"memory_counts"`
	DisplayedAt   *time.Time   `json:"displayed_at"`
	CreatedAt     time.Time    `json:"created_at"`
	UpdatedAt     time.Time    `json:"updated_at"`
}

type MemoryCounts struct {
	Photo int `json:"photo"`
	Video int `json:"video"`
	Audio int `json:"audio"`
}
type Memory struct {
	ID            string    `json:"id"`
	ArtworkID     string    `json:"artwork_id"`
	Kind          string    `json:"kind"`
	URL           string    `json:"url"`
	ThumbURL      *string   `json:"thumb_url"`
	Mime          string    `json:"mime"`
	Bytes         int64     `json:"bytes"`
	DurationMS    *int      `json:"duration_ms"`
	DurationLabel *string   `json:"duration_label"`
	Width         *int      `json:"width"`
	Height        *int      `json:"height"`
	Caption       string    `json:"caption"`
	CreatedAt     time.Time `json:"created_at"`
	DateLabel     string    `json:"date_label"`
}

// Chrono serializes fractional seconds in groups of three digits. Keep the
// established timestamp spelling for clients that compare revision tokens.
type apiTimestamp time.Time

func (t apiTimestamp) MarshalJSON() ([]byte, error) {
	d := time.Time(t).UTC()
	layout := "2006-01-02T15:04:05"
	switch n := d.Nanosecond(); {
	case n == 0:
	case n%1000000 == 0:
		layout += ".000"
	case n%1000 == 0:
		layout += ".000000"
	default:
		layout += ".000000000"
	}
	return json.Marshal(d.Format(layout + "Z"))
}
func (a Artwork) MarshalJSON() ([]byte, error) {
	type plain Artwork
	return json.Marshal(struct {
		plain
		Created   apiTimestamp  `json:"created_at"`
		Updated   apiTimestamp  `json:"updated_at"`
		Displayed *apiTimestamp `json:"displayed_at"`
	}{plain(a), apiTimestamp(a.CreatedAt), apiTimestamp(a.UpdatedAt), (*apiTimestamp)(a.DisplayedAt)})
}
func (m Memory) MarshalJSON() ([]byte, error) {
	type plain Memory
	return json.Marshal(struct {
		plain
		Created apiTimestamp `json:"created_at"`
	}{plain(m), apiTimestamp(m.CreatedAt)})
}

type readDate struct{ time.Time }

func (d *readDate) Scan(v any) error {
	switch v := v.(type) {
	case nil:
		d.Time = time.Time{}
		return nil
	case time.Time:
		d.Time = v.UTC()
		return nil
	case []byte:
		return d.Scan(string(v))
	case string:
		for _, layout := range []string{time.RFC3339Nano, time.DateOnly, "2006-01-02 15:04:05.999999999Z07:00", "2006-01-02 15:04:05.999999999"} {
			if t, e := time.Parse(layout, v); e == nil {
				d.Time = t.UTC()
				return nil
			}
		}
	}
	return fmt.Errorf("invalid database date %v", v)
}
func collectionShort(d time.Time) string {
	return fmt.Sprintf("%d.%d.%d", d.Year(), d.Month(), d.Day())
}
func collectionLong(d time.Time) string {
	return fmt.Sprintf("%d年%d月%d日", d.Year(), d.Month(), d.Day())
}
func collectionAge(b, d time.Time) int {
	y := d.Year() - b.Year()
	if d.Before(b.AddDate(y, 0, 0)) {
		y--
	}
	return min(120, max(0, y))
}
func collectionMonths(b, d time.Time) int {
	m := (d.Year()-b.Year())*12 + int(d.Month()-b.Month())
	target := time.Date(b.Year(), b.Month()+time.Month(m), 1, 0, 0, 0, 0, time.UTC)
	day := b.Day()
	anniversary := target.AddDate(0, 0, day-1)
	if anniversary.Month() != target.Month() {
		anniversary = target.AddDate(0, 1, 0)
	}
	if d.Before(anniversary) {
		m--
	}
	return min(1451, max(0, m))
}
func collectionRoom(age, floor int) string {
	name := fmt.Sprintf("%dさいのおへや", age)
	if floor > 0 {
		name += fmt.Sprintf(" %d", floor+1)
	}
	return name
}

var collectionCategories = map[string]string{"drawing": "絵画", "craft": "工作", "photo": "写真", "other": "その他"}

func (s *Server) collectionLocation() *time.Location {
	if s.SQLite {
		return time.FixedZone("JST", 9*3600)
	}
	return time.Local
}
func (s *Server) collectionToday() time.Time {
	d := time.Now().In(s.collectionLocation())
	return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
}
func (s *Server) collectionBirthday(ctx context.Context) (time.Time, error) {
	var b readDate
	err := s.DB.QueryRowContext(ctx, "SELECT child_birthday FROM museum_settings WHERE id=1").Scan(&b)
	return b.Time, err
}

const collectionColumns = `SELECT id,title,child_name,age,made_on,memo,category,image_file,thumb_file,model_file,model_kind,image_width,image_height,tint,favorite,slot_id,displayed_at,created_at,updated_at,catalog_no,model_width,model_height,model_depth,house_room_id,
 (SELECT age FROM house_rooms WHERE id=artworks.house_room_id),
 (SELECT floor FROM house_rooms WHERE id=artworks.house_room_id),
 (SELECT COUNT(*) FROM artwork_memories WHERE artwork_id=artworks.id AND kind='photo'),
 (SELECT COUNT(*) FROM artwork_memories WHERE artwork_id=artworks.id AND kind='audio'),
 (SELECT COUNT(*) FROM artwork_memories WHERE artwork_id=artworks.id AND kind='video')
 FROM artworks `

func (s *Server) readArtworks(ctx context.Context, whereAndOrder string, args ...any) ([]Artwork, error) {
	b, err := s.collectionBirthday(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, collectionColumns+whereAndOrder, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Artwork{}
	for rows.Next() {
		var a Artwork
		var image, thumb, model string
		var made, displayed, created, updated readDate
		var w, h, d *float64
		var roomAge, roomFloor *int
		if err = rows.Scan(&a.ID, &a.Title, &a.ChildName, &a.Age, &made, &a.Memo, &a.Category, &image, &thumb, &model, &a.ModelKind, &a.ImageWidth, &a.ImageHeight, &a.Tint, &a.Favorite, &a.SlotID, &displayed, &created, &updated, &a.CatalogNo, &w, &h, &d, &a.RoomID, &roomAge, &roomFloor, &a.MemoryCounts.Photo, &a.MemoryCounts.Audio, &a.MemoryCounts.Video); err != nil {
			return nil, err
		}
		a.CatalogLabel = fmt.Sprintf("No.%03d", a.CatalogNo)
		if a.Age != nil {
			a.AgeLabel = fmt.Sprintf("%d歳", *a.Age)
			a.AgeAtMade = min(120, max(0, *a.Age))
		}
		a.AuthorLabel = a.ChildName
		if a.AgeLabel != "" {
			if a.ChildName != "" {
				a.AuthorLabel += "（" + a.AgeLabel + "）"
			} else {
				a.AuthorLabel = a.AgeLabel
			}
		}
		if !b.IsZero() {
			a.AgeAtMade = collectionAge(b, made.Time)
			m := collectionMonths(b, made.Time)
			label := fmt.Sprintf("%dさい %dか月", m/12, m%12)
			a.AgeMonthLabel = &label
		}
		a.MadeOn = made.Format(time.DateOnly)
		a.DateShort = collectionShort(made.Time)
		a.DateLong = collectionLong(made.Time)
		a.MonthKey = made.Format("2006-01")
		a.MonthLabel = fmt.Sprintf("%d年 %d月", made.Year(), made.Month())
		a.CategoryLabel = collectionCategories[a.Category]
		if a.CategoryLabel == "" {
			a.CategoryLabel = "その他"
		}
		a.ImageURL = "/media/images/" + image
		a.ThumbURL = "/media/thumbs/" + thumb
		a.ModelURL = "/media/models/" + model
		if w != nil && h != nil && d != nil && *w > 0 && *h > 0 && *d > 0 && !math.IsInf(*w, 0) && !math.IsInf(*h, 0) && !math.IsInf(*d, 0) {
			a.ModelSize = &[3]float64{*w, *h, *d}
		}
		a.Displayed = a.SlotID != nil
		if a.Displayed {
			floor := "1F"
			a.Floor = &floor
		}
		if roomAge != nil && roomFloor != nil {
			v := collectionRoom(*roomAge, *roomFloor)
			a.RoomName = &v
		}
		if !displayed.IsZero() {
			a.DisplayedAt = &displayed.Time
		}
		a.CreatedAt = created.Time
		a.UpdatedAt = updated.Time
		result = append(result, a)
	}
	return result, rows.Err()
}

func collectionDuration(ms int) string {
	sec := max(0, ms) / 1000
	if sec >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", sec/3600, sec/60%60, sec%60)
	}
	return fmt.Sprintf("%d:%02d", sec/60, sec%60)
}
func (s *Server) readMemories(ctx context.Context, ids ...string) (map[string][]Memory, error) {
	out := make(map[string][]Memory)
	if len(ids) == 0 {
		return out, nil
	}
	// SQLite Durable Objects accept at most 100 bindings per statement.
	for len(ids) > 0 {
		count := min(len(ids), 100)
		marks := make([]string, count)
		args := make([]any, count)
		for i, id := range ids[:count] {
			marks[i] = fmt.Sprintf("$%d", i+1)
			args[i] = id
		}
		ids = ids[count:]
		rows, err := s.DB.QueryContext(ctx, `SELECT id,artwork_id,kind,file,thumb_file,mime,bytes,duration_ms,width,height,caption,created_at FROM artwork_memories WHERE artwork_id IN (`+strings.Join(marks, ",")+") ORDER BY created_at,id", args...)
		if err != nil {
			return nil, err
		}
		err = s.scanCollectionMemories(rows, out)
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}
func (s *Server) scanCollectionMemories(rows *sql.Rows, out map[string][]Memory) error {
	for rows.Next() {
		var m Memory
		var file string
		var thumb *string
		var created readDate
		if e := rows.Scan(&m.ID, &m.ArtworkID, &m.Kind, &file, &thumb, &m.Mime, &m.Bytes, &m.DurationMS, &m.Width, &m.Height, &m.Caption, &created); e != nil {
			return e
		}
		m.URL = "/media/memories/" + file
		if thumb != nil {
			u := "/media/memories/" + *thumb
			m.ThumbURL = &u
		}
		if m.DurationMS != nil {
			v := collectionDuration(*m.DurationMS)
			m.DurationLabel = &v
		}
		m.CreatedAt = created.Time
		m.DateLabel = collectionLong(created.In(s.collectionLocation()))
		out[m.ArtworkID] = append(out[m.ArtworkID], m)
	}
	return rows.Err()
}
