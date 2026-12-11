package templates

import (
	"cmp"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/a-h/templ"
)

// Session flags in the /today data island. static/todayflags.ts is generated
// from this block (go generate ./templates).
const (
	todayFCancelled = 1 << iota
	todayFScopeCancelled
	todayFSeeSchedule
	todayFHoliday
	todayFChanges
	todayFTimeChanged
	todayFAdded
	todayFNotice
	todayFIncomplete
	todayFResvReq
	todayFResvMaybe
	todayFOtherChanges
	todayFFixed
	todayFAddedUncertain
	todayFWeightCardio // collapsed into the weight and cardio bar on "All"
	todayFSquash       // collapsed into the squash court bar on "All"
)

// todayFUncollapsed are the flags keeping a session out of the weight and
// cardio / squash bars, so its warning stays visible as a row.
const todayFUncollapsed = todayFCancelled | todayFScopeCancelled | todayFSeeSchedule | todayFHoliday | todayFChanges

var (
	todayWeightCardioRe = regexp.MustCompile(`(?i)\bweight\b.*\bcardio\b|\bcardio\b.*\bweight\b`)
	todaySquashRe       = regexp.MustCompile(`(?i)\bsquash\b`)
	todayWCQueryRe      = regexp.MustCompile(`weight|cardio|fitness|gym`)
	todaySquashQueryRe  = regexp.MustCompile(`squash|court`)
)

// todayWhenPresets are the f-when time of day presets as f-from and f-to
// bounds in minutes, -1 for none (WHEN_PRESETS in static/todaystate.ts).
var todayWhenPresets = map[string][2]int{
	"morning":   {-1, 720},
	"afternoon": {720, 1020},
	"evening":   {1020, -1},
}

// todayFlags packs a session's indicator flags.
func todayFlags(s todaySession) int {
	var f int
	set := func(b bool, bit int) {
		if b {
			f |= bit
		}
	}
	set(s.EnrichedCancelled, todayFCancelled)
	set(s.EnrichedScopeCancelled, todayFScopeCancelled)
	set(s.EnrichedSeeSchedule, todayFSeeSchedule)
	set(s.Holiday, todayFHoliday)
	set(s.Changes, todayFChanges)
	set(s.EnrichedTimeChanged, todayFTimeChanged)
	set(s.EnrichedAdded, todayFAdded)
	set(s.EnrichedNotice, todayFNotice)
	set(s.Incomplete, todayFIncomplete)
	set(s.Reservations && s.ResvDefinite, todayFResvReq)
	set(s.Reservations && !s.ResvDefinite, todayFResvMaybe)
	set(s.EnrichedOtherChanges, todayFOtherChanges)
	set(s.Fixed, todayFFixed)
	set(s.EnrichedAddedUncertain, todayFAddedUncertain)
	switch {
	case f&todayFUncollapsed != 0:
	case strings.EqualFold(s.GroupTitle, "weight and cardio room") || todayWeightCardioRe.MatchString(s.Activity):
		f |= todayFWeightCardio
	case todaySquashRe.MatchString(s.Activity):
		f |= todayFSquash
	}
	return f
}

// todayIsland is the compact JSON island with every day of the feed, read by
// static/today.ts. Strings are interned into tables and referenced by index;
// see static/todaydata.ts for the decoder.
type todayIsland struct {
	V  int        `json:"v"`  // format version
	U  string     `json:"u"`  // dataset date
	C  []string   `json:"c"`  // category names (bit i of a session's cats)
	CS []string   `json:"cs"` // category page slugs ("" for Other)
	CT [][]string `json:"ct"` // category activity terms (nil for Other)
	S  []string   `json:"s"`  // sectors, in display order
	F  [][]any    `json:"f"`  // facilities: [slug, name, region, sector index, source url, address]
	G  [][]any    `json:"g"`  // schedule groups: [facility index, key, title]
	A  []string   `json:"a"`  // activity names
	T  []string   `json:"t"`  // clock range labels
	Q  []string   `json:"q"`  // date range qualifiers ("" first)
	D  [][]any    `json:"d"`  // days: [date, sessions]; session: [start, end, time, activity, group, flags, cats, qual?, old time + 1?]
	I  [][]any    `json:"i"`  // indicators: [class, label, title, external?]
	R  [][]any    `json:"r"`  // row status for each flags value having one: [flags, tone, primary indicators, secondary indicators]
}

// todayIndex is the island plus the lookups the server-rendered view needs.
type todayIndex struct {
	Island  todayIsland
	facIdx  map[string]int
	FacBy   map[string]todayFacility
	Sectors []string
}

