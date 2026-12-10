'use strict'
import {createPopover, type Popover} from './popover'
import {quickMatch, type QuickToken} from './quickfilter'
import {openSessionModal, openFacilityNoticesModal} from './sessionmodal'
import {
	F, decodeTodayData, searchTarget, compareNames, clock12, nowLabel, duration,
	mergedMinutes, count, ottawaNow, dateParts, httpURL, type Session, type Facility,
} from './todaydata'
import {
	parseState, stateQuery, stateParams, stateHref, cloneState, parseClock, formatClock, capQuery,
	queryTokens, catActivities, applyToggle, type State, type When,
} from './todaystate'
import {
	esc, facilityHref, chronoHTML, chronoDaysHTML, trayHTML, emptyHTML, starHTML,
	starredHeadHTML, stateInputsHTML, type Tray, type Empty,
} from './todayrender'
import {icon} from './icons'
import starFilled from './icons/star-filled.svg'
import clockIcon from './icons/clock.svg'

// The /today feed. The server renders the selected day (chronological, with
// the filters it can apply) and embeds the whole week as a JSON island; this
// script takes over from there: it renders every view and filter from the
// island, keeps the state in the URL, and opens the details modals. The first
// render reproduces the server's markup for the same state.

const data = decodeTodayData('today-data')
const advanced = document.body.classList.contains('today-advanced')

let st: State = parseState(new URLSearchParams(location.search), data)
if (advanced) {
	// the query replaces the simple filters
	const a = parseState(new URLSearchParams(), data)
	a.day = st.day
	a.xfac = st.xfac
	a.view = st.view
	a.sort = st.sort
	a.past = st.past
	st = a
}
if (st.starred && ottrecStarred.count() === 0) st.starred = false

// non-filter params kept in the URL and links (advanced search, noenrich)
const basePairs: [string, string][] = [...new URLSearchParams(location.search)].filter(([k]) => !k.startsWith('f-'))
const baseParams = new URLSearchParams(basePairs).toString()

function href(mod?: (s: State) => void): string {
	const h = stateHref(st, data, mod)
	if (!baseParams) return h
	return h.includes('?') ? h.replace('?', '?' + baseParams + '&') : h + '?' + baseParams
}

// transient view state (not in the URL)
const expandedFacs = new Set<number>()
let facSearch = ''
let facScope = true

// live Ottawa time; the ended and in-progress sessions are only marked while
// the island's first day is the current day in Ottawa (a page restored from
// the cache on a later day shows the stale banner instead)
let now = ottawaNow()
const loadedAt = Date.now()
const STALE_MS = 6 * 60 * 60 * 1000
let liveDay = data.days[0]?.date === now.date ? 0 : -1

function isPast(s: Session): boolean {
	return s.day === liveDay && s.end <= now.mins
}
function isNow(s: Session): boolean {
	return s.day === liveDay && s.start <= now.mins && s.end > now.mins && !(s.flags & F.CANCELLED)
}

// matching (templates/todayview.go todayMatcher, plus the parts that need the
// browser: ended sessions and the starred area)

const IGN = {FACS: 1, AREA: 2, CAT: 4, SUBACT: 8, SPECIAL: 16, TIME: 32, Q: 64, PAST: 128} as const

let qTokens: QuickToken[] = []
let qTokensFor = ''
let specialMask = 0

function specialEligible(key: 'wc' | 'squash'): boolean {
	if (advanced || st.cat >= 0) return false
	const q = st.q.toLowerCase()
	if (key === 'wc') return !q || !/weight|cardio|fitness|gym/.test(q)
	return !q || !/squash|court/.test(q)
}

function prepare() {
	if (qTokensFor !== st.q) {
		qTokens = queryTokens(st.q)
		qTokensFor = st.q
	}
	specialMask = 0
	if (specialEligible('wc') && !st.expand.has('wc')) specialMask |= F.WEIGHT_CARDIO
	if (specialEligible('squash') && !st.expand.has('squash')) specialMask |= F.SQUASH
}

function matches(s: Session, ign = 0): boolean {
	if (!(ign & IGN.PAST) && !st.past && isPast(s)) return false
	if (!(ign & IGN.FACS)) {
		if (st.xfac.has(s.fac.slug)) return false
		if (st.fac.size && !st.fac.has(s.fac.slug)) return false
	}
	if (!(ign & IGN.AREA) && (st.areas.size || st.starred)) {
		const inArea = st.areas.has(s.fac.sector)
		const inStar = st.starred && ottrecStarred.has(s.fac.slug)
		if (!inArea && !inStar) return false
	}
	if (!(ign & IGN.CAT) && st.cat >= 0) {
		if (!(s.cats & (1 << st.cat))) return false
		if (!(ign & IGN.SUBACT) && st.xact.has(s.act)) return false
	}
	if (!(ign & (IGN.SPECIAL | IGN.CAT)) && specialMask && s.flags & specialMask) return false
	if (!(ign & IGN.TIME)) {
		if (st.from !== null || st.to !== null) {
			if (st.from !== null && s.end <= st.from) return false
			if (st.to !== null && s.start >= st.to) return false
		} else if (st.when === 'morning') {
			if (s.start >= 720) return false
		} else if (st.when === 'afternoon') {
			if (s.start < 720 || s.start >= 1020) return false
		} else if (st.when === 'evening') {
			if (s.start < 1020) return false
		}
	}
	if (!(ign & IGN.Q) && qTokens.length && !quickMatch(searchTarget(s), qTokens)) return false
	return true
}

// activity names in each category, by frequency over the week
function subactsOf(cat: number): {name: string; total: number}[] {
	return catActivities(data, cat)
}

const presentCats = data.all.reduce((m, s) => m | s.cats, 0)

// elements

const $ = <T extends HTMLElement = HTMLElement>(id: string) => document.getElementById(id) as T | null
const feedEl = $('feed')!
const tabsEl = $('day-tabs')!
const summaryEl = $('result-summary')!
const toolsEl = $('feed-tools')!
const sortEl = $<HTMLSelectElement>('loc-sort')!
const viewLocBtn = $('view-loc')!
const viewChronoBtn = $('view-chrono')!
const pastBar = $('past-bar')!
const pastBtn = $('past-btn')!
const barsEl = $('special-bars')!
const tipEl = $('today-tip')!
const staleEl = $('stale-banner')!
const noticesEl = $('today-notices')
// the posted changes section is server-rendered for the initial filters
const noticesKey = () => stateHref(st, data, (s) => { s.view = 'chrono'; s.sort = '' })
const noticesFor = noticesKey()
const catPillsEl = $('cat-pills')
const trayEl = $('sub-tray')
const activePillsEl = $('active-pills')
const searchEl = $<HTMLInputElement>('search-input')
const advLink = $<HTMLAnchorElement>('advanced-link')

// rendering

