package templates

import (
	"bytes"
	"context"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/ottrec/website/pkg/ottrecidx"
)

// schedulesTestData loads the sample dataset, skipping the test when it isn't
// checked out next to the website module.
func schedulesTestData(t *testing.T) ottrecidx.DataRef {
	t.Helper()
	pb, err := os.ReadFile("../../data/data.pb")
	if err != nil {
		t.Skipf("sample data unavailable: %v", err)
	}
	idx, err := new(ottrecidx.Indexer).Load(pb)
	if err != nil {
		t.Fatal(err)
	}
	return idx.Data()
}

func schedulesTestRender(t *testing.T, c templ.Component) string {
	t.Helper()
	var buf bytes.Buffer
	if err := c.Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

var headingRe = regexp.MustCompile(`<h([1-6])[ >]`)

// headingLevels returns the levels of the headings in the html, in order.
func headingLevels(html string) []int {
	var out []int
	for _, m := range headingRe.FindAllStringSubmatch(html, -1) {
		out = append(out, int(m[1][0]-'0'))
	}
	return out
}

// TestSchedulesHeadings checks the document outline: one h1 on the
// multi-facility pages with an h2 per facility, the facility name as the h1
// on the single-facility page, and no skipped levels inside the articles.
func TestSchedulesHeadings(t *testing.T) {
	data := schedulesTestData(t)
	full := SchedulesTOC(SchedulesElide(data), MapFacilitySlugger(data))
	if len(full) == 0 {
		t.Fatal("no facilities")
	}

	for _, list := range []bool{false, true} {
		html := schedulesTestRender(t, WebsiteSchedulesPage(WebsiteSchedulesParams{
			Base:      "https://ottrec.ca/",
			Data:      data,
			Canonical: "schedules",
			Path:      "/schedules",
			Active:    "all",
			Title:     "Schedules",
			Search:    true,
			List:      list,
			TOC:       full,
		}))
		if n := strings.Count(html, "<h1"); n != 1 {
			t.Errorf("list=%v: %d h1 elements, want 1", list, n)
		}
		if n := strings.Count(html, `<h2 class="facility-name">`); n != len(full) {
			t.Errorf("list=%v: %d facility h2 elements, want %d", list, n, len(full))
		}
		checkOutline(t, html)
	}

	f := full[0]
	html := schedulesTestRender(t, WebsiteSchedulesPage(WebsiteSchedulesParams{
		Base:      "https://ottrec.ca/",
		Data:      data,
		Canonical: "schedules",
		Path:      "/schedules/facility/" + f.Slug,
		Title:     f.Name,
		Single:    true,
		TOC:       SchedulesFacilityTOC(f.Slug, f.Ref),
	}))
	if n := strings.Count(html, "<h1"); n != 1 || !strings.Contains(html, `<h1 class="facility-name">`) {
		t.Errorf("single: %d h1 elements, want only the facility name", n)
	}
	checkOutline(t, html)

	html = schedulesTestRender(t, WebsiteFacilityModal(WebsiteFacilityModalParams{Slug: f.Slug, Facility: f.Ref}))
	if strings.Contains(html, "<h1") || !strings.Contains(html, `<h2 class="facility-name">`) {
		t.Errorf("modal: facility name is not an h2")
	}
}

// checkOutline reports headings that skip a level going down.
func checkOutline(t *testing.T, html string) {
	t.Helper()
	prev := 0
	for i, lv := range headingLevels(html) {
		if prev != 0 && lv > prev+1 {
			t.Errorf("heading %d skips from h%d to h%d", i, prev, lv)
			return
		}
		prev = lv
	}
}