// buildTodayIndex builds the island from the feed. The island's per-day
// session order matches the feed's (hour groups flattened), which the
// server-rendered rows reference by index.
func buildTodayIndex(feed todayFeed) todayIndex {
	sectors := todaySectors()
	ix := todayIndex{
		facIdx:  map[string]int{},
		FacBy:   map[string]todayFacility{},
		Sectors: sectors,
	}
	is := &ix.Island
	is.V = 1
	is.U = feed.Updated
	is.C = categoryNames()
	for _, cat := range ScheduleCategories {
		is.CS = append(is.CS, cat.Slug)
		is.CT = append(is.CT, cat.Activities)
	}
	is.CS = append(is.CS, "")
	is.CT = append(is.CT, nil)
	is.S = sectors
	is.F = [][]any{}
	for i, f := range feed.Facilities {
		f.SourceURL = todayHTTPURL(f.SourceURL)
		ix.facIdx[f.Slug] = i
		ix.FacBy[f.Slug] = f
		is.F = append(is.F, []any{f.Slug, f.Name, f.Region, max(slices.Index(sectors, f.Sector), 0), f.SourceURL, todayAddressLine(f.Address)})
	}
	intern := func(tbl *[]string, m map[string]int, s string) int {
		i, ok := m[s]
		if !ok {
			i = len(*tbl)
			*tbl = append(*tbl, s)
			m[s] = i
		}
		return i
	}
	acts, times, quals, groups := map[string]int{}, map[string]int{}, map[string]int{}, map[string]int{}
	is.A, is.T, is.G = []string{}, []string{}, [][]any{}
	is.Q = []string{""}
	quals[""] = 0
	is.I, is.R = [][]any{}, [][]any{}
	inds, seen := map[todayIndicator]int{}, map[int]bool{}
	indexes := func(list []todayIndicator) []int {
		out := []int{}
		for _, ind := range list {
			i, ok := inds[ind]
			if !ok {
				i = len(is.I)
				inds[ind] = i
				row := []any{ind.Class, ind.Label, ind.Title}
				if ind.External {
					row = append(row, 1)
				}
				is.I = append(is.I, row)
			}
			out = append(out, i)
		}
		return out
	}
	for _, d := range feed.Days {
		ss := [][]int{}
		for _, h := range d.Hours {
			for _, s := range h.Sessions {
				fi := ix.facIdx[s.Slug]
				gk := strconv.Itoa(fi) + "\x00" + s.GroupKey
				gi, ok := groups[gk]
				if !ok {
					gi = len(is.G)
					groups[gk] = gi
					is.G = append(is.G, []any{fi, s.GroupKey, s.GroupTitle})
				}
				f := todayFlags(s)
				if !seen[f] {
					seen[f] = true
					tone := todayRowTone(f)
					if primary, secondary := todayIndicators(f); tone != "" || len(primary) > 0 || len(secondary) > 0 {
						is.R = append(is.R, []any{f, tone, indexes(primary), indexes(secondary)})
					}
				}
				row := []int{
					s.Start, s.End,
					intern(&is.T, times, s.Time),
					intern(&is.A, acts, s.Activity),
					gi, f, s.Cats,
					intern(&is.Q, quals, s.Qual),
					0,
				}
				if s.OldTime != "" {
					row[8] = intern(&is.T, times, s.OldTime) + 1
				}
				for len(row) > 7 && row[len(row)-1] == 0 {
					row = row[:len(row)-1]
				}
				ss = append(ss, row)
			}
		}
		is.D = append(is.D, []any{d.DateISO, ss})
	}
	return ix
}

// todayHTTPURL returns u if it is an http or https URL, or "" (the island's
// facility page links are rendered by the client without templ.URL).
func todayHTTPURL(u string) string {
	if p, err := url.Parse(u); err == nil && (strings.EqualFold(p.Scheme, "http") || strings.EqualFold(p.Scheme, "https")) {
		return u
	}
	return ""
}

// todayAddressLine joins a multi-line street address into one line.
func todayAddressLine(addr string) string {
	return strings.Join(strings.Fields(addr), " ")
}

// todayState is the /today filter and view state, carried in f-* URL query
// params (static/todaystate.ts reads and writes the same params).
type todayState struct {
	Day     int      // selected day index (0 = today)
	AllDays bool     // the "All / 7 days" tab (rendered as today by the server)
	Cat     int      // selected category index, -1 for all
	XAct    []string // activity names hidden within the category
	More    bool     // show every activity in the subtype tray
	Q       string   // quick search text
	Areas   []string // selected sectors
	Starred bool     // the starred area
	Fac     []string // facilities to show (empty = all)
	XFac    []string // hidden facilities
	From    int      // custom start bound (minutes), -1 = none
	To      int      // custom end bound (minutes), -1 = none
	View    string   // "loc" for by location, "" for chronological
	Sort    string   // by location order: "soonest", "alpha", "" for by area
	Past    bool     // show sessions that already ended today
	Expand  []string // expanded special bars: "wc", "squash"

	base [][2]string // non-filter params kept in links (advanced search, noenrich)
}

// Bounds on the quick search (Q_MAX and Q_TOKENS in static/todaystate.ts).
const (
	todayQMax    = 100 // runes
	todayQTokens = 8   // tokens matched
)

// todayCapQ trims the quick search text and truncates it to todayQMax runes.
func todayCapQ(v string) string {
	v = strings.TrimSpace(v)
	if utf8.RuneCountInString(v) > todayQMax {
		v = strings.TrimSpace(string([]rune(v)[:todayQMax]))
	}
	return v
}

// todayQueryTokens returns the first todayQTokens tokens of the quick search.
func todayQueryTokens(q string) []quickToken {
	t := quickTokens(q)
	return t[:min(len(t), todayQTokens)]
}

