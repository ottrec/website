'use strict'
import {quickTarget, quickTokens, quickMatch, type QuickTarget} from './quickfilter'

// Filters for the /activities directory: the "More activities" list by
// name, and the facilities by name or neighbourhood, drop-in schedules, and
// area (or the starred ones; starred.ts must load first). Every link is
// server-rendered; filtering only sets hidden.

const reveal = (id: string) => {
	const el = document.getElementById(id)
	if (el) el.hidden = false
	return el
}

// --- more activities ---

const moreQ = document.getElementById('acts-more-q') as HTMLInputElement | null
if (moreQ) {
	reveal('acts-more-search')
	const n = document.getElementById('acts-more-n')!
	const none = document.getElementById('acts-more-none')!
	const items = [...document.querySelectorAll<HTMLElement>('#acts-more-list > li')].map((li) => ({
		li,
		target: quickTarget(li.textContent || ''),
	}))
	const apply = () => {
		const tokens = quickTokens(moreQ.value)
		let shown = 0
		for (const it of items) {
			it.li.hidden = tokens.length > 0 && !quickMatch(it.target, tokens)
			if (!it.li.hidden) shown++
		}
		n.textContent = String(shown)
		none.hidden = shown > 0
		none.textContent = 'No activities match “' + moreQ.value.trim() + '”.'
	}
	moreQ.addEventListener('input', apply)
	window.addEventListener('pageshow', () => {
		moreQ.value = ''
		apply()
	})
}

// --- facilities by area ---

const facsQ = document.getElementById('acts-facs-q') as HTMLInputElement | null
const body = document.getElementById('acts-facs-body')
if (facsQ && body) {
	reveal('acts-facs-search')
	const dropinEl = reveal('acts-dropin')!
	const sectorsEl = reveal('acts-sectors')!
	const starredPill = sectorsEl.querySelector<HTMLElement>('[data-sector="*"]')!
	const n = document.getElementById('acts-facs-n')!
	const none = document.getElementById('acts-facs-none')!

	interface Fac {
		li: HTMLElement
		slug: string
		dropin: boolean
		target: QuickTarget
	}
	const sections = [...body.querySelectorAll<HTMLElement>('.acts-sector')].map((sec) => ({
		sec,
		name: sec.dataset['sector']!,
		count: sec.querySelector<HTMLElement>('.acts-sector-n')!,
		facs: [...sec.querySelectorAll<HTMLElement>('.acts-fac')].map((li): Fac => ({
			li,
			slug: li.dataset['fac']!,
			dropin: li.hasAttribute('data-dropin'),
			target: quickTarget(li.textContent || ''),
		})),
	}))

	let dropin = false
	let sector = '' // "", a sector name, or "*" for the starred ones

	const apply = () => {
		const hasStars = ottrecStarred.count() > 0
		starredPill.hidden = !hasStars
		if (sector === '*' && !hasStars) sector = ''
		for (const b of sectorsEl.querySelectorAll<HTMLElement>('[data-sector]'))
			b.setAttribute('aria-pressed', String(b.dataset['sector'] === sector))
		for (const b of dropinEl.querySelectorAll<HTMLElement>('[data-dropin]'))
			b.setAttribute('aria-pressed', String((b.dataset['dropin'] === '1') === dropin))

		const tokens = quickTokens(facsQ.value)
		let total = 0
		for (const s of sections) {
			let shown = 0
			const inSector = sector === '' || sector === '*' || sector === s.name
			for (const f of s.facs) {
				f.li.hidden = !inSector ||
					(sector === '*' && !ottrecStarred.has(f.slug)) ||
					(dropin && !f.dropin) ||
					(tokens.length > 0 && !quickMatch(f.target, tokens))
				if (!f.li.hidden) shown++
			}
			s.sec.hidden = shown === 0
			s.count.textContent = String(shown)
			total += shown
		}
		body.classList.toggle('one-sector', sector !== '' && sector !== '*')
		n.textContent = String(total)
		none.hidden = total > 0
		none.textContent = facsQ.value.trim()
			? 'No facilities match “' + facsQ.value.trim() + '”.'
			: 'No facilities match.'
	}

	facsQ.addEventListener('input', apply)
	dropinEl.addEventListener('click', (ev) => {
		const b = (ev.target as HTMLElement).closest<HTMLElement>('[data-dropin]')
		if (!b) return
		dropin = b.dataset['dropin'] === '1'
		apply()
	})
	sectorsEl.addEventListener('click', (ev) => {
		const b = (ev.target as HTMLElement).closest<HTMLElement>('[data-sector]')
		if (!b) return
		sector = b.dataset['sector']!
		apply()
	})
	ottrecStarred.onchange(apply)
	window.addEventListener('pageshow', () => {
		facsQ.value = ''
		apply()
	})
	apply()
}
