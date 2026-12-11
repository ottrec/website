package templates

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/dop251/goja"
	"github.com/ottrec/scraper/schema"
	"github.com/ottrec/website/internal/esbuild"
	"github.com/ottrec/website/pkg/ottrecidx"
	"golang.org/x/net/html"
	"google.golang.org/protobuf/proto"
)

// The /today page is rendered by the templ components, and again in the
// browser by static/today.ts from the data island. These tests run the real
// script in goja against the server-rendered page and compare what it renders
// with the server's markup for the same URL. That covers everything mirrored
// between the two: the state parsing and URLs (todaystate.ts), the matcher,
// tray, special bars, tabs, and empty state (today.ts), the quick search
// (quickfilter.ts), and the row markup (todayrender.ts).
//
// Not covered: the views and state the server doesn't render (by location,
// all 7 days, the starred area, the where and when pickers, ended and
// in-progress sessions).
//
// Known differences, left out of the queries below:
//   - The client keeps the non-filter params as written (advanced=, q=,
//     noenrich=true, their order) in links and form inputs; the server writes
//     advanced=1, the trimmed q, and noenrich=1.
//   - Values are trimmed with strings.TrimSpace on the server and
//     String.prototype.trim on the client, which disagree on U+0085 and
//     U+FEFF.
//   - A query string with a semicolon: net/url drops the pairs containing
//     it, URLSearchParams keeps them.

// todayParityParts are the ids of the server-rendered elements today.ts
// renders again.
var todayParityParts = []string{"cat-pills", "sub-tray", "today-tip", "day-tabs", "result-summary", "special-bars", "feed"}

// todayParityEnv defines the browser globals today.ts needs to load, from
// __page (ids, island, search, advanced, date). Elements exist for the ids in
// the server markup and record what the script sets on them, but are
// otherwise inert: no tree, no selectors, no events. The clock is midnight on
// page.date.
const todayParityEnv = `(() => {
	const page = __page
	const noop = () => {}
	const element = (id) => ({
		id, attrs: {}, dataset: {}, options: [],
		classList: {add: noop, remove: noop, toggle: noop, contains: () => false},
		setAttribute(k, v) { this.attrs[k] = String(v) },
		hasAttribute(k) { return k in this.attrs },
		addEventListener: noop,
		querySelector: () => null,
		querySelectorAll: () => [],
		closest: () => element(''),
		contains: () => false,
		add: noop,
	})
	const els = {}
	globalThis.__els = els
	globalThis.document = {
		body: {classList: {contains: (c) => c === 'today-advanced' && page.advanced}},
		activeElement: null,
		hidden: false,
		getElementById: (id) => page.ids.includes(id) ? els[id] ??= element(id) : null,
		querySelector: () => null,
		querySelectorAll: () => [],
		addEventListener: noop,
	}
	document.getElementById('today-data').textContent = page.island

	globalThis.window = globalThis
	globalThis.location = {pathname: '/today', search: page.search, hash: ''}
	globalThis.history = {state: null, replaceState: noop}
	globalThis.addEventListener = noop
	globalThis.setTimeout = globalThis.setInterval = globalThis.requestAnimationFrame = () => 0
	globalThis.clearTimeout = noop
	globalThis.matchMedia = () => ({matches: false, addEventListener: noop, removeEventListener: noop})
	globalThis.HTMLElement = globalThis.Option = function () {}
	globalThis.ottrecStarred = {has: () => false, count: () => 0, sync: noop, onchange: noop}

	const [year, month, day] = page.date.split('-')
	const parts = Object.entries({year, month, day, hour: '00', minute: '00'}).map(([type, value]) => ({type, value}))
	globalThis.Intl = {DateTimeFormat: function () { this.formatToParts = () => parts }}

	// application/x-www-form-urlencoded parsing and serializing as in the URL standard
	const decode = (s) => decodeURIComponent(s.replace(/\+/g, ' '))
	const encode = (s) => encodeURIComponent(s).replace(/[!'()~]/g, (c) => '%' + c.charCodeAt(0).toString(16).toUpperCase()).replace(/%20/g, '+')
	globalThis.URLSearchParams = class {
		constructor(init) {
			this.list = []
			if (typeof init === 'string') {
				for (const p of init.replace(/^\?/, '').split('&')) {
					const i = p.indexOf('=')
					if (p) this.list.push(i < 0 ? [decode(p), ''] : [decode(p.slice(0, i)), decode(p.slice(i + 1))])
				}
			} else if (init) for (const [k, v] of init) this.list.push([String(k), String(v)])
		}
		get(k) { return (this.list.find((p) => p[0] === k) || [k, null])[1] }
		getAll(k) { return this.list.filter((p) => p[0] === k).map((p) => p[1]) }
		[Symbol.iterator]() { return this.list[Symbol.iterator]() }
		toString() { return this.list.map(([k, v]) => encode(k) + '=' + encode(v)).join('&') }
	}
})()`

