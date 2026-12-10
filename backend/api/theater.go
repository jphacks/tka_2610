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

func splitTheaterMemo(memo string) []string {
	lines := []string{}
	wrap := func(text string) {
		rr := []rune(strings.TrimSpace(text))
		for len(rr) > 42 {
			cut := 42
			for i := 41; i >= 21; i-- {
				if strings.ContainsRune("、，, 　", rr[i]) {
					cut = i + 1
					break
				}
			}
			lines = append(lines, strings.TrimSpace(string(rr[:cut])))
			rr = rr[cut:]
		}
		if tail := strings.TrimSpace(string(rr)); tail != "" {
			lines = append(lines, tail)
		}
	}
	const end = "。！？!?♪"
	const close = "」』）)】\"”〉》"
	for _, p := range strings.Split(memo, "\n") {
		rr := []rune(strings.TrimSpace(p))
		depth, start := 0, 0
		for i := 0; i < len(rr); i++ {
			c := rr[i]
			if strings.ContainsRune("「『（(【〈《“", c) {
				depth++
			} else if strings.ContainsRune(close, c) {
				depth = max(0, depth-1)
			}
			if depth == 0 && strings.ContainsRune(end, c) {
				for i+1 < len(rr) && strings.ContainsRune(close+end, rr[i+1]) {
					i++
				}
				wrap(string(rr[start : i+1]))
				start = i + 1
			}
		}
		wrap(string(rr[start:]))
	}
	if len(lines) > 10 {
		lines = lines[:10]
		lines[9] += "…"
	}
	return lines
}
func theaterPlay(duration *int, unknown int) int {
	if duration == nil || *duration <= 0 {
		return unknown
	}
	return min(12000, *duration)
}
func theaterScene(a Artwork, mem []Memory, at int) (collectionJSON, int) {
	media := []Memory{}
	for _, m := range mem {
		if (m.Kind == "photo" || m.Kind == "video") && len(media) < 6 {
			media = append(media, m)
		}
	}
	voice := firstMemory(mem, "audio")
	voiceMS := 0
	if voice != nil {
		voiceMS = theaterPlay(voice.DurationMS, 6000)
	}
	text := splitTheaterMemo(a.Memo)
	lines := []collectionJSON{}
	memoEnd := 1000
	for _, line := range text {
		ms := max(1800, min(4500, 800+utf8.RuneCountInString(line)*80))
		lines = append(lines, collectionJSON{"text": line, "show_ms": memoEnd, "hide_ms": memoEnd + ms})
		memoEnd += ms
	}
	rounds := (len(media) + 1) / 2
	hold := 3800
	if rounds > 0 || voiceMS > 0 {
		hold = 5200
	}
	if rounds > 0 {
		hold = max(hold, 1000+rounds*3400)
	}
	if len(lines) > 0 {
		hold = max(hold, memoEnd+900)
	}
	if voiceMS > 0 {
		hold = max(hold, 1900+voiceMS)
	}
	if len(lines) > 0 {
		lines[len(lines)-1]["hide_ms"] = hold - 500
	}
	slots := []collectionJSON{}
	for i, m := range media {
		show := 500 + (i/2)*3400
		hide := show + 3400
		if i/2 == rounds-1 {
			hide = hold - 500
		}
		side := "left"
		if i%2 == 1 {
			side = "right"
		}
		var play any
		if m.Kind == "video" {
			play = min(theaterPlay(m.DurationMS, 8000), hide-show)
		}
		slots = append(slots, collectionJSON{"memory": m, "side": side, "show_ms": show, "hide_ms": hide, "play_ms": play})
	}
	return collectionJSON{"artwork": a, "start_ms": at, "arrive_ms": at + 2000, "hold_ms": hold, "media": slots, "memo": lines, "voice": voice, "voice_at_ms": 1000, "voice_ms": voiceMS}, at + 2000 + hold
}

type theaterPreset struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Title string `json:"title"`
	From  string `json:"from"`
	To    string `json:"to"`
}

