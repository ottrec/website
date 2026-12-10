'use strict'
import {lockScroll, unlockScroll} from './scrolllock'

// the shared starred facility store (starred.ts) is a global; see ottrecstarred.d.ts

// move starred facilities to the front of the page and the sidebar toc,
// keeping the alphabetical order within each group; on load only, so the page
// doesn't jump around when a star is toggled mid-read (must run before
// tocTracking so it sees the final document order)
function sortStarred() {
	const content = document.querySelector('.schedules-content')
	if (!content) return
	const sections = [...content.querySelectorAll<HTMLElement>('section.schedules-facility')]
	if (!sections.some((s) => ottrecStarred.has(s.id))) return
	const end = sections[sections.length - 1]!.nextSibling
	for (const s of [...sections.filter((s) => ottrecStarred.has(s.id)), ...sections.filter((s) => !ottrecStarred.has(s.id))])
		content.insertBefore(s, end)

	const toc = document.querySelector('.schedules-toc > nav > ul')
	if (!toc) return
	const items = [...toc.querySelectorAll<HTMLElement>(':scope > li')]
	const starred = (li: HTMLElement) => {
		const href = li.querySelector('a')?.getAttribute('href')
		return Boolean(href && ottrecStarred.has(decodeURIComponent(href.slice(1))))
	}
	for (const li of [...items.filter(starred), ...items.filter((li) => !starred(li))])
		toc.append(li)
}

// progressively enhance the advanced search with live query validation; the
// form still works without this (errors are shown when it is submitted)
function liveValidation() {
	const form = document.querySelector('.search-form-advanced')
	if (!form) return
	const textarea = form.querySelector<HTMLTextAreaElement>('textarea[name="q"]')
	if (!textarea) return

	const errEl = document.createElement('p')
	errEl.className = 'query-error'
	errEl.setAttribute('aria-live', 'polite')
	errEl.hidden = true
	textarea.after(errEl)

	let timer: ReturnType<typeof setTimeout> | undefined, ctrl: AbortController | null = null, seq = 0

	function show(msg: string) {
		errEl.textContent = msg || ''
		errEl.hidden = !msg
	}

	async function validate() {
		const q = textarea!.value.trim()
		const token = ++seq
		if (ctrl) ctrl.abort()
		if (!q) return show('')
		ctrl = new AbortController()
		try {
			const resp = await fetch('/api/ottrecql/validate?q=' + encodeURIComponent(q), {signal: ctrl.signal})
			if (!resp.ok) throw new Error('status ' + resp.status)
			const data = await resp.json()
			if (token === seq) show(data.error)
		} catch (err: any) {
			// don't get in the way if validation itself fails
			if (token === seq && err.name !== 'AbortError') show('')
		}
	}

	textarea.addEventListener('input', () => {
		clearTimeout(timer)
		timer = setTimeout(validate, 500)
	})
}

// highlight the currently visible facility/schedule group in the sidebar toc,
// keeping it scrolled into view
function tocTracking() {
	const toc = document.querySelector('.schedules-toc')
	if (!toc) return

	const links = new Map<string, HTMLAnchorElement>() // anchor id -> toc link
	for (const a of toc.querySelectorAll<HTMLAnchorElement>('a[href^="#"]'))
		links.set(decodeURIComponent(a.getAttribute('href')!.slice(1)), a)
	const targets = [...links.keys()].map((id) => document.getElementById(id)).filter((t): t is HTMLElement => Boolean(t))
	if (!targets.length) return

	function facilityLink(a: HTMLAnchorElement) {
		const li = a.closest('.schedules-toc > nav > ul > li')
		return li ? li.querySelector<HTMLAnchorElement>(':scope > a') : null
	}

	// scroll the toc itself (not the page) to keep the link visible below its
	// sticky head
	const head = toc.querySelector<HTMLElement>('.schedules-toc-head')
	function reveal(a: HTMLAnchorElement) {
		const r = a.getBoundingClientRect(), c = toc!.getBoundingClientRect()
		const top = c.top + (head?.offsetHeight ?? 0)
		if (r.top < top + 8) toc!.scrollTop += r.top - top - 24
		else if (r.bottom > c.bottom - 8) toc!.scrollTop += r.bottom - c.bottom + 24
	}

	let lastLink: HTMLAnchorElement | null = null, lastFac: HTMLAnchorElement | null = null
	function update() {
		// the current section is the last one starting in the top third of the
		// viewport, or the very last one once scrolled to the bottom
		const threshold = window.innerHeight * .3
		let current: HTMLElement | null = null
		for (const t of targets)
			if (t.getBoundingClientRect().top <= threshold) current = t
		if (window.innerHeight + window.scrollY >= document.documentElement.scrollHeight - 2)
			current = targets[targets.length - 1]!

		const link = (current && links.get(current.id)) || null
		const fac = link ? facilityLink(link) : null
		if (link === lastLink && fac === lastFac) return
		if (lastLink) lastLink.classList.remove('active')
		if (lastFac && lastFac !== lastLink) lastFac.classList.remove('active')
		if (link) link.classList.add('active')
		if (fac && fac !== link) fac.classList.add('active')
		lastLink = link
		lastFac = fac
		if (link) reveal(link)
	}

	let raf = 0
	function schedule() {
		if (!raf) raf = requestAnimationFrame(() => {
			raf = 0
			update()
		})
	}
	window.addEventListener('scroll', schedule, {passive: true})
	window.addEventListener('resize', schedule, {passive: true})
	update()
}

// on narrow screens the toc sidebar is hidden; reveal a button that opens it
// as a full-screen panel (closing on a link tap, the close button, or Escape)
function tocToggle() {
	const toggle = document.querySelector<HTMLButtonElement>('.schedules-toc-toggle')
	const toc = document.querySelector<HTMLElement>('.schedules-toc')
	if (!toggle || !toc) return

	const setOpen = (open: boolean) => {
		if (open === toc.classList.contains('open')) return
		toc.classList.toggle('open', open)
		toggle.setAttribute('aria-expanded', String(open))
		if (open) {
			lockScroll()
			// start at the current facility
			const cur = toc.querySelector<HTMLElement>(':scope > nav > ul > li > a.active')
			toc.scrollTop = cur ? cur.offsetTop - toc.clientHeight / 3 : 0
			toc.querySelector<HTMLElement>('.schedules-toc-close')?.focus()
		} else {
			unlockScroll()
		}
	}
	toggle.addEventListener('click', () => setOpen(!toc.classList.contains('open')))
	toc.querySelector('.schedules-toc-close')?.addEventListener('click', () => setOpen(false))
	// follow a link → jump to the section and dismiss the overlay
	toc.addEventListener('click', (ev) => {
		if ((ev.target as HTMLElement).closest('a[href^="#"]')) setOpen(false)
	})
	document.addEventListener('keydown', (ev) => {
		if (ev.key === 'Escape' && toc.classList.contains('open')) {
			setOpen(false)
			toggle.focus()
		}
	})
	// the panel only exists on narrow screens; close it when widening
	const narrow = matchMedia('(max-width: 960px)')
	narrow.addEventListener('change', () => { if (!narrow.matches) setOpen(false) })
	toggle.hidden = false
}

liveValidation()
sortStarred()
tocTracking()
tocToggle()