let urlTimer = 0
function writeURL() {
	clearTimeout(urlTimer)
	urlTimer = setTimeout(() => {
		let q = stateQuery(st, data)
		if (q) q += '&f-v=2&f-t=' + data.updated
		if (baseParams) q = q ? baseParams + '&' + q : baseParams
		const url = location.pathname + (q ? '?' + q : '') + location.hash
		if (url !== location.pathname + location.search + location.hash) history.replaceState(history.state, '', url)
	}, 250)
}

// focusKey identifies a focused element inside a re-rendered container, so
// focus can be restored to its replacement
function focusKey(root: HTMLElement): string | null {
	const el = document.activeElement
	if (!(el instanceof HTMLElement) || !root.contains(el)) return null
	for (const a of ['data-cat', 'data-sub', 'data-day', 'data-special', 'data-s', 'data-act']) {
		const v = el.getAttribute(a)
		if (v !== null) return `[${a}="${CSS.escape(v)}"]` + (el.matches('[data-hide]') ? ' [data-hide]' : '')
	}
	for (const a of ['data-sub-toggle', 'data-sub-more', 'data-sub-fewer']) if (el.hasAttribute(a)) return `[${a}]`
	return null
}
function rerender(root: HTMLElement, html: string) {
	const key = focusKey(root)
	// horizontally scrolled chip rows keep their position
	const scroll = [...root.querySelectorAll<HTMLElement>('.chip-row')].map((r) => r.scrollLeft)
	root.innerHTML = html
	const rows = root.querySelectorAll<HTMLElement>('.chip-row')
	if (rows.length === scroll.length) rows.forEach((r, i) => r.scrollLeft = scroll[i]!)
	if (key) (root.querySelector<HTMLElement>(key) ?? root.querySelector<HTMLElement>('[data-sub-toggle]'))?.focus({preventScroll: true})
}

// the hidden inputs of the tray and special bar forms
function stateInputs(): string {
	return stateInputsHTML([...basePairs, ...stateParams(st, data)])
}

function render() {
	prepare()
	now = ottawaNow()
	liveDay = data.days[0]?.date === now.date ? 0 : -1
	timeSig = timeSignature()

	const byDay = data.days.map((d) => d.sessions.filter((s) => matches(s)))
	const dayIdx = st.day === 'all' ? -1 : st.day
	const active = dayIdx < 0 ? byDay.flat() : byDay[dayIdx]!
	pastCount = liveDay < 0 ? 0 : data.days[liveDay]!.sessions.filter((s) => isPast(s) && matches(s, IGN.PAST)).length

	if (!advanced) {
		renderCats()
		renderTray()
		renderWhereLabel()
		renderWhenLabel()
		renderActivePills()
		renderAdvancedLink()
	}
	renderTip()
	renderTabs(byDay)
	summaryEl.textContent = count(active.length, 'session', 'sessions') + ' · ' +
		count(new Set(active.map((s) => s.fac.idx)).size, 'location', 'locations')
	sortEl.hidden = st.view !== 'loc'
	sortEl.value = st.sort
	viewLocBtn.setAttribute('aria-pressed', String(st.view === 'loc'))
	viewChronoBtn.setAttribute('aria-pressed', String(st.view === 'chrono'))

	// show/hide ended sessions
	const nl = nowLabel(now.mins)
	const showPastBar = (dayIdx === liveDay || dayIdx < 0) && liveDay >= 0 && pastCount > 0 &&
		!(active.length === 0 && dayIdx === liveDay && !st.past)
	pastBar.hidden = !showPastBar
	renderPastLabel()

	const collapsed = renderBars()

	clockInFeed = false
	if (active.length === 0) {
		const e = emptyState(byDay, collapsed, pastCount, nl)
		clockInFeed = !!e.past
		rerender(feedEl, emptyHTML(e))
	} else if (st.view === 'loc') {
		rerender(feedEl, locationHTML(active, dayIdx))
	} else {
		const o = {advanced, isNow, isPast}
		rerender(feedEl, dayIdx < 0
			? chronoDaysHTML(data.days.map((day, i) => ({day, sessions: byDay[i]!})), o)
			: chronoHTML(data.days[dayIdx]!, active, o))
	}
	if (noticesEl) noticesEl.hidden = noticesKey() !== noticesFor
	ottrecStarred.sync()
	requestAnimationFrame(syncChipScroll)
	syncStale()
	writeURL()
}

// the past sessions button label (with the current time)
let pastCount = 0
function renderPastLabel() {
	if (!pastBar.hidden)
		pastBtn.innerHTML = icon(clockIcon) + `<span>${st.past ? 'Hide' : 'Show'} sessions before ${nowLabel(now.mins)}</span><span class="panel-btn-n">(${pastCount})</span>`
}

// timeSignature changes when a minute passing changes the rendered feed: a
// session starting or ending, a new day, or the page going stale
let timeSig = ''
let clockInFeed = false // the feed shows the current time (the ended sessions empty state)
function timeSignature(): string {
	const n = ottawaNow()
	let ended = 0, started = 0
	if (data.days[0]?.date === n.date) {
		for (const s of data.days[0].sessions) {
			if (s.end <= n.mins) ended++
			if (s.start <= n.mins) started++
		}
	}
	return `${n.date} ${ended} ${started} ${Date.now() - loadedAt > STALE_MS}`
}

// tick re-renders when time changed the feed, otherwise only updates the
// current time in the past sessions button
function tick() {
	if (timeSignature() !== timeSig || clockInFeed) {
		render()
		return
	}
	now = ottawaNow()
	renderPastLabel()
}

function renderCats() {
	if (!catPillsEl) return
	let h = ''
	const link = (label: string, i: number, on: boolean) => {
		const to = href((s) => {
			s.cat = on ? -1 : i
			s.xact.clear()
			s.more = false
		})
		h += `<a class="pill cat-pill${on ? ' active' : ''}" href="${esc(to)}"${on ? ' aria-current="true"' : ''} data-cat="${esc(label)}">${esc(label)}</a>`
	}
	link('All', -1, st.cat < 0)
	data.cats.forEach((name, i) => {
		if (presentCats & (1 << i) || st.cat === i) link(name, i, st.cat === i)
	})
	rerender(catPillsEl, h)
}

function buildTray(): Tray | null {
	if (st.cat < 0) return null
	const list = subactsOf(st.cat)
	if (list.length <= 1) return null
	const live = new Map<string, number>()
	for (const s of data.all) if (matches(s, IGN.SUBACT | IGN.PAST)) live.set(s.act, (live.get(s.act) || 0) + 1)
	const excluded = list.filter((x) => st.xact.has(x.name)).length
	const CAP = 14
	let shown = list
	if (!st.more && list.length > CAP + 1) {
		shown = list.slice(0, CAP)
		for (const x of list.slice(CAP)) {
			let notable = st.xact.has(x.name)
			if (excluded > list.length / 2) notable = !notable
			if (notable) shown.push(x)
		}
	}
	const rem = list.length - shown.length
	return {
		toggle: excluded === 0 ? 'Hide all' : excluded === list.length ? 'Show all' : `Show all · ${excluded} hidden`,
		excluding: excluded > 0,
		chips: shown.map((x) => ({name: x.name, count: live.get(x.name) || 0, excluded: st.xact.has(x.name)})),
		more: rem > 0 ? `+ ${rem} more` : '',
		fewer: st.more && list.length > CAP + 1,
	}
}