// todayParityScript bundles static/today.ts like the asset pipeline does.
var todayParityScript = sync.OnceValues(func() (*goja.Program, error) {
	static := os.DirFS("../static")
	src, err := fs.ReadFile(static, "today.ts")
	if err != nil {
		return nil, err
	}
	js, err := esbuild.Transform("today.ts", string(src), esbuild.LocalFS(static))
	if err != nil {
		return nil, err
	}
	return goja.Compile("today.js", js, true)
})

// todayParityElement is what today.ts set on an element.
type todayParityElement struct {
	InnerHTML   *string           `json:"innerHTML"`
	TextContent *string           `json:"textContent"`
	Hidden      *bool             `json:"hidden"`
	Attrs       map[string]string `json:"attrs"`
}

// todayParityClient loads today.ts against the server-rendered page for the
// query and returns the elements it touched, by id.
func todayParityClient(t *testing.T, doc *html.Node, query string) map[string]todayParityElement {
	t.Helper()
	prog, err := todayParityScript()
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for n := range doc.Descendants() {
		if id := htmlAttr(n, "id"); n.Type == html.ElementNode && id != "" {
			ids = append(ids, id)
		}
	}
	island := htmlByID(doc, "today-data")
	if island == nil || island.FirstChild == nil {
		t.Fatal("no data island in the page")
	}
	var days struct {
		D [][]json.RawMessage `json:"d"`
	}
	var date string
	if err := json.Unmarshal([]byte(island.FirstChild.Data), &days); err != nil {
		t.Fatal(err)
	}
	if len(days.D) == 0 {
		t.Fatal("no days in the data island")
	}
	if err := json.Unmarshal(days.D[0][0], &date); err != nil {
		t.Fatal(err)
	}
	q, _ := url.ParseQuery(query)

	vm := goja.New()
	vm.Set("__page", map[string]any{
		"ids":      ids,
		"island":   island.FirstChild.Data,
		"search":   "?" + query,
		"advanced": q.Get("advanced") != "",
		"date":     date,
	})
	if _, err := vm.RunString(todayParityEnv); err != nil {
		t.Fatalf("%q: env: %v", query, err)
	}
	if _, err := vm.RunProgram(prog); err != nil {
		t.Fatalf("%q: today.ts: %v", query, err)
	}
	res, err := vm.RunString(`JSON.stringify(__els)`)
	if err != nil {
		t.Fatal(err)
	}
	var els map[string]todayParityElement
	if err := json.Unmarshal([]byte(res.String()), &els); err != nil {
		t.Fatal(err)
	}
	return els
}

func htmlAttr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func htmlHasAttr(n *html.Node, key string) bool {
	return slices.ContainsFunc(n.Attr, func(a html.Attribute) bool { return a.Key == key })
}

func htmlHasClass(n *html.Node, class string) bool {
	return slices.Contains(strings.Fields(htmlAttr(n, "class")), class)
}

func htmlByID(doc *html.Node, id string) *html.Node {
	for n := range doc.Descendants() {
		if n.Type == html.ElementNode && htmlAttr(n, "id") == id {
			return n
		}
	}
	return nil
}

// todayParityNoSpace are the classes of the elements whose children don't
// render the whitespace between them: flex containers, .cr-when (an inline
// element, then a block), and .sub-tray (hidden inputs, then a block).
var todayParityNoSpace = []string{"special-bar", "chip-row", "cr-line", "cr-meta", "cr-side", "cr-when", "day-tabs", "sub-tray", "feed-empty-actions"}

// todayParityNormalize serializes the children of root without the expected
// differences between the server's markup and the client's. The HTML parser
// has already sorted the attributes of a and s elements.
func todayParityNormalize(t *testing.T, root *html.Node, client bool) string {
	t.Helper()
	var drop []*html.Node
	for n := range root.Descendants() {
		// templ writes a space after an inline element followed by a line
		// break in the template, the client none
		if n.Type == html.TextNode && strings.TrimSpace(n.Data) == "" && slices.ContainsFunc(todayParityNoSpace, func(c string) bool { return htmlHasClass(n.Parent, c) }) {
			drop = append(drop, n)
		}
		if n.Type != html.ElementNode {
			continue
		}
		var without string
		switch {
		// client rows and tabs are focusable: rows open the details with
		// Enter, tabs have a roving tabindex for the arrow keys
		case client && (htmlHasClass(n, "cr") || htmlHasClass(n, "day-tab")):
			without = "tabindex"
		// Hide and the "All" tab need the script, so the server renders
		// them hidden
		case !client && (htmlHasClass(n, "cr-hide") || htmlHasClass(n, "day-tab-all")):
			without = "hidden"
		}
		n.Attr = slices.DeleteFunc(n.Attr, func(a html.Attribute) bool { return a.Key == without })
	}
	for _, n := range drop {
		n.Parent.RemoveChild(n)
	}
	var b strings.Builder
	for c := range root.ChildNodes() {
		if err := html.Render(&b, c); err != nil {
			t.Fatal(err)
		}
	}
	return b.String()
}

