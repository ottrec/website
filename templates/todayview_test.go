package templates

import (
	"bytes"
	"context"
	"encoding/json"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/ottrec/data-enrichment/enrich"
	"github.com/ottrec/data-enrichment/enrichidx"
	"github.com/ottrec/website/pkg/ottrecidx"
)

func TestQuickFilter(t *testing.T) {
	for _, tt := range []struct {
		q, target string
		want      bool
	}{
		{"swim", "lane swim Nepean Sportsplex Nepean", true},
		{"swimming", "lane swim Nepean Sportsplex", true},
		{"aqua fit", "aquafit general Pinecrest", true},
		{"aquafit", "aqua fit Pinecrest", true},
		{"skating", "public skate Bell Arena", true},
		{"mcquarrie", "lane swim Bob MacQuarrie Recreation Complex - Orléans", true},
		{"orleans", "lane swim Bob MacQuarrie Recreation Complex - Orléans", true},
		{"lariviere", "public skate Larivière Arena", true},
		{"badmington", "badminton Jack Purcell", true},
		{"st laurent", "lane swim St-Laurent Complex", true},
		{"lane nepean", "lane swim Nepean Sportsplex", true},
		{"lane kanata", "lane swim Nepean Sportsplex", false},
		{"hockey", "lane swim Nepean Sportsplex", false},
		{"", "anything", true},
	} {
		if got := quickMatch(quickTarget(tt.target), quickTokens(tt.q)); got != tt.want {
			t.Errorf("quickMatch(%q, %q) = %v, want %v", tt.target, tt.q, got, tt.want)
		}
	}
	if got := quickNorm("  Bob MacQuarrie -- Orléans!  "); got != "bob macquarrie orleans" {
		t.Errorf("quickNorm = %q", got)
	}
	for w, want := range map[string]string{"skating": "skat", "skate": "skat", "swimming": "swim", "classes": "class", "macquarrie": "mcquarri", "pass": "pass"} {
		if got := quickStem(w); got != want {
			t.Errorf("quickStem(%q) = %q, want %q", w, got, want)
		}
	}
}

func TestTodayParseClock(t *testing.T) {
	for v, want := range map[string]int{"06:00": 360, "6:30": 390, "23:59": 1439, "24:00": -1, "6": -1, "06:0": -1, "": -1, "ab:cd": -1, "+1:00": -1, "-1:00": -1, "1:+0": -1} {
		if got := todayParseClock(v); got != want {
			t.Errorf("todayParseClock(%q) = %d, want %d", v, got, want)
		}
	}
}

func TestTodayDuration(t *testing.T) {
	for m, want := range map[int]string{0: "0h", 900: "15h", 870: "14.5h", 885: "14h45m", 45: "45m", 30: "0.5h"} {
		if got := todayDuration(m); got != want {
			t.Errorf("todayDuration(%d) = %q, want %q", m, got, want)
		}
	}
	if got := todayMergedMinutes([][2]int{{360, 600}, {420, 700}, {800, 900}}); got != 440 {
		t.Errorf("todayMergedMinutes = %d", got)
	}
}

// todayTestData loads the sample dataset and its enrichment, skipping the
// test when the dataset isn't checked out next to the website module.
func todayTestData(t *testing.T) (ottrecidx.DataRef, enrichidx.Ref, time.Time) {
	t.Helper()
	pb, err := os.ReadFile("../../data/data.pb")
	if err != nil {
		t.Skipf("sample data unavailable: %v", err)
	}
	idx, err := new(ottrecidx.Indexer).Load(pb)
	if err != nil {
		t.Fatal(err)
	}
	data := idx.Data()
	en := enrichidx.Join(enrich.EnrichVersion("", data))
	now := data.Index().Updated().In(ottrecidx.TZ).Add(12 * time.Hour)
	return data, en, now
}

