'use strict'
import {quickTokens, quickMatch} from './quickfilter'
import {openSessionModal, openFacilityNoticesModal, type ModalFacility} from './sessionmodal'
import {decodeTodayData, searchTarget, ottawaNow, nowLabel, F, type Facility, type Session, type TodayData} from './todaydata'
import {icon} from './icons'
import clockIcon from './icons/clock.svg'
import {fillTimeSelect, setTimeSelect, timeSelectValue} from './timeselect'

// Enhancements for the category landing pages (/schedules/{slug}):
//  - the today card: text and time filters, ended sessions hidden behind a
//    panel button (live Ottawa time), the in-progress "Now" pill, the first
//    rows shown with a "Show N more" panel button, and the session details
//    modal (sessionmodal.ts)
//  - starred facilities first in each area (starred.ts must load first)
//  - the cancellations/notices lists collapsed to their first rows, and their
//    rows opening the posted changes
//  - incomplete-data rows opening the facility's notices and errors
// The page is fully server-rendered; without JS every row shows.

type FacilityModalOpener = (slug: string, group?: string) => void

const facilityModal = () => (window as unknown as {ottrecFacilityModal?: FacilityModalOpener}).ottrecFacilityModal

function plainClick(ev: MouseEvent): boolean {
	return ev.button === 0 && !ev.ctrlKey && !ev.metaKey && !ev.shiftKey && !ev.altKey
}

const dataEl = document.getElementById('activity-today-data')
const data: TodayData | null = dataEl ? decodeTodayData('activity-today-data') : null

function modalFacility(slug: string, name: string): ModalFacility {
	const f = data?.facs.find((f) => f.slug === slug)
	return f
		? {slug: f.slug, name: f.name, region: f.region, sector: f.sector, address: f.address, src: f.src}
		: {slug, name}
}

// --- today card ---

// upcoming sessions shown before the "Show N more" button (the server renders
// every row)
const SHOWN = 12

