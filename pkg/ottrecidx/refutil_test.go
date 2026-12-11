package ottrecidx

import (
	"testing"
	"time"

	"github.com/ottrec/scraper/schema"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestComputeEffectiveDateRange(t *testing.T) {
	for _, tc := range []struct {
		name     string
		now      string // scrape time (optionally with hh:mm), default 2026-06-01, "none" for none, "other-facility-has-one" to only have it on a separate facility
		date     string
		from, to int32   // scraped (MMDDW), 0 if open
		unset    bool    // range not parsed
		days     []int32 // schedule table days (MMDDW), 0 if unparsed

		expOK   bool
		expFrom schema.Date
		expTo   schema.Date
	}{
		{"bounded", "", "September 8 to December 20", 9_08_0, 12_20_0, false, nil, true, 2026_09_08_3, 2026_12_20_1},
		{"until", "", "until June 26", 0, 6_26_0, false, nil, true, 0, 2026_06_26_6},
		{"starting", "", "starting September 8", 9_08_0, 0, false, nil, true, 2026_09_08_3, 0},
		{"none", "", "", 0, 0, true, nil, false, 0, 0},

		// day headers as range iff no caption and all columns are at least month/day and
		// mostly contiguous
		{"headers/single", "", "", 0, 0, true, []int32{9_07_2}, true, 2026_09_07_2, 2026_09_07_2},
		{"headers/span", "", "", 0, 0, true, []int32{9_05_7, 9_06_1, 9_07_2}, true, 2026_09_05_7, 2026_09_07_2},
		{"headers/weekdays-only", "", "", 0, 0, true, []int32{0, 0, 0}, false, 0, 0},
		{"headers/partly-dated", "", "", 0, 0, true, []int32{9_05_7, 0}, false, 0, 0},
		{"headers/no-columns", "", "", 0, 0, true, []int32{}, false, 0, 0},
		{"headers/new-year", "", "", 0, 0, true, []int32{12_29_3, 12_30_4, 1_04_2}, true, 2026_12_29_3, 2027_01_04_2},                         // first/last != min/max
		{"headers/caption-wins", "", "September 8 to December 20", 9_08_0, 12_20_0, false, []int32{9_05_7}, true, 2026_09_08_3, 2026_12_20_1}, // not if caption
		{"headers/contiguous-at-limit", "", "", 0, 0, true, []int32{9_07_2, 9_14_2}, true, 2026_09_07_2, 2026_09_14_2},
		{"headers/contiguous-past-limit", "", "", 0, 0, true, []int32{9_07_2, 9_15_3}, false, 0, 0},
		{"headers/contiguous-not", "", "", 0, 0, true, []int32{9_07_2, 10_13_3}, false, 0, 0},
		{"headers/missing-day", "", "", 0, 0, true, []int32{9_00_0, 9_08_3}, false, 0, 0},
		{"headers/missing-month", "", "", 0, 0, true, []int32{70 /* day 7, no month */, 9_08_3}, false, 0, 0},

		// ranges spanning years
		{"new-year/before", "2026-12-30", "December 29 to January 4", 12_29_0, 1_04_0, false, nil, true, 2026_12_29_3, 2027_01_04_2},                 // schedule year decrement
		{"new-year/during", "2027-01-02", "December 29 to January 4", 12_29_0, 1_04_0, false, nil, true, 2026_12_29_3, 2027_01_04_2},                 // ^
		{"new-year/season", "2026-01-08", "September 1 to June 17", 9_01_0, 6_17_0, false, nil, true, 2025_09_01_2, 2026_06_17_4},                    // same for a longer multi-season schedule
		{"new-year/future-across-new-year", "2026-12-20", "December 29 to January 4", 12_29_0, 1_04_0, false, nil, true, 2026_12_29_3, 2027_01_04_2}, // should be correct even when schedule added early
		{"new-year/day after", "2027-01-05", "December 29 to January 4", 12_29_0, 1_04_0, false, nil, true, 2026_12_29_3, 2027_01_04_2},              // should not jump after schedule end before removal
		{"new-year/week after", "2027-01-11", "December 29 to January 4", 12_29_0, 1_04_0, false, nil, true, 2026_12_29_3, 2027_01_04_2},             // ^
		{"new-year/long-expired", "2027-06-01", "December 29 to January 4", 12_29_0, 1_04_0, false, nil, true, 2027_12_29_4, 2028_01_04_3},           // but if not removed for too long, it looks like a future schedule
		{"new-year/future-short", "2026-01-10", "March 14 to 22", 3_14_0, 3_22_0, false, nil, true, 2026_03_14_7, 2026_03_22_1},
		{"new-year/future-season", "2026-08-20", "September 8 to December 20", 9_08_0, 12_20_0, false, nil, true, 2026_09_08_3, 2026_12_20_1},
		{"new-year/forward-shift", "2025-12-19", "January 3 to March 22", 1_03_0, 3_22_0, false, nil, true, 2026_01_03_7, 2026_03_22_1},   // regression test
		{"new-year/headers-day-after", "2027-01-05", "", 0, 0, true, []int32{12_29_4, 12_30_5, 1_04_2}, true, 2026_12_29_3, 2027_01_04_2}, // ^

		// season schedules aren't published that early, if outside the range,
		// it's almost certainly not a future one
		{"season/just-ended", "2026-04-04", "September 9 to March 31", 9_09_0, 3_31_0, false, nil, true, 2025_09_09_3, 2026_03_31_3},
		{"season/last-day", "2026-03-31", "September 9 to March 31", 9_09_0, 3_31_0, false, nil, true, 2025_09_09_3, 2026_03_31_3},
		{"season/during-season", "2026-01-15", "September 9 to March 31", 9_09_0, 3_31_0, false, nil, true, 2025_09_09_3, 2026_03_31_3},
		{"season/published-early", "2026-08-25", "September 9 to March 31", 9_09_0, 3_31_0, false, nil, true, 2026_09_09_4, 2027_03_31_4},      // unless close to the start date
		{"season/published-very-early", "2026-09-27", "December 1 to April 30", 12_01_0, 4_30_0, false, nil, true, 2026_12_01_3, 2027_04_30_6}, // regression test

		// thresholds are based on the actual calendar/timezone
		{"calendar/leap-year-during", "2027-04-19", "September 9 to March 15", 9_09_0, 3_15_0, false, nil, true, 2027_09_09_5, 2028_03_15_4},
		{"calendar/leap-year-ended", "2027-04-18", "September 9 to March 15", 9_09_0, 3_15_0, false, nil, true, 2026_09_09_4, 2027_03_15_2},

		// year only on to date
		{"year-to-not-from/span-year-before", "2025-12-20", "October 7 to March 10, 2026", 10_07_0, 2026_03_10_0, false, nil, true, 2025_10_07_3, 2026_03_10_3},
		{"year-to-not-from/span-year-ended", "2026-01-15", "October 7 to March 10, 2026", 10_07_0, 2026_03_10_0, false, nil, true, 2025_10_07_3, 2026_03_10_3},
		{"year-to-not-from/span-year-later", "2026-03-18", "October 7 to March 10, 2026", 10_07_0, 2026_03_10_0, false, nil, true, 2025_10_07_3, 2026_03_10_3},
		{"year-to-not-from/new-year-before", "2025-12-01", "December 25 to January 10, 2026", 12_25_0, 2026_01_10_0, false, nil, true, 2025_12_25_5, 2026_01_10_7},
		{"year-to-not-from/new-year-during", "2026-01-05", "December 25 to January 10, 2026", 12_25_0, 2026_01_10_0, false, nil, true, 2025_12_25_5, 2026_01_10_7},
		{"year-to-not-from/new-year-later", "2026-06-01", "December 25 to January 10, 2026", 12_25_0, 2026_01_10_0, false, nil, true, 2025_12_25_5, 2026_01_10_7},
		{"year-to-not-from/before-next-year", "2026-06-01", "October 7 to December 30, 2025", 10_07_0, 2025_12_30_0, false, nil, true, 2025_10_07_3, 2025_12_30_3},

		// year only on from date
		{"year-from-not-to", "", "October 7, 2025 to March 10", 2025_10_07_0, 3_10_0, false, nil, true, 2025_10_07_3, 2026_03_10_3},

		// partially resolved underspecified effective date ranges
		{"partial/from-no-day", "", "October to December 30", 10_00_0, 12_30_0, false, nil, true, 2026_10_01_5, 2026_12_30_4},
		{"partial/to-no-month", "", "October 7 to 30", 10_07_0, 300 /* day 30, no month; a leading 0 would be octal */, false, nil, true, 2026_10_07_4, 2026_10_30_6},
		{"partial/to-no-day", "", "October 7 to December", 10_07_0, 12_00_0, false, nil, true, 2026_10_07_4, 2026_12_31_5},
		{"partial/to-no-day-year-from-to", "", "October 7 to March 2026", 10_07_0, 2026_03_00_0, false, nil, true, 2025_10_07_3, 2026_03_31_3},

		// malformed ranges
		{"invalid/from-not-a-date", "", "June 38 to July 5", 6_38_0, 7_05_0, false, nil, false, 0, 0},
		{"invalid/from-no-month", "", "7 to July 5", 70 /* day 7, no month */, 7_05_0, false, nil, false, 0, 0},
		{"invalid/to-no-month-no-from", "", "until 30", 0, 300 /* day 30, no month */, false, nil, false, 0, 0},
		{"invalid/explicitly-backwards", "", "October 7, 2026 to March 10, 2025", 2026_10_07_0, 2025_03_10_0, false, nil, false, 0, 0},

		// dataset time fallback when no facility scrape time
		{"no-scrape-time/from", "none", "September 8 to December 20", 9_08_0, 12_20_0, false, nil, false, 0, 0},                                                // cannot assume year
		{"no-scrape-time/to", "none", "until March 10", 0, 3_10_0, false, nil, false, 0, 0},                                                                    // ^
		{"no-scrape-time/from-dataset", "other-facility-has-one", "September 8 to December 20", 9_08_0, 12_20_0, false, nil, true, 2026_09_08_3, 2026_12_20_1}, // special case (see below)

		// some more edge cases
		{"misc/month-before-scrape-month", "2026-06-01", "until March 10", 0, 3_10_0, false, nil, true, 0, 2027_03_10_4},
		{"misc/to-invalid", "", "October 7 to June 38", 10_07_0, 6_38_0, false, nil, false, 0, 0},
		{"misc/from-no-day-year-from-to", "", "October to March 10, 2026", 10_00_0, 2026_03_10_0, false, nil, true, 2025_10_01_4, 2026_03_10_3},
		{"misc/shifts-forward-open-ended", "2026-12-01", "starting February 1", 2_01_0, 0, false, nil, true, 2027_02_01_2, 0}, // range with no to, but a potentially future from, always is in the future

		// open ranges across a year or month
		{"open/starting-after-new-year", "2027-01-02", "starting December 21", 12_21_0, 0, false, nil, true, 2026_12_21_2, 0},                // should not jump after new year
		{"open/starting-evening-before-new-year", "2026-12-31 20:07", "starting December 21", 12_21_0, 0, false, nil, true, 2026_12_21_2, 0}, // ^ (already the next year in utc)
		{"open/starting-season-after-new-year", "2027-01-02", "starting September 8", 9_08_0, 0, false, nil, true, 2026_09_08_3, 0},          // ^
		{"open/until-day-after", "2026-07-01", "until June 30", 0, 6_30_0, false, nil, true, 0, 2026_06_30_3},                                // should not jump after schedule end before removal
		{"open/until-evening-of-last-day", "2026-06-30 20:07", "until June 30", 0, 6_30_0, false, nil, true, 0, 2026_06_30_3},                // ^ (already the next month in utc)
		{"open/until-month-after", "2026-08-03", "until June 30", 0, 6_30_0, false, nil, true, 0, 2026_06_30_3},                              // ^
		{"open/until-after-new-year", "2027-01-02", "until December 21", 0, 12_21_0, false, nil, true, 0, 2026_12_21_2},                      // ^

		// february 29 may not exist in an assumed year
		{"leap/to-added-early", "2027-12-15", "January 8 to February 29", 1_08_0, 2_29_0, false, nil, true, 2028_01_08_7, 2028_02_29_3},
		{"leap/to-during", "2028-01-15", "December 27 to February 29", 12_27_0, 2_29_0, false, nil, true, 2027_12_27_2, 2028_02_29_3},
		{"leap/to-season", "2028-02-10", "September 5 to February 29", 9_05_0, 2_29_0, false, nil, true, 2027_09_05_1, 2028_02_29_3},
		{"leap/from-added-early", "2027-12-15", "February 29 to March 12", 2_29_0, 3_12_0, false, nil, true, 2028_02_29_3, 2028_03_12_1},
		{"leap/not-a-leap-year", "2027-02-20", "February 22 to 29", 2_22_0, 2_29_0, false, nil, false, 0, 0},
		{"leap/open-not-a-leap-year", "2029-01-10", "starting February 29", 2_29_0, 0, false, nil, false, 0, 0},
		{"invalid/to-day-not-in-from-month", "", "February 20 to 30", 2_20_0, 300 /* day 30, no month */, false, nil, false, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var pb []byte
			{
				var sch schema.Schedule_builder
				sch.Caption = "Test Facility - test - " + tc.date
				sch.XDate = tc.date
				if !tc.unset {
					// scraper always sets both sides if parsed, even if one is zero
					sch.XFrom = new(tc.from)
					sch.XTo = new(tc.to)
				}
				for _, d := range tc.days {
					sch.Days = append(sch.Days, schema.Date(d).String())
					sch.XDaydates = append(sch.XDaydates, d)
				}

				var grp schema.ScheduleGroup_builder
				grp.Label = "test"
				grp.Schedules = []*schema.Schedule{sch.Build()}

				var src schema.Source_builder
				now := time.Date(2026, time.June, 1, 0, 0, 0, 0, TZ)
				if tc.now != "" && tc.now != "none" && tc.now != "other-facility-has-one" {
					var err error
					if now, err = time.ParseInLocation(time.DateOnly, tc.now, TZ); err != nil {
						if now, err = time.ParseInLocation(time.DateOnly+" 15:04", tc.now, TZ); err != nil {
							panic(err)
						}
					}
				}
				if tc.now != "none" && tc.now != "other-facility-has-one" {
					src.XDate = timestamppb.New(now)
				}

				var fac schema.Facility_builder
				fac.Name = "Test Facility"
				fac.Source = src.Build()
				fac.ScheduleGroups = []*schema.ScheduleGroup{grp.Build()}

				var data schema.Data_builder
				data.Facilities = []*schema.Facility{fac.Build()}
				if tc.now == "other-facility-has-one" {
					// special case: other facility has a date
					var osrc schema.Source_builder
					osrc.XDate = timestamppb.New(now)
					var other schema.Facility_builder
					other.Name = "Other Facility"
					other.Source = osrc.Build()
					data.Facilities = append(data.Facilities, other.Build())
				}

				buf, err := proto.Marshal(data.Build())
				if err != nil {
					panic(err)
				}
				pb = buf
			}

			idx, err := new(Indexer).Load(pb)
			if err != nil {
				t.Fatal(err)
			}
			for ref := range idx.Data().Schedules() {
				er, ok := ref.ComputeEffectiveDateRange()
				if ok != tc.expOK {
					t.Fatalf("ok = %v, want %v (%v)", ok, tc.expOK, er)
				}
				if !ok {
					return
				}
				if er.From != tc.expFrom || er.To != tc.expTo {
					t.Errorf("range = %d..%d (%s to %s), want %d..%d", er.From, er.To, er.From, er.To, tc.expFrom, tc.expTo)
				}
			}
		})
	}
}