// TestTodayIsland checks that the island holds every session the feed
// placed, with the same fields and flags.
func TestTodayIsland(t *testing.T) {
	data, en, now := todayTestData(t)
	feed := buildTodayFeed(data, en, MapFacilitySlugger(data), now)
	ix := buildTodayIndex(feed)

	// round-trip through JSON like the page does
	buf, err := json.Marshal(ix.Island)
	if err != nil {
		t.Fatal(err)
	}
	var is struct {
		F [][]any           `json:"f"`
		G [][]any           `json:"g"`
		A []string          `json:"a"`
		T []string          `json:"t"`
		Q []string          `json:"q"`
		D []json.RawMessage `json:"d"`
	}
	if err := json.Unmarshal(buf, &is); err != nil {
		t.Fatal(err)
	}
	if len(is.D) != len(feed.Days) {
		t.Fatalf("island has %d days, feed %d", len(is.D), len(feed.Days))
	}
	total, flagged := 0, 0
	for di, d := range feed.Days {
		var day []json.RawMessage
		if err := json.Unmarshal(is.D[di], &day); err != nil {
			t.Fatal(err)
		}
		var date string
		var rows [][]int
		json.Unmarshal(day[0], &date)
		json.Unmarshal(day[1], &rows)
		if date != d.DateISO {
			t.Errorf("day %d: date %q, want %q", di, date, d.DateISO)
		}
		var ss []todaySession
		for _, h := range d.Hours {
			ss = append(ss, h.Sessions...)
		}
		if len(rows) != len(ss) {
			t.Fatalf("day %d: %d island sessions, feed %d", di, len(rows), len(ss))
		}
		for i, s := range ss {
			r := rows[i]
			for len(r) < 9 {
				r = append(r, 0)
			}
			g := is.G[r[4]]
			f := is.F[int(g[0].(float64))]
			old := ""
			if r[8] > 0 {
				old = is.T[r[8]-1]
			}
			got := []any{r[0], r[1], is.T[r[2]], is.A[r[3]], f[0], g[1], g[2], r[5], r[6], is.Q[r[7]], old}
			want := []any{s.Start, s.End, s.Time, s.Activity, s.Slug, s.GroupKey, s.GroupTitle, todayFlags(s), s.Cats, s.Qual, s.OldTime}
			if !slices.Equal(got, want) {
				t.Errorf("day %d session %d: island %v, feed %v", di, i, got, want)
			}
			total++
			if todayFlags(s)&^(todayFWeightCardio|todayFSquash) != 0 {
				flagged++
			}
		}
	}
	if total == 0 || flagged == 0 {
		t.Errorf("suspicious feed: %d sessions, %d with indicators", total, flagged)
	}
	if len(buf) > 300<<10 {
		t.Errorf("island is %d bytes", len(buf))
	}
}

// TestTodayFlags checks the indicator flags against the session fields.
func TestTodayFlags(t *testing.T) {
	s := todaySession{EnrichedCancelled: true, Holiday: true, Reservations: true, ResvDefinite: false, Activity: "weight and cardio room"}
	f := todayFlags(s)
	if f != todayFCancelled|todayFHoliday|todayFResvMaybe {
		t.Errorf("flags = %b", f)
	}
	if f := todayFlags(todaySession{Reservations: true, Activity: "weight and cardio room"}); f != todayFResvMaybe|todayFWeightCardio {
		t.Errorf("flags = %b", f)
	}
	if todayFlags(todaySession{Changes: true, Activity: "squash courts 1, 2"})&todayFSquash != 0 {
		t.Error("squash session with schedule changes is collapsible")
	}
	if todayFlags(todaySession{Activity: "squash courts 1, 2"})&todayFSquash == 0 {
		t.Error("squash not detected")
	}
	if todayFlags(todaySession{Activity: "lane swim", GroupTitle: "Weight and cardio room"})&todayFWeightCardio == 0 {
		t.Error("weight and cardio group not detected")
	}
	// the cancellation tier is if / else if, the holiday tier independent of it
	p, sec := todayIndicators(todayFCancelled | todayFChanges | todayFNotice | todayFSeeSchedule | todayFHoliday | todayFResvReq | todayFResvMaybe)
	var labels []string
	for _, i := range append(p, sec...) {
		labels = append(labels, i.Label)
	}
	if want := []string{"Separate holiday schedule", "Cancelled", "Reservation required"}; !slices.Equal(labels, want) {
		t.Errorf("indicators = %q, want %q", labels, want)
	}
	p, sec = todayIndicators(todayFScopeCancelled | todayFIncomplete | todayFAdded | todayFAddedUncertain | todayFTimeChanged)
	labels = nil
	for _, i := range append(p, sec...) {
		labels = append(labels, i.Label)
	}
	if want := []string{"May have been added", "Time changed", "May be affected by changes", "May be incomplete"}; !slices.Equal(labels, want) {
		t.Errorf("indicators = %q, want %q", labels, want)
	}
}