func theaterPresets(dates []time.Time, birth, today time.Time) []theaterPreset {
	first := today
	if len(dates) > 0 && dates[0].Before(first) {
		first = dates[0]
	}
	p := []theaterPreset{{"all", "これまで", "これまでの作品", first.Format(time.DateOnly), today.Format(time.DateOnly)}}
	if birth.IsZero() {
		return p
	}
	prev := -1
	for _, d := range dates {
		if d.Before(birth) {
			continue
		}
		age := collectionAge(birth, d)
		if prev == age {
			continue
		}
		prev = age
		from, to := birth.AddDate(age, 0, 0), birth.AddDate(age+1, 0, -1)
		if to.After(today) {
			to = today
		}
		p = append(p, theaterPreset{fmt.Sprintf("age%d", age), fmt.Sprintf("%dさい", age), fmt.Sprintf("%dさいの作品", age), from.Format(time.DateOnly), to.Format(time.DateOnly)})
	}
	return p
}
func theaterLot(seed uint32, id string) uint64 {
	h := uint64(0xcbf29ce484222325) ^ uint64(seed)
	v := uuid.MustParse(id)
	for _, b := range v {
		h ^= uint64(b)
		h *= 0x100000001b3
	}
	h += 0x9e3779b97f4a7c15
	h = (h ^ (h >> 30)) * 0xbf58476d1ce4e5b9
	h = (h ^ (h >> 27)) * 0x94d049bb133111eb
	return h ^ (h >> 31)
}
func theaterPicks(ws []Artwork, birth time.Time, seed uint32) []Artwork {
	chosen := []Artwork{}
	group := func(a Artwork) int {
		if birth.IsZero() {
			return collectionDate(a).Year()
		}
		return a.AgeAtMade
	}
	for start := 0; start < len(ws); {
		end := start + 1
		for end < len(ws) && group(ws[end]) == group(ws[start]) {
			end++
		}
		ids := make([]int, end-start)
		for i := range ids {
			ids[i] = start + i
		}
		sort.SliceStable(ids, func(i, j int) bool { return theaterLot(seed, ws[ids[i]].ID) < theaterLot(seed, ws[ids[j]].ID) })
		ids = ids[:min(2, len(ids))]
		sort.Ints(ids)
		for _, id := range ids {
			chosen = append(chosen, ws[id])
		}
		start = end
	}
	return chosen
}
func (s *Server) theater(r *http.Request) (any, error) {
	q := r.URL.Query()
	cat := q.Get("category")
	if cat != "" && cat != "all" && collectionCategories[cat] == "" {
		return nil, collectionError{400, "作品の種類を確認してください"}
	}
	parse := func(s string) (time.Time, error) {
		s = strings.TrimSpace(s)
		if s == "" {
			return time.Time{}, nil
		}
		t, e := time.Parse(time.DateOnly, s)
		if e != nil {
			return t, collectionError{400, "日付は 2026-04-01 のように指定してください"}
		}
		return t, nil
	}
	from, e := parse(q.Get("from"))
	if e != nil {
		return nil, e
	}
	to, e := parse(q.Get("to"))
	if e != nil {
		return nil, e
	}
	if !from.IsZero() && !to.IsZero() && from.After(to) {
		return nil, collectionError{400, "はじまりの日は、おわりの日より前にしてください"}
	}
	var seed *uint32
	if q.Has("digest") {
		v, e := strconv.ParseUint(q.Get("digest"), 10, 32)
		if e != nil {
			return nil, collectionError{400, "ダイジェストの指定を確認してください"}
		}
		n := uint32(v)
		seed = &n
	}
	today := s.collectionToday()
	birth, e := s.collectionBirthday(r.Context())
	if e != nil {
		return nil, e
	}
	rows, e := s.DB.QueryContext(r.Context(), "SELECT made_on FROM artworks WHERE made_on <= $1 AND id <> $2 ORDER BY made_on", today.Format(time.DateOnly), hiddenCollectionArtwork)
	if e != nil {
		return nil, e
	}
	dates := []time.Time{}
	for rows.Next() {
		var d readDate
		e = rows.Scan(&d)
		if e != nil {
			break
		}
		dates = append(dates, d.Time)
	}
	if e == nil {
		e = rows.Err()
	}
	rows.Close()
	if e != nil {
		return nil, e
	}
	var first, last any
	if len(dates) > 0 {
		first = dates[0].Format(time.DateOnly)
		last = dates[len(dates)-1].Format(time.DateOnly)
	}
	presets := theaterPresets(dates, birth, today)
	if to.IsZero() || to.After(today) {
		to = today
	}
	if from.IsZero() {
		from = today
		if len(dates) > 0 {
			from = dates[0]
		}
	}
	fromS, toS := from.Format(time.DateOnly), to.Format(time.DateOnly)
	filter := "WHERE made_on >= $1 AND made_on <= $2 AND id <> $3"
	args := []any{fromS, toS, hiddenCollectionArtwork}
	if cat != "" && cat != "all" {
		filter += " AND category=$4"
		args = append(args, cat)
	}
	ws, e := s.readArtworks(r.Context(), filter+" ORDER BY made_on ASC,created_at ASC,id", args...)
	if e != nil {
		return nil, e
	}
	if seed != nil {
		ws = theaterPicks(ws, birth, *seed)
	}
	truncated := len(ws) > 200
	if truncated {
		ws = ws[:200]
	}
	ids := make([]string, len(ws))
	for i, a := range ws {
		ids[i] = a.ID
	}
	mem, e := s.readMemories(r.Context(), ids...)
	if e != nil {
		return nil, e
	}
	scenes := []collectionJSON{}
	total := 0
	for _, a := range ws {
		scene, next := theaterScene(a, mem[a.ID], total)
		scenes = append(scenes, scene)
		total = next
	}
	if len(scenes) > 0 {
		total += 2000
	}
	noun := "作品"
	if cat == "drawing" {
		noun = "絵"
	}
	title := "えらんだ期間の" + noun
	if seed != nil {
		unit := "年齢"
		if birth.IsZero() {
			unit = "年"
		}
		title = unit + "ごとのダイジェスト"
		if noun == "絵" {
			title = unit + "ごとの絵のダイジェスト"
		}
	} else {
		for _, p := range presets {
			if p.From == fromS && p.To == toS {
				title = strings.ReplaceAll(p.Title, "作品", noun)
				break
			}
		}
	}
	duration := collectionSeconds(total)
	seconds := (total + 999) / 1000
	if seconds >= 60 {
		duration = fmt.Sprintf("約%d分", seconds/60)
		if seconds%60 > 0 {
			duration += fmt.Sprintf("%d秒", seconds%60)
		}
	}
	return collectionJSON{"title": title, "period_label": collectionShort(from) + " — " + collectionShort(to), "from": fromS, "to": toS, "digest": seed, "artwork_count": len(ws), "truncated": truncated, "transition_ms": 2000, "outro_ms": 2000, "total_ms": total, "duration_label": duration, "available": collectionJSON{"first": first, "last": last, "today": today.Format(time.DateOnly), "presets": presets}, "scenes": scenes}, nil
}