// todaySplitList splits a comma-separated param value, dropping empty and
// repeated items.
func todaySplitList(v string) []string {
	var out []string
	seen := map[string]bool{}
	for s := range strings.SplitSeq(v, ",") {
		if s = strings.TrimSpace(s); s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// todayParseClock parses H:MM or HH:MM into minutes, or -1.
func todayParseClock(v string) int {
	h, m, ok := strings.Cut(v, ":")
	digits := func(s string) bool {
		return !strings.ContainsFunc(s, func(r rune) bool { return r < '0' || r > '9' })
	}
	if !ok || len(h) < 1 || len(h) > 2 || len(m) != 2 || !digits(h) || !digits(m) {
		return -1
	}
	hh, _ := strconv.Atoi(h)
	mm, _ := strconv.Atoi(m)
	if hh > 23 || mm > 59 {
		return -1
	}
	return hh*60 + mm
}

// todayFormatClock formats minutes as HH:MM.
func todayFormatClock(m int) string {
	return fmt.Sprintf("%02d:%02d", m/60, m%60)
}

// parseTodayState reads the state from the URL query. Unknown values are
// dropped. f-cat historically took a comma-separated list of categories (any
// of them); the single category covering most of those sessions is used.
func parseTodayState(q url.Values, feed todayFeed, ix todayIndex) todayState {
	st := todayState{Cat: -1, From: -1, To: -1}
	if v := q.Get("f-day"); v == "all" {
		st.AllDays = true
	} else if v != "" {
		for i, d := range feed.Days {
			if d.DateISO == v {
				st.Day = i
			}
		}
	}
	cats := categoryNames()
	var catIdx []int
	for _, name := range todaySplitList(q.Get("f-cat")) {
		if i := slices.Index(cats, name); i >= 0 {
			catIdx = append(catIdx, i)
		}
	}
	switch len(catIdx) {
	case 0:
	case 1:
		st.Cat = catIdx[0]
	default:
		var union int
		for _, c := range catIdx {
			union |= 1 << c
		}
		counts := make([]int, len(cats))
		for _, d := range feed.Days {
			for _, h := range d.Hours {
				for _, s := range h.Sessions {
					if s.Cats&union == 0 {
						continue
					}
					for _, c := range catIdx {
						if s.Cats&(1<<c) != 0 {
							counts[c]++
						}
					}
				}
			}
		}
		st.Cat = catIdx[0]
		for _, c := range catIdx {
			if counts[c] > counts[st.Cat] || counts[c] == counts[st.Cat] && c < st.Cat {
				st.Cat = c
			}
		}
	}
	var subs []string
	if st.Cat >= 0 {
		subs = todayCatActivities(feed, st.Cat)
		for _, a := range q["f-xact"] {
			if a = strings.TrimSpace(a); slices.Contains(subs, a) && !slices.Contains(st.XAct, a) {
				st.XAct = append(st.XAct, a)
			}
		}
		st.More = q.Get("f-more") == "1"
	}
	st.Q = todayCapQ(q.Get("f-q"))
	for _, a := range todaySplitList(q.Get("f-area")) {
		if slices.Contains(ix.Sectors, a) {
			st.Areas = append(st.Areas, a)
		}
	}
	st.Starred = q.Get("f-starred") == "1"
	for _, s := range todaySplitList(q.Get("f-fac")) {
		if _, ok := ix.FacBy[s]; ok {
			st.Fac = append(st.Fac, s)
		}
	}
	for _, s := range todaySplitList(q.Get("f-xfac")) {
		if _, ok := ix.FacBy[s]; ok {
			st.XFac = append(st.XFac, s)
		}
	}
	st.From = todayParseClock(q.Get("f-from"))
	st.To = todayParseClock(q.Get("f-to"))
	if when, ok := todayWhenPresets[q.Get("f-when")]; ok && st.From < 0 && st.To < 0 {
		st.From, st.To = when[0], when[1]
	}
	if q.Get("f-view") == "loc" {
		st.View = "loc"
	}
	switch v := q.Get("f-sort"); v {
	case "soonest", "alpha":
		st.Sort = v
	}
	st.Past = q.Get("f-past") == "1"
	for _, e := range todaySplitList(q.Get("f-expand")) {
		if e == "wc" || e == "squash" {
			st.Expand = append(st.Expand, e)
		}
	}

	// the f-toggle-* params of the subtype tray and special bar buttons
	// (submitted with the current state as hidden inputs)
	if st.Cat >= 0 {
		if a := strings.TrimSpace(q.Get("f-toggle-xact")); slices.Contains(subs, a) {
			if i := slices.Index(st.XAct, a); i >= 0 {
				st.XAct = slices.Delete(st.XAct, i, i+1)
			} else {
				st.XAct = append(st.XAct, a)
			}
		}
		if q.Get("f-toggle-xact-all") == "1" {
			if len(st.XAct) == 0 {
				st.XAct = slices.Clone(subs)
			} else {
				st.XAct = nil
			}
		}
		if q.Get("f-toggle-more") == "1" {
			st.More = !st.More
		}
	}
	if e := q.Get("f-toggle-expand"); e == "wc" || e == "squash" {
		if i := slices.Index(st.Expand, e); i >= 0 {
			st.Expand = slices.Delete(st.Expand, i, i+1)
		} else {
			st.Expand = append(st.Expand, e)
		}
	}
	return st
}

// todayCatActivities returns the names of the activities in a category over
// the feed's week, most frequent first (the subtype tray order).
func todayCatActivities(feed todayFeed, cat int) []string {
	counts := map[string]int{}
	var names []string
	for _, d := range feed.Days {
		for _, h := range d.Hours {
			for _, s := range h.Sessions {
				if s.Cats&(1<<cat) == 0 {
					continue
				}
				if counts[s.Activity] == 0 {
					names = append(names, s.Activity)
				}
				counts[s.Activity]++
			}
		}
	}
	slices.SortStableFunc(names, func(a, b string) int {
		return cmp.Or(cmp.Compare(counts[b], counts[a]), todayCompareNames(a, b))
	})
	return names
}

// params returns the URL query params for the state (the non-filter params
// first), in the order static/todaystate.ts writes them.
func (st todayState) params(feed todayFeed) [][2]string {
	out := slices.Clone(st.base)
	add := func(k, v string) {
		out = append(out, [2]string{k, v})
	}
	if st.Q != "" {
		add("f-q", st.Q)
	}
	if st.Cat >= 0 {
		add("f-cat", categoryNames()[st.Cat])
		for _, a := range st.XAct {
			add("f-xact", a)
		}
		if st.More {
			add("f-more", "1")
		}
	}
	if st.AllDays {
		add("f-day", "all")
	} else if st.Day > 0 && st.Day < len(feed.Days) {
		add("f-day", feed.Days[st.Day].DateISO)
	}
	if st.View != "" {
		add("f-view", st.View)
	}
	if st.Sort != "" {
		add("f-sort", st.Sort)
	}
	if len(st.Areas) > 0 {
		add("f-area", strings.Join(st.Areas, ","))
	}
	if st.Starred {
		add("f-starred", "1")
	}
	if len(st.Fac) > 0 {
		add("f-fac", strings.Join(st.Fac, ","))
	}
	if len(st.XFac) > 0 {
		add("f-xfac", strings.Join(st.XFac, ","))
	}
	if st.From >= 0 {
		add("f-from", todayFormatClock(st.From))
	}
	if st.To >= 0 {
		add("f-to", todayFormatClock(st.To))
	}
	if st.Past {
		add("f-past", "1")
	}
	if len(st.Expand) > 0 {
		add("f-expand", strings.Join(st.Expand, ","))
	}
	return out
}

// href returns the /today URL for the state.
func (st todayState) href(feed todayFeed) string {
	var b strings.Builder
	for i, p := range st.params(feed) {
		if i == 0 {
			b.WriteByte('?')
		} else {
			b.WriteByte('&')
		}
		v := url.QueryEscape(p[1])
		if strings.HasPrefix(p[0], "f-") {
			v = strings.ReplaceAll(v, "%2C", ",")
			v = strings.ReplaceAll(v, "%3A", ":")
		}
		b.WriteString(p[0])
		b.WriteByte('=')
		b.WriteString(v)
	}
	return "/today" + b.String()
}

// allDaysHref is the link to the "All / 7 days" tab.
func (v *todayView) allDaysHref() string {
	st := v.State
	st.AllDays = true
	return st.href(v.Feed)
}

// todayIgnore selects the filters [todayMatcher.ok] skips.
type todayIgnore int

const (
	todayIgnFacs todayIgnore = 1 << iota
	todayIgnArea
	todayIgnCat
	todayIgnSubAct
	todayIgnSpecial
	todayIgnTime
	todayIgnQ
)

// todayMatcher applies the state's filters to sessions, mirroring matches()
// in static/today.ts except for the parts that need the browser: hiding
// sessions that already ended, and the starred area (with it selected, the
// areas aren't applied on the server since the union needs the stars).
type todayMatcher struct {
	st       todayState
	tokens   []quickToken
	targets  map[string]quickTargetText
	xact     map[string]bool
	fac      map[string]bool
	xfac     map[string]bool
	areas    map[string]bool
	from, to int
	special  int // flags of the collapsed special bars
}

func newTodayMatcher(st todayState, advanced bool) *todayMatcher {
	m := &todayMatcher{
		st:      st,
		tokens:  todayQueryTokens(st.Q),
		targets: map[string]quickTargetText{},
		xact:    map[string]bool{},
		fac:     map[string]bool{},
		xfac:    map[string]bool{},
		areas:   map[string]bool{},
		from:    st.From,
		to:      st.To,
	}
	for _, a := range st.XAct {
		m.xact[a] = true
	}
	for _, f := range st.Fac {
		m.fac[f] = true
	}
	for _, f := range st.XFac {
		m.xfac[f] = true
	}
	if !st.Starred {
		for _, a := range st.Areas {
			m.areas[a] = true
		}
	}
	if !advanced {
		if m.specialEligible("wc") && !slices.Contains(st.Expand, "wc") {
			m.special |= todayFWeightCardio
		}
		if m.specialEligible("squash") && !slices.Contains(st.Expand, "squash") {
			m.special |= todayFSquash
		}
	}
	return m
}

// specialEligible reports whether the special bar for key collapses its
// sessions: only on "All", and not when searching for them.
func (m *todayMatcher) specialEligible(key string) bool {
	if m.st.Cat >= 0 {
		return false
	}
	q := strings.ToLower(m.st.Q)
	switch key {
	case "wc":
		return q == "" || !todayWCQueryRe.MatchString(q)
	case "squash":
		return q == "" || !todaySquashQueryRe.MatchString(q)
	}
	return false
}

// todaySearchText is the quick search target for a session.
func todaySearchText(s *todaySession) string {
	return s.Activity + " " + s.Facility + " " + s.Region
}

func (m *todayMatcher) ok(s *todaySession, ign todayIgnore) bool {
	if ign&todayIgnFacs == 0 {
		if m.xfac[s.Slug] {
			return false
		}
		if len(m.fac) > 0 && !m.fac[s.Slug] {
			return false
		}
	}
	if ign&todayIgnArea == 0 && len(m.areas) > 0 && !m.areas[s.Sector] {
		return false
	}
	if ign&todayIgnCat == 0 && m.st.Cat >= 0 {
		if s.Cats&(1<<m.st.Cat) == 0 {
			return false
		}
		if ign&todayIgnSubAct == 0 && m.xact[s.Activity] {
			return false
		}
	}
	if ign&(todayIgnSpecial|todayIgnCat) == 0 && m.special != 0 && todayFlags(*s)&m.special != 0 {
		return false
	}
	if ign&todayIgnTime == 0 {
		if m.from >= 0 && s.End <= m.from {
			return false
		}
		if m.to >= 0 && s.Start >= m.to {
			return false
		}
	}
	if ign&todayIgnQ == 0 && len(m.tokens) > 0 {
		key := todaySearchText(s)
		t, ok := m.targets[key]
		if !ok {
			t = quickTarget(key)
			m.targets[key] = t
		}
		if !quickMatch(t, m.tokens) {
			return false
		}
	}
	return true
}

// todayView is the server-rendered /today page state.
type todayView struct {
	Params   WebsiteTodayParams
	Feed     todayFeed
	Index    todayIndex
	State    todayState
	DayIdx   int
	Day      todayFeedDay
	Hours    []todayViewHour
	Count    int
	FacCount int
	Tabs     []todayTab
	Cats     []todayLink
	Tray     *todayTray
	Bars     []todaySpecialBar
	Empty    *todayEmpty
	Notices  []todayNoticeFac
	NoticesN int // facilities with notices, including ones left out by the size cap
	Errors   []facilityErrorItem
	CatTip   *ScheduleCategory
}

type todayViewHour struct {
	Label string
	Rows  []todayViewRow
}

type todayViewRow struct {
	Idx   int // index into the island's sessions for the day
	S     todaySession
	Flags int
}

type todayTab struct {
	Idx      int
	Wd, Date string
	Href     string
	Active   bool
	Dim      bool
}

type todayLink struct {
	Label  string
	Href   string
	Active bool
}

// todayTray is the subtype tray. Its controls are submit buttons of a GET
// form carrying the current state (f-toggle-* params, applied by
// parseTodayState), so the combinations aren't a crawlable link graph.
type todayTray struct {
	Toggle    string // "Hide all" / "Show all" label (f-toggle-xact-all)
	Excluding bool   // some activities are hidden
	Chips     []todayTrayChip
	More      string // "+ N more" label (f-toggle-more)
	Fewer     bool   // show the "Show fewer" button (f-toggle-more)
}

type todayTrayChip struct {
	Name     string
	Count    int
	Excluded bool
}

type todaySpecialBar struct {
	Key      string // wc, squash (f-toggle-expand)
	Expanded bool
	Label    string // "Show weight & cardio rooms"
	Meta     string // "17 locations · 20 sessions"
	Summary  string // per-facility hours
}

type todayEmpty struct {
	Message     string
	AllCats     string // "Search "x" across All activities (N)"
	AllCatsHref string
	Next        string // "Skip to Thursday, Dec 10 (N) →"
	NextHref    string
	ResetHref   string
}

type todayNoticeFac struct {
	Name, Slug, SourceURL string
	Groups                []todayNoticeGroup
	Notifications         string
	SpecialHours          string
}

type todayNoticeGroup struct {
	Title   string
	Changes string
}

// todayNoticesCap bounds the raw notice HTML embedded in the page.
const todayNoticesCap = 150 << 10

// todaySpecialLabels are the special bar labels.
var todaySpecialLabels = map[string]string{
	"wc":     "weight & cardio rooms",
	"squash": "squash courts",
}

// todayCount formats a count with a singular or plural noun.
func todayCount(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// todayClock12 formats minutes like clock12 in the client ("6am",
// "9:30pm").
func todayClock12(mins int) string {
	h, m := mins/60%24, mins%60
	h12 := h % 12
	if h12 == 0 {
		h12 = 12
	}
	suf := "am"
	if h >= 12 {
		suf = "pm"
	}
	if m == 0 {
		return strconv.Itoa(h12) + suf
	}
	return fmt.Sprintf("%d:%02d%s", h12, m, suf)
}

// todayDuration formats a duration in minutes like duration in the
// client ("15h", "14.5h", "14h45m").
func todayDuration(mins int) string {
	switch {
	case mins <= 0:
		return "0h"
	case mins%30 == 0:
		return strconv.FormatFloat(float64(mins)/60, 'f', -1, 64) + "h"
	case mins >= 60:
		return fmt.Sprintf("%dh%dm", mins/60, mins%60)
	}
	return fmt.Sprintf("%dm", mins)
}

// todayMergedMinutes totals the union of the intervals.
func todayMergedMinutes(iv [][2]int) int {
	if len(iv) == 0 {
		return 0
	}
	iv = slices.Clone(iv)
	slices.SortFunc(iv, func(a, b [2]int) int {
		return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1]))
	})
	total := 0
	cs, ce := iv[0][0], iv[0][1]
	for _, x := range iv[1:] {
		if x[0] <= ce {
			ce = max(ce, x[1])
		} else {
			total += ce - cs
			cs, ce = x[0], x[1]
		}
	}
	return total + ce - cs
}

