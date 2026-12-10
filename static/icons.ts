'use strict'

// Inline stroke icons for scripts, matching the server-rendered ones
// (static.SVGIcon). Import the icon file and pass it to icon():
//
//	import star from './icons/star.svg'
//	el.innerHTML = icon(star, 'extra-class') + ' Starred'

const ROOT = '<svg xmlns="http://www.w3.org/2000/svg" '

/** icon returns the inline markup for an imported icon file, with the icon class plus any extra classes. */
export function icon(svg: string, ...classes: string[]): string {
	const s = svg.trim()
	if (!s.startsWith(ROOT)) throw new Error('not an icon file')
	const cls = ['icon', ...classes].join(' ')
	return '<svg class="' + cls + '" aria-hidden="true" focusable="false" width="1em" height="1em" ' + s.slice(ROOT.length)
}

/** iconElement returns an imported icon file as an element. */
export function iconElement(svg: string, ...classes: string[]): SVGSVGElement {
	const t = document.createElement('template')
	t.innerHTML = icon(svg, ...classes)
	return t.content.firstElementChild as SVGSVGElement
}
