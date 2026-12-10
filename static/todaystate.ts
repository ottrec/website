'use strict'
import {compareNames, type TodayData} from './todaydata'
import {quickTokens, type QuickToken} from './quickfilter'

// /today filter and view state, kept in f-* URL query params (parsed and
// written the same way by templates/todayview.go, which renders the selected
// day with the filters it can apply):
//
//	f-q       quick search text
//	f-cat     category name (older links: comma-separated names, see parseState)
//	f-xact    activity hidden within the category (repeated)
//	f-more    1: list every activity in the category
//	f-day     YYYY-MM-DD within the week, or "all"
//	f-view    loc: by location (default chronological)
//	f-sort    soonest, alpha (by location; default by area)
//	f-area    comma-separated areas (sectors)
//	f-starred 1: the starred area
//	f-fac     comma-separated facility slugs to show
//	f-xfac    comma-separated facility slugs to hide
//	f-when    morning, afternoon, evening (read only, sets f-from and f-to)
//	f-from    HH:MM, sessions ending after
//	f-to      HH:MM, sessions starting before
//	f-past    1: show sessions that already ended today
//	f-expand  comma-separated expanded bars: wc, squash
//	f-v, f-t  format version and dataset date (written, not read)
//
// The subtype tray and special bar buttons submit a GET form with the state
// as hidden inputs plus one of these (read once, never written; see
// applyToggle):
//
//	f-toggle-xact      activity to hide or show
//	f-toggle-xact-all  1: hide every activity, or show all if any is hidden
//	f-toggle-more      1: toggle f-more
//	f-toggle-expand    wc, squash: toggle in f-expand
//
// f-q is truncated to Q_MAX code points, and only its first Q_TOKENS tokens
// are matched. f-xact keeps the category's activity names only, f-fac and
// f-xfac known facility slugs only.

/** Time of day presets as from/to bounds in minutes (todayWhenPresets in templates/todayview.go). */
export const WHEN_PRESETS: Record<string, {from: number | null; to: number | null}> = {
	morning: {from: null, to: 720},
	afternoon: {from: 720, to: 1020},
	evening: {from: 1020, to: null},
}

/** whenPreset returns the name of the preset matching the state's bounds, or ''. */
export function whenPreset(st: State): string {
	for (const [k, p] of Object.entries(WHEN_PRESETS)) if (p.from === st.from && p.to === st.to) return k
	return ''
}

export interface State {
	day: number | 'all'
	cat: number // -1 for all
	xact: Set<string>
	more: boolean
	q: string
	areas: Set<string>
	starred: boolean
	fac: Set<string>
	xfac: Set<string>
	from: number | null
	to: number | null
	view: 'chrono' | 'loc'
	sort: '' | 'soonest' | 'alpha'
	past: boolean
	expand: Set<string>
}

/** Q_MAX bounds the quick search text (code points). */
export const Q_MAX = 100
/** Q_TOKENS bounds the quick search tokens matched. */
export const Q_TOKENS = 8

/** capQuery trims the quick search text and truncates it to Q_MAX code points. */
export function capQuery(v: string): string {
	v = v.trim()
	const cps = [...v]
	return cps.length > Q_MAX ? cps.slice(0, Q_MAX).join('').trim() : v
}

/** queryTokens returns the first Q_TOKENS tokens of the quick search. */
export function queryTokens(q: string): QuickToken[] {
	return quickTokens(q).slice(0, Q_TOKENS)
}

const catActs = new WeakMap<TodayData, Map<number, {name: string; total: number}[]>>()

/** catActivities returns the activities in a category over the week, most frequent first. */
export function catActivities(data: TodayData, cat: number): {name: string; total: number}[] {
	let byCat = catActs.get(data)
	if (!byCat) catActs.set(data, byCat = new Map())
	let list = byCat.get(cat)
	if (!list) {
		const m = new Map<string, number>()
		for (const s of data.all) if (s.cats & (1 << cat)) m.set(s.act, (m.get(s.act) || 0) + 1)
		list = [...m].map(([name, total]) => ({name, total})).sort((a, b) => b.total - a.total || compareNames(a.name, b.name))
		byCat.set(cat, list)
	}
	return list
}

export function defaultState(): State {
	return {
		day: 0, cat: -1, xact: new Set(), more: false, q: '', areas: new Set(), starred: false,
		fac: new Set(), xfac: new Set(), from: null, to: null,
		view: 'chrono', sort: '', past: false, expand: new Set(),
	}
}

export function cloneState(st: State): State {
	return {
		...st,
		xact: new Set(st.xact), areas: new Set(st.areas), fac: new Set(st.fac),
		xfac: new Set(st.xfac), expand: new Set(st.expand),
	}
}

/** parseClock parses HH:MM into minutes. */
export function parseClock(v: string): number | null {
	const m = /^(\d{1,2}):(\d{2})$/.exec(v)
	if (!m) return null
	const h = Number(m[1]), mm = Number(m[2])
	return h <= 23 && mm <= 59 ? h * 60 + mm : null
}

/** formatClock formats minutes as HH:MM. */
export function formatClock(mins: number): string {
	return String(Math.floor(mins / 60)).padStart(2, '0') + ':' + String(mins % 60).padStart(2, '0')
}

function splitList(v: string | null): string[] {
	const out = new Set<string>()
	for (const s of (v || '').split(',')) if (s.trim()) out.add(s.trim())
	return [...out]
}

/**
 * parseState reads the state from query params. Unknown values are dropped.
 * f-cat used to be a multi-select (sessions in any of the categories); a
 * list maps to the single category covering most of those sessions.
 */