// todayTabLabels formats a feed day's tab labels.
func todayTabLabels(d todayFeedDay, i int) (wd, date string) {
	t, err := time.Parse(time.DateOnly, d.DateISO)
	if err != nil {
		return d.Weekday, d.DateISO
	}
	wd = t.Format("Mon")
	if i == 0 {
		wd = "Today"
	}
	return wd, t.Format("Jan 2")
}

// todayDayHeading formats a day as "Wednesday, December 9".
func todayDayHeading(d todayFeedDay) string {
	return d.Weekday + ", " + d.Month
}

// buildTodayView builds the server-rendered page state.
func buildTodayView(params WebsiteTodayParams) todayView {
	return buildTodayViewFeed(params, buildTodayFeed(params.Filtered, params.Enrich, MapFacilitySlugger(params.Data), timeNow()))
}

// buildTodayViewFeed is buildTodayView for an already built feed.
func buildTodayViewFeed(params WebsiteTodayParams, feed todayFeed) todayView {
	ix := buildTodayIndex(feed)
	st := parseTodayState(params.URL, feed, ix)
	if params.Advanced {
		// the query replaces the simple filters
		st = todayState{Day: st.Day, AllDays: st.AllDays, Cat: -1, XFac: st.XFac, From: -1, To: -1, View: st.View, Sort: st.Sort, Past: st.Past}
		st.base = [][2]string{{"advanced", "1"}}
		if params.Query != "" {
			st.base = append(st.base, [2]string{"q", params.Query})
		}
	}
	if v, _ := strconv.ParseBool(params.URL.Get("noenrich")); v {
		st.base = append(st.base, [2]string{"noenrich", "1"})
	}
	v := todayView{Params: params, Feed: feed, Index: ix, State: st}
	if len(feed.Days) == 0 {
		return v
	}
	v.DayIdx = min(st.Day, len(feed.Days)-1)
	v.Day = feed.Days[v.DayIdx]
	m := newTodayMatcher(st, params.Advanced)

	all := func(yield func(day int, idx int, s *todaySession) bool) {
		for di, d := range feed.Days {
			i := 0
			for _, h := range d.Hours {
				for k := range h.Sessions {
					if !yield(di, i, &h.Sessions[k]) {
						return
					}
					i++
				}
			}
		}
	}

	// the rendered day
	facs := map[string]bool{}
	dayCounts := make([]int, len(feed.Days))
	all(func(di, i int, s *todaySession) bool {
		if !m.ok(s, 0) {
			return true
		}
		dayCounts[di]++
		if di != v.DayIdx {
			return true
		}
		label := todayHourLabel(min(s.Start/60, 23))
		if n := len(v.Hours); n == 0 || v.Hours[n-1].Label != label {
			v.Hours = append(v.Hours, todayViewHour{Label: label})
		}
		h := &v.Hours[len(v.Hours)-1]
		h.Rows = append(h.Rows, todayViewRow{Idx: i, S: *s, Flags: todayFlags(*s)})
		v.Count++
		facs[s.Slug] = true
		return true
	})
	v.FacCount = len(facs)

	// day tabs
	for i, d := range feed.Days {
		wd, date := todayTabLabels(d, i)
		ts := st
		ts.Day, ts.AllDays = i, false
		v.Tabs = append(v.Tabs, todayTab{
			Idx:    i,
			Wd:     wd,
			Date:   date,
			Href:   ts.href(feed),
			Active: i == v.DayIdx,
			Dim:    dayCounts[i] == 0 && i != v.DayIdx,
		})
	}

	if !params.Advanced {
		v.buildCats(m)
		v.buildBars(m)
	}
	if v.Count == 0 {
		v.buildEmpty(m, dayCounts)
	}
	v.buildNotices()
	v.Errors = buildFacilityErrors(params.Filtered, MapFacilitySlugger(params.Data))
	if st.Cat >= 0 && st.Cat < len(ScheduleCategories) {
		v.CatTip = &ScheduleCategories[st.Cat]
	}
	return v
}