// todayParityCheck compares what today.ts renders for the query with the
// server-rendered page.
func todayParityCheck(t *testing.T, page, query string) {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(page))
	if err != nil {
		t.Fatal(err)
	}
	q, _ := url.ParseQuery(query)
	els := todayParityClient(t, doc, query)
	for _, id := range todayParityParts {
		server := htmlByID(doc, id)
		if server == nil {
			if id == "feed" {
				t.Fatalf("%q: no #feed in the page", query)
			}
			continue
		}
		el := els[id]
		if el.Hidden != nil && *el.Hidden != htmlHasAttr(server, "hidden") {
			t.Errorf("%q: #%s hidden: server %v, client %v", query, id, htmlHasAttr(server, "hidden"), *el.Hidden)
		}
		for k, v := range el.Attrs {
			if sv := htmlAttr(server, k); sv != v {
				t.Errorf("%q: #%s %s: server %q, client %q", query, id, k, sv, v)
			}
		}
		var inner string
		switch {
		case el.InnerHTML != nil:
			inner = *el.InnerHTML
		case el.TextContent != nil:
			inner = html.EscapeString(*el.TextContent)
		case id == "today-tip" && q.Get("advanced") != "":
			continue // the client leaves the advanced search tip alone
		default:
			t.Errorf("%q: #%s not rendered by the client", query, id)
			continue
		}
		nodes, err := html.ParseFragment(strings.NewReader(inner), &html.Node{Type: html.ElementNode, Data: server.Data, DataAtom: server.DataAtom})
		if err != nil {
			t.Fatal(err)
		}
		client := &html.Node{Type: html.ElementNode, Data: server.Data, DataAtom: server.DataAtom, Attr: server.Attr}
		for _, n := range nodes {
			client.AppendChild(n)
		}
		want, got := todayParityNormalize(t, server, false), todayParityNormalize(t, client, true)
		if got != want {
			i := 0
			for i < len(got) && i < len(want) && got[i] == want[i] {
				i++
			}
			from := max(i-200, 0)
			t.Errorf("%q: #%s differs at byte %d\nserver: …%s\nclient: …%s", query, id, i, want[from:min(i+200, len(want))], got[from:min(i+200, len(got))])
		}
	}
}

// todayParityFixture is a small dataset and a hand-built feed over it.
type todayParityFixture struct {
	data ottrecidx.DataRef
	facs []todayFacility // in the order given, not the feed's
	feed todayFeed
}

// todayParityFacility describes a fixture facility. The region and sector
// are set directly, since the fixture facilities have no coordinates.
type todayParityFacility struct {
	name, region, sector, src, address, notifications string
}

func newTodayParityFixture(t *testing.T, facs []todayParityFacility) *todayParityFixture {
	t.Helper()
	var msg schema.Data
	for _, f := range facs {
		msg.SetFacilities(append(msg.GetFacilities(), schema.Facility_builder{
			Name:              f.name,
			Address:           f.address,
			Source:            schema.Source_builder{Url: f.src}.Build(),
			NotificationsHtml: f.notifications,
		}.Build()))
	}
	pb, err := proto.Marshal(&msg)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := new(ottrecidx.Indexer).Load(pb)
	if err != nil {
		t.Fatal(err)
	}
	fx := &todayParityFixture{data: idx.Data()}
	slug := MapFacilitySlugger(fx.data)
	refs := map[string]ottrecidx.FacilityRef{}
	for fac := range fx.data.Facilities() {
		refs[fac.GetName()] = fac
	}
	for _, f := range facs {
		fx.facs = append(fx.facs, todayFacility{
			Slug:      slug(f.name),
			Name:      f.name,
			Region:    f.region,
			Sector:    f.sector,
			SourceURL: f.src,
			Address:   f.address,
			Ref:       refs[f.name],
		})
	}
	return fx
}

