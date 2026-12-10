package api

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

var hiddenCollectionArtwork = uuid.NewSHA1(uuid.NameSpaceURL, []byte("memory-museum/atelier/13_forest_birdhouse")).String()

func (s *Server) recallWorks(r *http.Request, category string, descending bool) ([]Artwork, error) {
	q := "WHERE made_on <= $1 AND id <> $2"
	args := []any{s.collectionToday().Format(time.DateOnly), hiddenCollectionArtwork}
	if category != "" && category != "all" {
		q += " AND category=$3"
		args = append(args, category)
	}
	if descending {
		q += " ORDER BY made_on DESC,created_at DESC,id"
	} else {
		q += " ORDER BY made_on ASC,created_at ASC,id"
	}
	return s.readArtworks(r.Context(), q, args...)
}
func collectionDate(a Artwork) time.Time { d, _ := time.Parse(time.DateOnly, a.MadeOn); return d }
func collectionDays(d time.Time) int64   { return d.Unix()/86400 + 719163 }
func momentWorks(works []Artwork, today time.Time) (string, []Artwork) {
	v := []Artwork{}
	year := 0
	same := true
	for _, a := range works {
		d := collectionDate(a)
		if d.Year() < today.Year() && d.Month() == today.Month() {
			if year == 0 {
				year = d.Year()
			} else if year != d.Year() {
				same = false
			}
			v = append(v, a)
		}
	}
	if len(v) > 0 {
		if same {
			return fmt.Sprintf("%d年前の%d月", today.Year()-year, today.Month()), v
		}
		return fmt.Sprintf("これまでの%d月", today.Month()), v
	}
	if len(works) == 0 {
		return "作品を振り返る", v
	}
	date := collectionDate(works[0])
	for _, a := range works {
		d := collectionDate(a)
		if d.Year() != today.Year() || d.Month() != today.Month() {
			date = d
			break
		}
	}
	for _, a := range works {
		d := collectionDate(a)
		if d.Year() == date.Year() && d.Month() == date.Month() {
			v = append(v, a)
		}
	}
	return fmt.Sprintf("%d年%d月の作品", date.Year(), date.Month()), v
}
func firstMemory(v []Memory, kind string) *Memory {
	for i := range v {
		if v[i].Kind == kind {
			return &v[i]
		}
	}
	return nil
}
func recallCard(a Artwork, m []Memory) collectionJSON {
	return collectionJSON{"artwork": a, "photo": firstMemory(m, "photo"), "voice": firstMemory(m, "audio")}
}
func (s *Server) recollections(r *http.Request) (any, error) {
	q := r.URL.Query()
	want := -1
	if q.Has("age") {
		v, e := strconv.Atoi(q.Get("age"))
		if e != nil || v < 0 || v > 120 {
			return nil, collectionError{400, "年齢の指定を確認してください"}
		}
		want = v
	}
	ws, e := s.recallWorks(r, "", true)
	if e != nil {
		return nil, e
	}
	today := s.collectionToday()
	title, candidates := momentWorks(ws, today)
	featIndex := -1
	if len(candidates) > 0 {
		featIndex = int(collectionDays(today) % int64(len(candidates)))
	}
	var featured any
	moments, voices, videos := []collectionJSON{}, []collectionJSON{}, []collectionJSON{}
	selectedCards := []Artwork{}
	audio, video := []Artwork{}, []Artwork{}
	for i, a := range candidates {
		if i != featIndex && len(selectedCards) < 4 {
			selectedCards = append(selectedCards, a)
		}
	}
	ids := map[string]bool{}
	if featIndex >= 0 {
		ids[candidates[featIndex].ID] = true
	}
	for _, a := range selectedCards {
		ids[a.ID] = true
	}
	byAge := map[int][]Artwork{}
	for _, a := range ws {
		if a.MemoryCounts.Audio > 0 && len(audio) < 6 {
			audio = append(audio, a)
			ids[a.ID] = true
		}
		if a.MemoryCounts.Video > 0 && len(video) < 6 {
			video = append(video, a)
			ids[a.ID] = true
		}
		byAge[a.AgeAtMade] = append(byAge[a.AgeAtMade], a)
	}
	idList := make([]string, 0, len(ids))
	for id := range ids {
		idList = append(idList, id)
	}
	mem, e := s.readMemories(r.Context(), idList...)
	if e != nil {
		return nil, e
	}
	if featIndex >= 0 {
		a := candidates[featIndex]
		featured = recallCard(a, mem[a.ID])
	}
	for _, a := range selectedCards {
		moments = append(moments, recallCard(a, mem[a.ID]))
	}
	for _, a := range audio {
		if firstMemory(mem[a.ID], "audio") != nil {
			voices = append(voices, recallCard(a, mem[a.ID]))
		}
	}
	for _, a := range video {
		for _, m := range mem[a.ID] {
			if m.Kind == "video" && len(videos) < 6 {
				videos = append(videos, collectionJSON{"artwork": a, "video": m})
			}
		}
	}
	ages := make([]int, 0, len(byAge))
	for k := range byAge {
		ages = append(ages, k)
	}
	sort.Ints(ages)
	albums := []collectionJSON{}
	var selected *int
	ageArt := []Artwork{}
	for _, age := range ages {
		items := byAge[age]
		albums = append(albums, collectionJSON{"age": age, "label": fmt.Sprintf("%dさいのころ", age), "count": len(items), "cover_url": items[0].ThumbURL})
	}
	if len(ages) > 0 {
		if _, ok := byAge[want]; !ok {
			want = ages[len(ages)-1]
		}
		selected = &want
		ageArt = byAge[want]
	}
	return collectionJSON{"moment_title": title, "moment_note": "作品を作った日から選んでいます", "featured": featured, "moments": moments, "voices": voices, "videos": videos, "age_albums": albums, "selected_age": selected, "age_artworks": ageArt, "total": len(ws)}, nil
}