// buildCats builds the category pills and the subtype tray.
func (v *todayView) buildCats(m *todayMatcher) {
	st, feed := v.State, v.Feed
	present := 0
	for _, d := range feed.Days {
		for _, h := range d.Hours {
			for _, s := range h.Sessions {
				present |= s.Cats
			}
		}
	}
	allSt := st
	allSt.Cat, allSt.XAct, allSt.More = -1, nil, false
	v.Cats = append(v.Cats, todayLink{Label: "All", Href: allSt.href(feed), Active: st.Cat < 0})
	for i, name := range categoryNames() {
		if present&(1<<i) == 0 && st.Cat != i {
			continue
		}
		cs := allSt
		if st.Cat != i {
			cs.Cat = i
		}
		v.Cats = append(v.Cats, todayLink{Label: name, Href: cs.href(feed), Active: st.Cat == i})
	}
	if st.Cat < 0 {
		return
	}

	// subtypes, by frequency over the week
	type sub struct {
		name         string
		total, count int
	}
	var subs []*sub
	byName := map[string]*sub{}
	for _, d := range feed.Days {
		for _, h := range d.Hours {
			for k := range h.Sessions {
				s := &h.Sessions[k]
				if s.Cats&(1<<st.Cat) == 0 {
					continue
				}
				x := byName[s.Activity]
				if x == nil {
					x = &sub{name: s.Activity}
					byName[s.Activity] = x
					subs = append(subs, x)
				}
				x.total++
				if m.ok(s, todayIgnSubAct) {
					x.count++
				}
			}
		}
	}
	if len(subs) <= 1 {
		return
	}
	slices.SortStableFunc(subs, func(a, b *sub) int {
		return cmp.Or(cmp.Compare(b.total, a.total), todayCompareNames(a.name, b.name))
	})
	excluded := 0
	for _, x := range subs {
		if m.xact[x.name] {
			excluded++
		}
	}
	t := &todayTray{Excluding: excluded > 0}
	switch {
	case excluded == 0:
		t.Toggle = "Hide all"
	case excluded == len(subs):
		t.Toggle = "Show all"
	default:
		t.Toggle = "Show all · " + strconv.Itoa(excluded) + " hidden"
	}

	const trayCap = 14
	shown := subs
	capped := !st.More && len(subs) > trayCap+1
	if capped {
		shown = slices.Clone(subs[:trayCap])
		for _, x := range subs[trayCap:] {
			notable := m.xact[x.name]
			if excluded > len(subs)/2 {
				notable = !notable
			}
			if notable {
				shown = append(shown, x)
			}
		}
	}
	for _, x := range shown {
		t.Chips = append(t.Chips, todayTrayChip{Name: x.name, Count: x.count, Excluded: m.xact[x.name]})
	}
	if rem := len(subs) - len(shown); rem > 0 {
		t.More = "+ " + strconv.Itoa(rem) + " more"
	}
	t.Fewer = st.More && len(subs) > trayCap+1
	v.Tray = t
}

