package ottrecidx

import (
	"time"

	"github.com/ottrec/scraper/cachelink"
	"github.com/ottrec/scraper/schema"
)

// this file contains the internal representation of data based on the schema

type schemaObj interface {
	xData | xFacility | xScheduleGroup | xSchedule | xActivity | xTime
}

type xData struct {
	Attribution []string
}

type xFacility struct {
	Name              string
	Description       string
	SourceURL         string
	SourceDate        time.Time
	Address           string
	Longitude         float32 // geocoded (lng+lat zero if not present)
	Latitude          float32 // geocoded (lng+lat zero if not present)
	NotificationsHTML string
	SpecialHoursHTML  string
	Errors            []string // without the cachelink suffix
	ErrorTails        []string // cachelink tail of each error, nil if none
}

type xScheduleGroup struct {
	Label               string
	Title               string // derived
	ReservationLinks    []ReservationLink
	ScheduleChangesHTML string
	NoResv              bool
}

type xSchedule struct {
	Caption   string
	Name      string           // derived
	Date      string           // derived
	DateRange schema.DateRange // derived (from+to zero if not parsed)
	Days      []string
	DayDates  []schema.Date // derived (zero if not parsed)
}

type xActivity struct {
	Label         string
	Name          string // derived
	Resv, HasResv bool   // derived
}

type xTime struct {
	ScheduleDay int // index into xSchedule.Days
	Label       string
	Weekday     time.Weekday      // derived (-1 if not parsed)
	Range       schema.ClockRange // derived (start+end zero if not parsed)
}

// note: don't count simple data holders which:
// 	- are returned directly;
//	- don't need to be able to backref;
//	- and don't have children
// as schema objects since that will add unnecessary complexity and overhead

type ReservationLink struct {
	Label string
	URL   string
}

func newData(a *arena, sa *stringInterner, data *schema.Data) *xData {
	x := a.New[xData]()
	x.Attribution = mapSlice(a, data.GetAttribution(), sa.InternFast)
	return x
}

func newFacility(a *arena, sa *stringInterner, fac *schema.Facility) *xFacility {
	x := a.New[xFacility]()
	x.Name = sa.Intern(fac.GetName())
	x.Description = sa.InternFast(fac.GetDescription())
	if src := fac.GetSource(); src != nil {
		x.SourceURL = sa.InternFast(src.GetUrl())
		if v := src.GetXDate(); v != nil {
			x.SourceDate = v.AsTime()
		}
	}
	x.Address = sa.InternFast(fac.GetAddress())
	if ll := fac.GetXLnglat(); ll != nil {
		x.Longitude = ll.GetLng()
		x.Latitude = ll.GetLat()
	}
	x.NotificationsHTML = sa.InternFast(fac.GetNotificationsHtml())
	x.SpecialHoursHTML = sa.InternFast(fac.GetSpecialHoursHtml())
	x.Errors, x.ErrorTails = cutErrorTails(a, sa, fac.GetXErrors())
	return x
}

func newScheduleGroup(a *arena, sa *stringInterner, grp *schema.ScheduleGroup) *xScheduleGroup {
	x := a.New[xScheduleGroup]()
	x.Label = sa.Intern(grp.GetLabel())
	x.Title = sa.Intern(grp.GetXTitle())
	x.ReservationLinks = mapSlice(a, grp.GetReservationLinks(), func(lnk *schema.ReservationLink) ReservationLink {
		return makeReservationLink(sa, lnk)
	})
	x.ScheduleChangesHTML = sa.Intern(grp.GetScheduleChangesHtml())
	x.NoResv = grp.GetXNoresv()
	return x
}

func newSchedule(a *arena, sa *stringInterner, grp *schema.Schedule) *xSchedule {
	x := a.New[xSchedule]()
	x.Caption = sa.Intern(grp.GetCaption())
	x.Name = sa.Intern(grp.GetXName())
	x.Date = sa.Intern(grp.GetXDate())
	if v, ok := grp.AsXParsedDate(); ok {
		x.DateRange = v
	}
	x.Days = mapSlice(a, grp.GetDays(), sa.InternFast)
	x.DayDates = mapSlice(a, grp.GetXDaydates(), func(t int32) schema.Date {
		return schema.Date(t)
	})
	return x
}