function renderTray() {
	if (!trayEl) return
	const t = buildTray()
	trayEl.hidden = !t
	rerender(trayEl, t ? stateInputs() + trayHTML(t) : '')
}

function renderTabs(byDay: Session[][]) {
	const key = focusKey(tabsEl)
	let h = ''
	data.days.forEach((d, i) => {
		const on = st.day === i
		// "Today" only while the first day is the current day
		const wd = i === 0 && liveDay !== 0 ? dateParts(d.date).shortWd : d.shortWd
		h += `<a class="day-tab${on ? ' active' : ''}${!on && !byDay[i]!.length ? ' dim' : ''}" role="tab" id="day-tab-${i}" aria-controls="feed" aria-selected="${on}" href="${esc(href((s) => { s.day = i }))}" data-day="${i}" tabindex="${on ? 0 : -1}"><span class="dt-wd">${esc(wd)}</span><span class="dt-date">${esc(d.shortDate)}</span></a>`
	})
	const on = st.day === 'all'
	h += `<a class="day-tab day-tab-all${on ? ' active' : ''}" role="tab" id="day-tab-all" aria-controls="feed" aria-selected="${on}" href="${esc(href((s) => { s.day = 'all' }))}" data-day="all" tabindex="${on ? 0 : -1}"><span class="dt-wd">All</span><span class="dt-date">7 days</span></a>`
	tabsEl.innerHTML = h
	feedEl.setAttribute('aria-labelledby', 'day-tab-' + st.day)
	if (key) tabsEl.querySelector<HTMLElement>(key)?.focus({preventScroll: true})
}

function renderBars(): boolean {
	const pool = st.day === 'all' ? data.all : data.days[st.day]!.sessions
	let h = ''
	let collapsed = false
	for (const [key, bit, label] of [['wc', F.WEIGHT_CARDIO, 'weight & cardio rooms'], ['squash', F.SQUASH, 'squash courts']] as const) {
		if (!specialEligible(key)) continue
		const list = pool.filter((s) => s.flags & bit && matches(s, IGN.SPECIAL))
		if (!list.length) continue
		const byFac = new Map<number, {fac: Facility; days: Map<number, [number, number][]>; min: number; max: number}>()
		for (const s of list) {
			let r = byFac.get(s.fac.idx)
			if (!r) byFac.set(s.fac.idx, r = {fac: s.fac, days: new Map(), min: s.start, max: s.end})
			let iv = r.days.get(s.day)
			if (!iv) r.days.set(s.day, iv = [])
			iv.push([s.start, s.end])
			r.min = Math.min(r.min, s.start)
			r.max = Math.max(r.max, s.end)
		}
		const parts = [...byFac.values()].sort((a, b) => compareNames(a.fac.name, b.fac.name)).map((r) => {
			let mins = 0
			for (const iv of r.days.values()) mins += mergedMinutes(iv)
			return `${r.fac.name} (${duration(mins)}, ${clock12(r.min)}–${clock12(r.max)})`
		})
		let meta = count(byFac.size, 'location', 'locations')
		if (list.length !== byFac.size) meta += ' · ' + count(list.length, 'session', 'sessions')
		const expanded = st.expand.has(key)
		if (!expanded) collapsed = true
		h += `<button type="submit" class="special-bar${expanded ? ' expanded' : ''}" name="f-toggle-expand" value="${key}" data-special="${key}" aria-expanded="${expanded}">` +
			`<span class="sb-title">${expanded ? 'Hide' : 'Show'} ${label} <span class="sb-meta">(${esc(meta)})</span></span>` +
			(expanded ? '' : `<span class="sb-list">${esc(parts.join(', '))}</span>`) + '</button>'
	}
	barsEl.hidden = !h
	rerender(barsEl, h ? stateInputs() + h : '')
	return collapsed
}

function emptyState(byDay: Session[][], collapsed: boolean, pastCount: number, nl: string): Empty {
	const dayIdx = st.day === 'all' ? -1 : st.day
	const onlyPast = dayIdx >= 0 && dayIdx === liveDay && !st.past && pastCount > 0
	const e: Empty = {message: '', allCats: '', allCatsHref: '', past: '', next: '', nextHref: '', resetHref: ''}
	if (collapsed) e.message = 'Only collapsed weight & cardio / squash court sessions match these filters. Expand above to view them.'
	else if (onlyPast) e.message = `All ${pastCount} matching sessions today ended before ${nl}.`
	else e.message = 'No sessions match these filters' + (dayIdx >= 0 ? ' on ' + data.days[dayIdx]!.weekday : '') + '.'
	if (st.cat >= 0 && st.q && !advanced) {
		const pool = dayIdx < 0 ? data.all : data.days[dayIdx]!.sessions
		let n = pool.filter((s) => matches(s, IGN.CAT)).length
		let week = false
		if (!n && dayIdx >= 0) {
			n = data.all.filter((s) => matches(s, IGN.CAT)).length
			week = n > 0
		}
		if (n) {
			e.allCats = `Search "${st.q}" across All activities${week ? ' (7 days)' : ''} (${n})`
			e.allCatsHref = href((s) => {
				s.cat = -1
				s.xact.clear()
				s.more = false
				if (week) s.day = 'all'
			})
		}
	}
	if (onlyPast) e.past = `Show sessions before ${nl} (${pastCount})`
	if (dayIdx >= 0) {
		const next = byDay.findIndex((l, i) => i > dayIdx && l.length > 0)
		if (next >= 0) {
			const d = data.days[next]!
			e.next = `Skip to ${d.weekday}, ${d.shortDate} (${byDay[next]!.length}) →`
			e.nextHref = href((s) => { s.day = next })
		}
	}
	e.resetHref = href((s) => {
		const keep = {day: s.day, view: s.view, sort: s.sort}
		Object.assign(s, parseState(new URLSearchParams(), data), keep)
	})
	return e
}

// by location view

interface FacEntry {
	fac: Facility
	sessions: Session[]
	quals: Set<string>
	notice: boolean
	other: boolean
	incomplete: boolean
	soonest: number
}