func TestSingleDayDate(t *testing.T) {
	for _, tc := range []struct {
		name     string
		now      string  // scrape time
		date     string  // caption date text
		from, to int32   // scraped range, 0 if open
		unset    bool    // range not parsed
		days     []int32 // schedule table days, 0 if a weekday-only column

		exp []schema.Date // per column, 0 if not a single date
	}{
		{"same-year", "2026-03-01", "March 16 to 22", 3_16_0, 3_22_0, false, []int32{3_16_2, 3_17_3, 3_22_1}, []schema.Date{2026_03_16_2, 2026_03_17_3, 2026_03_22_1}},
		{"weekday-columns", "2026-03-01", "March 16 to 22", 3_16_0, 3_22_0, false, []int32{2, 3}, []schema.Date{0, 0}},
		{"explicit-year-column", "2026-03-01", "March 16 to 22", 3_16_0, 3_22_0, false, []int32{2027_03_16_3}, []schema.Date{2027_03_16_3}},

		{"new-year/before", "2026-12-10", "December 28 to January 3", 12_28_0, 1_03_0, false, []int32{12_28_2, 12_31_5, 1_01_6, 1_02_7, 1_03_1}, []schema.Date{2026_12_28_2, 2026_12_31_5, 2027_01_01_6, 2027_01_02_7, 2027_01_03_1}},
		{"new-year/during", "2027-01-02", "December 28 to January 3", 12_28_0, 1_03_0, false, []int32{12_28_2, 1_03_1}, []schema.Date{2026_12_28_2, 2027_01_03_1}},
		{"new-year/explicit-years", "2026-12-10", "December 26, 2026 to January 3, 2027", 2026_12_26_0, 2027_01_03_0, false, []int32{12_26_7, 1_02_7, 1_03_1}, []schema.Date{2026_12_26_7, 2027_01_02_7, 2027_01_03_1}},
		{"new-year/to-day-only", "2026-12-10", "December 31 to January 1", 12_31_0, 1_01_0, false, []int32{12_31_5, 1_01_6}, []schema.Date{2026_12_31_5, 2027_01_01_6}},
		{"new-year/headers-only", "2026-12-10", "", 0, 0, true, []int32{12_30_4, 12_31_5, 1_01_6}, []schema.Date{2026_12_30_4, 2026_12_31_5, 2027_01_01_6}},

		{"long/from-side", "2026-01-08", "September 1 to June 17", 9_01_0, 6_17_0, false, []int32{9_01_2, 12_25_5}, []schema.Date{2025_09_01_2, 2025_12_25_5}},
		{"long/to-side", "2026-01-08", "September 1 to June 17", 9_01_0, 6_17_0, false, []int32{1_05_2, 6_16_3, 6_17_4}, []schema.Date{2026_01_05_2, 2026_06_16_3, 2026_06_17_4}},

		// use the year of the closest side for columns out of the declared date range
		{"outside/after-same-year", "2026-12-15", "December 21 to 31", 12_21_0, 12_31_0, false, []int32{12_31_5, 1_01_6}, []schema.Date{2026_12_31_5, 2027_01_01_6}},
		{"outside/before-same-year", "2026-12-15", "January 2 to 8", 1_02_0, 1_08_0, false, []int32{12_31_5, 1_02_7}, []schema.Date{2026_12_31_5, 2027_01_02_7}},
		{"outside/after-new-year", "2026-12-10", "December 29 to January 2", 12_29_0, 1_02_0, false, []int32{12_20_1, 12_29_3, 1_02_7, 1_04_2}, []schema.Date{2026_12_20_1, 2026_12_29_3, 2027_01_02_7, 2027_01_04_2}},
		{"outside/before-new-year", "2026-12-10", "December 29 to January 4", 12_29_0, 1_04_0, false, []int32{12_20_1, 1_06_4}, []schema.Date{2026_12_20_1, 2027_01_06_4}},
		{"outside/before-until", "2026-12-15", "until January 5", 0, 1_05_0, false, []int32{12_30_4, 1_05_3, 1_06_4}, []schema.Date{2026_12_30_4, 2027_01_05_3, 2027_01_06_4}},
		{"outside/after-starting", "2026-12-15", "starting December 21", 12_21_0, 0, false, []int32{12_20_1, 12_21_2, 1_02_7}, []schema.Date{2026_12_20_1, 2026_12_21_2, 2027_01_02_7}},

		// february 29 doesn't exist in every year
		{"leap/in-year", "2028-02-20", "February 22 to March 1", 2_22_0, 3_01_0, false, []int32{2_28_2, 2_29_3}, []schema.Date{2028_02_28_2, 2028_02_29_3}},
		{"leap/in-to-year", "2028-01-15", "December 27 to February 29", 12_27_0, 2_29_0, false, []int32{12_27_2, 2_29_3}, []schema.Date{2027_12_27_2, 2028_02_29_3}},
		{"leap/next-year", "2027-02-20", "February 22 to March 1", 2_22_0, 3_01_0, false, []int32{2_28_1, 2_29_2}, []schema.Date{2027_02_28_1, 0}}, // not in a year of the range, even though it's in the one after
		{"leap/no-year", "2026-02-20", "February 22 to March 1", 2_22_0, 3_01_0, false, []int32{2_28_7, 2_29_1}, []schema.Date{2026_02_28_7, 0}},   // not in any year next to the range either
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sch schema.Schedule_builder
			sch.Caption = "Test Facility - test - " + tc.date
			sch.XDate = tc.date
			if !tc.unset {
				sch.XFrom = new(tc.from)
				sch.XTo = new(tc.to)
			}
			for _, d := range tc.days {
				sch.Days = append(sch.Days, schema.Date(d).String())
				sch.XDaydates = append(sch.XDaydates, d)
			}

			var grp schema.ScheduleGroup_builder
			grp.Label = "test"
			grp.Schedules = []*schema.Schedule{sch.Build()}

			now, err := time.ParseInLocation(time.DateOnly, tc.now, TZ)
			if err != nil {
				panic(err)
			}
			var src schema.Source_builder
			src.XDate = timestamppb.New(now)

			var fac schema.Facility_builder
			fac.Name = "Test Facility"
			fac.Source = src.Build()
			fac.ScheduleGroups = []*schema.ScheduleGroup{grp.Build()}

			var data schema.Data_builder
			data.Facilities = []*schema.Facility{fac.Build()}
			pb, err := proto.Marshal(data.Build())
			if err != nil {
				panic(err)
			}

			idx, err := new(Indexer).Load(pb)
			if err != nil {
				t.Fatal(err)
			}
			for ref := range idx.Data().Schedules() {
				if n := ref.NumDays(); n != len(tc.exp) {
					t.Fatalf("NumDays = %d, want %d", n, len(tc.exp))
				}
				for i, exp := range tc.exp {
					d, ok := ref.SingleDayDate(i)
					if ok != (exp != 0) {
						t.Errorf("column %d (%d): ok = %v (%d), want %v", i, tc.days[i], ok, d, exp != 0)
						continue
					}
					if ok && d != exp {
						t.Errorf("column %d (%d) = %d (%s), want %d", i, tc.days[i], d, d, exp)
					}
				}
			}
		})
	}
}

