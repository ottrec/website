package main

import (
	"bufio"
	"context"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ottrec/scraper/cachelink"
	"golang.org/x/net/html"
	"golang.org/x/time/rate"
)

// linkFixture has the structure of a facility page: the place node in the main
// content block, with collapse sections whose content is another node.
const linkFixture = `<!DOCTYPE html>
<html lang="en"><head><title>Test Complex | City of Ottawa</title></head><body>
<button data-target="#main-menu-toggler" data-toggle="collapse" role="button">Menu</button>
<div id="main-menu-toggler"><table><tr><td>not in the place node</td></tr></table></div>
<div id="block-mainpagecontent">
<article class="node node--type-place node--view-mode-full">
 <div class="node__content">
  <table><tr><th>Outside</th><td>any section</td></tr></table>
  <div class="col collapse-region">
   <h2 class="no-toc"><button aria-expanded="false" data-target="#section-a" data-toggle="collapse" role="button" class="collapse-section btn">Drop-in schedule - Winter Break</button></h2>
   <div class="collapse collapse-wrapper" id="section-a">
    <article class="node node--type-article node--view-mode-default">
     <p>The schedules listed in the charts below are subject to change.</p>
     <table><caption>Test Complex -&nbsp;all drop-ins - December 19 to 25&nbsp;</caption><thead><tr><td>&nbsp;</td><th scope="col">Saturday, December 19&nbsp;</th><th scope="col">Sunday, December 20</th></tr></thead><tbody><tr><th scope="row">Lane swim</th><td>7:30 – 8:30 am&nbsp;<br><strong>Play Free</strong></td><td id="own">7:30 – 8:30 am</td></tr><tr><th scope="row">Indoor Cycling&nbsp;</th><td>&nbsp;</td><td>n/a</td></tr></tbody></table>
     <table><tr><th>No caption</th></tr></table>
    </article>
   </div>
  </div>
  <div class="col collapse-region">
   <h2 class="no-toc"><button data-target="#section-b" data-toggle="collapse" role="button">Facility <span>information</span><script>var x = "y"</script></button></h2>
   <div class="collapse collapse-wrapper" id="section-b"><p>No table.</p></div>
  </div>
  <div class="col collapse-region">
   <h2 class="no-toc"><button data-target="#section-c" data-toggle="collapse" role="button">Drop-in schedule - skating</button></h2>
   <div class="collapse collapse-wrapper" id="section-c">
    <table><caption>Skating</caption><tr><td></td><th>Monday</th></tr><tr><th>Public skate<table><tr><td>nested</td></tr></table></th><td>1 - 2 pm</td></tr></table>
   </div>
  </div>
 </div>
</article>
</div>
</body></html>`

const linkFixturePath = "/en/recreation-and-parks/facilities/place-listing/test-complex"

func parseHTML(t *testing.T, s string) *html.Node {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(s))
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

// linkIDs returns the tag of each element with a cachelink id.
func linkIDs(t *testing.T, doc *html.Node) map[string]string {
	t.Helper()
	ids := map[string]string{}
	for n := range doc.Descendants() {
		if id := attr(n, "id"); n.Type == html.ElementNode && strings.HasPrefix(id, "!") {
			if _, dup := ids[id]; dup {
				t.Errorf("duplicate id %q", id)
			}
			ids[id] = n.Data
		}
	}
	return ids
}