function chipIcons(f: number): string {
	const ic = (cls: string, title: string) => `<span class="ci ${cls}" title="${esc(title)}"></span>`
	let h = ''
	if (f & F.ADDED) h += ic('ci-ok', f & F.ADDED_UNCERTAIN ? 'This session may have been added based on posted special hours or schedule changes.' : 'This session was added based on posted special hours or schedule changes.')
	if (f & F.TIME_CHANGED) h += ic('ci-ok', 'The time for this session was changed based on posted special hours or schedule changes.')
	if (f & F.SEE_SCHEDULE) h += ic('ci-err', 'A separate holiday or special event schedule is posted for this facility and may affect this time.')
	else if (f & F.HOLIDAY) h += ic('ci-err', 'This time may be affected by holiday or special event schedules.')
	if (f & F.CANCELLED) h += ic('ci-err', 'This session is marked as cancelled in the posted schedule changes.')
	else if (f & F.SCOPE_CANCELLED) h += ic('ci-err', 'This session may be affected by posted special hours or schedule changes.')
	else if (f & F.CHANGES) h += ic('ci-warn', 'There are schedule changes posted for this facility.')
	if (f & F.RESV_REQ) h += ic('ci-resv', 'This activity requires a reservation.')
	else if (f & F.RESV_MAYBE) h += ic('ci-maybe', 'This activity may require a reservation.')
	return h
}

function chipTone(f: number): string {
	if (f & (F.CANCELLED | F.SCOPE_CANCELLED | F.SEE_SCHEDULE | F.HOLIDAY)) return ' chip-err'
	if (f & F.CHANGES) return ' chip-warn'
	if (f & (F.ADDED | F.TIME_CHANGED)) return ' chip-ok'
	return ''
}

function chipHTML(s: Session, showQual: boolean, omitAct: boolean, hideAct: boolean): string {
	const f = s.flags
	const nowOn = isNow(s)
	const icons = chipIcons(f)
	let cls = 'chip' + chipTone(f)
	if (isPast(s)) cls += ' chip-past'
	if (omitAct) cls += ' chip-dense'
	if (f & F.CANCELLED) cls += ' chip-cancel'
	let h = `<button type="button" class="${cls}" data-s="${s.day}.${s.idx}"${nowOn ? ' title="Happening now"' : ''}>`
	h += `<span class="chip-top"><span class="chip-time">${nowOn ? '<span class="now-dot" aria-label="Now"></span>' : ''}${esc(s.time)}</span>`
	if (icons) h += `<span class="chip-icons">${icons}</span>`
	h += '</span>'
	if (s.oldTime) h += `<s class="chip-old">${esc(s.oldTime)}</s>`
	const act = !(omitAct || hideAct)
	if (act || f & F.FIXED) h += `<span class="chip-act">${act ? esc(s.act) : ''}${f & F.FIXED ? `<span class="chip-fixed">${act ? ' · ' : ''}special date</span>` : ''}</span>`
	if (showQual && s.qual) h += `<span class="chip-qual">${esc(s.qual)}</span>`
	return h + '</button>'
}

function locationHTML(active: Session[], dayIdx: number): string {
	const byFac = new Map<number, FacEntry>()
	for (const s of active) {
		let e = byFac.get(s.fac.idx)
		if (!e) byFac.set(s.fac.idx, e = {fac: s.fac, sessions: [], quals: new Set(), notice: false, other: false, incomplete: false, soonest: s.day * 10000 + s.start})
		e.sessions.push(s)
		e.quals.add(s.qual)
		if (s.flags & F.NOTICE) e.notice = true
		if (s.flags & F.OTHER_CHANGES) e.other = true
		if (s.flags & F.INCOMPLETE) e.incomplete = true
	}
	const hideAct = st.cat >= 0 && subactsOf(st.cat).filter((x) => !st.xact.has(x.name)).length === 1

	const block = (e: FacEntry): string => {
		const fi = e.fac.idx
		const expanded = advanced || expandedFacs.has(fi)
		const uniformQual = e.quals.size === 1 ? [...e.quals][0]! : ''
		const chipQual = e.quals.size > 1
		let badges = ''
		if (e.notice) badges += '<button type="button" class="ind ind-muted ind-info fb-badge" data-fac-notice title="A notice is posted for this facility. Click to read the posted text.">Facility notice</button>'
		else if (e.other) badges += '<button type="button" class="fb-other" data-fac-notice title="Schedule changes are posted for other dates outside this window. Click to read.">(changes for other dates)</button>'
		if (e.incomplete) badges += '<button type="button" class="ind ind-muted fb-badge" data-fac-notice title="Some data for this facility could not be processed, so the times listed here may be incomplete.">May be incomplete</button>'

		let body = ''
		if (dayIdx >= 0) {
			const acts = new Map<string, {name: string; list: Session[]; quals: Set<string>}>()
			for (const s of e.sessions) {
				let g = acts.get(s.act)
				if (!g) acts.set(s.act, g = {name: s.act, list: [], quals: new Set()})
				g.list.push(s)
				g.quals.add(s.qual)
			}
			if (e.sessions.length > 10 && acts.size >= 2) {
				const groups = [...acts.values()]
				const CAP = 8
				const shown = expanded ? groups : groups.slice(0, CAP)
				const rem = groups.length - shown.length
				body = '<div class="fb-acts">'
				for (const g of shown) {
					const gq = chipQual && g.quals.size === 1 ? [...g.quals][0]! : ''
					body += `<div class="fb-act"><div class="fb-act-name"><span>${esc(g.name)}</span>${gq ? `<span class="fb-act-qual">${esc(gq)}</span>` : ''}</div>` +
						`<div class="fb-chips">${g.list.map((s) => chipHTML(s, chipQual && !gq, true, false)).join('')}</div></div>`
				}
				body += '</div>'
				if (rem > 0) body += `<button type="button" class="panel-btn fb-more" data-expand-fac>+ ${rem} more ${rem === 1 ? 'activity' : 'activities'}</button>`
				if (expanded && !advanced && groups.length > CAP) body += '<button type="button" class="fb-fewer" data-collapse-fac>Show fewer activities</button>'
			} else {
				const cap = expanded ? e.sessions.length : 10
				const rem = e.sessions.length - Math.min(cap, e.sessions.length)
				body = '<div class="fb-chips">' + e.sessions.slice(0, cap).map((s) => chipHTML(s, chipQual, false, hideAct)).join('')
				if (rem > 0) body += `<button type="button" class="chip chip-more" data-expand-fac>+ ${rem} more</button>`
				if (expanded && !advanced && e.sessions.length > 10) body += '<button type="button" class="fb-fewer" data-collapse-fac>Show fewer</button>'
				body += '</div>'
			}
		} else {
			const days = new Map<number, Session[]>()
			for (const s of e.sessions) {
				let l = days.get(s.day)
				if (!l) days.set(s.day, l = [])
				l.push(s)
			}
			const keys = [...days.keys()]
			const all = expanded || e.sessions.length <= 12
			const shown = all ? keys : keys.slice(0, 3)
			body = '<div class="fb-days">'
			for (const di of shown) {
				const d = data.days[di]!
				const ds = days.get(di)!
				const cap = expanded ? ds.length : 8
				const rem = ds.length - Math.min(cap, ds.length)
				body += `<div class="fb-day"><div class="fb-day-name${di === liveDay ? ' today' : ''}">${esc(d.shortWd)} <span>${esc(d.shortDate.split(' ')[1]!)}</span></div>` +
					`<div class="fb-chips">${ds.slice(0, cap).map((s) => chipHTML(s, chipQual, false, hideAct)).join('')}` +
					(rem > 0 ? `<button type="button" class="chip chip-more" data-expand-fac>+ ${rem} more</button>` : '') + '</div></div>'
			}
			const remDays = keys.length - shown.length
			if (remDays > 0) body += `<button type="button" class="fb-more-days" data-expand-fac>+ ${remDays} more ${remDays === 1 ? 'day' : 'days'} (${e.sessions.length} sessions total)</button>`
			if (expanded && !advanced && keys.length > 3 && e.sessions.length > 12) body += '<button type="button" class="fb-fewer" data-collapse-fac>Collapse days</button>'
			body += '</div>'
		}

		let h = `<article class="fb" data-f="${fi}"><div class="fb-head"><div class="fb-title">`
		h += `<h3 class="fb-name"><a class="fb-link" href="${esc(facilityHref(e.fac.slug))}">${esc(e.fac.name)}</a></h3>`
		if (e.fac.region) h += `<span class="fb-region">${esc(e.fac.region)}</span>`
		if (uniformQual) h += `<span class="fb-qual">${e.fac.region ? '· ' : ''}${esc(uniformQual)}</span>`
		h += badges + '</div><div class="fb-actions">'
		const src = httpURL(e.fac.src)
		if (advanced && src) h += `<a class="cr-src" href="${esc(src)}" target="_blank" rel="noopener">Ottawa.ca ↗</a>`
		h += starHTML(e.fac.slug) + `<button type="button" class="fb-hide" data-hide title="Hide all sessions from ${esc(e.fac.name)}">Hide</button>`
		return h + '</div></div>' + body + '</article>'
	}

	const entries = [...byFac.values()]
	const starred = entries.filter((e) => ottrecStarred.has(e.fac.slug)).sort((a, b) => compareNames(a.fac.name, b.fac.name))
	const rest = entries.filter((e) => !ottrecStarred.has(e.fac.slug))
	const group = (head: string, items: FacEntry[]) =>
		`<section class="fb-section">${head}<div class="fb-list">${items.map(block).join('')}</div></section>`
	let h = '<div class="locations">'
	if (starred.length) h += group(starredHeadHTML(), starred)
	if (!st.sort) {
		for (const sec of data.sectors) {
			const items = rest.filter((e) => e.fac.sector === sec).sort((a, b) => compareNames(a.fac.name, b.fac.name))
			if (items.length) h += group(`<h2 class="fb-group">${esc(sec)} <span>(${items.length})</span></h2>`, items)
		}
	} else {
		if (st.sort === 'soonest') rest.sort((a, b) => a.soonest - b.soonest || compareNames(a.fac.name, b.fac.name))
		else rest.sort((a, b) => compareNames(a.fac.name, b.fac.name))
		if (rest.length) h += group('', rest)
	}
	return h + '</div>'
}