func TestTimeWeekdayRange(t *testing.T) {
	tm := func(label string, wkday time.Weekday, start, end int32) *schema.TimeRange {
		var b schema.TimeRange_builder
		b.Label = label
		if wkday >= 0 {
			b.XWkday = new(schema.Weekday(wkday))
		}
		if start >= 0 {
			b.XStart = new(start)
			b.XEnd = new(end)
		}
		return b.Build()
	}

	// a weekday column and a dated column without a weekday in the header
	var sch schema.Schedule_builder
	sch.Caption = "Test Facility - test - December 21 to 27"
	sch.XDate = "December 21 to 27"
	sch.XFrom = new(int32(12_21_0))
	sch.XTo = new(int32(12_27_0))
	sch.Days = []string{"Monday", "December 25"}
	sch.XDaydates = []int32{2, 12_25_0}

	var act schema.Schedule_Activity_builder
	act.Label = "test"
	act.Days = []*schema.Schedule_ActivityDay{
		schema.Schedule_ActivityDay_builder{Times: []*schema.TimeRange{
			tm("9 - 10 am", time.Monday, 9*60, 10*60),
			tm("9 = 10 am", time.Monday, -1, -1), // the weekday is from the header
		}}.Build(),
		schema.Schedule_ActivityDay_builder{Times: []*schema.TimeRange{
			tm("1 - 2 pm", -1, 13*60, 14*60), // the range is from the label
			tm("1 = 2 pm", -1, -1, -1),
		}}.Build(),
	}
	sch.Activities = []*schema.Schedule_Activity{act.Build()}

	var grp schema.ScheduleGroup_builder
	grp.Label = "test"
	grp.Schedules = []*schema.Schedule{sch.Build()}

	var src schema.Source_builder
	src.XDate = timestamppb.New(time.Date(2026, time.December, 15, 0, 0, 0, 0, TZ))

	var fac schema.Facility_builder
	fac.Name = "Test Facility"
	fac.Source = src.Build()
	fac.ScheduleGroups = []*schema.ScheduleGroup{grp.Build()}

	var data schema.Data_builder
	data.Facilities = []*schema.Facility{fac.Build()}
	pb, err := proto.Marshal(data.Build())
	if err != nil {
		panic(err)
	}

	idx, err := new(Indexer).Load(pb)
	if err != nil {
		t.Fatal(err)
	}

	exp := []struct {
		label string
		wkday time.Weekday // -1 if not parsed
		rng   schema.ClockRange
		rngOK bool
		date  schema.Date // 0 if not a single date
	}{
		{"9 - 10 am", time.Monday, schema.ClockRange{Start: 9 * 60, End: 10 * 60}, true, 0},
		{"9 = 10 am", time.Monday, schema.ClockRange{}, false, 0},
		{"1 - 2 pm", -1, schema.ClockRange{Start: 13 * 60, End: 14 * 60}, true, 2026_12_25_6},
		{"1 = 2 pm", -1, schema.ClockRange{}, false, 2026_12_25_6},
	}
	var i int
	for ref := range idx.Data().Times() {
		if i >= len(exp) {
			t.Fatalf("more than %d times", len(exp))
		}
		x := exp[i]
		i++
		if l := ref.GetLabel(); l != x.label {
			t.Fatalf("time %d: label = %q, want %q", i, l, x.label)
		}
		if w, ok := ref.GetWeekday(); ok != (x.wkday >= 0) || (ok && w != x.wkday) {
			t.Errorf("%q: weekday = %v (ok=%v), want %v", x.label, w, ok, x.wkday)
		}
		if r, ok := ref.GetRange(); ok != x.rngOK || r != x.rng {
			t.Errorf("%q: range = %v (ok=%v), want %v (ok=%v)", x.label, r, ok, x.rng, x.rngOK)
		}
		if d, ok := ref.SingleDate(); ok != (x.date != 0) || (ok && d != x.date) {
			t.Errorf("%q: single date = %d (ok=%v), want %d", x.label, d, ok, x.date)
		}
	}
	if i != len(exp) {
		t.Fatalf("%d times, want %d", i, len(exp))
	}
}