func squash(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func TestWalkLinksIDs(t *testing.T) {
	doc := parseHTML(t, linkFixture)
	walkLinks(doc, setLinkID)

	exp := map[string]string{
		// outside any section
		"!0": "article", "!00": "table", "!000": "tr", "!0000": "th", "!0001": "td",
		// the first section: two tables, and a cell with an id of its own
		"!1": "button", "!10": "table",
		"!100": "tr", "!1000": "td", "!1001": "th", "!1002": "th",
		"!101": "tr", "!1010": "th", "!1011": "td",
		"!102": "tr", "!1020": "th", "!1021": "td", "!1022": "td",
		"!11": "table", "!110": "tr", "!1100": "th",
		// no table, but it still counts
		"!2": "button",
		// a nested table: its row and cell are first a row and a cell of the
		// outer one
		"!3": "button", "!30": "table",
		"!300": "tr", "!3000": "td", "!3001": "th",
		"!301": "tr", "!3010": "th", "!3011": "td", "!3012": "td",
		"!302": "tr",
		"!31":  "table",
	}
	if act := linkIDs(t, doc); !maps.Equal(act, exp) {
		for _, id := range slices.Sorted(maps.Keys(act)) {
			if exp[id] != act[id] {
				t.Errorf("unexpected id %q on %s", id, act[id])
			}
		}
		for _, id := range slices.Sorted(maps.Keys(exp)) {
			if _, ok := act[id]; !ok {
				t.Errorf("missing id %q", id)
			}
		}
	}

	for id, text := range map[string]string{
		"!1":    "Drop-in schedule - Winter Break",
		"!1001": "Saturday, December 19",
		"!1020": "Indoor Cycling",
		"!1021": "",
		"!3011": "nested",
		"!3012": "1 - 2 pm",
		"own":   "7:30 – 8:30 am",
	} {
		if n := findID(doc, id); n == nil {
			t.Errorf("no element with id %q", id)
		} else if act := squash(linkText(n)); act != text {
			t.Errorf("text of %q = %q, want %q", id, act, text)
		}
	}
}

func TestWalkLinksText(t *testing.T) {
	p := walkLinks(parseHTML(t, linkFixture), nil)

	var labels []string
	var tables []int
	for _, sec := range p.sections {
		labels = append(labels, sec.label)
		tables = append(tables, len(sec.tables))
	}
	if exp := []string{"", "Drop-in schedule - Winter Break", `Facility informationvar x = "y"`, "Drop-in schedule - skating"}; !slices.Equal(labels, exp) {
		t.Errorf("labels = %q, want %q", labels, exp)
	}
	if exp := []int{1, 2, 0, 2}; !slices.Equal(tables, exp) {
		t.Fatalf("tables = %v, want %v", tables, exp)
	}

	for _, tc := range []struct {
		sec, table int
		caption    string
		rows       [][]string
	}{
		{0, 0, "", [][]string{{"Outside", "any section"}}},
		{1, 0, "Test Complex - all drop-ins - December 19 to 25 ", [][]string{
			{" ", "Saturday, December 19 ", "Sunday, December 20"},
			{"Lane swim", "7:30 – 8:30 am Play Free", "7:30 – 8:30 am"},
			{"Indoor Cycling ", " ", "n/a"},
		}},
		{1, 1, "", [][]string{{"No caption"}}},
		{3, 0, "Skating", [][]string{
			{"", "Monday"},
			{"Public skatenested", "nested", "1 - 2 pm"},
			{"nested"},
		}},
		{3, 1, "", [][]string{{"nested"}}},
	} {
		table := p.sections[tc.sec].tables[tc.table]
		if table.caption != tc.caption {
			t.Errorf("section %d table %d: caption = %q, want %q", tc.sec, tc.table, table.caption, tc.caption)
		}
		if !slices.EqualFunc(table.rows, tc.rows, slices.Equal[[]string]) {
			t.Errorf("section %d table %d: rows = %q, want %q", tc.sec, tc.table, table.rows, tc.rows)
		}
	}
}

func TestLinkFields(t *testing.T) {
	p := walkLinks(parseHTML(t, linkFixture), nil)

	// the fields in canonical form
	for _, tc := range []struct {
		tail   cachelink.Tail
		fields []string // nil if the tail names nothing
	}{
		{cachelink.Tail{}, []string{"enrecreationandparksfacilitiesplacelistingtestcomplex"}},
		{cachelink.Tail{Level: cachelink.LevelSection}, []string{"enrecreationandparksfacilitiesplacelistingtestcomplex", ""}},
		{cachelink.Tail{Level: cachelink.LevelSection, Section: 2}, []string{"enrecreationandparksfacilitiesplacelistingtestcomplex", "facilityinformationvarxy"}},
		{cachelink.Tail{Level: cachelink.LevelSection, Section: 4}, nil},
		{cachelink.Tail{Level: cachelink.LevelTable, Section: 1, Table: 0}, []string{"enrecreationandparksfacilitiesplacelistingtestcomplex", "dropinschedulewinterbreak", "testcomplexalldropinsdecember19to25"}},
		{cachelink.Tail{Level: cachelink.LevelTable, Section: 1, Table: 1}, []string{"enrecreationandparksfacilitiesplacelistingtestcomplex", "dropinschedulewinterbreak", ""}},
		{cachelink.Tail{Level: cachelink.LevelTable, Section: 1, Table: 2}, nil},
		{cachelink.Tail{Level: cachelink.LevelTable, Section: 2, Table: 0}, nil},
		{cachelink.Tail{Level: cachelink.LevelRow, Section: 1, Table: 0, Row: 2}, []string{"enrecreationandparksfacilitiesplacelistingtestcomplex", "dropinschedulewinterbreak", "testcomplexalldropinsdecember19to25", "indoorcycling"}},
		{cachelink.Tail{Level: cachelink.LevelRow, Section: 1, Table: 0, Row: 3}, nil},
		{cachelink.Tail{Level: cachelink.LevelCell, Section: 1, Table: 0, Row: 2, Cell: 1}, []string{"enrecreationandparksfacilitiesplacelistingtestcomplex", "dropinschedulewinterbreak", "testcomplexalldropinsdecember19to25", "indoorcycling", "saturdaydecember19"}},
		{cachelink.Tail{Level: cachelink.LevelCell, Section: 1, Table: 0, Row: 0, Cell: 2}, []string{"enrecreationandparksfacilitiesplacelistingtestcomplex", "dropinschedulewinterbreak", "testcomplexalldropinsdecember19to25", "", "sundaydecember20"}},
		{cachelink.Tail{Level: cachelink.LevelCell, Section: 1, Table: 0, Row: 2, Cell: 3}, nil},
		{cachelink.Tail{Level: cachelink.LevelCell, Section: 1, Table: 1, Row: 0, Cell: 1}, nil},
		// more cells than the first row
		{cachelink.Tail{Level: cachelink.LevelCell, Section: 3, Table: 0, Row: 1, Cell: 2}, []string{"enrecreationandparksfacilitiesplacelistingtestcomplex", "dropinscheduleskating", "skating", "publicskatenested", ""}},
		{cachelink.Tail{Level: cachelink.LevelCell, Section: 0, Table: 0, Row: 0, Cell: 1}, []string{"enrecreationandparksfacilitiesplacelistingtestcomplex", "", "", "outside", "anysection"}},
		{cachelink.Tail{Level: cachelink.LevelCell, Section: 1, Table: -1}, nil},
		{cachelink.Tail{Level: 5}, nil},
	} {
		fields, ok := p.fields(linkFixturePath, tc.tail)
		if ok != (tc.fields != nil) {
			t.Errorf("%+v: ok = %t, want %t", tc.tail, ok, tc.fields != nil)
			continue
		}
		if !ok {
			continue
		}
		if len(fields) != tc.tail.Level+1 {
			t.Errorf("%+v: %d fields, want %d", tc.tail, len(fields), tc.tail.Level+1)
		}
		content := cachelink.Content(fields...)
		if exp := cachelink.Content(tc.fields...); content != exp {
			t.Errorf("%+v: content of %q = %d, want %d (%q)", tc.tail, fields, content, exp, tc.fields)
		}

		// and back through a link
		head := cachelink.Head{Time: time.Date(2026, 12, 13, 23, 5, 22, 0, cachelink.TZ), Page: 46}
		link, err := cachelink.Parse(cachelink.Encode(head, tc.tail, content))
		if err != nil {
			t.Errorf("%+v: parse: %v", tc.tail, err)
			continue
		}
		if link.Tail != tc.tail {
			t.Errorf("%+v: parsed as %+v", tc.tail, link.Tail)
		}
		if again, ok := p.fields(linkFixturePath, link.Tail); !ok || !link.Verify(cachelink.Content(again...)) {
			t.Errorf("%+v: does not verify", tc.tail)
		}
		if link.Verify(content ^ 1) {
			t.Errorf("%+v: verifies against other content", tc.tail)
		}
	}

	// an entry which is not a page has its path, and nothing in it
	if fields, ok := (linkPage{}).fields(linkFixturePath, cachelink.Tail{}); !ok || !slices.Equal(fields, []string{linkFixturePath}) {
		t.Errorf("page of an empty entry: %q, %t", fields, ok)
	}
	if _, ok := (linkPage{}).fields(linkFixturePath, cachelink.Tail{Level: cachelink.LevelSection}); ok {
		t.Errorf("an empty entry has a section")
	}

	// every tail the page has names something
	var n int
	for tail := range p.tails {
		n++
		if _, ok := p.fields(linkFixturePath, tail); !ok {
			t.Errorf("%+v: no fields", tail)
		}
	}
	if exp := 4 + 5 + 9 + 19; n != exp { // sections, tables, rows and cells
		t.Errorf("%d tails, want %d", n, exp)
	}
}

func TestSanitizeLinkIDs(t *testing.T) {
	out, err := sanitize([]byte(linkFixture), "ottawa.ca", "/20261213230522")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{
		`<td id="!1021">`,
		`<td id="own">7:30 – 8:30 am</td>`,
		`<button data-target="#section-b" data-toggle="collapse" role="button" id="!2">Facility <span>information</span><!--`,
		`<article class="node node--type-place node--view-mode-full" id="!0">`,
	} {
		if !strings.Contains(string(out), s) {
			t.Errorf("sanitized page does not contain %q", s)
		}
	}
	if n := strings.Count(string(out), ` id="!`); n != 33 {
		t.Errorf("%d cachelink ids, want 33", n)
	}
	if strings.Contains(string(out), `"!1012"`) {
		t.Errorf("the id of a cell with one of its own was replaced")
	}
}

func TestWalkLinksOdd(t *testing.T) {
	for name, page := range map[string]string{
		"Empty":      ``,
		"NoMain":     strings.Replace(linkFixture, `id="block-mainpagecontent"`, ``, 1),
		"TwoMain":    strings.Replace(linkFixture, `<div id="main-menu-toggler">`, `<div id="block-mainpagecontent">`, 1),
		"NoNode":     strings.Replace(linkFixture, `node--type-place`, `node--type-page`, 1),
		"TwoNodes":   strings.Replace(linkFixture, `node--type-article`, `node--type-place`, 1),
		"Unbalanced": `<div id="block-mainpagecontent"><div class="node node--type-place"><table><td><table><tr><button role="button" data-toggle="collapse" data-target="#x"><caption id="x"><td></table></div>`,
	} {
		t.Run(name, func(t *testing.T) {
			doc := parseHTML(t, page)
			p := walkLinks(doc, setLinkID)
			if ids := linkIDs(t, doc); name != "Unbalanced" && (len(ids) != 0 || len(p.sections) != 0) {
				t.Errorf("ids %v, %d sections", ids, len(p.sections))
			}
			for tail := range p.tails {
				p.fields("/", tail)
			}
		})
	}

	// a section whose content can't be found still counts
	for _, tc := range []struct {
		name, old, new string
	}{
		{"Missing", `data-target="#section-a"`, `data-target="#section-x"`},
		{"Empty", `data-target="#section-a"`, `data-target=""`},
		{"Hash", `data-target="#section-a"`, `data-target="#"`},
		{"Class", `data-target="#section-a"`, `data-target=".collapse-wrapper"`},
		{"Compound", `data-target="#section-a"`, `data-target="#section-a table"`},
		{"Duplicate", `id="section-a"`, `id="section-c"`}, // of the third section's
	} {
		t.Run("Target"+tc.name, func(t *testing.T) {
			if strings.Count(linkFixture, tc.old) != 1 {
				t.Fatalf("%q is not in the fixture once", tc.old)
			}
			doc := parseHTML(t, strings.Replace(linkFixture, tc.old, tc.new, 1))
			p := walkLinks(doc, setLinkID)
			if len(p.sections) != 4 {
				t.Fatalf("%d sections, want 4", len(p.sections))
			}

			// the tables of a section without content are outside any section
			var tables []int
			for _, sec := range p.sections {
				tables = append(tables, len(sec.tables))
			}
			exp, last := []int{3, 0, 0, 2}, "!02"
			if tc.name == "Duplicate" {
				exp, last = []int{5, 0, 0, 0}, "!04"
			}
			if !slices.Equal(tables, exp) {
				t.Errorf("tables = %v, want %v", tables, exp)
			}
			if ids := linkIDs(t, doc); ids["!1"] != "button" || ids["!3"] != "button" || ids[last] != "table" || ids["!10"] != "" {
				t.Errorf("ids = %v", ids)
			}
		})
	}
}

func TestCachelinkPath(t *testing.T) {
	for path, exp := range map[string]string{
		"/c1cdq21ek10b1j":      "c1cdq21ek10b1j",
		"/C1CDQ21EK10B1J":      "C1CDQ21EK10B1J",
		"/c1cdq21ekj":          "c1cdq21ekj", // a page
		"/cIcdq2LekOob1j":      "cIcdq2LekOob1j",
		"/c1cdq21ek":           "", // too short
		"/c1cdq21ek10b1j/":     "",
		"/c1cdq21ek10b1j/x":    "",
		"/c1cdq21ek10b1j?x":    "",
		"/c1cdq21ek10b1j?":     "",
		"/c1cdq21ek10b1u":      "", // not in the alphabet
		"/c1cdq21ek10b1%6A":    "",
		"/c1cdq21ek10-b1j":     "",
		"/d1cdq21ek10b1j":      "",
		"/20261213230522":      "",
		"/2026121323":          "",
		"/ottawa.ca":           "",
		"/contact-us-today":    "",
		"/__cache":             "",
		"/20261213230522/c1cd": "",
		"/":                    "",
	} {
		u, err := url.ParseRequestURI(path)
		if err != nil {
			t.Fatal(err)
		}
		if act, ok := cachelinkPath(u); act != exp || ok != (exp != "") {
			t.Errorf("%s: %q, %t, want %q", path, act, ok, exp)
		}
	}
}

func TestSlotVersion(t *testing.T) {
	at := func(s string) time.Time {
		v, err := time.ParseInLocation(time.DateTime, s, cachelink.TZ)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	s := &view{versions: []version{
		{Time: at("2026-12-12 23:05:59")},
		{Time: at("2026-12-13 23:04:00")},
		{Time: at("2026-12-13 23:05:22")},
		{Time: at("2026-12-13 23:06:00")},
	}}
	for stamp, exp := range map[string]int{
		"2026-12-12 23:04:00": 0,
		"2026-12-12 23:05:59": 0,
		"2026-12-12 23:06:00": -1,
		"2026-12-13 23:03:59": -1,
		"2026-12-13 23:04:01": 1, // the first of the two in the slot
		"2026-12-13 23:05:22": 1,
		"2026-12-13 23:06:30": 3,
		"2026-12-13 23:08:00": -1, // no clamping
		"2026-12-11 23:05:00": -1,
	} {
		link, err := cachelink.Parse(cachelink.Encode(cachelink.Head{Time: at(stamp)}, cachelink.Tail{}, 0))
		if err != nil {
			t.Fatal(err)
		}
		act, ok := s.slotVersion(link.Head)
		if !ok {
			act = -1
		}
		if act != exp {
			t.Errorf("%s: version %d, want %d", stamp, act, exp)
		}
	}
}

// Environment variables for TestCachelinkCache.
const (
	// envCacheRepo is a git repository with the cache branch's history up to
	// cacheCommit. It is only read.
	envCacheRepo = "OTTREC_TEST_CACHE_REPO"
	// envCachelinks is a file of "link<TAB>id" lines to resolve against it,
	// where id is the fragment the link has to redirect to, empty for a page.
	envCachelinks = "OTTREC_TEST_CACHELINKS"

	cacheCommit = "26d9d29833ab689d4b983ab80acd2dfc821ea8b3" // 2026-12-14T04:05:22Z
	cacheStamp  = "20261213230522"
)

// TestCachelinkCache resolves cachelinks against the real cache.
func TestCachelinkCache(t *testing.T) {
	repo := os.Getenv(envCacheRepo)
	if repo == "" {
		t.Skipf("%s is not set", envCacheRepo)
	}

	// git must not fetch missing objects, or ask for anything
	t.Setenv("GIT_NO_LAZY_FETCH", "1")
	t.Setenv("GIT_TERMINAL_PROMPT", "0")
	t.Setenv("GIT_ASKPASS", "/bin/true")
	t.Setenv("SSH_ASKPASS", "/bin/true")
	t.Setenv("GIT_OPTIONAL_LOCKS", "0")
	os.Unsetenv("SSH_AUTH_SOCK")

	ctx := context.Background()
	srv, err := newServer(ctx, repo, cacheCommit)
	if err != nil {
		t.Fatal(err)
	}
	srv.limit = rate.NewLimiter(rate.Inf, 0)

	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}
	// status checks the status of a response in the cachelink namespace.
	status := func(t *testing.T, path string, code int) *httptest.ResponseRecorder {
		t.Helper()
		w := get(path)
		if w.Code != code {
			t.Errorf("GET %s: status %d, want %d", path, w.Code, code)
		}
		if cc := w.Header().Get("Cache-Control"); cc != "no-store" {
			t.Errorf("GET %s: Cache-Control %q, want no-store", path, cc)
		}
		return w
	}
	redirect := func(t *testing.T, path, to string) {
		t.Helper()
		if w := status(t, path, http.StatusFound); w.Code == http.StatusFound && w.Header().Get("Location") != to {
			t.Errorf("GET %s: redirect to %s, want %s", path, w.Header().Get("Location"), to)
		}
	}

	v := srv.snapshot()
	cur := len(v.versions) - 1
	if v.versions[cur].Hash != cacheCommit || v.versions[cur].Stamp != cacheStamp {
		t.Fatalf("last version is %s at %s", v.versions[cur].Hash, v.versions[cur].Stamp)
	}
	head := cachelink.Head{Time: v.versions[cur].Time, Page: 46}

	const (
		page = "/" + cacheStamp + "/ottawa.ca/en/recreation-and-parks/facilities/place-listing/ray-friel-recreation-complex"
		link = "c1cdq21ek10b1j"
	)

	t.Run("Reference", func(t *testing.T) {
		redirect(t, "/"+link, page+"#!10b1")
		redirect(t, "/"+strings.ToUpper(link), page+"#!10b1")
		redirect(t, "/cIcdq2Iek1Ob1j", page+"#!10b1")
		redirect(t, "/"+cachelink.Encode(head, cachelink.Tail{}, cachelink.Content("/en/recreation-and-parks/facilities/place-listing/ray-friel-recreation-complex")), page)
	})

	t.Run("Page", func(t *testing.T) {
		w := get(page)
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s: status %d", page, w.Code)
		}
		doc := parseHTML(t, w.Body.String())

		cell := findID(doc, "!10b1")
		if cell == nil {
			t.Fatalf("no element with id !10b1")
		}
		if cell.Data != "td" || squash(linkText(cell)) != "" {
			t.Errorf("!10b1 is a %s with text %q, want a blank td", cell.Data, linkText(cell))
		}
		row := cell.Parent
		if cells := findAll(row, isTag("th", "td")); attr(row, "id") != "!10b" || len(cells) < 2 || cells[1] != cell || squash(linkText(cells[0])) != "Indoor Cycling" {
			t.Errorf("!10b1 is not the cell after the label of the Indoor Cycling row")
		}
		table := findID(doc, "!10")
		if table == nil || !slices.Contains(findAll(table, isTag("tr")), row) {
			t.Fatalf("!10b1 is not in table !10")
		}
		if hdr := findAll(findAll(table, isTag("tr"))[0], isTag("th", "td")); len(hdr) < 2 || squash(linkText(hdr[1])) != "Saturday, December 19" || attr(hdr[1], "id") != "!1001" {
			t.Errorf("the column of !10b1 is not Saturday, December 19")
		}
		if btn := findID(doc, "!1"); btn == nil || squash(linkText(btn)) != "Drop-in schedule - Winter Break" {
			t.Errorf("!1 is not the Winter Break section")
		}

		// moving to another version does not carry a fragment along
		var seek int
		for _, a := range findAll(doc, isTag("a")) {
			class := strings.Fields(attr(a, "class"))
			if !slices.Contains(class, "__cpb") && !slices.Contains(class, "__cpn") {
				continue
			}
			seek++
			if href := attr(a, "href"); strings.Contains(href, "#") {
				t.Errorf("seekbar link %s has a fragment", href)
			}
		}
		if seek < len(v.versions) {
			t.Errorf("%d seekbar links for %d versions", seek, len(v.versions))
		}
	})

	// a page link resolves whatever was stored: this entry is a 301
	t.Run("Redirected", func(t *testing.T) {
		const (
			page = "/" + cacheStamp + "/ottawa.ca/en/recreation-and-parks/facilities/place-listing/shenkman-arts-centre"
			link = "c1cdq26jjv"
		)
		redirect(t, "/"+link, page)
		// it leaves the site, so it is shown rather than replayed
		if w := get(page); w.Code != http.StatusOK || w.Header().Get("X-Ottrec-Webarchive-Status") != "301" {
			t.Errorf("GET %s: status %d (archived %q), want the stored 301 shown", page, w.Code, w.Header().Get("X-Ottrec-Webarchive-Status"))
		}

		// the check still has to match
		w := status(t, "/"+link[:len(link)-1]+"w", http.StatusNotFound)
		for _, s := range []string{"check character", `href="` + page + `"`} {
			if !strings.Contains(w.Body.String(), s) {
				t.Errorf("mismatched %s: body does not contain %q", link, s)
			}
		}
		// and nothing in it can be named
		h := cachelink.Head{Time: head.Time, Page: 210}
		for _, tail := range []cachelink.Tail{
			{Level: cachelink.LevelSection},
			{Level: cachelink.LevelSection, Section: 1},
			{Level: cachelink.LevelCell, Section: 1, Row: 1, Cell: 1},
		} {
			path := "/" + cachelink.Encode(h, tail, 0)
			if w := status(t, path, http.StatusNotFound); !strings.Contains(w.Body.String(), "is not a page") {
				t.Errorf("GET %s: not the page for an entry which is not a page", path)
			}
		}
	})

	t.Run("Mismatch", func(t *testing.T) {
		path := "/" + link[:len(link)-1] + "k"
		w := status(t, path, http.StatusNotFound)
		if loc := w.Header().Get("Location"); loc != "" {
			t.Errorf("GET %s: redirects to %s", path, loc)
		}
		body := w.Body.String()
		for _, s := range []string{
			"check character",
			`href="` + page + `#!10b1"`,
			`href="` + page + `"`,
			"Drop-in schedule - Winter Break",
			"Ray Friel Recreation Complex - all drop-ins - December 19 to 25",
			"Indoor Cycling",
			"Saturday, December 19",
		} {
			if !strings.Contains(body, s) {
				t.Errorf("GET %s: body does not contain %q", path, s)
			}
		}
	})

	t.Run("Invalid", func(t *testing.T) {
		status(t, "/c1cdq21ej10b1j", http.StatusBadRequest)  // k1
		status(t, "/c1cdq21ek10b1zj", http.StatusBadRequest) // unfinished ordinal
		status(t, "/cccccccccccc", http.StatusBadRequest)
	})

	t.Run("NotFound", func(t *testing.T) {
		enc := func(h cachelink.Head, tail cachelink.Tail) string {
			s := cachelink.Encode(h, tail, 0)
			if s == "" {
				t.Fatalf("encode %+v %+v", h, tail)
			}
			return "/" + s
		}
		// no version in the slot: after the last one, between two, and the
		// slots next to one
		status(t, enc(cachelink.Head{Time: head.Time.Add(time.Hour), Page: 46}, cachelink.Tail{}), http.StatusNotFound)
		status(t, enc(cachelink.Head{Time: head.Time.Add(-time.Hour), Page: 46}, cachelink.Tail{}), http.StatusNotFound)
		status(t, enc(cachelink.Head{Time: head.Time.Add(2 * time.Minute), Page: 46}, cachelink.Tail{}), http.StatusNotFound)
		status(t, enc(cachelink.Head{Time: head.Time.Add(-2 * time.Minute), Page: 46}, cachelink.Tail{}), http.StatusNotFound)
		// a rank past the end
		status(t, enc(cachelink.Head{Time: head.Time, Page: 1000}, cachelink.Tail{}), http.StatusNotFound)
		// a section, table, row and cell which don't exist
		for _, tail := range []cachelink.Tail{
			{Level: cachelink.LevelSection, Section: 40},
			{Level: cachelink.LevelTable, Section: 1, Table: 7},
			{Level: cachelink.LevelRow, Section: 1, Table: 0, Row: 200},
			{Level: cachelink.LevelCell, Section: 1, Table: 0, Row: 11, Cell: 8},
		} {
			if w := status(t, enc(head, tail), http.StatusNotFound); !strings.Contains(w.Body.String(), "nothing at "+tail.ID()) {
				t.Errorf("GET %s: not the page for a missing element", enc(head, tail))
			}
		}
	})

	// every element of every page, there and back
	t.Run("RoundTrip", func(t *testing.T) {
		tree, err := srv.tree(ctx, cacheCommit)
		if err != nil {
			t.Fatal(err)
		}
		names := make([]string, len(tree.entries))
		for i, te := range tree.entries {
			names[i] = te.name
		}

		var entries, pages, facilities, links, noID, mismatched int
		var levels [cachelink.LevelCell + 1]int
		for _, te := range tree.entries {
			rank, ok := cachelink.KeyIndex(names, te.name)
			if !ok {
				continue
			}
			e, err := srv.linkEntry(ctx, cacheCommit, te)
			if err != nil {
				t.Fatal(err)
			}
			if e.url == nil {
				continue
			}
			entries++
			h := cachelink.Head{Time: v.versions[cur].Time, Page: rank}
			to := v.pageURL(cur, true, e.url)

			// the ids in the page as served are the ones the links redirect to
			ids := map[string]string{}
			if e.html {
				pages++
				buf, err := srv.cat(ctx, cacheCommit, te.name)
				if err != nil {
					t.Fatal(err)
				}
				_, _, body, err := parseEntry(buf)
				if err != nil {
					t.Fatal(err)
				}
				clean, err := sanitize(body, e.url.Host, "/"+cacheStamp)
				if err != nil {
					t.Fatal(err)
				}
				ids = linkIDs(t, parseHTML(t, string(clean)))
			} else if len(e.page.sections) != 0 {
				t.Errorf("%s: sections in an entry which is not a page", te.name)
			} else {
				// nothing in it can be named
				status(t, "/"+cachelink.Encode(h, cachelink.Tail{Level: cachelink.LevelSection}, 0), http.StatusNotFound)
			}

			tails := slices.Collect(e.page.tails)
			if len(tails) != 0 {
				facilities++
			}
			named := map[string]bool{}
			for _, tail := range tails {
				named[tail.ID()] = true
			}
			for id := range ids {
				if !named[id] {
					t.Errorf("%s: id %s names nothing", te.name, id)
				}
			}
			for _, tail := range append([]cachelink.Tail{{}}, tails...) {
				fields, ok := e.page.fields(e.url.EscapedPath(), tail)
				if !ok {
					t.Errorf("%s: no fields for %+v", te.name, tail)
					continue
				}
				// an element with an id already is left without this one
				id := tail.ID()
				if _, ok := ids[id]; !ok && id != "" {
					noID++
				}
				exp := to
				if id != "" {
					exp += "#" + id
				}
				content := cachelink.Content(fields...)
				redirect(t, "/"+cachelink.Encode(h, tail, content), exp)
				links++
				levels[tail.Level]++

				// and one with another check character
				if links%1000 == 0 {
					mismatched++
					status(t, "/"+cachelink.Encode(h, tail, content^1), http.StatusNotFound)
				}
			}
		}
		t.Logf("%d stored responses, %d of them 200 html, %d with a place node; %d links resolved (%d pages, %d sections, %d tables, %d rows, %d cells), %d of them to an element without the id; %d more with a wrong check",
			entries, pages, facilities, links, levels[0], levels[1], levels[2], levels[3], levels[4], noID, mismatched)
		if facilities == 0 || levels[cachelink.LevelCell] == 0 {
			t.Errorf("nothing to resolve")
		}
	})

	t.Run("File", func(t *testing.T) {
		name := os.Getenv(envCachelinks)
		if name == "" {
			t.Skipf("%s is not set", envCachelinks)
		}
		f, err := os.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()

		var n int
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			if sc.Text() == "" {
				continue
			}
			link, id, _ := strings.Cut(sc.Text(), "\t")
			n++
			w := status(t, "/"+link, http.StatusFound)
			if w.Code != http.StatusFound {
				continue
			}
			_, frag, _ := strings.Cut(w.Header().Get("Location"), "#")
			if frag != id {
				t.Errorf("%s: redirect to %s, want fragment %q", link, w.Header().Get("Location"), id)
			}
		}
		if err := sc.Err(); err != nil {
			t.Fatal(err)
		}
		t.Logf("%d links from %s resolved", n, name)
	})
}
