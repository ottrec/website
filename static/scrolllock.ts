'use strict'

// Background scroll lock shared by the modal and the bottom sheets. Nested
// locks are counted; the page scrolls again when the last one is released.
// The scrollbar width is replaced with padding so the page doesn't shift.

let locks = 0

export function lockScroll() {
	if (locks++) return
	const html = document.documentElement
	const gap = window.innerWidth - html.clientWidth
	if (gap > 0) document.body.style.paddingRight = gap + 'px'
	document.body.style.overflow = 'hidden'
}

export function unlockScroll() {
	if (!locks || --locks) return
	document.body.style.overflow = ''
	document.body.style.paddingRight = ''
}