// session returns a plain session at facility fac.
func (fx *todayParityFixture) session(fac, start, end int, activity, group string) todaySession {
	f := fx.facs[fac]
	return todaySession{
		Start:      start,
		End:        end,
		Time:       todayClockLabel(schema.ClockRange{Start: schema.ClockTime(start), End: schema.ClockTime(end)}),
		Activity:   activity,
		Facility:   f.Name,
		Slug:       f.Slug,
		Region:     f.Region,
		Sector:     f.Sector,
		Cats:       activityCategoryMask(strings.ToLower(activity)),
		SourceURL:  f.SourceURL,
		GroupKey:   strconv.Itoa(fac) + "/" + group,
		GroupTitle: group,
	}
}

// build assembles the feed from each day's sessions, like buildTodayFeed.
func (fx *todayParityFixture) build(first time.Time, days [][]todaySession) {
	fx.feed = todayFeed{Updated: first.Format(time.DateOnly)}
	seen := map[string]bool{}
	for i, ss := range days {
		d := first.AddDate(0, 0, i)
		slices.SortStableFunc(ss, func(a, b todaySession) int {
			if a.Start != b.Start {
				return a.Start - b.Start
			}
			if c := strings.Compare(a.Facility, b.Facility); c != 0 {
				return c
			}
			return strings.Compare(a.Activity, b.Activity)
		})
		day := todayFeedDay{
			DateISO: d.Format(time.DateOnly),
			Weekday: d.Weekday().String(),
			WdIndex: int(d.Weekday()),
			Month:   d.Format("January 2"),
			Empty:   len(ss) == 0,
		}
		for _, s := range ss {
			s.Weekday = day.WdIndex
			seen[s.Slug] = true
			h := min(s.Start/60, 23)
			if n := len(day.Hours); n == 0 || day.Hours[n-1].Hour != h {
				day.Hours = append(day.Hours, todayHourGroup{Hour: h, Label: todayHourLabel(h)})
			}
			day.Hours[len(day.Hours)-1].Sessions = append(day.Hours[len(day.Hours)-1].Sessions, s)
		}
		fx.feed.Days = append(fx.feed.Days, day)
	}
	for _, f := range fx.facs {
		if seen[f.Slug] {
			fx.feed.Facilities = append(fx.feed.Facilities, f)
		}
	}
	slices.SortStableFunc(fx.feed.Facilities, func(a, b todayFacility) int { return strings.Compare(a.Name, b.Name) })
}

// page renders the shelf, the feed card, and the data island for the query.
func (fx *todayParityFixture) page(t *testing.T, query string) (todayView, string) {
	t.Helper()
	q, _ := url.ParseQuery(query) // like (*url.URL).Query
	v := buildTodayViewFeed(WebsiteTodayParams{
		Base:     "https://ottrec.ca/",
		Data:     fx.data,
		Filtered: fx.data,
		Advanced: q.Get("advanced") != "",
		Query:    strings.TrimSpace(q.Get("q")),
		URL:      q,
	}, fx.feed)
	var buf bytes.Buffer
	for _, c := range []templ.Component{todayShelf(v), todayFeedCard(v), templ.JSONScript("today-data", v.Index.Island)} {
		if err := c.Render(context.Background(), &buf); err != nil {
			t.Fatal(err)
		}
	}
	return v, buf.String()
}