// shelf: category tip, where/when labels, active pills, advanced search link

function renderTip() {
	if (advanced) return
	const slug = st.cat >= 0 ? data.catSlugs[st.cat] : ''
	tipEl.hidden = !slug
	tipEl.innerHTML = slug
		? `<a href="/schedules/${esc(slug)}">See the <span>${esc(data.cats[st.cat]!)} activity page</span> for locations and cancellations at a glance →</a>`
		: ''
}

function facBySlug(slug: string): Facility | undefined {
	return data.facs.find((f) => f.slug === slug)
}

function renderWhereLabel() {
	const label = $('where-label')
	const btn = $('where-btn')
	if (!label || !btn) return
	const parts: string[] = []
	if (st.fac.size === 1) {
		const name = facBySlug([...st.fac][0]!)?.name || ''
		parts.push(name.length > 22 ? name.slice(0, 21) + '…' : name)
	} else if (st.fac.size > 1) parts.push(st.fac.size + ' locations')
	else if (st.areas.size || st.starred) parts.push([...(st.starred ? ['Starred'] : []), ...st.areas].join(', '))
	if (st.xfac.size) parts.push(st.xfac.size + ' hidden')
	label.textContent = parts.join(' · ') || 'Anywhere'
	btn.classList.toggle('active', parts.length > 0)
}

function renderWhenLabel() {
	const label = $('when-label')
	const btn = $('when-btn')
	if (!label || !btn) return
	const custom = st.from !== null || st.to !== null
	label.textContent = custom
		? st.from !== null && st.to !== null ? `${clock12(st.from)} – ${clock12(st.to)}` : st.from !== null ? `After ${clock12(st.from)}` : `Before ${clock12(st.to!)}`
		: st.when ? st.when[0]!.toUpperCase() + st.when.slice(1) : 'Any time'
	btn.classList.toggle('active', custom || !!st.when)
}

function renderActivePills() {
	if (!activePillsEl) return
	let h = ''
	if (st.starred) h += `<button type="button" class="pill active" data-rm-star>${icon(starFilled)} Starred ×</button>`
	for (const a of st.areas) h += `<button type="button" class="pill active" data-rm-area="${esc(a)}">Area: ${esc(a)} ×</button>`
	for (const slug of st.fac) h += `<button type="button" class="pill active" data-rm-fac="${esc(slug)}">Only: ${esc(facBySlug(slug)?.name || slug)} ×</button>`
	for (const slug of st.xfac) h += `<button type="button" class="pill" data-rm-xfac="${esc(slug)}">Hidden: <s>${esc(facBySlug(slug)?.name || slug)}</s> · Show</button>`
	if ((st.starred ? 1 : 0) + st.areas.size + st.fac.size + st.xfac.size > 1) h += '<button type="button" class="link-btn" data-rm-all>Reset where</button>'
	activePillsEl.hidden = !h
	activePillsEl.innerHTML = h
}

