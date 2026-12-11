// Package ottrecexph exports a XHTML-compatible version of the scraped data
// (either raw, parsed, or combined) primarily intended for manual comparisons,
// LLM consumption (though I'll probably make a proper MCP server since LLMs
// tend to get overwhelmed and miss times randomly), and debugging. It can also
// be used as a simplified target for re-scraping. It is intended to be the most
// similar in format to the original webpage. The structure may change without
// notice.
package ottrecexph

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/ottrec/scraper/schema"
	"github.com/ottrec/website/pkg/ottrecidx"
	"github.com/pgaskin/xmlwriter"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

type Options struct {
	// Show raw data only.
	Raw bool
	// Indentation to use, if any.
	Indent string
	// Canonical URL for the page, if known.
	Canonical string
	// Source protobuf URL, if known.
	Source string
	// Include JavaScript (e.g. to dim past/future schedules).
	Script bool
	// Extra stuff to add to the page.
	IncludeHead, IncludeTop, IncludeBottom func(w *xmlwriter.XMLWriter) error
}

const xhtml xmlwriter.NS = "http://www.w3.org/1999/xhtml"

const css = `
	:root {
		color-scheme: light;
		--background: #F6F6F3;
		--card: #FFFFFF;
		--bg-header: rgba(229, 229, 222, .96);
		--bg-shelf: #F1F1EC;
		--bg-subtle: #F1F1EC;
		--row-neutral: #F7F7F3;
		--border: #D8D8D0;
		--border-card: #D4D4CC;
		--shadow-card: 0 1px 2px rgba(0, 0, 0, .05);
		--foreground: #121211;
		--muted-foreground: #5C5C57;
		--bg-active: #DCEAF8;
		--fg-active: #0B4B8C;
		--primary: #0B5CAD;
		--link: #0B5CAD;
		--error: #B91C1C;
		--warning: #B45309;
		--info: #0B5CAD;
		--r-card: .375rem;
		--r-control: .25rem;
		--page-width: 84rem;
		--page-pad-x: 1rem;
		--pad-card-x: 1.15rem;
		--font-sans: 'IBM Plex Sans', ui-sans-serif, system-ui, -apple-system, BlinkMacSystemFont, 'Segoe UI', sans-serif;
		--font-mono: 'IBM Plex Mono', ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
	}

	* {
		box-sizing: border-box;
	}
	html {
		font-size: 16px;
		-webkit-text-size-adjust: 100%;
		background: var(--background);
		color: var(--foreground);
	}
	body {
		margin: 0;
		font-family: var(--font-sans);
		font-size: 1rem;
		line-height: 1.5;
		-webkit-font-smoothing: antialiased;
		-moz-osx-font-smoothing: grayscale;
	}
	h1, h2, h3, h4, h5, h6 {
		margin: 0;
		line-height: 1.25;
		letter-spacing: -.015em;
	}
	code {
		font-family: var(--font-mono);
	}
	a {
		color: var(--link);
		text-decoration: none;
	}
	a:hover {
		text-decoration: underline;
	}
	:focus-visible {
		outline: 2px solid var(--primary);
		outline-offset: 2px;
	}
	::selection {
		background: var(--bg-active);
		color: var(--fg-active);
	}

	main {
		max-width: var(--page-width);
		margin: 0 auto;
		padding: 1.25rem var(--page-pad-x) 0;
	}

	.facility {
		position: relative;
		display: flex;
		flex-wrap: wrap;
		column-gap: 1.35rem;
		margin: 0 0 1.4rem;
		padding: .9rem var(--pad-card-x) 0;
		background: var(--bg-shelf);
		border: 1px solid var(--border-card);
		border-radius: var(--r-card);
		box-shadow: var(--shadow-card);
	}
	.facility > * {
		flex: 0 0 100%;
		min-width: 0;
	}
	.facility-name {
		font-size: 1.1rem;
		font-weight: 700;
		line-height: 1.3;
		letter-spacing: -.01em;
	}
	.facility > hgroup p {
		margin: .1rem 0 0;
		font-size: .7rem;
		color: var(--muted-foreground);
		font-variant-numeric: tabular-nums;
	}

	.facility > section > h2,
	.schedule-group > section > h4 {
		margin: 0 0 .16rem;
		font-size: .7rem;
		font-weight: 600;
		line-height: 1.4;
		letter-spacing: .01em;
		color: var(--muted-foreground);
	}
	section.facility-special-hours > h2,
	section.schedule-group-schedule-changes > h4 {
		color: var(--warning);
	}
	section.facility-notifications > h2 {
		color: var(--info);
	}
	section.facility-errors > h2 {
		color: var(--error);
	}

	.facility-address-section {
		margin: .55rem 0;
	}
	address {
		font-style: normal;
		font-size: .76rem;
	}
	address p {
		margin: .1rem 0;
	}
	.facility-url a {
		word-break: break-all;
	}

	.facility-special-hours,
	.facility-notifications,
	.facility-errors {
		flex: 1 1 15rem;
		margin-top: .55rem;
	}
	.facility-address-section + section:not(.facility-schedules)::before {
		content: "";
		position: absolute;
		left: var(--pad-card-x);
		right: var(--pad-card-x);
		margin-top: -.55rem;
		border-top: 1px solid var(--border);
	}
	.facility-errors ul {
		margin: 0;
		padding-left: 1.15rem;
		font-size: .75rem;
		line-height: 1.44;
		color: var(--error);
	}

	.raw-html {
		font-size: .76rem;
		line-height: 1.44;
		overflow-wrap: break-word;
	}
	pre.raw-html {
		margin: 0;
		font-family: inherit;
		white-space: pre-wrap;
	}
	.raw-html p {
		margin: .16rem 0;
	}
	.raw-html ul, .raw-html ol {
		margin: .14rem 0;
		padding-left: 1.15rem;
	}
	.raw-html li {
		margin: .08rem 0;
	}
	.raw-html h1, .raw-html h2, .raw-html h3, .raw-html h4, .raw-html h5, .raw-html h6 {
		margin: .3rem 0 .12rem;
		font-size: .75rem;
		font-weight: 600;
		letter-spacing: normal;
	}
	.raw-html > :first-child {
		margin-top: 0;
	}
	.raw-html > :last-child {
		margin-bottom: 0;
	}

	.facility-schedules {
		margin-top: .85rem;
	}
	.facility-address-section + .facility-schedules {
		margin-top: .3rem;
	}
	.facility-schedules > h2 {
		display: none;
	}
	.schedule-group {
		display: flow-root;
		margin: 0 calc(-1 * var(--pad-card-x));
		padding: .55rem var(--pad-card-x) 0;
		background: var(--card);
	}
	.facility-schedules > h2 + .schedule-group {
		padding-top: .95rem;
		border-top: 1px solid var(--border);
	}
	.schedule-group:last-child {
		padding-bottom: .5rem;
		border-radius: 0 0 calc(var(--r-card) - 1px) calc(var(--r-card) - 1px);
	}
	.schedule-group > h3 {
		margin: 0 0 .45rem;
		padding-bottom: .28rem;
		border-bottom: 1.5px solid var(--border);
		font-size: .9rem;
		font-weight: 600;
		line-height: 1.35;
	}
	.schedule-group-schedule-changes {
		margin: .3rem 0 .55rem;
		padding: .38rem .65rem;
		background: var(--row-neutral);
		border-radius: var(--r-control);
	}
	.schedule-group-reservation {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: .15rem .75rem;
		margin: .3rem 0 .55rem;
		font-size: .73rem;
	}
	section.schedule-group-reservation > h4 {
		margin: 0;
	}
	.schedule-group-reservation ul {
		display: flex;
		flex-wrap: wrap;
		gap: .15rem .75rem;
		margin: 0;
		padding: 0;
		list-style: none;
	}
	.schedule-group-resvlink {
		font-weight: 500;
	}
	.schedule-group-resvlink::after {
		content: "\2197";
		margin-left: .2em;
		font-size: .85em;
		opacity: .7;
	}
	.schedule-group-noresv {
		margin: .3rem 0 .55rem;
		font-size: .73rem;
		color: var(--muted-foreground);
	}

	.table-wrap {
		overflow-x: auto;
		margin: .55rem 0;
	}
	table.schedule {
		table-layout: fixed;
		border-collapse: collapse;
		min-width: 100%;
		font-size: .7rem;
		font-variant-numeric: tabular-nums;
	}
	table.schedule caption {
		padding: .2rem 0 .38rem;
		text-align: left;
		font-weight: 600;
	}
	table.schedule caption .schedule-date {
		font-weight: 400;
		color: var(--muted-foreground);
	}
	table.schedule th, table.schedule td {
		padding: .32rem .48rem;
		border: 1px solid var(--border);
		line-height: 1.45;
		vertical-align: top;
	}
	table.schedule thead th {
		min-width: 5.5em;
		background: var(--bg-shelf);
		font-weight: 600;
		text-align: center;
	}
	table.schedule tbody th {
		min-width: 7.5em;
		max-width: 11em;
		background: var(--row-neutral);
		font-weight: 600;
		text-align: left;
		vertical-align: middle;
		word-break: break-word;
	}
	table.schedule td {
		background: var(--card);
		text-align: center;
	}
	table.schedule td > span {
		display: block;
		white-space: nowrap;
	}

	footer {
		margin-top: 3rem;
		padding: 1.25rem max(var(--page-pad-x), calc((100% - var(--page-width)) / 2 + var(--page-pad-x))) 2rem;
		border-top: 1px solid var(--border);
		font-size: .75rem;
		color: var(--muted-foreground);
	}
	footer p {
		margin: .15rem 0;
	}

	@media not print {
		table.schedule-past, table.schedule-future { opacity: .45; }
		table.schedule-past caption::after, table.schedule-future caption::after { font-weight: 400; color: var(--muted-foreground); }
		table.schedule-past caption::after { content: " (past)"; }
		table.schedule-future caption::after { content: " (future)"; }
	}
	@media print {
		.facility { box-shadow: none; }
		table.schedule, table.schedule tr { break-inside: avoid; }
	}

	.activity-reservation-required,
	.activity-reservation-required-maybe {
		display: inline-block;
		margin-left: 2px;
		padding: 1px 4px;
		border-radius: 3px;
		font-size: 0;
		line-height: 1.1;
		vertical-align: middle;
		white-space: nowrap;
	}
	.activity-reservation-required::after,
	.activity-reservation-required-maybe::after {
		font-size: .6rem;
		font-weight: 700;
	}
	.activity-reservation-required {
		background: var(--bg-active);
		color: var(--fg-active);
	}
	.activity-reservation-required::after {
		content: "R";
	}
	.activity-reservation-required-maybe {
		border: 1px solid var(--border);
		background: var(--bg-subtle);
		color: var(--muted-foreground);
	}
	.activity-reservation-required-maybe::after {
		content: "R?";
	}
`

