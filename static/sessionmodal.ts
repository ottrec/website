'use strict'
import {createModal, type Modal} from './modal'
import {F, httpURL} from './todaydata'

// Session details modal, shared by /today and the activity pages' today
// lists. It shows the session's status (from the indicator flags) and the
// verbatim City of Ottawa text behind it, fetched from the /api/changes,
// /api/reservations, and /api/errors fragments, with links to the official
// page and the facility schedule.
//
//	import {openSessionModal, openFacilityNoticesModal} from './sessionmodal'
//	openFacilityNoticesModal({facility, group?: {key, title}, kicker?, onHide?})
//	openSessionModal({date: 'Wednesday, December 9', time: '6–8am', activity: 'lane swim',
//		facility: {slug, name, region, sector, address, src}, group: {key, title},
//		qual: 'Sep 8, 2026 to Dec 20, 2026', flags: s.flags, onHide: () => hide(slug),
//		next: {href: '/today?f-fac=…&f-cat=Swimming&f-day=all', label: 'Next 7 days at this pool'}})
//
// flags are the F bits from todaydata.ts (templates/todayview.go todayFlags).
// The "Full schedule" link opens the facility modal (facilitymodal.ts) for
// the session's schedule group. Styles: .sessmodal in today.css.

export interface ModalFacility {
	slug: string
	name: string
	region?: string
	sector?: string
	address?: string
	src?: string
}

export interface SessionDetails {
	date: string // "Wednesday, December 9"
	time: string
	oldTime?: string
	activity: string
	facility: ModalFacility
	group: {key: string; title?: string}
	qual?: string
	flags: number
	/** shows a "Hide <facility>" action calling this */
	onHide?: () => void
	/** a footer link to the facility's upcoming sessions (label without the arrow) */
	next?: {href: string; label: string} | undefined
}

export interface FacilityNotices {
	facility: ModalFacility
	/** limits the schedule changes to one schedule group (key "" = facility notices only) */
	group?: {key: string; title?: string}
	/** keys of the schedule groups to show the posted changes of, in place of group's */
	groups?: string[]
	/** replaces the default kicker (e.g. the dates of a posted change) */
	kicker?: string
	onHide?: () => void
}

let modal: Modal | null = null
let token = 0

