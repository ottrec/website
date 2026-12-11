'use strict'
import {quickTarget, type QuickTarget} from './quickfilter'

// Decoder for the /today data island (templates/todayview.go todayIsland):
// the week's sessions with interned facility, group, activity, time label,
// and qualifier tables, plus the status tone and indicators the server
// resolved for each flags value.

export {F} from './todayflags'

interface Island {
	v: number
	u: string
	c: string[]
	cs: string[]
	ct: (string[] | null)[]
	s: string[]
	f: [string, string, string, number, string, string][]
	g: [number, string, string][]
	a: string[]
	t: string[]
	q: string[]
	d: [string, number[][]][]
	i: [string, string, string, number?][]
	r: [number, string, number[], number[]][]
}

/** Indicator is a labeled status pill on a session (todayIndicator). */
export interface Indicator {
	cls: string
	label: string
	title: string
	external: boolean // links to the official page instead of the details
}

export interface Facility {
	idx: number
	slug: string
	name: string
	region: string
	sector: string
	src: string
	address: string
}

export interface Group {
	idx: number
	fac: Facility
	key: string
	title: string
}

/** Status is the row tone and indicators of a flags value (todayRowTone, todayIndicators). */
interface Status {
	tone: string           // err, warn, ok, or ''
	primary: Indicator[]   // status pills after the activity
	secondary: Indicator[] // status pills at the end of the row
}

export interface Session extends Status {
	day: number
	idx: number
	start: number
	end: number
	time: string
	act: string
	actIdx: number
	group: Group
	fac: Facility
	flags: number
	cats: number
	qual: string
	oldTime: string
	target?: QuickTarget
}

export interface Day {
	idx: number
	date: string     // 2026-12-09
	weekday: string  // Wednesday
	month: string    // December 9
	shortWd: string  // Wed, or Today for the first day
	shortDate: string // Dec 9
	sessions: Session[]
}

export interface TodayData {
	updated: string
	cats: string[]
	catSlugs: string[]
	catTerms: (string[] | null)[]
	sectors: string[]
	facs: Facility[]
	groups: Group[]
	acts: string[]
	days: Day[]
	all: Session[]
}

const WEEKDAYS = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday']
const MONTHS = ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December']

/** dateParts returns the weekday and month labels for a YYYY-MM-DD date. */
export function dateParts(date: string): {weekday: string; month: string; shortWd: string; shortDate: string} {
	const [y, m, d] = date.split('-').map(Number) as [number, number, number]
	const wd = WEEKDAYS[new Date(Date.UTC(y, m - 1, d)).getUTCDay()]!
	const mon = MONTHS[m - 1]!
	return {weekday: wd, month: mon + ' ' + d, shortWd: wd.slice(0, 3), shortDate: mon.slice(0, 3) + ' ' + d}
}

/** decodeTodayData parses the island in the element with the given id. */
export function decodeTodayData(id: string): TodayData {
	const is = JSON.parse(document.getElementById(id)!.textContent!) as Island
	const facs: Facility[] = is.f.map(([slug, name, region, sector, src, address], idx) => ({
		idx, slug, name, region, sector: is.s[sector] || '', src, address,
	}))
	const groups: Group[] = is.g.map(([fac, key, title], idx) => ({idx, fac: facs[fac]!, key, title}))
	const inds: Indicator[] = is.i.map(([cls, label, title, external]) => ({cls, label, title, external: !!external}))
	const plain: Status = {tone: '', primary: [], secondary: []}
	const status = new Map<number, Status>()
	for (const [flags, tone, primary, secondary] of is.r)
		status.set(flags, {tone, primary: primary.map((i) => inds[i]!), secondary: secondary.map((i) => inds[i]!)})
	const all: Session[] = []
	const days: Day[] = is.d.map(([date, rows], dayIdx) => {
		const p = dateParts(date)
		const sessions = rows.map((r, idx): Session => {
			const group = groups[r[4]!]!
			const s: Session = {
				day: dayIdx,
				idx,
				start: r[0]!,
				end: r[1]!,
				time: is.t[r[2]!]!,
				act: is.a[r[3]!]!,
				actIdx: r[3]!,
				group,
				fac: group.fac,
				flags: r[5]!,
				...(status.get(r[5]!) ?? plain),
				cats: r[6]!,
				qual: is.q[r[7] ?? 0] || '',
				oldTime: r[8] ? is.t[r[8] - 1]! : '',
			}
			all.push(s)
			return s
		})
		return {idx: dayIdx, date, ...p, shortWd: dayIdx === 0 ? 'Today' : p.shortWd, sessions}
	})
	return {
		updated: is.u,
		cats: is.c,
		catSlugs: is.cs,
		catTerms: is.ct,
		sectors: is.s,
		facs,
		groups,
		acts: is.a,
		days,
		all,
	}
}