const js = `
(function(){
	var today = new Date(); today.setHours(0,0,0,0);
	var t = today.toISOString().slice(0,10);
	document.querySelectorAll('table.schedule').forEach(function(tbl){
		var cap = tbl.querySelector('caption');
		if (!cap) return;
		var fe = cap.querySelector('time.schedule-date-from');
		var te = cap.querySelector('time.schedule-date-to');
		var f = fe ? fe.getAttribute('datetime') : null;
		var e = te ? te.getAttribute('datetime') : null;
		if (!f && !e) return;
		if (f && t < f) tbl.classList.add('schedule-future');
		else if (e && t > e) tbl.classList.add('schedule-past');
	});
})();
`

func HTML(data ottrecidx.DataRef, opt *Options) ([]byte, error) {
	if opt == nil {
		opt = new(Options)
	}

	b := bytes.NewBuffer(nil)
	x := xmlwriter.New(b)

	x.Indent(opt.Indent)
	x.Raw([]byte("<!DOCTYPE html>\n"))
	x.Start(xhtml, "html", xhtml.Bind(""))
	x.Attr(nil, "lang", "en")

	x.Start(nil, "head")
	{
		x.Start(nil, "meta")
		x.Attr(nil, "charset", "utf-8")
		x.End(true)

		x.Start(nil, "title")
		x.Text(false, "Ottawa Recreation Schedules")
		x.End(false)

		x.Start(nil, "meta")
		x.Attr(nil, "name", "generator")
		x.Attr(nil, "content", "ottrec")
		x.End(true)

		x.Start(nil, "meta")
		x.Attr(nil, "name", "robots")
		x.Attr(nil, "content", "noindex, nofollow")
		x.End(true)

		x.Start(nil, "meta")
		x.Attr(nil, "name", "dcterms.title")
		x.Attr(nil, "content", "Ottawa Recreation Schedules")
		x.End(true)

		x.Start(nil, "meta")
		x.Attr(nil, "name", "dcterms.format")
		if opt.Raw {
			x.Attr(nil, "content", "html-raw")
		} else {
			x.Attr(nil, "content", "html-parsed")
		}
		x.End(true)

		if u := opt.Canonical; u != "" {
			x.Start(nil, "meta")
			x.Attr(nil, "name", "dcterms.identifier")
			x.Attr(nil, "content", u)
			x.End(true)
		}

		if u := opt.Source; u != "" {
			x.Start(nil, "meta")
			x.Attr(nil, "name", "dcterms.source")
			x.Attr(nil, "content", u)
			x.End(true)
		}

		if t := data.Index().Updated(); !t.IsZero() {
			x.Start(nil, "meta")
			x.Attr(nil, "name", "dcterms.date")
			x.Attr(nil, "content", t.UTC().Format(time.RFC3339))
			x.End(true)
		}

		for s := range data.GetAttribution() {
			x.Start(nil, "meta")
			x.Attr(nil, "name", "dcterms.rights")
			x.Attr(nil, "content", s)
			x.End(true)
		}

		if u := opt.Canonical; u != "" {
			x.Start(nil, "link")
			x.Attr(nil, "rel", "canonical")
			x.Attr(nil, "href", u)
			x.End(true)
		}

		if inc := opt.IncludeHead; inc != nil {
			if err := inc(x); err != nil {
				return nil, err
			}
		}

		x.Start(nil, "style")
		x.Raw([]byte(`/*<![CDATA[*/`))
		for line := range strings.Lines(strings.TrimSpace(css)) {
			x.Raw([]byte(strings.TrimSpace(line)))
		}
		x.Raw([]byte(`/*]]>*/`))
		x.End(false)
	}
	x.End(false)

	x.Start(nil, "body")
	{
		if inc := opt.IncludeTop; inc != nil {
			if err := inc(x); err != nil {
				return nil, err
			}
		}

		x.Start(nil, "main")
		for fac := range data.Facilities() {
			x.Start(nil, "article")
			x.Attr(nil, "class", "facility")

			x.Start(nil, "hgroup")
			{
				x.Start(nil, "h1")
				x.Attr(nil, "class", "facility-name")
				x.Text(false, fac.GetName())
				x.End(false)

				if t := fac.GetSourceDate(); !t.IsZero() {
					x.Start(nil, "p")
					x.Text(true, "Updated ")
					x.Start(nil, "time")
					x.Attr(nil, "class", "facility-updated")
					x.Attr(nil, "datetime", t.Format(time.RFC3339))
					x.Text(false, t.Format("Mon Jan 2 15:04:05 2006"))
					x.End(false)
					x.End(false)
				}
			}
			x.End(false)

			x.Start(nil, "section")
			x.Attr(nil, "class", "facility-address-section")
			x.Start(nil, "h2")
			x.Text(false, "Address")
			x.End(false)
			x.Start(nil, "address")
			{
				if s := fac.GetAddress(); s != "" {
					x.Start(nil, "p")
					x.Attr(nil, "class", "facility-address")
					if lng, lat, ok := fac.GetLngLat(); ok {
						x.Attr(nil, "data-lat", strconv.FormatFloat(float64(lat), 'f', -1, 32))
						x.Attr(nil, "data-lng", strconv.FormatFloat(float64(lng), 'f', -1, 32))
					}
					for line := range strings.Lines(strings.TrimSpace(s)) {
						x.Text(true, strings.TrimSpace(line))
						x.Start(nil, "br")
						x.End(true)
					}
					x.End(false)
				}

				x.Start(nil, "p")
				x.Attr(nil, "class", "facility-url")
				x.Start(nil, "a")
				x.Attr(nil, "href", fac.GetSourceURL())
				x.Text(false, fac.GetSourceURL())
				x.End(false)
				x.End(false)
			}
			x.End(false)
			x.End(false)

			if h := strings.TrimSpace(fac.GetSpecialHoursHTML()); h != "" {
				x.Start(nil, "section")
				x.Attr(nil, "class", "facility-special-hours")
				x.Start(nil, "h2")
				x.Text(false, "Special Hours")
				x.End(false)
				rawHTML(x, h)
				x.End(false)
			}

			if h := strings.TrimSpace(fac.GetNotificationsHTML()); h != "" {
				x.Start(nil, "section")
				x.Attr(nil, "class", "facility-notifications")
				x.Start(nil, "h2")
				x.Text(false, "Notifications")
				x.End(false)
				rawHTML(x, h)
				x.End(false)
			}

			var hasErrors bool
			for e := range fac.GetErrors() {
				if !hasErrors {
					x.Start(nil, "section")
					x.Attr(nil, "class", "facility-errors")
					x.Start(nil, "h2")
					x.Text(false, "Errors")
					x.End(false)
					x.Start(nil, "ul")
					hasErrors = true
				}
				x.Start(nil, "li")
				x.Text(false, e)
				x.End(false)
			}
			if hasErrors {
				x.End(false)
				x.End(false)
			}

			x.Start(nil, "section")
			x.Attr(nil, "class", "facility-schedules")
			x.Start(nil, "h2")
			x.Text(false, "Schedules")
			x.End(false)
			for grp := range fac.ScheduleGroups() {
				x.Start(nil, "section")
				x.Attr(nil, "class", "schedule-group")

				x.Start(nil, "h3")
				if opt.Raw {
					x.Text(false, grp.GetLabel())
				} else {
					x.Attr(nil, "data-raw", grp.GetLabel())
					x.Text(false, grp.GetTitle())
				}
				x.End(false)

				if h := strings.TrimSpace(grp.GetScheduleChangesHTML()); h != "" {
					x.Start(nil, "section")
					x.Attr(nil, "class", "schedule-group-schedule-changes")
					x.Start(nil, "h4")
					x.Text(false, "Schedule Changes")
					x.End(false)
					rawHTML(x, h)
					x.End(false)
				}

				for range grp.GetReservationLinks() {
					x.Start(nil, "section")
					x.Attr(nil, "class", "schedule-group-reservation")
					x.Start(nil, "h4")
					x.Text(false, "Reservation")
					x.End(false)
					x.Start(nil, "ul")
					for u := range grp.GetReservationLinks() {
						x.Start(nil, "li")
						x.Start(nil, "a")
						x.Attr(nil, "class", "schedule-group-resvlink")
						x.Attr(nil, "href", u.URL)
						x.Text(false, u.Label)
						x.End(false)
						x.End(false)
					}
					x.End(false)
					x.End(false)
					break
				}

				if opt.Raw && grp.GetNoResv() {
					x.Start(nil, "p")
					x.Attr(nil, "class", "schedule-group-noresv")
					x.Text(false, "Reservation not required.")
					x.End(false)
				}

				for sch := range grp.Schedules() {
					x.Start(nil, "div")
					x.Attr(nil, "class", "table-wrap")
					x.Start(nil, "table")
					x.Attr(nil, "class", "schedule")

					x.Start(nil, "caption")
					if !opt.Raw {
						x.Attr(nil, "data-raw", sch.GetCaption())
					}
					if s := sch.GetName(); opt.Raw || s == "" {
						x.Text(false, sch.GetCaption())
					} else {
						x.Start(nil, "span")
						x.Attr(nil, "class", "schedule-name")
						x.Text(false, s)
						x.End(false)
						if er, ok := sch.ComputeEffectiveDateRange(); ok {
							if hasFrom, hasTo := !er.From.IsZero(), !er.To.IsZero(); hasFrom || hasTo {
								x.Text(false, " - ")
								x.Start(nil, "span")
								x.Attr(nil, "class", "schedule-date")
								if er.From != er.To {
									switch {
									case hasFrom && !hasTo:
										x.Text(false, "starting ")
									case !hasFrom && hasTo:
										x.Text(false, "until ")
									}
									if hasFrom {
										if er.From.IsValid() {
											x.Start(nil, "time")
											x.Attr(nil, "class", "schedule-date-from")
											if t, ok := er.From.GoTime(ottrecidx.TZ); ok {
												x.Attr(nil, "datetime", t.Format("2006-01-02"))
											}
											x.Text(false, er.From.String())
											x.End(false)
										} else {
											x.Text(false, "<invalid>")
										}
									}
									if hasFrom && hasTo {
										x.Text(false, " to ")
									}
								}
								if hasTo {
									if er.To.IsValid() {
										x.Start(nil, "time")
										x.Attr(nil, "class", "schedule-date-to")
										if t, ok := er.To.GoTime(ottrecidx.TZ); ok {
											x.Attr(nil, "datetime", t.Format("2006-01-02"))
										}
										x.Text(false, er.To.String())
										x.End(false)
									} else {
										x.Text(false, "<invalid>")
									}
								}
								x.End(false)
							}
						} else if s := sch.GetDate(); s != "" {
							x.Text(false, " - ")
							x.Start(nil, "span")
							x.Attr(nil, "class", "schedule-date")
							x.Text(false, s)
							x.End(false)
						}
					}
					x.End(false)

					x.Start(nil, "thead")
					x.Start(nil, "tr")
					x.Start(nil, "th")
					x.End(false)
					for i := range sch.NumDays() {
						x.Start(nil, "th")
						if !opt.Raw {
							x.Attr(nil, "data-raw", sch.GetDay(i))
						}
						if d, ok := sch.GetDayDate(i); opt.Raw || !ok {
							x.Text(false, sch.GetDay(i))
						} else {
							x.Text(false, d.String())
						}
						x.End(false)
					}
					x.End(false)
					x.End(false)

					x.Start(nil, "tbody")
					for act := range sch.Activities() {
						x.Start(nil, "tr")
						x.Start(nil, "th")
						if !opt.Raw {
							x.Attr(nil, "data-raw", act.GetLabel())
						}
						x.Start(nil, "span")
						x.Attr(nil, "class", "activity")
						if s := act.GetName(); opt.Raw || s == "" {
							x.Text(false, act.GetLabel())
						} else {
							x.Text(false, s)
						}
						x.End(false)
						if !opt.Raw {
							if req, def := act.GuessReservationRequirement(); req {
								x.Start(nil, "span")
								x.Attr(nil, "class", "activity-reservation")
								if def {
									x.Start(nil, "span")
									x.Attr(nil, "class", "activity-reservation-required")
									x.Attr(nil, "title", "reservation required")
									x.Text(false, " (reservation required)")
									x.End(false)
								} else {
									x.Start(nil, "span")
									x.Attr(nil, "class", "activity-reservation-required-maybe")
									x.Attr(nil, "title", "reservation may be required")
									x.Text(false, " (reservation may be required)")
									x.End(false)
								}
								x.End(false)
							}
						}
						x.End(false)
						for i := range sch.NumDays() {
							x.Start(nil, "td")
							for tm := range act.DayTimes(i) {
								x.Start(nil, "span")
								if !opt.Raw {
									x.Attr(nil, "data-raw", tm.GetLabel())
								}
								if r, ok := tm.GetRange(); opt.Raw || !ok {
									x.Text(false, tm.GetLabel())
								} else {
									clockRange(x, r)
								}
								x.End(false)
							}
							x.End(false)
						}
						x.End(false)
					}
					x.End(false)

					x.End(false)
					x.End(false)
				}

				x.End(false)
			}
			x.End(false)

			x.End(false)
		}
		x.End(false)

		{
			started := false
			for s := range data.GetAttribution() {
				if !started {
					x.Start(nil, "footer")
					started = true
				}
				x.Start(nil, "p")
				x.Text(false, s)
				x.End(false)
			}
			if started {
				x.End(false)
			}
		}

		if opt.Script {
			x.Start(nil, "script")
			x.Raw([]byte("//<![CDATA[\n" + strings.TrimSpace(js) + "\n//]]>"))
			x.End(false)
		}

		if inc := opt.IncludeBottom; inc != nil {
			if err := inc(x); err != nil {
				return nil, err
			}
		}
	}
	x.End(false)

	x.End(false)

	return b.Bytes(), x.Close()
}