// todayCompareNames orders names like String.prototype.localeCompare does for
// the activity names (case-insensitive first).
func todayCompareNames(a, b string) int {
	return cmp.Or(cmp.Compare(strings.ToLower(a), strings.ToLower(b)), cmp.Compare(a, b))
}

// buildBars builds the collapsible weight and cardio / squash bars.
func (v *todayView) buildBars(m *todayMatcher) {
	day := v.Day
	for _, key := range []string{"wc", "squash"} {
		if !m.specialEligible(key) {
			continue
		}
		bit := todayFWeightCardio
		if key == "squash" {
			bit = todayFSquash
		}
		type rec struct {
			name     string
			iv       [][2]int
			min, max int
		}
		var recs []*rec
		byFac := map[string]*rec{}
		n := 0
		for _, h := range day.Hours {
			for k := range h.Sessions {
				s := &h.Sessions[k]
				if todayFlags(*s)&bit == 0 || !m.ok(s, todayIgnSpecial) {
					continue
				}
				n++
				r := byFac[s.Slug]
				if r == nil {
					r = &rec{name: s.Facility, min: s.Start, max: s.End}
					byFac[s.Slug] = r
					recs = append(recs, r)
				}
				r.iv = append(r.iv, [2]int{s.Start, s.End})
				r.min, r.max = min(r.min, s.Start), max(r.max, s.End)
			}
		}
		if n == 0 {
			continue
		}
		slices.SortStableFunc(recs, func(a, b *rec) int { return todayCompareNames(a.name, b.name) })
		var parts []string
		for _, r := range recs {
			parts = append(parts, r.name+" ("+todayDuration(todayMergedMinutes(r.iv))+", "+todayClock12(r.min)+"–"+todayClock12(r.max)+")")
		}
		meta := todayCount(len(recs), "location", "locations")
		if n != len(recs) {
			meta += " · " + todayCount(n, "session", "sessions")
		}
		expanded := slices.Contains(v.State.Expand, key)
		b := todaySpecialBar{Key: key, Expanded: expanded, Meta: meta}
		if expanded {
			b.Label = "Hide " + todaySpecialLabels[key]
		} else {
			b.Label = "Show " + todaySpecialLabels[key]
			b.Summary = strings.Join(parts, ", ")
		}
		v.Bars = append(v.Bars, b)
	}
}

