'use strict'
import {icon} from './icons'
import starFilled from './icons/star-filled.svg'
import {F, httpURL, type Day, type Indicator, type Session} from './todaydata'

// HTML builders for the /today feed. The chronological row, hour group, tray,
// and empty state markup mirrors templates/today.templ (todayRow,
// todayChronoDay, todayTrayChips) so the client's first render matches the
// server-rendered page. Keep them in sync (templates/todayparity_test.go
// compares the two).

/** esc escapes text for HTML text and attribute values. */
export function esc(s: string): string {
	return s.replace(/[&<>"']/g, (c) => c === '&' ? '&amp;' : c === '<' ? '&lt;' : c === '>' ? '&gt;' : c === '"' ? '&quot;' : '&#39;')
}

/** facilityHref is a facility's schedule page. */
export function facilityHref(slug: string): string {
	return '/schedules/facility/' + slug
}

function pillHTML(ind: Indicator, fhref: string, src: string): string {
	if (ind.external && src)
		return `<a class="ind ${ind.cls}" href="${esc(src)}" target="_blank" rel="noopener" title="${esc(ind.title)}">${esc(ind.label)} ↗</a>`
	if (ind.external)
		return `<span class="ind ${ind.cls}" title="${esc(ind.title)}">${esc(ind.label)}</span>`
	return `<a class="ind ${ind.cls}" href="${esc(fhref)}" title="${esc(ind.title)}">${esc(ind.label)}</a>`
}

/** starHTML is the facility star toggle (templates facStar; starred.ts wires it). */
export function starHTML(slug: string): string {
	return `<button type="button" class="fac-star" data-fac-star="${esc(slug)}" aria-pressed="false" aria-label="Star facility" hidden></button>`
}

export interface RowOptions {
	advanced: boolean // show the qualifier, the official page link, and Hide
	now: boolean      // in progress
	past: boolean     // already ended
}

/** rowHTML renders a chronological session row (todayRow). */
export function rowHTML(s: Session, o: RowOptions): string {
	const f = s.flags
	const {primary, secondary} = s
	const fhref = facilityHref(s.fac.slug)
	const src = httpURL(s.fac.src)
	let cls = 'cr'
	if (s.tone) cls += ' cr-' + s.tone
	if (f & F.CANCELLED) cls += ' cr-cancel'
	if (o.past) cls += ' cr-past'
	// focusable to open the details with Enter; the server-rendered rows don't
	// need it (they're replaced on load and do nothing without JS)
	let h = `<div class="${cls}" data-s="${s.day}.${s.idx}" tabindex="0">`
	h += `<div class="cr-when"><span class="cr-time">${esc(s.time)}</span>`
	if (s.oldTime) h += `<s class="cr-old">${esc(s.oldTime)}</s>`
	h += '</div><div class="cr-main"><div class="cr-line">'
	h += `<span class="cr-act">${esc(s.act)}</span>`
	if (f & F.FIXED) h += '<span class="cr-fixed">· special date</span>'
	if (o.now) h += '<span class="ind ind-now">Now</span>'
	for (const ind of primary) h += pillHTML(ind, fhref, src)
	h += '</div><div class="cr-meta">'
	h += `<a class="cr-fac" href="${esc(fhref)}">${esc(s.fac.name)}</a>` + starHTML(s.fac.slug)
	if (s.fac.region) h += `<span>· ${esc(s.fac.region)}</span>`
	if (o.advanced && s.qual) h += `<span class="cr-qual">· ${esc(s.qual)}</span>`
	if (f & F.OTHER_CHANGES) h += `<a class="cr-other" href="${esc(fhref)}">(schedule changes for other dates)</a>`
	h += '</div></div>'
	if (secondary.length || o.advanced) {
		h += '<div class="cr-side">'
		for (const ind of secondary) h += pillHTML(ind, fhref, src)
		if (o.advanced) {
			if (src) h += `<a class="cr-src" href="${esc(src)}" target="_blank" rel="noopener">Ottawa.ca ↗</a>`
			h += '<button type="button" class="cr-hide" data-hide>Hide</button>'
		}
		h += '</div>'
	}
	return h + '</div>'
}

export interface FeedOptions {
	advanced: boolean
	isNow: (s: Session) => boolean
	isPast: (s: Session) => boolean
}

function hoursHTML(sessions: Session[], o: FeedOptions): string {
	let h = ''
	let label = ''
	for (const s of sessions) {
		const l = hourLabelOf(s)
		if (l !== label) {
			if (label) h += '</div></section>'
			label = l
			h += `<section class="hr"><h3 class="hr-label">${l}</h3><div class="hr-rows">`
		}
		h += rowHTML(s, {advanced: o.advanced, now: o.isNow(s), past: o.isPast(s)})
	}
	if (label) h += '</div></section>'
	return h
}

function hourLabelOf(s: Session): string {
	const h = Math.min(Math.floor(s.start / 60), 23)
	return (h % 12 === 0 ? 12 : h % 12) + (h < 12 ? ' AM' : ' PM')
}

/** chronoHTML renders one day in the chronological view (todayChronoDay). */
export function chronoHTML(day: Day, sessions: Session[], o: FeedOptions): string {
	return `<div class="chrono"><h2 class="visually-hidden">${esc(day.weekday + ', ' + day.month)}</h2>${hoursHTML(sessions, o)}</div>`
}

/** chronoDaysHTML renders several days in the chronological view, each under a heading. */
export function chronoDaysHTML(days: {day: Day; sessions: Session[]}[], o: FeedOptions): string {
	let h = '<div class="chrono-days">'
	for (const {day, sessions} of days) {
		if (!sessions.length) continue
		h += `<section class="chrono-day"><h2 class="chrono-day-head">${esc(day.weekday + ', ' + day.month)} <span class="chrono-day-n">· ${sessions.length}</span></h2>`
		h += `<div class="chrono">${hoursHTML(sessions, o)}</div></section>`
	}
	return h + '</div>'
}

/**
 * stateInputsHTML renders query params as the hidden inputs of the tray and
 * special bar forms (todayStateInputs).
 */
export function stateInputsHTML(params: [string, string][]): string {
	return params.map(([k, v]) => `<input type="hidden" name="${esc(k)}" value="${esc(v)}">`).join('')
}

export interface TrayChip {
	name: string
	count: number
	excluded: boolean
}

export interface Tray {
	toggle: string
	excluding: boolean
	chips: TrayChip[]
	more: string
	fewer: boolean
}

/**
 * trayHTML renders the subtype exclusion chips (todayTrayChips): submit
 * buttons with f-toggle-* params, inside the #sub-tray form.
 */
export function trayHTML(t: Tray): string {
	let h = '<div class="chip-row sub-chips" id="sub-chips">'
	h += `<button type="submit" class="sub-toggle${t.excluding ? ' active' : ''}" name="f-toggle-xact-all" value="1" data-sub-toggle>${esc(t.toggle)}</button>`
	for (const c of t.chips) {
		let cls = 'sub-chip'
		if (c.excluded) cls += ' off'
		if (c.count === 0 && !c.excluded) cls += ' zero'
		h += `<button type="submit" class="${cls}" name="f-toggle-xact" value="${esc(c.name)}" data-sub="${esc(c.name)}" aria-pressed="${!c.excluded}"><span class="sub-check" aria-hidden="true"></span><span class="sub-name">${esc(c.name)}</span><span class="sub-count">${c.count}</span></button>`
	}
	if (t.more) h += `<button type="submit" class="sub-more" name="f-toggle-more" value="1" data-sub-more>${esc(t.more)}</button>`
	if (t.fewer) h += '<button type="submit" class="sub-fewer" name="f-toggle-more" value="1" data-sub-fewer>Show fewer</button>'
	return h + '</div>'
}

export interface Empty {
	message: string
	allCats: string
	allCatsHref: string
	past: string // show past sessions button label
	next: string
	nextHref: string
	resetHref: string
}

/** emptyHTML renders the empty state (todayChronoDay). */
export function emptyHTML(e: Empty): string {
	let h = `<div class="feed-empty"><p>${esc(e.message)}</p><div class="feed-empty-actions">`
	if (e.allCats) h += `<a class="btn btn-primary" href="${esc(e.allCatsHref)}" data-act="allcats">${esc(e.allCats)}</a>`
	if (e.past) h += `<button type="button" class="btn btn-subtle" data-act="past">${esc(e.past)}</button>`
	if (e.next) h += `<a href="${esc(e.nextHref)}" data-act="next">${esc(e.next)}</a>`
	h += `<a href="${esc(e.resetHref)}" data-act="reset">Reset filters</a>`
	return h + '</div></div>'
}

/** starredHeadHTML is the starred group heading in the by location view. */
export function starredHeadHTML(): string {
	return `<h2 class="fb-group">${icon(starFilled, 'fb-group-star')}Starred</h2>`
}