func TestTodayState(t *testing.T) {
	data, en, now := todayTestData(t)
	feed := buildTodayFeed(data, en, MapFacilitySlugger(data), now)
	ix := buildTodayIndex(feed)
	parse := func(q string) todayState {
		v, err := url.ParseQuery(q)
		if err != nil {
			t.Fatal(err)
		}
		return parseTodayState(v, feed, ix)
	}
	cats := categoryNames()

	st := parse("f-day=" + feed.Days[2].DateISO + "&f-cat=Skating&f-xact=public+skate&f-q=+bob+&f-from=09:00&f-when=morning&f-view=loc&f-sort=alpha&f-past=1&f-expand=wc,nope")
	if st.Day != 2 || cats[st.Cat] != "Skating" || !slices.Equal(st.XAct, []string{"public skate"}) || st.Q != "bob" ||
		st.From != 540 || st.To != -1 || st.View != "loc" || st.Sort != "alpha" || !st.Past || !slices.Equal(st.Expand, []string{"wc"}) {
		t.Errorf("parsed %+v", st)
	}
	// f-when fills in the bounds unless they are given
	if st := parse("f-when=afternoon"); st.From != 720 || st.To != 1020 {
		t.Errorf("parsed %+v", st)
	}
	if st := parse("f-when=evening"); st.From != 1020 || st.To != -1 {
		t.Errorf("parsed %+v", st)
	}
	if got := parse(strings.TrimPrefix(st.href(feed), "/today?")); !slices.Equal(got.XAct, st.XAct) || got.Day != st.Day || got.Cat != st.Cat || got.From != st.From {
		t.Errorf("href round trip: %s -> %+v", st.href(feed), got)
	}

	if st := parse("f-day=1999-01-01&f-xact=public+skate"); st.Day != 0 || st.XAct != nil {
		t.Errorf("stale day / xact without category: %+v", st)
	}
	if st := parse("f-day=all"); !st.AllDays {
		t.Error("f-day=all")
	}
	// the old multi-select maps to the category covering most of the sessions
	if st := parse("f-cat=Lane+Swim,Swimming"); cats[st.Cat] != "Swimming" {
		t.Errorf("legacy f-cat: %q", cats[st.Cat])
	}
	if st := parse("f-cat=Nope,Hockey"); cats[st.Cat] != "Hockey" {
		t.Errorf("legacy f-cat with unknown: %q", cats[st.Cat])
	}
	slug := feed.Facilities[0].Slug
	if st := parse("f-area=West,Nowhere&f-fac=nope&f-xfac=gone," + slug + "," + slug); !slices.Equal(st.Areas, []string{"West"}) || st.Fac != nil || !slices.Equal(st.XFac, []string{slug}) {
		t.Errorf("areas/facilities: %+v", st)
	}
}