// buildEmpty builds the empty state for a day without matching sessions.
func (v *todayView) buildEmpty(m *todayMatcher, dayCounts []int) {
	st, feed := v.State, v.Feed
	e := &todayEmpty{}
	collapsed := false
	for _, b := range v.Bars {
		if !b.Expanded {
			collapsed = true
		}
	}
	if collapsed {
		e.Message = "Only collapsed weight & cardio / squash court sessions match these filters. Expand above to view them."
	} else {
		e.Message = "No sessions match these filters on " + v.Day.Weekday + "."
	}
	if st.Cat >= 0 && st.Q != "" && !v.Params.Advanced {
		n, week := 0, false
		for _, h := range v.Day.Hours {
			for k := range h.Sessions {
				if m.ok(&h.Sessions[k], todayIgnCat) {
					n++
				}
			}
		}
		if n == 0 {
			for _, d := range feed.Days {
				for _, h := range d.Hours {
					for k := range h.Sessions {
						if m.ok(&h.Sessions[k], todayIgnCat) {
							n++
						}
					}
				}
			}
			week = n > 0
		}
		if n > 0 {
			as := st
			as.Cat, as.XAct, as.More = -1, nil, false
			as.AllDays = week
			e.AllCats = `Search "` + st.Q + `" across All activities`
			if week {
				e.AllCats += " (7 days)"
			}
			e.AllCats += " (" + strconv.Itoa(n) + ")"
			e.AllCatsHref = as.href(feed)
		}
	}
	for i := v.DayIdx + 1; i < len(feed.Days); i++ {
		if dayCounts[i] > 0 {
			ns := st
			ns.Day = i
			d := feed.Days[i]
			_, date := todayTabLabels(d, i)
			e.Next = "Skip to " + d.Weekday + ", " + date + " (" + strconv.Itoa(dayCounts[i]) + ") →"
			e.NextHref = ns.href(feed)
			break
		}
	}
	rs := todayState{Day: st.Day, Cat: -1, From: -1, To: -1, View: st.View, Sort: st.Sort, base: st.base}
	e.ResetHref = rs.href(feed)
	v.Empty = e
}