// TestTodayParity compares the server and client rendering of a week with
// sessions in every status, across the filters the server applies.
func TestTodayParity(t *testing.T) {
	fx := newTodayParityFixture(t, []todayParityFacility{
		{"Alpha Pool", "Centretown", "Central", "https://ottawa.ca/alpha", "1 Alpha St\nOttawa ON", "<p>Pool closed Friday.</p>"},
		{"Bob MacQuarrie Recreation Complex - Orléans", "Orléans", "East", "https://ottawa.ca/bob?a=1&b=2", "2 Bob Rd", ""},
		{`O'Brien & Sons "Arena" <1>`, "", "West", "", "", ""},                                     // no region, no official page
		{"Zed Gym & Fitness Centre", "Barrhaven", "South", "javascript:alert(1)", "4 Zed Ave", ""}, // official page not http(s)
		{"alpha annex", "Somewhere", "Other", "http://example.com/annex", "", ""},
	})
	const alpha, bob, obrien, zed, annex = 0, 1, 2, 3, 4
	hm := func(h, m int) int { return h*60 + m }
	with := func(s todaySession, mods ...func(*todaySession)) todaySession {
		for _, m := range mods {
			m(&s)
		}
		return s
	}
	var (
		cancelled   = func(s *todaySession) { s.EnrichedCancelled = true }
		scope       = func(s *todaySession) { s.EnrichedScopeCancelled = true }
		seeSchedule = func(s *todaySession) { s.EnrichedSeeSchedule = true }
		holiday     = func(s *todaySession) { s.Holiday = true }
		changes     = func(s *todaySession) { s.Changes = true }
		timeChanged = func(s *todaySession) { s.EnrichedTimeChanged = true }
		oldTime     = func(s *todaySession) { s.EnrichedTimeChanged, s.OldTime = true, "1–3pm" }
		added       = func(s *todaySession) { s.EnrichedAdded = true }
		uncertain   = func(s *todaySession) { s.EnrichedAdded, s.EnrichedAddedUncertain = true, true }
		notice      = func(s *todaySession) { s.EnrichedNotice = true }
		incomplete  = func(s *todaySession) { s.Incomplete = true }
		other       = func(s *todaySession) { s.EnrichedOtherChanges = true }
		resv        = func(s *todaySession) { s.Reservations, s.ResvDefinite = true, true }
		resvMaybe   = func(s *todaySession) { s.Reservations = true }
		fixed       = func(s *todaySession) { s.Fixed = true }
		qual        = func(s *todaySession) { s.Qual = "Sep 8 to Dec 20" }
	)

	// the sessions of a full day
	full := func() []todaySession {
		ss := []todaySession{
			fx.session(alpha, hm(6, 0), hm(8, 0), "lane swim", "Swim and aquafitness"),
			with(fx.session(alpha, hm(9, 0), hm(10, 30), "public swim", "Swim and aquafitness"), resv),
			with(fx.session(alpha, hm(10, 0), hm(11, 0), "aquafit - deep", "Swim and aquafitness"), resvMaybe, qual),
			with(fx.session(alpha, hm(12, 0), hm(13, 0), "lane swim", "Swim and aquafitness"), cancelled, changes, resv),
			with(fx.session(alpha, hm(13, 0), hm(14, 0), "public swim", "Swim and aquafitness"), oldTime),
			with(fx.session(alpha, hm(15, 0), hm(16, 0), "family swim", "Swim and aquafitness"), added),
			with(fx.session(alpha, hm(16, 0), hm(17, 15), "wave swim", "Swim and aquafitness"), uncertain, holiday),
			with(fx.session(alpha, hm(18, 0), hm(19, 0), "lane swim", "Swim and aquafitness"), scope, notice),
			with(fx.session(alpha, hm(19, 0), hm(20, 0), "public swim", "Swim and aquafitness"), fixed, holiday),
			with(fx.session(alpha, hm(20, 0), hm(21, 0), "lane swim", "Swim and aquafitness"), seeSchedule, holiday, qual),
			with(fx.session(alpha, hm(21, 0), hm(22, 0), "aquafit", "Swim and aquafitness"), changes, incomplete),
			fx.session(alpha, hm(6, 0), hm(22, 0), "weight and cardio room", "Weight and cardio room"),

			with(fx.session(bob, hm(8, 0), hm(9, 0), "public skate", "Skating"), notice),
			with(fx.session(bob, hm(9, 0), hm(10, 0), "50+ skate", "Skating"), incomplete),
			with(fx.session(bob, hm(10, 0), hm(11, 0), "shinny hockey - adult", "Skating"), other),
			with(fx.session(bob, hm(11, 0), hm(13, 0), "pickleball", "Gym"), notice, incomplete, resv, other),
			with(fx.session(bob, hm(13, 30), hm(15, 0), "badminton - doubles", "Gym"), timeChanged, added, resvMaybe),
			fx.session(bob, hm(12, 0), hm(13, 0), "lane swim", "Swim"),
			fx.session(bob, hm(5, 30), hm(12, 0), "weight and cardio room", "Fitness"),
			fx.session(bob, hm(11, 0), hm(23, 0), "weight and cardio room", "Fitness"),
			with(fx.session(bob, hm(7, 0), hm(9, 15), "cardio and weight room - women only", "Fitness"), changes), // not collapsed
			fx.session(bob, hm(8, 0), hm(12, 0), "squash courts 1, 2", "Courts"),

			with(fx.session(obrien, hm(14, 30), hm(16, 0), `drop-in "hockey" <adult> & puck`, "Arena"), holiday, fixed),
			with(fx.session(obrien, hm(16, 0), hm(17, 0), "ringette", "Arena"), seeSchedule, cancelled),
			fx.session(obrien, hm(17, 0), hm(18, 0), "shinny (40+) ~ it's *fun*!", "Arena"),
			fx.session(obrien, hm(23, 0), hm(24, 30), "public skate", "Arena"),
			fx.session(obrien, hm(9, 0), hm(9, 45), "Squash", ""),

			with(fx.session(zed, hm(7, 0), hm(8, 0), "volleyball", "Gym"), seeSchedule),
			with(fx.session(zed, hm(8, 0), hm(9, 0), "basketball", "Gym"), holiday, resv),
			fx.session(zed, hm(6, 0), hm(21, 30), "spin", "Weight and cardio room"), // collapsed by its group
			fx.session(zed, hm(17, 0), hm(18, 0), "racquetball", "Courts"),
		}
		// more activities than the subtype tray shows, with ties in the
		// frequency order
		for i := range 18 {
			name := fmt.Sprintf("craft circle %02d", i)
			if i%5 == 0 {
				name = strings.ToUpper(name[:1]) + name[1:]
			}
			for k := range 1 + i%3 {
				ss = append(ss, fx.session(annex, hm(9+k, 15*(i%4)), hm(10+k, 15*(i%4)), name, "Community"))
			}
		}
		return ss
	}
	// a day with only collapsed sessions
	collapsed := []todaySession{
		fx.session(zed, hm(6, 0), hm(12, 0), "weight and cardio room", "Fitness"),
		fx.session(bob, hm(8, 0), hm(12, 0), "squash courts 1, 2", "Courts"),
	}
	// a day without swims or skating
	dry := slices.DeleteFunc(full(), func(s todaySession) bool { return s.Cats&0b1111 != 0 })
	first := time.Date(2026, 12, 9, 0, 0, 0, 0, ottrecidx.TZ)
	fx.build(first, [][]todaySession{full(), dry, full()[:12], full(), collapsed, nil, full()[5:]})

	// every status is in the fixture
	var statuses int
	for _, d := range fx.feed.Days {
		for _, h := range d.Hours {
			for _, s := range h.Sessions {
				statuses |= todayFlags(s)
			}
		}
	}
	if statuses != todayFSquash<<1-1 {
		t.Errorf("fixture flags %b", statuses)
	}

	day := func(i int) string { return "f-day=" + fx.feed.Days[i].DateISO }
	slug := func(i int) string { return fx.facs[i].Slug }
	queries := []string{
		"",
		"f-expand=wc,squash",
		"f-expand=squash",
		"f-toggle-expand=wc",
		"f-expand=wc&f-toggle-expand=wc",
		"f-past=1&f-sort=alpha",

		// search
		"f-q=swim",
		"f-q=swimming+alpha",
		"f-q=orleans",
		"f-q=mcquarrie+skating",
		"f-q=barrhaven",
		"f-q=gym",
		"f-q=fitness",
		"f-q=cardio+rooms",
		"f-q=weights",
		"f-q=squash",
		"f-q=court&f-expand=wc",
		"f-q=zzzzzzzz",
		"f-q=" + url.QueryEscape(`"hockey" <adult> & puck`),
		"f-q=" + url.QueryEscape(strings.Repeat("craft circle é ", 20)),

		// categories and the subtype tray
		"f-cat=Swimming",
		"f-cat=Lane+Swim",
		"f-cat=Lane%20Swim,Swimming,Nope",
		"f-cat=Nope",
		"f-cat=Racquetball,Volleyball",
		"f-cat=Volleyball,Racquetball",
		"f-cat=Swimming&f-xact=lane+swim&f-xact=nope&f-xact=wave+swim",
		"f-cat=Swimming&f-toggle-xact=public+swim",
		"f-cat=Swimming&f-xact=lane+swim&f-toggle-xact=lane+swim",
		"f-cat=Swimming&f-toggle-xact-all=1",
		"f-cat=Swimming&f-xact=lane+swim&f-toggle-xact-all=1",
		"f-cat=Hockey",
		"f-cat=Squash",
		"f-cat=Racquetball",
		"f-cat=Other",
		"f-cat=Other&f-more=1",
		"f-cat=Other&f-toggle-more=1&f-xact=craft+circle+16",
		"f-cat=Other&f-xact=craft+circle+17&f-xact=Craft+circle+15&f-xact=spin",
		"f-cat=Other&f-toggle-xact-all=1&f-toggle-xact=craft+circle+01",
		"f-cat=Other&f-q=craft+01",
		"f-xact=lane+swim&f-more=1",

		// where and when
		"f-area=West",
		"f-area=East,Other,Nowhere",
		"f-fac=" + slug(alpha),
		"f-fac=" + slug(obrien) + "," + slug(zed) + ",nope",
		"f-xfac=" + slug(alpha) + "," + slug(annex),
		"f-fac=" + slug(zed),
		"f-fac=" + slug(zed) + "&f-expand=wc",
		"f-from=09:00&f-to=12:00",
		"f-from=9:30",
		"f-to=06:00",
		"f-from=25:00&f-to=nope",
		"f-when=morning",
		"f-when=evening&f-cat=Skating",
		"f-when=afternoon&f-from=20:00",

		// other days
		day(1),
		day(1) + "&f-cat=Swimming",
		day(1) + "&f-cat=Skating&f-q=public",
		day(2) + "&f-expand=wc,squash",
		day(3) + "&f-cat=Aquafit&f-xact=aquafit",
		day(4),
		day(4) + "&f-cat=Swimming&f-q=squash",
		day(5),
		day(5) + "&f-cat=Other&f-q=craft",
		day(6) + "&f-area=Central&f-from=12:00",
		"f-day=1999-01-01",

		// empty states
		"f-cat=Squash&f-q=zzzzzzzz",
		"f-cat=Swimming&f-q=skate",
		"f-cat=Swimming&f-q=" + url.QueryEscape(`"hockey" <adult>`),
		"f-fac=" + slug(zed) + "&f-to=06:30",

		// repeated, unknown, and oddly written values
		"f-q=badmington",
		"f-q=pikleball",
		"f-q=aqua+fit",
		"f-q=aquafit",
		"f-q=skating+50",
		"f-q=obrien",
		"f-q=o%27brien",
		"f-q=sons+arena",
		"f-q=hocky",
		"f-q=40%2B",
		"f-q=a",
		"f-q=%25",
		"f-q=" + url.QueryEscape(strings.Repeat("😀", 120)),
		"f-q=swim&f-q=skate",
		"f-cat=Hockey&f-xact=" + url.QueryEscape(`drop-in "hockey" <adult> & puck`),
		"f-cat=Hockey&f-xact=" + url.QueryEscape("shinny (40+) ~ it's *fun*!"),
		"f-cat=Hockey&f-xact=%20ringette%20",
		"f-cat=Swimming&f-cat=Skating",
		"f-cat=swimming",
		"f-cat=Lane+Swim,Aquafit",
		"f-cat=Aquafit,Lane+Swim",
		"f-area=West,West,%20East%20",
		"f-expand=squash,wc,squash",
		"f-fac=" + slug(alpha) + "," + slug(alpha),
		day(2) + "&" + day(3),
		"f-from=09:00&f-from=10:00",
		"f-from=0:00",
		"f-to=00:00",
		"f-from=23:59",
		"f-from=%D9%A9:00",
		"f-more=1&f-cat=Other&f-more=0",
		"f-toggle-xact=lane+swim&f-cat=Swimming&f-toggle-xact=public+swim",
		"f-cat=Swimming&f-toggle-xact-all=2",
		"f-cat=Swimming&f-toggle-more=1&f-toggle-xact-all=1&f-toggle-xact=lane+swim&f-toggle-expand=wc",
		"f-sort=nope&f-view=nope&f-past=0&f-when=nope",

		// advanced search
		"advanced=1",
		"advanced=1&q=" + url.QueryEscape(`activity("lane sw") and time(18:00-21:00)`),
		"advanced=1&q=facility(alpha)&" + day(2) + "&f-xfac=" + slug(bob) + "&f-cat=Swimming&f-q=swim&f-past=1",
		"advanced=1&noenrich=1&" + day(5),
	}
	// the parts of the view the queries are meant to reach
	seen := map[string]bool{}
	for _, q := range queries {
		v, page := fx.page(t, q)
		todayParityCheck(t, page, q)
		seen["rows"] = seen["rows"] || v.Count > 0
		seen["tip"] = seen["tip"] || v.CatTip != nil
		seen["notices"] = seen["notices"] || len(v.Notices) > 0
		if v.Tray != nil {
			seen["tray"] = true
			seen["tray excluding"] = seen["tray excluding"] || v.Tray.Excluding
			seen["tray more"] = seen["tray more"] || v.Tray.More != ""
			seen["tray fewer"] = seen["tray fewer"] || v.Tray.Fewer
		}
		for _, b := range v.Bars {
			seen["bar "+b.Key+" expanded "+strconv.FormatBool(b.Expanded)] = true
		}
		if v.Empty != nil {
			seen["empty"] = true
			seen["empty collapsed"] = seen["empty collapsed"] || strings.HasPrefix(v.Empty.Message, "Only collapsed")
			seen["empty all categories"] = seen["empty all categories"] || v.Empty.AllCats != "" && !strings.Contains(v.Empty.AllCats, "7 days")
			seen["empty all categories, week"] = seen["empty all categories, week"] || strings.Contains(v.Empty.AllCats, "7 days")
			seen["empty next"] = seen["empty next"] || v.Empty.Next != ""
		}
	}
	for _, k := range []string{
		"rows", "tip", "notices", "tray", "tray excluding", "tray more", "tray fewer",
		"bar wc expanded false", "bar wc expanded true", "bar squash expanded false", "bar squash expanded true",
		"empty", "empty collapsed", "empty all categories", "empty all categories, week", "empty next",
	} {
		if !seen[k] {
			t.Errorf("no query reaches: %s", k)
		}
	}
}