// TestTodayStateCaps checks the bounds on the f-q, f-xact, and f-xfac input.
func TestTodayStateCaps(t *testing.T) {
	data, en, now := todayTestData(t)
	feed := buildTodayFeed(data, en, MapFacilitySlugger(data), now)
	ix := buildTodayIndex(feed)
	parse := func(q url.Values) todayState {
		return parseTodayState(q, feed, ix)
	}

	st := parse(url.Values{"f-q": {"  " + strings.Repeat("é ", 300)}})
	if n := utf8.RuneCountInString(st.Q); n > todayQMax || n < todayQMax-1 || st.Q != strings.TrimSpace(st.Q) {
		t.Errorf("f-q: %d runes %q", n, st.Q)
	}
	if n := len(newTodayMatcher(st, false).tokens); n != todayQTokens {
		t.Errorf("f-q: %d tokens, want %d", n, todayQTokens)
	}
	if st := parse(url.Values{"f-q": {" lane swim "}}); st.Q != "lane swim" || len(newTodayMatcher(st, false).tokens) != 2 {
		t.Errorf("f-q: %q", st.Q)
	}

	subs := todayCatActivities(feed, slices.Index(categoryNames(), "Swimming"))
	if len(subs) < 2 || !slices.Contains(subs, "lane swim") {
		t.Fatalf("swimming activities: %q", subs)
	}
	xact := []string{"nope", "lane swim", "lane swim", subs[1], " " + subs[1] + " ", "Lane Swim"}
	for i := range 1000 {
		xact = append(xact, "x"+strconv.Itoa(i))
	}
	st = parse(url.Values{"f-cat": {"Swimming"}, "f-xact": xact})
	if !slices.Equal(st.XAct, []string{"lane swim", subs[1]}) {
		t.Errorf("f-xact: %q", st.XAct)
	}

	a, b := feed.Facilities[0].Slug, feed.Facilities[1].Slug
	st = parse(url.Values{"f-xfac": {strings.Repeat("nope,", 1000) + b + "," + a + "," + b}})
	if !slices.Equal(st.XFac, []string{b, a}) {
		t.Errorf("f-xfac: %q", st.XFac)
	}
	if h := st.href(feed); strings.Contains(h, "nope") {
		t.Errorf("href: %s", h)
	}
}

// TestTodayStateToggles checks the f-toggle-* params of the tray and special
// bar buttons.
func TestTodayStateToggles(t *testing.T) {
	data, en, now := todayTestData(t)
	feed := buildTodayFeed(data, en, MapFacilitySlugger(data), now)
	ix := buildTodayIndex(feed)
	parse := func(q string) todayState {
		v, err := url.ParseQuery(q)
		if err != nil {
			t.Fatal(err)
		}
		return parseTodayState(v, feed, ix)
	}
	subs := todayCatActivities(feed, slices.Index(categoryNames(), "Swimming"))

	for _, tt := range []struct {
		q    string
		xact []string
		more bool
	}{
		{"f-cat=Swimming&f-toggle-xact=lane+swim", []string{"lane swim"}, false},
		{"f-cat=Swimming&f-xact=lane+swim&f-xact=public+swim&f-toggle-xact=lane+swim", []string{"public swim"}, false},
		{"f-cat=Swimming&f-toggle-xact=nope", nil, false},
		{"f-cat=Swimming&f-toggle-xact-all=1", subs, false},
		{"f-cat=Swimming&f-xact=public+swim&f-toggle-xact-all=1", nil, false},
		{"f-cat=Swimming&f-toggle-more=1", nil, true},
		{"f-cat=Swimming&f-more=1&f-toggle-more=1", nil, false},
		{"f-toggle-xact=lane+swim&f-toggle-more=1", nil, false},
	} {
		st := parse(tt.q)
		if !slices.Equal(st.XAct, tt.xact) || st.More != tt.more {
			t.Errorf("%s: xact %q more %v", tt.q, st.XAct, st.More)
		}
		if h := st.href(feed); strings.Contains(h, "toggle") {
			t.Errorf("%s: href %s", tt.q, h)
		}
	}
	for q, want := range map[string][]string{
		"f-toggle-expand=wc":                    {"wc"},
		"f-expand=wc&f-toggle-expand=squash":    {"wc", "squash"},
		"f-expand=wc,squash&f-toggle-expand=wc": {"squash"},
		"f-toggle-expand=nope":                  nil,
	} {
		if st := parse(q); !slices.Equal(st.Expand, want) {
			t.Errorf("%s: expand %q", q, st.Expand)
		}
	}
}

// todayTestRender renders the page for a query and returns the view and HTML.
func todayTestRender(t *testing.T, data ottrecidx.DataRef, en enrichidx.Ref, q string) (todayView, string) {
	t.Helper()
	v, _ := url.ParseQuery(q)
	params := WebsiteTodayParams{Base: "https://ottrec.ca/", Data: data, Filtered: data, Enrich: en, URL: v}
	var buf bytes.Buffer
	if err := WebsiteTodayPage(params).Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	return buildTodayView(params), buf.String()
}