/** searchTarget returns the session's quick search target (activity, facility, region). */
export function searchTarget(s: Session): QuickTarget {
	return s.target ??= quickTarget(s.act + ' ' + s.fac.name + ' ' + s.fac.region)
}

/** httpURL returns u if it is an http(s) URL, or '' (todayHTTPURL). */
export function httpURL(u: string): string {
	return /^https?:/i.test(u) ? u : ''
}

/** compareNames orders names case-insensitively (todayCompareNames). */
export function compareNames(a: string, b: string): number {
	const x = a.toLowerCase(), y = b.toLowerCase()
	return x < y ? -1 : x > y ? 1 : a < b ? -1 : a > b ? 1 : 0
}

/** clock12 formats minutes like "6am" or "9:30pm". */
export function clock12(mins: number): string {
	const h = Math.floor(mins / 60) % 24, m = mins % 60
	const h12 = h % 12 === 0 ? 12 : h % 12
	const suf = h < 12 ? 'am' : 'pm'
	return m === 0 ? h12 + suf : h12 + ':' + String(m).padStart(2, '0') + suf
}

/** nowLabel formats minutes like "1:15 PM" (the show/hide past sessions label). */
export function nowLabel(mins: number): string {
	return clock12(mins).toUpperCase().replace(/(AM|PM)$/, ' $1')
}

/** hourLabel formats the hour of a start time like "9 AM" (todayHourLabel). */
export function hourLabel(start: number): string {
	const h = Math.min(Math.floor(start / 60), 23)
	const h12 = h % 12 === 0 ? 12 : h % 12
	return h12 + (h < 12 ? ' AM' : ' PM')
}

/** duration formats minutes like "15h", "14.5h", or "14h45m" (todayDuration). */
export function duration(mins: number): string {
	if (mins <= 0) return '0h'
	if (mins % 30 === 0) return mins / 60 + 'h'
	const h = Math.floor(mins / 60), m = mins % 60
	return h > 0 ? h + 'h' + m + 'm' : m + 'm'
}

/** mergedMinutes totals the union of the intervals. */
export function mergedMinutes(iv: [number, number][]): number {
	if (!iv.length) return 0
	const s = [...iv].sort((a, b) => a[0] - b[0] || a[1] - b[1])
	let [cs, ce] = s[0]!
	let total = 0
	for (const [a, b] of s.slice(1)) {
		if (a <= ce) ce = Math.max(ce, b)
		else {
			total += ce - cs
			cs = a
			ce = b
		}
	}
	return total + ce - cs
}

/** count formats a count with a singular or plural noun. */
export function count(n: number, one: string, many: string): string {
	return n === 1 ? '1 ' + one : n + ' ' + many
}

/** ottawaNow returns the current date (YYYY-MM-DD) and minutes from midnight in Ottawa. */
export function ottawaNow(): {date: string; mins: number} {
	const parts = new Intl.DateTimeFormat('en-CA', {
		timeZone: 'America/Toronto', year: 'numeric', month: '2-digit', day: '2-digit',
		hour: '2-digit', minute: '2-digit', hourCycle: 'h23',
	}).formatToParts(new Date())
	const get = (t: string) => parts.find((p) => p.type === t)?.value || '0'
	return {
		date: get('year') + '-' + get('month') + '-' + get('day'),
		mins: (Number(get('hour')) % 24) * 60 + Number(get('minute')),
	}
}