const rowsEl = document.getElementById('cat-today-rows')
if (data && rowsEl && data.days.length) {
	const day = data.days[0]!
	const q = document.getElementById('cat-today-q') as HTMLInputElement
	const from = document.getElementById('cat-today-from') as HTMLSelectElement
	const to = document.getElementById('cat-today-to') as HTMLSelectElement
	const presets = [...document.querySelectorAll<HTMLElement>('#cat-today-when [data-from], #cat-today-when [data-to]')]
	fillTimeSelect(from)
	fillTimeSelect(to)
	const clear = document.getElementById('cat-today-clear')!
	const countEl = document.getElementById('cat-today-count')!
	const pastBar = document.getElementById('cat-past-bar')!
	const pastBtn = document.getElementById('cat-past-btn')!
	const none = document.getElementById('cat-today-none')!
	const more = document.getElementById('cat-today-more')!
	const card = document.getElementById('sec-today')!

	document.getElementById('cat-today-filters')!.hidden = false
	document.getElementById('cat-today-hint')!.hidden = false

	interface Row {
		el: HTMLElement
		s: Session
		nowPill: HTMLElement | null
	}
	const rows: Row[] = []
	for (const el of rowsEl.querySelectorAll<HTMLElement>('.cr[data-s]')) {
		const s = day.sessions[Number(el.dataset['s']!.split('.')[1])]
		if (!s) continue
		el.tabIndex = 0
		rows.push({el, s, nowPill: null})
	}

	let showPast = false
	let expanded = false

	// a time of day button's bound in minutes (data-from, data-to), or null
	const presetTime = (b: HTMLElement, k: 'from' | 'to'): number | null => {
		const v = b.dataset[k]
		return v ? Number(v) : null
	}

	const apply = () => {
		const now = ottawaNow()
		const live = now.date === day.date
		const tokens = quickTokens(q.value)
		const fromMin = timeSelectValue(from)
		const toMin = timeSelectValue(to)
		for (const b of presets) b.setAttribute('aria-pressed', String(presetTime(b, 'from') === fromMin && presetTime(b, 'to') === toMin))
		const timed = fromMin !== null || toMin !== null
		const filtering = tokens.length > 0 || timed

		let matched = 0, past = 0, shown = 0, visible = 0
		const vis: Row[] = []
		for (const r of rows) {
			const s = r.s
			const isPast = live && s.end <= now.mins
			const isNow = live && !isPast && s.start <= now.mins && !(s.flags & F.CANCELLED)
			r.el.classList.toggle('cr-past', isPast)
			if (isNow && !r.nowPill) {
				r.nowPill = document.createElement('span')
				r.nowPill.className = 'ind ind-now'
				r.nowPill.textContent = 'Now'
				// after "· special date", as on /today
				;(r.el.querySelector('.cr-fixed') ?? r.el.querySelector('.cr-act'))!.after(r.nowPill)
			} else if (!isNow && r.nowPill) {
				r.nowPill.remove()
				r.nowPill = null
			}
			let ok = (!tokens.length || quickMatch(searchTarget(s), tokens)) &&
				(fromMin === null || s.end > fromMin) &&
				(toMin === null || s.start < toMin)
			if (ok) matched++
			if (ok && isPast && !timed) {
				past++
				if (!showPast) ok = false
			}
			if (ok) vis.push(r)
			else r.el.hidden = true
		}
		visible = vis.length
		const capped = !filtering && !expanded && visible > SHOWN
		vis.forEach((r, i) => {
			r.el.hidden = capped && i >= SHOWN
			if (!r.el.hidden) shown++
		})

		countEl.textContent = filtering
			? matched + ' of ' + (rows.length === 1 ? '1 session' : rows.length + ' sessions')
			: rows.length === 1 ? '1 session' : rows.length + ' sessions'
		clear.hidden = !filtering

		pastBar.hidden = past === 0
		if (past) pastBtn.innerHTML = icon(clockIcon) +
			`<span>${showPast ? 'Hide' : 'Show'} sessions before ${nowLabel(now.mins)}</span><span class="panel-btn-n">(${past})</span>`

		none.hidden = shown > 0
		none.textContent = past > 0 && !showPast
			? 'All matching sessions for today have ended.'
			: 'No sessions match your filter.'

		more.hidden = filtering || visible <= SHOWN
		more.textContent = expanded
			? 'Show fewer sessions today'
			: 'Show ' + (visible - SHOWN) + (visible - SHOWN === 1 ? ' more session today' : ' more sessions today')
	}

	const setTimes = (fromMin: number | null, toMin: number | null) => {
		setTimeSelect(from, fromMin)
		setTimeSelect(to, toMin)
	}
	for (const el of [q, from, to]) el.addEventListener('input', apply)
	clear.addEventListener('click', () => {
		q.value = ''
		setTimes(null, null)
		apply()
		q.focus()
	})
	// the time of day buttons set both bounds, or clear them when pressed again
	for (const b of presets) b.addEventListener('click', () => {
		if (b.getAttribute('aria-pressed') === 'true') setTimes(null, null)
		else setTimes(presetTime(b, 'from'), presetTime(b, 'to'))
		apply()
	})
	pastBtn.addEventListener('click', () => {
		showPast = !showPast
		apply()
	})
	more.addEventListener('click', () => {
		expanded = !expanded
		apply()
		if (!expanded && card.getBoundingClientRect().top < 0) card.scrollIntoView()
	})

	const sessionAt = (t: Element) => rows.find((r) => r.el === t.closest('.cr'))?.s

	// the facility rows' "Next 7 days" link
	const nextQuery = card.dataset['todayQuery']
	const openSession = (s: Session) => openSessionModal({
		date: day.weekday + ', ' + day.month,
		time: s.time,
		oldTime: s.oldTime,
		activity: s.act,
		facility: modalFacility(s.fac.slug, s.fac.name),
		group: {key: s.group.key, title: s.group.title},
		qual: s.qual,
		flags: s.flags,
		next: nextQuery ? {
			href: '/today?f-fac=' + encodeURIComponent(s.fac.slug) + '&' + nextQuery,
			label: 'Next 7 days at this ' + (card.dataset['venue'] || 'facility'),
		} : undefined,
	})

	// the facility schedule, limited to the session group when all of the
	// facility's sessions today are in one
	const openFacility = (f: Facility) => {
		const keys = new Set(day.sessions.filter((s) => s.fac === f).map((s) => s.group.key))
		const open = facilityModal()
		if (open) open(f.slug, keys.size === 1 ? [...keys][0] : undefined)
		else location.href = '/schedules/facility/' + f.slug
	}

	rowsEl.addEventListener('click', (ev) => {
		const t = ev.target as HTMLElement
		const s = sessionAt(t)
		if (!s) return
		const link = t.closest<HTMLAnchorElement>('a')
		if (link && (link.target === '_blank' || !plainClick(ev))) return
		ev.preventDefault()
		if (link?.classList.contains('cr-fac')) openFacility(s.fac)
		else openSession(s)
	})
	rowsEl.addEventListener('keydown', (ev) => {
		if (ev.key !== 'Enter' && ev.key !== ' ') return
		const t = ev.target as HTMLElement
		if (!t.classList.contains('cr')) return
		ev.preventDefault()
		const s = sessionAt(t)
		if (s) openSession(s)
	})

	apply()
	// keep the ended/in-progress state current
	setInterval(apply, 60_000)
	// don't keep filter values across reloads or bfcache restores
	window.addEventListener('pageshow', (ev) => {
		if (!ev.persisted) return
		q.value = ''
		setTimes(null, null)
		apply()
	})
}