// buildNotices collects the posted text behind the disrupted sessions on the
// rendered day (cancelled, possibly cancelled, time changed, or added), per
// facility and schedule group.
func (v *todayView) buildNotices() {
	const disrupted = todayFCancelled | todayFScopeCancelled | todayFTimeChanged | todayFAdded
	type key struct{ slug, group string }
	seen := map[key]bool{}
	byFac := map[string]*todayNoticeFac{}
	var order []*todayNoticeFac
	for _, h := range v.Hours {
		for _, r := range h.Rows {
			if r.Flags&disrupted == 0 || seen[key{r.S.Slug, r.S.GroupKey}] {
				continue
			}
			seen[key{r.S.Slug, r.S.GroupKey}] = true
			f, ok := v.Index.FacBy[r.S.Slug]
			if !ok {
				continue
			}
			nf := byFac[r.S.Slug]
			if nf == nil {
				nf = &todayNoticeFac{
					Name:          f.Name,
					Slug:          f.Slug,
					SourceURL:     f.SourceURL,
					Notifications: strings.TrimSpace(f.Ref.GetNotificationsHTML()),
					SpecialHours:  strings.TrimSpace(f.Ref.GetSpecialHoursHTML()),
				}
				byFac[r.S.Slug] = nf
				order = append(order, nf)
			}
			if grp, ok := FacilityGroupByKey(f.Ref, r.S.GroupKey); ok {
				if c := strings.TrimSpace(grp.GetScheduleChangesHTML()); c != "" {
					nf.Groups = append(nf.Groups, todayNoticeGroup{Title: strings.TrimSpace(grp.GetTitle()), Changes: c})
				}
			}
		}
	}
	slices.SortStableFunc(order, func(a, b *todayNoticeFac) int { return todayCompareNames(a.Name, b.Name) })
	size := 0
	for _, nf := range order {
		if len(nf.Groups) == 0 && nf.Notifications == "" && nf.SpecialHours == "" {
			continue
		}
		v.NoticesN++
		n := len(nf.Notifications) + len(nf.SpecialHours)
		for _, g := range nf.Groups {
			n += len(g.Changes)
		}
		if size+n > todayNoticesCap && len(v.Notices) > 0 {
			continue
		}
		size += n
		v.Notices = append(v.Notices, *nf)
	}
}

// todayIndicator is a labeled status pill on a chronological row.
type todayIndicator struct {
	Class    string // ind-err, ind-warn, ind-ok, ind-muted, ind-resv, ind-maybe
	Label    string
	Title    string
	External bool // links to the official facility page instead of the details
}

// todayIndicators returns the row's primary (after the activity) and
// secondary (at the end of the row) status pills, following the indicator
// blocks and precedence of the session warnings. The island carries them for
// the client (todayIsland.I and R).
func todayIndicators(f int) (primary, secondary []todayIndicator) {
	if f&todayFAdded != 0 {
		if f&todayFAddedUncertain != 0 {
			primary = append(primary, todayIndicator{"ind-ok", "May have been added", "This session may have been added based on posted special hours or schedule changes.", false})
		} else {
			primary = append(primary, todayIndicator{"ind-ok", "Added", "This session was added based on posted special hours or schedule changes.", false})
		}
	}
	if f&todayFTimeChanged != 0 {
		primary = append(primary, todayIndicator{"ind-ok", "Time changed", "The time for this session was changed based on posted special hours or schedule changes.", false})
	}
	if f&todayFSeeSchedule != 0 {
		primary = append(primary, todayIndicator{"ind-err", "Separate holiday schedule", "A separate holiday or special event schedule is posted for this facility and may affect this time.", true})
	} else if f&todayFHoliday != 0 {
		primary = append(primary, todayIndicator{"ind-err", "Holiday / event schedule?", "This time may be affected by holiday or special event schedules.", true})
	}
	switch {
	case f&todayFCancelled != 0:
		primary = append(primary, todayIndicator{"ind-err", "Cancelled", "This session is marked as cancelled in the posted schedule changes.", false})
	case f&todayFScopeCancelled != 0:
		primary = append(primary, todayIndicator{"ind-err", "May be affected by changes", "This session may be affected by posted special hours or schedule changes.", false})
	case f&todayFChanges != 0:
		primary = append(primary, todayIndicator{"ind-warn", "Schedule changes", "There are schedule changes posted for this facility.", false})
	case f&todayFNotice != 0:
		secondary = append(secondary, todayIndicator{"ind-muted ind-info", "Facility notice", "A notice is posted for this facility.", false})
	}
	if f&todayFIncomplete != 0 {
		secondary = append(secondary, todayIndicator{"ind-muted", "May be incomplete", "Some data for this facility could not be processed, so the times listed here may be incomplete.", false})
	}
	if f&todayFResvReq != 0 {
		secondary = append(secondary, todayIndicator{"ind-resv", "Reservation required", "This activity requires a reservation.", false})
	} else if f&todayFResvMaybe != 0 {
		secondary = append(secondary, todayIndicator{"ind-maybe", "May require reservation", "This activity may require a reservation.", false})
	}
	return
}

// todayRowTone returns the row's status tone (err, warn, ok, or ""), the
// suffix of its cr-* class.
func todayRowTone(f int) string {
	switch {
	case f&(todayFCancelled|todayFScopeCancelled|todayFSeeSchedule|todayFHoliday) != 0:
		return "err"
	case f&todayFChanges != 0:
		return "warn"
	case f&(todayFAdded|todayFTimeChanged) != 0:
		return "ok"
	}
	return ""
}

// todayFacilityHref is the facility's schedule page.
func todayFacilityHref(slug string) string {
	return "/schedules/facility/" + slug
}

// todaySummary is the results count line.
func (v *todayView) todaySummary() string {
	return todayCount(v.Count, "session", "sessions") + " · " + todayCount(v.FacCount, "location", "locations")
}

// noticesLabel is the summary of the posted notices section.
func (v *todayView) noticesLabel() string {
	return "Posted changes for " + todayDayHeading(v.Day) + " (" + strconv.Itoa(v.NoticesN) + ")"
}

// todayCurrent marks the selected link of a group.
func todayCurrent(on bool) templ.Attributes {
	if on {
		return templ.Attributes{"aria-current": "true"}
	}
	return nil
}