// TestTodaySSR checks that the server-rendered day covers the feed's sessions
// for the day: all of them with the special bars expanded, and the rest
// summarized in the collapsed bars by default.
func TestTodaySSR(t *testing.T) {
	data, en, now := todayTestData(t)
	old := timeNow
	timeNow = func() time.Time { return now }
	defer func() { timeNow = old }()
	feed := buildTodayFeed(data, en, MapFacilitySlugger(data), now)

	for di := range feed.Days {
		var ss []todaySession
		for _, h := range feed.Days[di].Hours {
			ss = append(ss, h.Sessions...)
		}
		q := "f-expand=wc,squash"
		if di > 0 {
			q += "&f-day=" + feed.Days[di].DateISO
		}
		v, html := todayTestRender(t, data, en, q)
		if v.Count != len(ss) {
			t.Errorf("day %d expanded: rendered %d sessions, feed %d", di, v.Count, len(ss))
		}
		if n := strings.Count(html, `class="cr`) - strings.Count(html, `class="cr-`); n != len(ss) {
			t.Errorf("day %d expanded: %d rows in the html, feed %d", di, n, len(ss))
		}
		for _, s := range ss {
			if s.EnrichedCancelled && !strings.Contains(html, ">Cancelled</a>") {
				t.Errorf("day %d: cancelled session without the pill", di)
				break
			}
		}

		v, _ = todayTestRender(t, data, en, strings.TrimPrefix(q, "f-expand=wc,squash"))
		special := 0
		for _, s := range ss {
			if todayFlags(s)&(todayFWeightCardio|todayFSquash) != 0 {
				special++
			}
		}
		if v.Count != len(ss)-special {
			t.Errorf("day %d default: rendered %d sessions, feed %d minus %d collapsed", di, v.Count, len(ss), special)
		}
	}

	v, html := todayTestRender(t, data, en, "f-q=swim")
	if v.Count == 0 || strings.Contains(html, ">weight and cardio room<") {
		t.Errorf("f-q=swim rendered %d sessions", v.Count)
	}
	for _, h := range v.Hours {
		for _, r := range h.Rows {
			if !quickMatch(quickTarget(todaySearchText(&r.S)), quickTokens("swim")) {
				t.Errorf("f-q=swim rendered %q at %q", r.S.Activity, r.S.Facility)
			}
		}
	}
	v, _ = todayTestRender(t, data, en, "f-cat=Swimming")
	if v.Count == 0 || v.Tray == nil || len(v.Bars) != 0 {
		t.Errorf("f-cat=Swimming: %d sessions, tray %v, %d bars", v.Count, v.Tray != nil, len(v.Bars))
	}
	for _, h := range v.Hours {
		for _, r := range h.Rows {
			if r.S.Cats&1 == 0 {
				t.Errorf("f-cat=Swimming rendered %q", r.S.Activity)
			}
		}
	}
	if _, html := todayTestRender(t, data, en, "f-cat=Squash&f-q=zzzzzzzz"); !strings.Contains(html, "No sessions match these filters") {
		t.Error("no empty state")
	}

	// the subtype tray and special bars are form buttons, so the links
	// reachable from /today don't carry their state
	hrefRe := regexp.MustCompile(`<a [^>]*href="(/today\?[^"]*)"`)
	for _, q := range []string{"", "f-cat=Swimming", "f-cat=Other", "f-day=" + feed.Days[3].DateISO, "f-cat=Swimming&f-q=zzzzzzzz"} {
		_, html := todayTestRender(t, data, en, q)
		links := hrefRe.FindAllStringSubmatch(html, -1)
		if len(links) == 0 {
			t.Errorf("%q: no /today links", q)
		}
		for _, m := range links {
			if strings.Contains(m[1], "f-xact=") || strings.Contains(m[1], "f-expand=") || strings.Contains(m[1], "f-more=") || strings.Contains(m[1], "f-toggle") {
				t.Errorf("%q: link %s", q, m[1])
			}
		}
		if q == "f-cat=Swimming" && (!strings.Contains(html, `name="f-toggle-xact" value="lane swim"`) || !strings.Contains(html, `<input type="hidden" name="f-cat" value="Swimming">`)) {
			t.Errorf("%q: no tray form", q)
		}
		if q == "" && !strings.Contains(html, `name="f-toggle-expand" value="wc"`) {
			t.Errorf("%q: no special bar buttons", q)
		}
	}
	if len(html) > 1<<20 {
		t.Errorf("page is %d bytes", len(html))
	}
}