export function parseState(params: URLSearchParams, data: TodayData): State {
	const st = defaultState()
	const day = params.get('f-day')
	if (day === 'all') st.day = 'all'
	else if (day) {
		const i = data.days.findIndex((d) => d.date === day)
		if (i >= 0) st.day = i
	}
	const cats = splitList(params.get('f-cat')).map((n) => data.cats.indexOf(n)).filter((i) => i >= 0)
	if (cats.length === 1) st.cat = cats[0]!
	else if (cats.length > 1) {
		const union = cats.reduce((m, c) => m | (1 << c), 0)
		const counts = new Map<number, number>()
		for (const s of data.all)
			if (s.cats & union)
				for (const c of cats)
					if (s.cats & (1 << c)) counts.set(c, (counts.get(c) || 0) + 1)
		st.cat = cats[0]!
		for (const c of cats) {
			const n = counts.get(c) || 0, best = counts.get(st.cat) || 0
			if (n > best || (n === best && c < st.cat)) st.cat = c
		}
	}
	if (st.cat >= 0) {
		const subs = new Set(catActivities(data, st.cat).map((x) => x.name))
		for (const a of params.getAll('f-xact')) if (subs.has(a.trim())) st.xact.add(a.trim())
		st.more = params.get('f-more') === '1'
	}
	st.q = capQuery(params.get('f-q') || '')
	for (const a of splitList(params.get('f-area'))) if (data.sectors.includes(a)) st.areas.add(a)
	st.starred = params.get('f-starred') === '1'
	const slugs = new Set(data.facs.map((f) => f.slug))
	for (const s of splitList(params.get('f-fac'))) if (slugs.has(s)) st.fac.add(s)
	for (const s of splitList(params.get('f-xfac'))) if (slugs.has(s)) st.xfac.add(s)
	st.from = parseClock(params.get('f-from') || '')
	st.to = parseClock(params.get('f-to') || '')
	const when = params.get('f-when') || ''
	if (Object.prototype.hasOwnProperty.call(WHEN_PRESETS, when) && st.from === null && st.to === null) ({from: st.from, to: st.to} = WHEN_PRESETS[when]!)
	if (params.get('f-view') === 'loc') st.view = 'loc'
	const sort = params.get('f-sort')
	if (sort === 'soonest' || sort === 'alpha') st.sort = sort
	st.past = params.get('f-past') === '1'
	for (const e of splitList(params.get('f-expand'))) if (e === 'wc' || e === 'squash') st.expand.add(e)
	for (const k of ['f-toggle-xact', 'f-toggle-xact-all', 'f-toggle-more', 'f-toggle-expand']) {
		const v = params.get(k)
		if (v !== null) applyToggle(st, data, k, v)
	}
	return st
}

/**
 * applyToggle applies a tray or special bar button's f-toggle-* param
 * (templates/todayview.go parseTodayState).
 */
export function applyToggle(st: State, data: TodayData, name: string, value: string) {
	if (name === 'f-toggle-expand') {
		if ((value === 'wc' || value === 'squash') && !st.expand.delete(value)) st.expand.add(value)
		return
	}
	if (st.cat < 0) return
	if (name === 'f-toggle-xact') {
		const a = value.trim()
		if (catActivities(data, st.cat).some((x) => x.name === a) && !st.xact.delete(a)) st.xact.add(a)
	} else if (name === 'f-toggle-xact-all' && value === '1') {
		const none = st.xact.size === 0
		st.xact.clear()
		if (none) for (const x of catActivities(data, st.cat)) st.xact.add(x.name)
	} else if (name === 'f-toggle-more' && value === '1') {
		st.more = !st.more
	}
}

/** stateParams returns the query params for the state (todayState.params, without the non-filter ones). */
export function stateParams(st: State, data: TodayData): [string, string][] {
	const parts: [string, string][] = []
	const add = (k: string, v: string) => parts.push([k, v])
	if (st.q) add('f-q', st.q)
	if (st.cat >= 0) {
		add('f-cat', data.cats[st.cat]!)
		for (const a of st.xact) add('f-xact', a)
		if (st.more) add('f-more', '1')
	}
	if (st.day === 'all') add('f-day', 'all')
	else if (st.day > 0 && st.day < data.days.length) add('f-day', data.days[st.day]!.date)
	if (st.view !== 'chrono') add('f-view', st.view)
	if (st.sort) add('f-sort', st.sort)
	if (st.areas.size) add('f-area', [...st.areas].join(','))
	if (st.starred) add('f-starred', '1')
	if (st.fac.size) add('f-fac', [...st.fac].join(','))
	if (st.xfac.size) add('f-xfac', [...st.xfac].join(','))
	if (st.from !== null) add('f-from', formatClock(st.from))
	if (st.to !== null) add('f-to', formatClock(st.to))
	if (st.past) add('f-past', '1')
	if (st.expand.size) add('f-expand', [...st.expand].join(','))
	return parts
}

/** stateQuery returns the query string for the state (todayState.href). */
export function stateQuery(st: State, data: TodayData): string {
	return stateParams(st, data).map(([k, v]) => {
		// the same escaping as the server's (url.QueryEscape, then , and : kept)
		const e = encodeURIComponent(v).replace(/[!'()*]/g, (c) => '%' + c.charCodeAt(0).toString(16).toUpperCase())
		return k + '=' + e.replace(/%20/g, '+').replace(/%2C/gi, ',').replace(/%3A/gi, ':')
	}).join('&')
}

/** stateHref returns the /today URL for the state, or for a modified copy. */
export function stateHref(st: State, data: TodayData, mod?: (st: State) => void): string {
	let s = st
	if (mod) {
		s = cloneState(st)
		mod(s)
	}
	const q = stateQuery(s, data)
	return '/today' + (q ? '?' + q : '')
}