function esc(s: string): string {
	return s.replace(/[&<>"']/g, (c) => c === '&' ? '&amp;' : c === '<' ? '&lt;' : c === '>' ? '&gt;' : c === '"' ? '&quot;' : '&#39;')
}

function getModal(): Modal {
	if (!modal) {
		modal = createModal('sessmodal', 'Session details')
		modal.content.addEventListener('click', (ev) => {
			const a = (ev.target as HTMLElement).closest<HTMLAnchorElement>('a[data-sm-facility]')
			if (!a || ev.button !== 0 || ev.ctrlKey || ev.metaKey || ev.shiftKey || ev.altKey) return
			const open = (window as unknown as {ottrecFacilityModal?: (slug: string, group?: string) => void}).ottrecFacilityModal
			if (!open) return
			ev.preventDefault()
			modal!.close()
			open(a.dataset['smFacility']!, a.dataset['smGroup'] || undefined)
		})
	}
	return modal
}

async function fragment(url: string): Promise<DocumentFragment> {
	const resp = await fetch(url)
	if (!resp.ok) throw new Error('status ' + resp.status)
	const t = document.createElement('template')
	t.innerHTML = await resp.text()
	return t.content
}

function statusPills(f: number, src: string): string {
	const pill = (cls: string, label: string) => `<span class="sm-pill ${cls}">${label}</span>`
	const out: string[] = []
	if (f & F.ADDED) out.push(pill('sm-ok', f & F.ADDED_UNCERTAIN
		? 'May have been added based on posted special hours or schedule changes'
		: 'Added based on posted special hours or schedule changes'))
	if (f & F.TIME_CHANGED) out.push(pill('sm-ok', 'Time changed based on posted special hours or schedule changes'))
	const holiday = f & F.SEE_SCHEDULE
		? 'Separate holiday or special event schedule posted'
		: f & F.HOLIDAY ? 'May be affected by holiday or special event schedules' : ''
	if (holiday) out.push(src
		? `<a class="sm-pill sm-err" href="${esc(src)}" target="_blank" rel="noopener">${holiday} ↗</a>`
		: pill('sm-err', holiday))
	if (f & F.CANCELLED) out.push(pill('sm-err', 'Marked as cancelled in posted schedule changes'))
	else if (f & F.SCOPE_CANCELLED) out.push(pill('sm-err', 'May be affected by posted special hours or schedule changes'))
	else if (f & F.CHANGES) out.push(pill('sm-warn', 'Schedule changes posted for this facility'))
	else if (f & F.NOTICE) out.push(pill('sm-muted sm-info', 'Notice posted for this facility'))
	else if (f & F.OTHER_CHANGES) out.push(pill('sm-muted sm-info', 'Schedule changes posted for other dates'))
	return out.length ? `<div class="sm-status">${out.join('')}</div>` : ''
}

function subLine(parts: (string | undefined)[]): string {
	const s = parts.filter(Boolean).map((p) => esc(p!)).join(' · ')
	return s ? `<p class="sm-sub">${s}</p>` : ''
}

function footHTML(fac: ModalFacility, groupKey: string, groupTitle: string, hide: boolean, next?: {href: string; label: string}): string {
	let h = '<div class="sm-foot"><div class="sm-links">'
	const src = httpURL(fac.src || '')
	if (src) h += `<a class="sm-src" href="${esc(src)}" target="_blank" rel="noopener">Facility website ↗</a>`
	h += `<a href="/schedules/facility/${esc(fac.slug)}" data-sm-facility="${esc(fac.slug)}" data-sm-group="${esc(groupKey)}">` +
		(groupTitle ? `Full schedule (${esc(groupTitle)})` : 'Full facility schedule') + '</a>'
	h += '</div>'
	if (hide) h += `<button type="button" class="sm-hide">Hide ${esc(fac.name)}</button>`
	if (next) h += `<a class="sm-next" href="${esc(next.href)}">${esc(next.label)} →</a>`
	return h + '</div>'
}

function open(html: string, label: string, onHide: (() => void) | undefined): {m: Modal; t: number} {
	const m = getModal()
	const t = ++token
	m.dialog.setAttribute('aria-label', label)
	m.content.innerHTML = `<div class="sm">${html}</div>`
	m.content.querySelector('.sm-hide')?.addEventListener('click', () => {
		m.close()
		onHide?.()
	})
	m.open()
	m.content.scrollTop = 0
	return {m, t}
}

const loading = '<p class="sm-loading">Loading…</p>'
const failed = '<p class="sm-empty">Couldn’t load the details. Check the official facility page.</p>'

/** openSessionModal shows a session's status and the posted text behind it. */
export function openSessionModal(d: SessionDetails): void {
	const fac = d.facility
	const f = d.flags
	let kicker = d.date + ' · ' + d.time
	if (d.oldTime) kicker += ' (was ' + d.oldTime + ')'
	if (f & F.FIXED) kicker += ' · special date'
	const resv = f & (F.RESV_REQ | F.RESV_MAYBE)
	let h = `<p class="sm-kicker">${esc(kicker)}</p>`
	h += `<h2 class="sm-title">${esc(d.activity)} <span class="sm-at">·</span> ${esc(fac.name)}</h2>`
	h += subLine([fac.region, fac.sector, fac.address, d.qual])
	h += statusPills(f, httpURL(fac.src || ''))
	if (resv) h += `<section class="sm-box sm-resv"><h3 class="sm-box-head ${f & F.RESV_REQ ? 'sm-resv-req' : 'sm-resv-maybe'}">${f & F.RESV_REQ ? 'Reservation required' : 'May require a reservation'}</h3><div class="sm-resv-body">${loading}</div></section>`
	h += `<section class="sm-verbatim"><div class="sm-verbatim-body">${loading}</div></section>`
	if (f & F.INCOMPLETE) h += `<section class="sm-box sm-errors"><h3 class="sm-box-head sm-errors-head">Some facility data couldn’t be parsed automatically</h3><div class="sm-errors-body">${loading}</div></section>`
	h += footHTML(fac, d.group.key, d.group.title || '', !!d.onHide, d.next)
	const {m, t} = open(h, d.activity + ', ' + fac.name, d.onHide)

	const q = 'facility=' + encodeURIComponent(fac.slug) + '&group=' + encodeURIComponent(d.group.key)
	fill(m, t, '.sm-verbatim-body', '/api/changes?' + q, (frag) => {
		const boxes = [...frag.querySelectorAll('.dm-box')]
		return boxes.length ? boxes : [...frag.querySelectorAll('.dm-empty')]
	})
	if (resv) fill(m, t, '.sm-resv-body', '/api/reservations?' + q, (frag) => [...frag.querySelectorAll('.dm-links, .dm-empty')])
	if (f & F.INCOMPLETE) fill(m, t, '.sm-errors-body', '/api/errors?facility=' + encodeURIComponent(fac.slug), (frag) => [...frag.querySelectorAll('.dm-errors, .dm-empty')])
}

/**
 * openFacilityNoticesModal shows everything posted for a facility (all
 * schedule groups, or only n.group's) and its data errors.
 */
export function openFacilityNoticesModal(n: FacilityNotices): void {
	const fac = n.facility
	let h = `<p class="sm-kicker">${esc(n.kicker || 'Facility notices and posted changes')}</p>`
	h += `<h2 class="sm-title">${esc(fac.name)}</h2>`
	h += subLine([fac.region, fac.sector, fac.address])
	h += `<section class="sm-verbatim"><div class="sm-verbatim-body">${loading}</div></section>`
	h += `<section class="sm-box sm-errors" hidden><h3 class="sm-box-head sm-errors-head">Some facility data couldn’t be parsed automatically</h3><div class="sm-errors-body"></div></section>`
	h += footHTML(fac, n.group?.key || '', n.group?.title || '', !!n.onHide)
	const {m, t} = open(h, fac.name, n.onHide)
	const slug = encodeURIComponent(fac.slug)
	const keys = n.groups ?? (n.group ? [n.group.key] : null)
	const scope = keys ? keys.map((k) => '&group=' + encodeURIComponent(k)).join('') : '&all=1'
	fill(m, t, '.sm-verbatim-body', '/api/changes?facility=' + slug + scope, (frag) => {
		const boxes = [...frag.querySelectorAll('.dm-box')]
		return boxes.length ? boxes : [...frag.querySelectorAll('.dm-empty')]
	})
	fill(m, t, '.sm-errors-body', '/api/errors?facility=' + slug, (frag) => {
		const errs = [...frag.querySelectorAll('.dm-errors')]
		if (errs.length) m.content.querySelector<HTMLElement>('.sm-errors')!.hidden = false
		return errs
	})
}

async function fill(m: Modal, t: number, sel: string, url: string, pick: (frag: DocumentFragment) => Element[]) {
	let nodes: Element[] | null = null
	try {
		nodes = pick(await fragment(url))
	} catch {
		// shown as a failure below
	}
	if (t !== token) return
	const el = m.content.querySelector<HTMLElement>(sel)
	if (!el) return
	if (nodes) el.replaceChildren(...nodes)
	else el.innerHTML = failed
}
