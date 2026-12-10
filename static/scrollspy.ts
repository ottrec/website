'use strict'
export {}

// Table of contents scroll-spy: for every [data-scrollspy] element, marks the
// in-page link (a[href^="#"]) of the last section scrolled past the sticky
// header with .active and aria-current="location". Without JS, the links are
// plain anchors.

// decode percent-decodes a fragment, keeping a malformed one as it is
function decode(s: string): string {
	try {
		return decodeURIComponent(s)
	} catch {
		return s
	}
}

function initScrollSpy(nav: HTMLElement) {
	const links: {a: HTMLAnchorElement; target: HTMLElement}[] = []
	for (const a of nav.querySelectorAll<HTMLAnchorElement>('a[href^="#"]')) {
		const target = document.getElementById(decode(a.hash.slice(1)))
		if (target) links.push({a, target})
	}
	if (!links.length) return

	let current: HTMLAnchorElement | null = null
	// a followed link stays current until the page scrolls away from where it
	// jumped to (near the end of the page, its section may not reach the top)
	let pinned: {a: HTMLAnchorElement; y: number} | null = null
	const linkFor = (hash: string) => links.find(({target}) => '#' + target.id === decode(hash))?.a
	const update = () => {
		let next = links[0]!.a
		if (pinned && (Number.isNaN(pinned.y) || Math.abs(window.scrollY - pinned.y) < 2)) {
			next = pinned.a
		} else {
			pinned = null
			// a section is current once its top passes a line a little below
			// the sticky header; at the bottom of the page, the last one is
			const header = document.querySelector('.site-header')?.getBoundingClientRect().bottom ?? 0
			const line = header + Math.min(96, window.innerHeight / 4)
			const atEnd = window.innerHeight + window.scrollY >= document.documentElement.scrollHeight - 2
			for (const {a, target} of links) {
				if (atEnd || target.getBoundingClientRect().top <= line) next = a
			}
		}
		if (next === current) return
		current?.classList.remove('active')
		current?.removeAttribute('aria-current')
		next.classList.add('active')
		next.setAttribute('aria-current', 'location')
		current = next
	}

	let queued = false
	const schedule = () => {
		if (queued) return
		queued = true
		requestAnimationFrame(() => {
			queued = false
			update()
		})
	}
	window.addEventListener('hashchange', () => {
		const a = linkFor(location.hash)
		pinned = a ? {a, y: window.scrollY} : null
		update()
	})
	// a page loaded with a fragment: pinned until the browser has scrolled to
	// it, which is done by the load event
	const initial = linkFor(location.hash)
	if (initial) {
		pinned = {a: initial, y: NaN}
		window.addEventListener('load', () => {
			if (pinned && Number.isNaN(pinned.y)) pinned.y = window.scrollY
			update()
		}, {once: true})
	}
	window.addEventListener('scroll', schedule, {passive: true})
	window.addEventListener('resize', schedule, {passive: true})
	update()
}

for (const el of document.querySelectorAll<HTMLElement>('[data-scrollspy]')) initScrollSpy(el)