// TestTodayParityFlags compares the server and client rows for every
// combination of the ten independent status fields, with the reservation
// state, special date, uncertain addition, old time, and qualifier varied
// across them, with and without an official page to link, in the simple and
// advanced layouts.
func TestTodayParityFlags(t *testing.T) {
	fx := newTodayParityFixture(t, []todayParityFacility{
		{"Linked", "Region", "Central", "https://ottawa.ca/linked", "", ""},
		{"Unlinked", "", "Other", "", "", ""},
	})
	days := make([][]todaySession, len(fx.facs))
	flags := map[int]bool{}
	for fac := range fx.facs {
		for i := range 1 << 10 {
			bit := func(n int) bool { return i&(1<<n) != 0 }
			s := fx.session(fac, 6*60+i%900, 7*60+i%900, "lane swim", "Swim")
			s.EnrichedCancelled = bit(0)
			s.EnrichedScopeCancelled = bit(1)
			s.EnrichedSeeSchedule = bit(2)
			s.Holiday = bit(3)
			s.Changes = bit(4)
			s.EnrichedTimeChanged = bit(5)
			s.EnrichedAdded = bit(6)
			s.EnrichedNotice = bit(7)
			s.Incomplete = bit(8)
			s.EnrichedOtherChanges = bit(9)
			// out of step between the facilities
			k := i + fac
			s.Reservations, s.ResvDefinite = k%3 > 0, k%3 == 2
			s.Fixed = k%5 < 2
			s.EnrichedAddedUncertain = bit(6) && k%7 < 3
			if bit(5) && k%11 < 5 {
				s.OldTime = "1–3pm"
			}
			if k%13 < 4 {
				s.Qual = "until Dec 20"
			}
			days[fac] = append(days[fac], s)
			flags[todayFlags(s)] = true
		}
	}
	fx.build(time.Date(2026, 12, 9, 0, 0, 0, 0, ottrecidx.TZ), days)
	if len(flags) <= 1<<10 {
		t.Errorf("fixture has %d flag combinations", len(flags))
	}
	for i, d := range fx.feed.Days {
		for _, q := range []string{"f-day=" + d.DateISO, "advanced=1&f-day=" + d.DateISO} {
			v, page := fx.page(t, q)
			if v.Count != len(days[i]) {
				t.Fatalf("%q: %d of %d sessions", q, v.Count, len(days[i]))
			}
			todayParityCheck(t, page, q)
		}
	}
}