func digestWorks(works []Artwork, today time.Time, yearOnly bool) []Artwork {
	first := today.AddDate(-1, 0, 0)
	if first.Month() != today.Month() {
		first = first.AddDate(0, 0, -1)
	}
	if yearOnly {
		start := sort.Search(len(works), func(i int) bool { return !collectionDate(works[i]).Before(first) })
		works = works[start:]
	}
	n := min(8, len(works))
	if n <= 2 {
		return works
	}
	from, to := collectionDays(collectionDate(works[0])), collectionDays(collectionDate(works[len(works)-1]))
	picked := []Artwork{works[0]}
	last := 0
	for slot := 1; slot < n-1; slot++ {
		target := from + (to-from)*int64(slot)/int64(n-1)
		best := last + 1
		bestDist := int64(1 << 62)
		for i := last + 1; i <= len(works)-(n-slot); i++ {
			dist := collectionDays(collectionDate(works[i])) - target
			if dist < 0 {
				dist = -dist
			}
			if dist < bestDist {
				best = i
				bestDist = dist
			}
		}
		picked = append(picked, works[best])
		last = best
	}
	return append(picked, works[len(works)-1])
}
func (s *Server) digest(r *http.Request) (any, error)    { return s.collectionDigest(r, false) }
func (s *Server) miniature(r *http.Request) (any, error) { return s.collectionDigest(r, true) }
func (s *Server) collectionDigest(r *http.Request, mini bool) (any, error) {
	q := r.URL.Query()
	scope := q.Get("scope")
	if !q.Has("scope") {
		scope = "all"
	}
	if scope != "all" && scope != "year" {
		return nil, collectionError{400, "ダイジェストの期間を確認してください"}
	}
	cat := q.Get("category")
	if q.Has("category") && cat != "all" && collectionCategories[cat] == "" {
		return nil, collectionError{400, "作品の種類を確認してください"}
	}
	all, e := s.recallWorks(r, cat, false)
	if e != nil {
		return nil, e
	}
	ws := digestWorks(all, s.collectionToday(), scope == "year")
	ids := make([]string, 0, len(ws))
	for _, a := range ws {
		ids = append(ids, a.ID)
	}
	mem, e := s.readMemories(r.Context(), ids...)
	if e != nil {
		return nil, e
	}
	title := "これまでの作品"
	if cat == "drawing" {
		title = "絵のうつりかわり"
	}
	if scope == "year" {
		title = "この1年の作品"
		if cat == "drawing" {
			title = "この1年の絵"
		}
	}
	period := ""
	if len(ws) > 0 {
		period = ws[0].DateShort + " — " + ws[len(ws)-1].DateShort
	}
	items := []collectionJSON{}
	total := 0
	for _, a := range ws {
		mm := mem[a.ID]
		voice := firstMemory(mm, "audio")
		if mini {
			photos := []Memory{}
			for _, m := range mm {
				if m.Kind == "photo" && len(photos) < 3 {
					photos = append(photos, m)
				}
			}
			hold := 4500
			if len(photos) > 0 {
				hold = 6000
			}
			if n := utf8.RuneCountInString(strings.TrimSpace(a.Memo)); n > 0 {
				hold = max(hold, max(8000, min(14000, 2500+n*70)))
			}
			total += hold
			items = append(items, collectionJSON{"artwork": a, "photos": photos, "voice": voice, "hold_ms": hold})
			continue
		}
		hold := 4000
		if voice != nil {
			hold = 6000
			if voice.DurationMS != nil {
				hold = max(4000, min(8000, *voice.DurationMS))
			}
		}
		items = append(items, collectionJSON{"kind": "artwork", "artwork": a, "voice": voice, "duration_ms": hold})
		total += hold
		if photo := firstMemory(mm, "photo"); photo != nil {
			items = append(items, collectionJSON{"kind": "photo", "artwork": a, "photo": photo, "duration_ms": 2500})
			total += 2500
		}
	}
	if mini {
		total += max(0, len(items)-1) * 2400
		return collectionJSON{"title": title, "period_label": period, "entries": items, "transition_ms": 2400, "duration_label": collectionSeconds(total)}, nil
	}
	if len(ws) > 1 {
		items = append(items, collectionJSON{"kind": "comparison", "first": ws[0], "last": ws[len(ws)-1], "duration_ms": 6000})
		total += 6000
	}
	return collectionJSON{"title": title, "period_label": period, "slides": items, "artwork_count": len(ws), "duration_label": collectionSeconds(total)}, nil
}
