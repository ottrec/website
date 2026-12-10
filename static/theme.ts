'use strict'
import {applyColorScheme, savedTheme, KEY, type Theme} from './theme-apply'

// The header's color scheme button cycles Day -> Night -> Auto, persisting the
// choice (see theme-apply.ts) and firing a themechange event on the window
// (e.g. for map tiles). Also scrolls the header's active nav link into view
// when the link row overflows (narrow screens).

const LABELS: Record<Theme, string> = {
	light: 'Day',
	dark: 'Night',
	auto: 'Auto',
} as const

const NEXT: Record<Theme, Theme> = {
	light: 'dark',
	dark: 'auto',
	auto: 'light',
} as const

const btn = document.getElementById('theme-toggle')
if (btn) init(btn)

function init(btn: HTMLElement) {
	function apply(t: Theme) {
		applyColorScheme(t)
		btn.dataset['theme'] = t // the icon is set from this in css
		const label = 'Color scheme: ' + LABELS[t] + ' (switch to ' + LABELS[NEXT[t]] + ')'
		btn.setAttribute('aria-label', label)
		btn.title = label
		window.dispatchEvent(new CustomEvent('themechange'))
	}

	btn.addEventListener('click', () => {
		const next = NEXT[savedTheme()]
		try {
			// 'auto' is stored explicitly since the default (no key) is light
			localStorage.setItem(KEY, next)
		} catch {}
		apply(next)
	})

	// follow changes made in other tabs
	window.addEventListener('storage', (ev) => {
		if (ev.key === KEY || ev.key === null) apply(savedTheme())
	})

	btn.hidden = false
	apply(savedTheme())
}

const nav = document.querySelector<HTMLElement>('.site-nav')
const active = nav?.querySelector<HTMLElement>('a.active')
if (nav && active && nav.scrollWidth > nav.clientWidth) {
	const end = active.offsetLeft - nav.offsetLeft + active.offsetWidth
	if (end > nav.clientWidth) nav.scrollLeft = end - nav.clientWidth + 8
}