// --- starred facilities first, on load only (a live re-sort would move rows
// while reading) ---

for (const ul of document.querySelectorAll<HTMLElement>('.cat-fac-list')) {
	const items = [...ul.querySelectorAll<HTMLElement>(':scope > li')]
	const starred = (li: HTMLElement) => ottrecStarred.has(li.dataset['fac'] || '')
	if (items.some(starred))
		ul.append(...items.filter(starred), ...items.filter((li) => !starred(li)))
}

// --- cancellations and notices ---

for (const list of document.querySelectorAll<HTMLElement>('.cat-change-list')) {
	const btn = list.parentElement!.querySelector<HTMLButtonElement>('.cat-changes-more')
	if (!btn) continue
	const n = Number(list.dataset['shown'])
	const noun = list.dataset['noun']!
	const one = list.dataset['nounOne']!
	const items = [...list.children] as HTMLElement[]
	let open = false
	const apply = () => {
		items.forEach((li, i) => li.hidden = !open && i >= n)
		btn.textContent = open ? 'Show fewer ' + noun : 'Show ' + (items.length - n) + ' more ' + (items.length - n === 1 ? one : noun)
		btn.setAttribute('aria-expanded', String(open))
	}
	btn.hidden = false
	btn.addEventListener('click', () => {
		open = !open
		apply()
		if (!open && list.getBoundingClientRect().top < 0) list.scrollIntoView()
	})
	apply()
}

// change rows open the posted text for their schedule group; incomplete-data
// rows the facility's notices and errors. Links inside keep their behavior.
document.addEventListener('click', (ev) => {
	const t = ev.target as HTMLElement
	const row = t.closest<HTMLElement>('.cat-change, .facerrs-list > li')
	if (!row || t.closest('a, button') || !plainClick(ev)) return
	const slug = row.dataset['slug']!
	const name = row.querySelector('a')?.textContent?.trim() || slug
	if (row.classList.contains('cat-change'))
		openFacilityNoticesModal({
			facility: modalFacility(slug, name),
			group: {key: row.dataset['group'] || '', title: row.dataset['groupTitle'] || ''},
			groups: (row.dataset['groups'] || '').split(',').filter(Boolean),
			kicker: row.dataset['dates'] || '',
		})
	else
		openFacilityNoticesModal({facility: modalFacility(slug, name)})
})
for (const row of document.querySelectorAll<HTMLElement>('.cat-change, .facerrs-list > li')) {
	row.classList.add('clickable')
	row.tabIndex = 0
	row.addEventListener('keydown', (ev) => {
		if ((ev.key === 'Enter' || ev.key === ' ') && ev.target === row) {
			ev.preventDefault()
			row.click()
		}
	})
}