// advancedQuery translates the simple filters into a starting ottrecql query
function advancedQuery(): string {
	const str = (s: string) => '"' + s.replace(/["\\]/g, '\\$&') + '"'
	const parts: string[] = []
	const terms = st.cat >= 0 ? data.catTerms[st.cat] : null
	if (terms) parts.push(`activity(${terms.map(str).join(', ')})`)
	if (st.cat >= 0 && st.xact.size) parts.push(`not activity(${[...st.xact].map(str).join(', ')})`)
	if (st.fac.size) parts.push(`facility(${[...st.fac].map((s) => str(facBySlug(s)?.name || s)).join(', ')})`)
	for (const slug of st.xfac) {
		const f = facBySlug(slug)
		if (f) parts.push(`not facility(${str(f.name)})`)
	}
	const range = (a: number, b: number) => `time(${formatClock(a)}-${formatClock(b)})`
	if (st.from !== null || st.to !== null) parts.push(range(st.from ?? 0, st.to ?? 1439))
	else if (st.when === 'morning') parts.push(range(0, 720))
	else if (st.when === 'afternoon') parts.push(range(720, 1020))
	else if (st.when === 'evening') parts.push(range(1020, 1439))
	return parts.join(' and ')
}

function renderAdvancedLink() {
	if (!advLink) return
	const q = advancedQuery()
	advLink.href = '/today?advanced=1' + (q ? '&q=' + encodeURIComponent(q) : '')
}

// where / when popovers

const popovers: Popover[] = []

// whereFocusKey identifies the focused control in the Where panel's area
// chips and location list, so focus can move to its re-rendered replacement
// (a row's Hide and Show buttons count as the same control)
function whereFocusKey(): string | null {
	const el = document.activeElement
	if (!(el instanceof HTMLElement) || !$('where-panel')!.contains(el)) return null
	for (const a of ['data-area', 'data-inc', 'data-quickhide', 'data-unhide']) {
		const v = el.getAttribute(a)
		if (v === null) continue
		const q = CSS.escape(v)
		return a === 'data-quickhide' || a === 'data-unhide' ? `[data-quickhide="${q}"], [data-unhide="${q}"]` : `[${a}="${q}"]`
	}
	return null
}

function renderWherePanel() {
	const panel = $('where-panel')!
	const key = whereFocusKey()
	renderWhereLists()
	// keep focus in the open panel when the focused control was replaced
	if (!panel.hidden && (key || document.activeElement === document.body) && !panel.contains(document.activeElement))
		(key && panel.querySelector<HTMLElement>(key) || panel).focus({preventScroll: true})
}

function renderWhereLists() {
	const areasEl = $('where-areas')!
	let h = ''
	if (ottrecStarred.count() > 0)
		h += `<button type="button" class="area-chip area-star${st.starred ? ' active' : ''}" data-area="*" aria-pressed="${st.starred}" title="Starred locations (${ottrecStarred.count()})" aria-label="Starred locations">${icon(starFilled)}</button>`
	for (const sec of data.sectors) {
		const on = st.areas.has(sec)
		h += `<button type="button" class="area-chip${on ? ' active' : ''}" data-area="${esc(sec)}" aria-pressed="${on}">${esc(sec)}</button>`
	}
	areasEl.innerHTML = h

	const counts = new Map<number, number>()
	for (const s of data.all)
		if (matches(s, IGN.FACS | IGN.AREA | IGN.Q | IGN.TIME | IGN.PAST)) counts.set(s.fac.idx, (counts.get(s.fac.idx) || 0) + 1)
	const scoped = st.cat >= 0
	const scopeEl = $('fac-scope')!
	scopeEl.hidden = !scoped
	if (scoped) {
		const name = data.cats[st.cat] === 'Other' ? 'other activities' : data.cats[st.cat]!.toLowerCase()
		$('fac-scope-text')!.textContent = `Only offering ${name} this week`
		$<HTMLInputElement>('fac-scope-toggle')!.checked = facScope
	}
	const q = facSearch.trim().toLowerCase()
	const keep = (f: Facility) => {
		if (scoped && facScope && !counts.has(f.idx) && !st.fac.has(f.slug) && !st.xfac.has(f.slug)) return false
		return !q || `${f.name} ${f.region} ${f.sector}`.toLowerCase().includes(q)
	}
	const rows = (list: Facility[]) => list.map((f) => {
		const inc = st.fac.has(f.slug), hid = st.xfac.has(f.slug), star = ottrecStarred.has(f.slug)
		return `<div class="wp-row"><label class="wp-row-main"><input type="checkbox" data-inc="${esc(f.slug)}"${inc ? ' checked' : ''}/>` +
			`<span class="wp-row-text"><span class="wp-row-name${hid ? ' hidden-fac' : ''}">${star ? icon(starFilled, 'wp-star') : ''}${esc(f.name)}</span>` +
			`<span class="wp-row-meta">${esc(f.region || f.sector)} · ${counts.get(f.idx) || 0}/wk</span></span></label>` +
			(hid ? `<button type="button" class="wp-unhide" data-unhide="${esc(f.slug)}">Hidden · Show</button>`
				: `<button type="button" class="wp-hide" data-quickhide="${esc(f.slug)}" title="Exclude this location">Hide</button>`) + '</div>'
	}).join('')
	const shown = new Set<number>()
	let list = ''
	if (ottrecStarred.count() > 0 && ((!st.areas.size && !st.starred) || st.starred || q)) {
		const facs = data.facs.filter((f) => ottrecStarred.has(f.slug) && keep(f)).sort((a, b) => compareNames(a.name, b.name))
		if (facs.length) {
			for (const f of facs) shown.add(f.idx)
			list += `<div class="wp-group"><div class="wp-group-head">${icon(starFilled)} Starred</div>${rows(facs)}</div>`
		}
	}
	for (const sec of data.sectors) {
		if ((st.areas.size || st.starred) && !st.areas.has(sec) && !q) continue
		const facs = data.facs.filter((f) => f.sector === sec && keep(f)).sort((a, b) => compareNames(a.name, b.name))
		if (!facs.length) continue
		for (const f of facs) shown.add(f.idx)
		list += `<div class="wp-group"><div class="wp-group-head">${esc(sec)}</div>${rows(facs)}</div>`
	}
	$('fac-count')!.textContent = `${shown.size} of ${data.facs.length}`
	$('fac-list')!.innerHTML = list || '<div class="wp-empty"><p>No matching locations.</p><p>Only facilities with sessions this week are listed.' +
		(scoped && facScope ? ' Try unchecking the box above to see all active locations.' : '') + '</p></div>'
}

function renderWhenPanel() {
	const custom = st.from !== null || st.to !== null
	for (const b of document.querySelectorAll<HTMLElement>('#when-presets [data-when]')) {
		const on = !custom && st.when === b.dataset['when']
		b.classList.toggle('active', on)
		b.setAttribute('aria-pressed', String(on))
	}
	$('when-clear')!.hidden = !custom
	$<HTMLInputElement>('when-from')!.value = st.from !== null ? formatClock(st.from) : ''
	$<HTMLInputElement>('when-to')!.value = st.to !== null ? formatClock(st.to) : ''
}

function setupFilters() {
	const whereAnchor = $('where-anchor'), whenAnchor = $('when-anchor')
	if (whereAnchor) {
		whereAnchor.hidden = false
		popovers.push(createPopover($('where-btn')!, $('where-panel')!, {
			onChange(open) {
				if (!open) return
				renderWherePanel()
				if (!matchMedia('(max-width: 639px)').matches) $('fac-search')!.focus()
			},
		}))
		const panel = $('where-panel')!
		panel.addEventListener('click', (ev) => {
			const t = ev.target as HTMLElement
			const area = t.closest<HTMLElement>('[data-area]')
			if (area) {
				const a = area.dataset['area']!
				if (a === '*') st.starred = !st.starred
				else if (!st.areas.delete(a)) st.areas.add(a)
			} else if (t.closest('#where-reset')) {
				st.areas.clear()
				st.starred = false
				st.fac.clear()
				st.xfac.clear()
				facSearch = ''
				$<HTMLInputElement>('fac-search')!.value = ''
			} else if (t.closest('[data-unhide]')) {
				st.xfac.delete(t.closest<HTMLElement>('[data-unhide]')!.dataset['unhide']!)
			} else if (t.closest('[data-quickhide]')) {
				const slug = t.closest<HTMLElement>('[data-quickhide]')!.dataset['quickhide']!
				st.fac.delete(slug)
				hideFacility(slug)
				renderWherePanel()
				return
			} else return
			render()
			renderWherePanel()
		})
		panel.addEventListener('change', (ev) => {
			const t = ev.target as HTMLInputElement
			if (t.dataset['inc']) {
				const slug = t.dataset['inc']
				if (t.checked) {
					st.fac.add(slug)
					st.xfac.delete(slug)
				} else st.fac.delete(slug)
			} else if (t.id === 'fac-scope-toggle') {
				facScope = t.checked
				renderWherePanel()
				return
			} else return
			render()
			renderWherePanel()
		})
		$('fac-search')!.addEventListener('input', (ev) => {
			facSearch = (ev.target as HTMLInputElement).value
			renderWherePanel()
		})
	}
	if (whenAnchor) {
		whenAnchor.hidden = false
		const p = createPopover($('when-btn')!, $('when-panel')!, {onChange: (open) => open && renderWhenPanel()})
		popovers.push(p)
		$('when-presets')!.addEventListener('click', (ev) => {
			const b = (ev.target as HTMLElement).closest<HTMLElement>('[data-when]')
			if (!b) return
			st.when = b.dataset['when'] as When
			st.from = st.to = null
			render()
			p.close(true)
		})
		const custom = () => {
			st.from = parseClock($<HTMLInputElement>('when-from')!.value)
			st.to = parseClock($<HTMLInputElement>('when-to')!.value)
			if (st.from !== null || st.to !== null) st.when = ''
			render()
			renderWhenPanel()
		}
		$('when-from')!.addEventListener('change', custom)
		$('when-to')!.addEventListener('change', custom)
		$('when-clear')!.addEventListener('click', () => {
			st.from = st.to = null
			render()
			renderWhenPanel()
			// the button hides itself
			$('when-from')!.focus()
		})
	}
	if (searchEl) {
		searchEl.closest('form')!.addEventListener('submit', (ev) => ev.preventDefault())
		searchEl.addEventListener('input', () => {
			st.q = capQuery(searchEl.value)
			render()
		})
	}
	activePillsEl?.addEventListener('click', (ev) => {
		const t = (ev.target as HTMLElement).closest<HTMLElement>('button')
		if (!t) return
		if (t.hasAttribute('data-rm-star')) st.starred = false
		else if (t.dataset['rmArea']) st.areas.delete(t.dataset['rmArea'])
		else if (t.dataset['rmFac']) st.fac.delete(t.dataset['rmFac'])
		else if (t.dataset['rmXfac']) st.xfac.delete(t.dataset['rmXfac'])
		else if (t.hasAttribute('data-rm-all')) {
			st.starred = false
			st.areas.clear()
			st.fac.clear()
			st.xfac.clear()
		} else return
		render()
	})
}

// links handled in place: a plain primary click applies the link's state

function plainClick(ev: MouseEvent): boolean {
	return ev.button === 0 && !ev.ctrlKey && !ev.metaKey && !ev.shiftKey && !ev.altKey
}

function stateFromLink(a: HTMLAnchorElement): State {
	const s = parseState(new URL(a.href).searchParams, data)
	if (advanced) {
		const keep = cloneState(st)
		keep.day = s.day
		keep.xfac = s.xfac
		keep.expand = s.expand
		return keep
	}
	return s
}

function followLink(ev: MouseEvent, a: HTMLAnchorElement, after?: () => void) {
	if (!plainClick(ev)) return
	ev.preventDefault()
	const s = stateFromLink(a)
	// keep the parts the links don't carry over
	s.starred = s.starred && ottrecStarred.count() > 0
	if (s.cat !== st.cat || s.day !== st.day) expandedFacs.clear()
	st = s
	render()
	after?.()
}

catPillsEl?.addEventListener('click', (ev) => {
	const a = (ev.target as HTMLElement).closest<HTMLAnchorElement>('a[data-cat]')
	if (a) followLink(ev, a)
})
// the tray and special bar buttons (without JS they submit their form)
function toggleClick(ev: MouseEvent, root: HTMLElement) {
	const b = (ev.target as HTMLElement).closest<HTMLButtonElement>('button[name^="f-toggle-"]')
	if (!b || !root.contains(b)) return
	ev.preventDefault()
	applyToggle(st, data, b.name, b.value)
	render()
}
trayEl?.addEventListener('click', (ev) => toggleClick(ev, trayEl))
barsEl.addEventListener('click', (ev) => toggleClick(ev, barsEl))
tabsEl.addEventListener('click', (ev) => {
	const a = (ev.target as HTMLElement).closest<HTMLAnchorElement>('a[data-day]')
	if (a) followLink(ev, a)
})
tabsEl.addEventListener('keydown', (ev) => {
	const tabs = [...tabsEl.querySelectorAll<HTMLAnchorElement>('a[data-day]')]
	const i = tabs.findIndex((t) => t.getAttribute('aria-selected') === 'true')
	let next: number
	switch (ev.key) {
		case 'ArrowRight': next = (i + 1) % tabs.length; break
		case 'ArrowLeft': next = (i - 1 + tabs.length) % tabs.length; break
		case 'Home': next = 0; break
		case 'End': next = tabs.length - 1; break
		default: return
	}
	ev.preventDefault()
	const d = tabs[next]!.dataset['day']!
	st.day = d === 'all' ? 'all' : Number(d)
	expandedFacs.clear()
	render()
	tabsEl.querySelector<HTMLElement>(`[data-day="${d}"]`)?.focus()
})

// toolbar

viewLocBtn.addEventListener('click', () => { st.view = 'loc'; render() })
viewChronoBtn.addEventListener('click', () => { st.view = 'chrono'; render() })
sortEl.addEventListener('change', () => { st.sort = sortEl.value as State['sort']; render() })
pastBtn.addEventListener('click', () => { st.past = !st.past; render() })
toolsEl.hidden = false
for (const id of ['legend', 'errors']) {
	const btn = $(id + '-btn'), panel = $(id + '-panel')
	if (btn && panel) popovers.push(createPopover(btn, panel))
}
$('errors-panel')?.addEventListener('click', (ev) => {
	const row = (ev.target as HTMLElement).closest<HTMLAnchorElement>('[data-err-slug]')
	if (!row || !plainClick(ev)) return
	ev.preventDefault()
	const slug = row.dataset['errSlug']!
	popovers.find((p) => p.panel.id === 'errors-panel')?.close(false)
	const f = facBySlug(slug)
	openFacilityNoticesModal({
		facility: f ? modalFacility(f) : {slug, name: row.querySelector('.errors-name')?.textContent || slug},
		onHide: () => hideFacility(slug),
	})
})

// hiding facilities

let toastTimer = 0
function hideFacility(slug: string) {
	st.xfac.add(slug)
	render()
	const toast = $('toast')!
	$('toast-msg')!.textContent = 'Hid ' + (facBySlug(slug)?.name || slug)
	toast.hidden = false
	clearTimeout(toastTimer)
	toastTimer = setTimeout(() => toast.hidden = true, 5000)
	$('toast-undo')!.onclick = () => {
		st.xfac.delete(slug)
		toast.hidden = true
		render()
	}
}

// feed clicks: sessions open the details, facility names the schedule

function sessionAt(el: Element | null): Session | undefined {
	const id = el?.closest<HTMLElement>('[data-s]')?.dataset['s']
	if (!id) return undefined
	const [d, i] = id.split('.').map(Number) as [number, number]
	return data.days[d]?.sessions[i]
}

function modalFacility(f: Facility) {
	return {slug: f.slug, name: f.name, region: f.region, sector: f.sector, address: f.address, src: f.src}
}

function openSession(s: Session) {
	const d = data.days[s.day]!
	openSessionModal({
		date: d.weekday + ', ' + d.month,
		time: s.time,
		oldTime: s.oldTime,
		activity: s.act,
		facility: modalFacility(s.fac),
		group: {key: s.group.key, title: s.group.title},
		qual: s.qual,
		flags: s.flags,
		onHide: () => hideFacility(s.fac.slug),
	})
}

// openFacility opens the facility schedule, limited to the session group
// when the selected category's sessions there are all in one group
function openFacility(f: Facility) {
	let group: string | undefined
	if (st.cat >= 0) {
		const keys = new Set(data.all.filter((s) => s.fac === f && s.cats & (1 << st.cat)).map((s) => s.group.key))
		if (keys.size === 1) group = [...keys][0]
	}
	const open = (window as unknown as {ottrecFacilityModal?: (slug: string, group?: string) => void}).ottrecFacilityModal
	if (open) open(f.slug, group)
	else location.href = facilityHref(f.slug)
}

feedEl.addEventListener('click', (ev) => {
	const t = ev.target as HTMLElement
	const act = t.closest<HTMLElement>('[data-act]')
	if (act) {
		if (act.dataset['act'] === 'past') {
			st.past = true
			render()
		} else if (act instanceof HTMLAnchorElement) followLink(ev, act)
		return
	}
	const fb = t.closest<HTMLElement>('[data-f]')
	const facEl = t.closest<HTMLAnchorElement>('a.cr-fac, a.fb-link')
	if (facEl) {
		if (!plainClick(ev)) return
		ev.preventDefault()
		const f = sessionAt(facEl)?.fac ?? data.facs[Number(fb?.dataset['f'])]
		if (f) openFacility(f)
		return
	}
	if (t.closest('[data-hide]')) {
		const f = sessionAt(t)?.fac ?? data.facs[Number(fb?.dataset['f'])]
		if (f) hideFacility(f.slug)
		return
	}
	if (t.closest('[data-fac-notice]')) {
		const f = data.facs[Number(fb?.dataset['f'])]
		if (f) openFacilityNoticesModal({facility: modalFacility(f), onHide: () => hideFacility(f.slug)})
		return
	}
	if (t.closest('[data-expand-fac]') || t.closest('[data-collapse-fac]')) {
		const fi = Number(fb?.dataset['f'])
		if (t.closest('[data-expand-fac]')) expandedFacs.add(fi)
		else expandedFacs.delete(fi)
		render()
		return
	}
	const link = t.closest<HTMLAnchorElement>('a')
	if (link && (link.target === '_blank' || !plainClick(ev))) return
	const s = sessionAt(t)
	if (!s) return
	ev.preventDefault()
	openSession(s)
})
feedEl.addEventListener('keydown', (ev) => {
	if (ev.key !== 'Enter' && ev.key !== ' ') return
	const t = ev.target as HTMLElement
	if (!t.classList.contains('cr')) return
	ev.preventDefault()
	const s = sessionAt(t)
	if (s) openSession(s)
})

// mobile chip rows: edge chevrons while a row overflows

function syncChipScroll() {
	for (const wrap of document.querySelectorAll<HTMLElement>('.chip-scroll')) {
		const row = wrap.querySelector<HTMLElement>('.chip-row')
		if (!row) continue
		const max = row.scrollWidth - row.clientWidth
		wrap.querySelector<HTMLElement>('.chip-chev-l')!.hidden = max <= 4 || row.scrollLeft <= 4
		wrap.querySelector<HTMLElement>('.chip-chev-r')!.hidden = max <= 4 || row.scrollLeft >= max - 4
	}
}
document.querySelector('.today-shelf')?.addEventListener('scroll', syncChipScroll, {capture: true, passive: true})
document.querySelector('.today-shelf')?.addEventListener('click', (ev) => {
	const chev = (ev.target as HTMLElement).closest<HTMLElement>('.chip-chev')
	if (!chev) return
	chev.parentElement!.querySelector('.chip-row')?.scrollBy({left: chev.classList.contains('chip-chev-l') ? -160 : 160, behavior: 'smooth'})
})
addEventListener('resize', syncChipScroll)

// stale page: a new day in Ottawa or open for more than 6 hours

function syncStale() {
	const rolled = ottawaNow().date !== data.days[0]?.date
	const aged = Date.now() - loadedAt > STALE_MS
	staleEl.hidden = !rolled && !aged
	if (!staleEl.hidden) $('stale-reason')!.textContent = rolled
		? 'Click here to refresh today’s schedule.'
		: 'The schedule data was loaded more than 6 hours ago and may be outdated. Click here to reload.'
}
staleEl.addEventListener('click', () => location.reload())
document.addEventListener('visibilitychange', () => {
	if (!document.hidden) tick()
})

ottrecStarred.onchange(() => {
	if (st.starred && ottrecStarred.count() === 0) st.starred = false
	render()
	if (popovers.some((p) => p.isOpen && p.panel.id === 'where-panel')) renderWherePanel()
})

setupFilters()
render()
// keep "now" and the ended sessions current
setInterval(tick, 60_000)