// TestTodayParitySample compares the server and client rendering of the full
// page for the sample dataset.
func TestTodayParitySample(t *testing.T) {
	data, en, now := todayTestData(t)
	old := timeNow
	timeNow = func() time.Time { return now }
	defer func() { timeNow = old }()
	feed := buildTodayFeed(data, en, MapFacilitySlugger(data), now)

	queries := []string{"", "f-expand=wc,squash", "f-q=swim", "f-cat=Swimming", "f-cat=Other&f-more=1", "f-area=West&f-when=evening", "f-cat=Squash&f-q=zzzzzzzz", "advanced=1"}
	for i := range feed.Days {
		if i > 0 {
			queries = append(queries, "f-day="+feed.Days[i].DateISO+"&f-expand=wc,squash", "f-day="+feed.Days[i].DateISO+"&f-cat=Skating")
		}
	}
	const query = `activity("lane sw") and time(18:00-21:00)`
	queries = append(queries, "advanced=1&q="+url.QueryEscape(query))
	for _, q := range queries {
		v, _ := url.ParseQuery(q)
		params := WebsiteTodayParams{Base: "https://ottrec.ca/", Data: data, Filtered: data, Enrich: en, URL: v, Advanced: v.Get("advanced") != "", Query: v.Get("q")}
		if params.Query != "" {
			node, err := SchedulesParseQuery(params.Query)
			if err != nil {
				t.Fatal(err)
			}
			if params.Filtered, err = SchedulesFilter(data, node); err != nil {
				t.Fatal(err)
			}
		}
		todayParityCheck(t, schedulesTestRender(t, WebsiteTodayPage(params)), q)
	}
}
