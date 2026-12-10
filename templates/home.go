package templates

import (
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/a-h/templ"
	"github.com/ottrec/data-enrichment/enrichidx"
	"github.com/ottrec/website/pkg/ottrecidx"
	"github.com/ottrec/website/pkg/ottregions"
)

// WebsiteHomeParams parameterizes the homepage. Enrich (zero = unavailable)
// only affects the session count on the "This week" card.
type WebsiteHomeParams struct {
	Base   string
	Data   ottrecidx.DataRef
	Enrich enrichidx.Ref
}

// countedCategory is a category with the number of facilities offering it
// (the same count as the category page).
type countedCategory struct {
	ScheduleCategory
	Facilities int
}

var categoryCountsCache struct {
	sync.Mutex
	key string
	val []countedCategory
}

// buildCategoryCounts counts the facilities offering each category, for the
// homepage and the activities directory. It filters the data once per
// category, so the result is cached per dataset.
func buildCategoryCounts(data ottrecidx.DataRef) ([]countedCategory, error) {
	key := data.Index().Hash()
	categoryCountsCache.Lock()
	defer categoryCountsCache.Unlock()
	if categoryCountsCache.val != nil && categoryCountsCache.key == key {
		return categoryCountsCache.val, nil
	}
	cats := make([]countedCategory, 0, len(ScheduleCategories))
	for _, cat := range ScheduleCategories {
		filtered, err := SchedulesFilter(data, cat.Query())
		if err != nil {
			return nil, err
		}
		n := 0
		for range filtered.Facilities() {
			n++
		}
		cats = append(cats, countedCategory{cat, n})
	}
	categoryCountsCache.key, categoryCountsCache.val = key, cats
	return cats, nil
}

// homeSummary holds the counts and the typeahead data shown on the homepage.
type homeSummary struct {
	Categories       []countedCategory
	OtherActivities  int // long-tail activities on the /activities directory
	Facilities       int // every facility in the dataset
	ActiveFacilities int // facilities with a session in the next week
	WeekSessions     int // sessions in the next week, excluding cancelled ones
	Search           homeSearchJSON
}

// homeSearchJSON is the search typeahead data island read by static/home.ts.
// Rows are arrays to keep it compact.
type homeSearchJSON struct {
	Categories [][4]any    `json:"c"` // slug, name, match terms, facility count
	Facilities [][3]string `json:"f"` // slug, name, region ("" if unknown)
	Activities []string    `json:"a"` // long-tail activity names (linked to a schedules search)
}

// Activities is the number of activities on the /activities directory: the
// categories plus the long tail.
func (s *homeSummary) Activities() int {
	return len(s.Categories) + s.OtherActivities
}

var homeSummaryCache struct {
	sync.Mutex
	key string
	val *homeSummary
}

// buildHomeSummary computes the homepage counts. It builds the week's feed, so
// the result is cached per dataset, enrichment availability, and feed date.
func buildHomeSummary(data ottrecidx.DataRef, enrich enrichidx.Ref) (*homeSummary, error) {
	key := data.Index().Hash() + "\x00" + TodayFeedDate()
	if enrich.OK() {
		key += "\x00enrich"
	}
	homeSummaryCache.Lock()
	defer homeSummaryCache.Unlock()
	if homeSummaryCache.val != nil && homeSummaryCache.key == key {
		return homeSummaryCache.val, nil
	}

	s := &homeSummary{}
	_, others := buildActivityDirectory(data)
	cats, err := buildCategoryCounts(data)
	if err != nil {
		return nil, err
	}
	for _, cat := range cats {
		s.Categories = append(s.Categories, cat)
		s.Search.Categories = append(s.Search.Categories, [4]any{cat.Slug, cat.Name, strings.Join(cat.Activities, " "), cat.Facilities})
	}
	s.OtherActivities = len(others)
	s.Search.Activities = others

	slugger := MapFacilitySlugger(data)
	for fac := range data.Facilities() {
		var region string
		if r := fac.Region(); r != ottregions.RegionUnknown {
			region = r.Name()
		}
		s.Facilities++
		s.Search.Facilities = append(s.Search.Facilities, [3]string{slugger(fac.GetName()), fac.GetName(), region})
	}

	feed := buildTodayFeed(data, enrich, MapFacilitySlugger(data), timeNow())
	s.WeekSessions, s.ActiveFacilities = todayFeedSummary(feed)

	homeSummaryCache.key, homeSummaryCache.val = key, s
	return s, nil
}

// WebsiteHomePage renders the homepage.
func WebsiteHomePage(params WebsiteHomeParams) (templ.Component, int, error) {
	sum, err := buildHomeSummary(params.Data, params.Enrich)
	if err != nil {
		return nil, 0, err
	}
	return websiteHomePage(params, sum), http.StatusOK, nil
}

// homeNewsItem is an entry in the homepage "What's new" list.
type homeNewsItem struct {
	ISO  string
	Date string
	Body templ.Component
}

// homeNews is the changelog, newest first. The homepage shows the first
// [homeNewsShown] and collapses the rest.
var homeNews = []homeNewsItem{
	{"2026-12-09", "Dec 9, 2026", templ.Raw(`You can now search for activities and facilities directly from the homepage.`)},
	{"2026-12-09", "Dec 9, 2026", templ.Raw(`The <a href="/today">today</a> page has been completely reworked to make filtering easier and more flexible, and to make the list of activities much easier to read.`)},
	{"2026-12-09", "Dec 9, 2026", templ.Raw(`The activity pages (e.g., <a href="/schedules/skating">skating</a>) have been redesigned to be less cluttered and more relevant.`)},
	{"2026-12-09", "Dec 9, 2026", templ.Raw("I've put in a a significant amount of effort redesigning this website from the ground up to improve the design, readability, and functionality.")},
	{"2026-07-10", "July 10, 2026", templ.Raw(`I've added some tips to various parts of the website to make it easier to use.`)},
	{"2026-07-08", "July 8, 2026", templ.Raw(`The activity pages have been completely revamped and now include facility information and a list of upcoming activities.`)},
	{"2026-07-07", "July 7, 2026", templ.Raw(`The <a href="/today">today</a> page now shows more helpful warnings about potential cancellations or time changes.`)},
	{"2026-06-15", "Jun 15, 2026", templ.Raw(`You can now find <a href="/today">upcoming activities</a> over the next week as a chronological timeline, which should be much easier to read on small screens.`)},
	{"2026-06-14", "Jun 14, 2026", templ.Raw(`You can now get a rough idea of where a facility is with the new region/area labels. See <a href="/about/regions">here</a> for more info.`)},
	{"2026-06-13", "Jun 13, 2026", templ.Raw(`Star facilities to bring them to the top of the page and highlight them on the map.`)},
	{"2026-06-12", "Jun 12, 2026", templ.Raw(`Filter schedules with <a href="/about/ottrecql">custom queries</a> to build your own page with only the facilities and activities you care about.`)},
}

const homeNewsShown = 4

// homeLocations formats a facility count as "1 location" / "N locations".
func homeLocations(n int) string {
	if n == 1 {
		return "1 location"
	}
	return strconv.Itoa(n) + " locations"
}

// homeThousands formats n with comma thousands separators.
func homeThousands(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0 && s[i-1] != '-'; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