type activityInterner struct {
	a  *arena
	sa *stringInterner
	c  map[string][]*xActivity
	n  int64
}

func (c *activityInterner) newActivity(act *schema.Schedule_Activity) *xActivity {
	c.n++
	if c.c == nil {
		c.c = make(map[string][]*xActivity, 512)
	}
	if s, ok := c.c[act.GetLabel()]; ok {
		for _, x := range s {
			if x.Label == act.GetLabel() &&
				x.Name == act.GetXName() &&
				x.Resv == act.GetXResv() &&
				x.HasResv == act.HasXResv() {
				return x
			}
		}
	}

	x := c.a.New[xActivity]()
	x.Label = c.sa.Intern(act.GetLabel())
	x.Name = c.sa.Intern(act.GetXName())
	x.Resv = act.GetXResv()
	x.HasResv = act.HasXResv()

	s, ok := c.c[x.Label]
	if !ok {
		s = make([]*xActivity, 0, 4)
	}
	s = append(s, x)
	c.c[x.Label] = s

	return x
}

type timeInterner struct {
	a  *arena
	sa *stringInterner
	c  map[string][]*xTime
	n  int64
}

func (c *timeInterner) newTime(scheduleDay int, tm *schema.TimeRange) *xTime {
	// the weekday is parsed from the day header and the range from the time
	// label, so handle them separately (i.e., not [schema.TimeRange.AsXParsed])
	// so we keep one even if the other isn't present (see [TimeRef.GetWeekday])
	// (this is extremely rare) (doing it this way lets us still do
	// time/weekday-only filtering/grouping even if the time range as a whole is
	// incomplete due to the lack of a weekday or a parseable time range) (and
	// this is more correct at any rate since the intention of ottrecidx is to
	// basically be an optimized version of the protobuf, which stores these
	// fields individually)
	wkday, rng := time.Weekday(-1), schema.ClockRange{}
	if tm.HasXWkday() {
		wkday = time.Weekday(tm.GetXWkday())
	}
	if tm.HasXStart() && tm.HasXEnd() {
		rng = schema.ClockRange{
			Start: schema.ClockTime(tm.GetXStart()),
			End:   schema.ClockTime(tm.GetXEnd()),
		}
	}

	c.n++
	if c.c == nil {
		c.c = make(map[string][]*xTime, 4096)
	}
	if s, ok := c.c[tm.GetLabel()]; ok {
		for _, x := range s {
			if x.ScheduleDay == scheduleDay &&
				x.Label == tm.GetLabel() &&
				x.Weekday == wkday &&
				x.Range == rng {
				return x
			}
		}
	}

	x := c.a.New[xTime]()
	x.ScheduleDay = scheduleDay
	x.Label = c.sa.Intern(tm.GetLabel())
	x.Weekday = wkday
	x.Range = rng

	s, ok := c.c[x.Label]
	if !ok {
		s = make([]*xTime, 0, 4)
	}
	s = append(s, x)
	c.c[x.Label] = s

	return x
}

func cutErrorTails(a *arena, sa *stringInterner, errs []string) (msgs, tails []string) {
	if errs == nil {
		return nil, nil
	}
	msgs = a.MakeSlice[string](len(errs), len(errs))
	for i, s := range errs {
		msg, tail, ok := cachelink.CutSuffix(s)
		msgs[i] = sa.InternFast(msg)
		if ok {
			if tails == nil {
				tails = a.MakeSlice[string](len(errs), len(errs))
			}
			tails[i] = sa.Intern(tail)
		}
	}
	return msgs, tails
}

func makeReservationLink(sa *stringInterner, lnk *schema.ReservationLink) ReservationLink {
	return ReservationLink{
		Label: sa.InternFast(lnk.GetLabel()),
		URL:   sa.InternFast(lnk.GetUrl()),
	}
}

func mapSlice[T, U any](a *arena, s []T, fn func(T) U) []U {
	if s == nil {
		return nil
	}
	x := a.MakeSlice[U](len(s), cap(s))
	for i, v := range s {
		x[i] = fn(v)
	}
	return x
}