func clockRange(x *xmlwriter.XMLWriter, r schema.ClockRange) {
	_, sh, sm := r.Start.Split()
	_, eh, em := r.End.Split()

	sdh := sh % 12
	if sdh == 0 {
		sdh = 12
	}
	edh := eh % 12
	if edh == 0 {
		edh = 12
	}
	esuf := "am"
	if eh >= 12 {
		esuf = "pm"
	}

	var st string
	if (sh < 12) == (eh < 12) {
		st = fmt.Sprintf("%d:%02d", sdh, sm)
	} else {
		ssuf := "am"
		if sh >= 12 {
			ssuf = "pm"
		}
		st = fmt.Sprintf("%d:%02d%s", sdh, sm, ssuf)
	}
	et := fmt.Sprintf("%d:%02d%s", edh, em, esuf)

	x.Start(nil, "time")
	x.Attr(nil, "datetime", fmt.Sprintf("%02d:%02d", sh, sm))
	x.Text(false, st)
	x.End(false)
	x.Text(false, "\u2013")
	x.Start(nil, "time")
	x.Attr(nil, "datetime", fmt.Sprintf("%02d:%02d", eh, em))
	x.Text(false, et)
	x.End(false)
}

func rawHTML(x *xmlwriter.XMLWriter, raw string) {
	nodes, err := html.ParseFragment(strings.NewReader(raw), &html.Node{
		Type:     html.ElementNode,
		DataAtom: atom.Body,
		Data:     "body",
	})
	if err == nil {
		b := bytes.NewBuffer(nil)
		x2 := xmlwriter.New(b)
		x2.Start(xhtml, "div", xhtml.Bind(""))
		x2.Attr(nil, "class", "raw-html")
		for _, node := range nodes {
			renderHTML(x2, node)
		}
		x2.End(false)
		err = x2.Close()
		if err == nil {
			x.Raw(b.Bytes())
			return
		} else {
			err = fmt.Errorf("render: %w", err)
		}
	} else {
		err = fmt.Errorf("parse: %w", err)
	}
	x.Start(nil, "pre")
	x.Attr(nil, "class", "raw-html")
	x.Attr(nil, "data-error", "convert raw html: "+err.Error())
	x.Text(false, raw)
	x.End(false)
}

func renderHTML(w *xmlwriter.XMLWriter, n *html.Node) {
	switch n.Type {
	case html.ErrorNode:
		// ignore
	case html.TextNode:
		w.Text(false, n.Data)
	case html.DocumentNode:
		for c := range n.ChildNodes() {
			renderHTML(w, c)
		}
		return
	case html.ElementNode:
		w.Start(nil, n.Data)
		for _, a := range n.Attr {
			// note: I don't bother with namespace handling here
			w.Attr(nil, a.Key, a.Val)
		}
		for c := range n.ChildNodes() {
			renderHTML(w, c)
		}
		// note: will emit an error if there were children
		w.End(map[string]bool{
			"area":   true,
			"base":   true,
			"br":     true,
			"col":    true,
			"embed":  true,
			"hr":     true,
			"img":    true,
			"input":  true,
			"keygen": true,
			"link":   true,
			"meta":   true,
			"param":  true,
			"source": true,
			"track":  true,
			"wbr":    true,
		}[n.Data]) // will emit an error if has children
	case html.CommentNode:
		w.Comment(true, n.Data)
	case html.DoctypeNode:
		// ignore
	case html.RawNode:
		// ignore
		// w.Raw([]byte(n.Data))
	default:
		// ignore
	}
}
