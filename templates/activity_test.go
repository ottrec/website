package templates

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestActivityPeriodsLegend(t *testing.T) {
	if got, want := activityPeriodsLegend(), "Morning <11am · Afternoon 11–5 · Evening 5pm+"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

var ldJSONRe = regexp.MustCompile(`(?s)<script type="application/ld\+json">(.*?)</script>`)

// TestActivityPage checks that the category landing pages server-render
// today's sessions (matching the island the script reads), every facility
// with its links, and valid JSON-LD.
func TestActivityPage(t *testing.T) {
	data, en, now := todayTestData(t)
	old := timeNow
	timeNow = func() time.Time { return now }
	defer func() { timeNow = old }()

	for _, cat := range ScheduleCategories {
		filtered, err := SchedulesFilter(data, cat.Query())
		if err != nil {
			t.Fatal(err)
		}
		params := WebsiteActivityParams{Base: "https://ottrec.ca/", Data: data, Filtered: filtered, Enrich: en, Cat: cat, Links: ActivityLinksBySlug(cat.Slug)}
		v := buildActivityView(params)
		html := schedulesTestRender(t, WebsiteActivityPage(params))

		if n := strings.Count(html, `class="cr`) - strings.Count(html, `class="cr-`); n != len(v.Rows) {
			t.Errorf("%s: %d rows in the html, %d today", cat.Slug, n, len(v.Rows))
		}
		if len(v.Rows) > 0 {
			if len(v.Island.D) != 1 {
				t.Fatalf("%s: island has %d days", cat.Slug, len(v.Island.D))
			}
			buf, _ := json.Marshal(v.Island.D[0][1])
			var ss [][]int
			if err := json.Unmarshal(buf, &ss); err != nil {
				t.Fatal(err)
			}
			if len(ss) != len(v.Rows) {
				t.Errorf("%s: island has %d sessions, %d rows", cat.Slug, len(ss), len(v.Rows))
			}
			for i, r := range v.Rows {
				if v.Island.A[ss[i][3]] != r.S.Activity || ss[i][0] != r.S.Start {
					t.Errorf("%s: row %d doesn't match the island", cat.Slug, i)
					break
				}
			}
		}
		for _, sec := range v.Sectors {
			for _, f := range sec.Facilities {
				for _, want := range []string{
					`href="/schedules/facility/` + f.Slug + `" data-facility-modal="` + f.Slug + `"`,
					`href="` + templEscapeAttr(v.FacilityTodayHref(f.Slug)) + `"`,
				} {
					if !strings.Contains(html, want) {
						t.Errorf("%s: missing %s", cat.Slug, want)
					}
				}
			}
		}
		for _, href := range []string{v.TodayHref, v.AllHref, v.MapHref} {
			if !strings.Contains(html, `href="`+href+`"`) {
				t.Errorf("%s: missing %s", cat.Slug, href)
			}
		}
		if lv := headingLevels(html); len(lv) == 0 || lv[0] != 1 || strings.Count(html, "<h1") != 1 {
			t.Errorf("%s: headings %v", cat.Slug, lv)
		}
		m := ldJSONRe.FindAllStringSubmatch(html, -1)
		if len(m) == 0 {
			t.Errorf("%s: no JSON-LD", cat.Slug)
		}
		for _, x := range m {
			if !json.Valid([]byte(x[1])) {
				t.Errorf("%s: invalid JSON-LD", cat.Slug)
			}
		}
	}

	// nothing scheduled that far out
	timeNow = func() time.Time { return now.AddDate(2, 0, 0) }
	cat := ScheduleCategories[0]
	filtered, _ := SchedulesFilter(data, cat.Query())
	html := schedulesTestRender(t, WebsiteActivityPage(WebsiteActivityParams{Data: data, Filtered: filtered, Enrich: en, Cat: cat}))
	if !strings.Contains(html, "No drop-in sessions today.") || strings.Contains(html, `id="activity-today-data"`) {
		t.Error("no empty state")
	}
}

// templEscapeAttr escapes & like templ does in attribute values.
func templEscapeAttr(s string) string {
	return strings.ReplaceAll(s, "&", "&amp;")
}

// TestActivitiesPage checks that the directory links every facility and
// long-tail activity.
func TestActivitiesPage(t *testing.T) {
	data := schedulesTestData(t)
	c, _, err := WebsiteActivitiesPage(WebsiteParams{Base: "https://ottrec.ca/", Data: data})
	if err != nil {
		t.Fatal(err)
	}
	html := schedulesTestRender(t, c)
	slugger := MapFacilitySlugger(data)
	n := 0
	for fac := range data.Facilities() {
		n++
		if slug := slugger(fac.GetName()); !strings.Contains(html, `href="/schedules/facility/`+slug+`"`) {
			t.Errorf("missing facility %s", slug)
		}
	}
	if !strings.Contains(html, `<span id="acts-facs-n">`+strconv.Itoa(n)+`</span>`) {
		t.Error("wrong facility count")
	}
	_, others := buildActivityDirectory(data)
	if got := strings.Count(html, `href="/schedules?q=`); got != len(others) {
		t.Errorf("%d activity links, want %d", got, len(others))
	}
	for _, cat := range ScheduleCategories {
		if !strings.Contains(html, `href="/schedules/`+cat.Slug+`"`) {
			t.Errorf("missing category %s", cat.Slug)
		}
	}
}
