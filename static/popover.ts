'use strict'
import {lockScroll, unlockScroll} from './scrolllock'

// Popover panels (styles in website.css): a dropdown card below the trigger on
// wide screens, a bottom sheet over a backdrop on narrow ones (below 640px),
// where it also locks the page scroll. One popover is open at a time. Escape,
// a click outside, the backdrop, and [data-popover-close] buttons in the panel
// close it; focus returns to the trigger when the panel had it. Tab wraps
// around inside an open bottom sheet.
//
// Markup (the trigger and panel are rendered hidden by the server when they
// only work with JS):
//
//	<div class="popover-anchor">
//		<button type="button" class="btn" data-popover="where-panel">Where</button>
//		<div class="popover" id="where-panel" role="dialog" aria-label="Where" hidden>
//			<div class="popover-head sheet-only">
//				<span class="popover-title">Where</span>
//				<button type="button" class="btn btn-subtle popover-done" data-popover-close>Done</button>
//			</div>
//			...
//		</div>
//	</div>
//
// On narrow screens the panel is position: fixed, so it must not be inside an
// element with a transform, filter, or backdrop-filter.

export interface Popover {
	readonly trigger: HTMLElement
	readonly panel: HTMLElement
	readonly isOpen: boolean
	open(): void
	close(restoreFocus?: boolean): void
	toggle(): void
}

export interface PopoverOptions {
	/** called after the popover opens or closes */
	onChange?: (open: boolean) => void
}

const narrow = matchMedia('(max-width: 639px)')

const focusable = 'a[href], button:not([disabled]), input:not([disabled]):not([type="hidden"]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])'

let current: Popover | null = null
let backdrop: HTMLElement | null = null

function getBackdrop(): HTMLElement {
	if (!backdrop) {
		backdrop = document.createElement('div')
		backdrop.className = 'sheet-backdrop'
		backdrop.hidden = true
		backdrop.addEventListener('click', () => current?.close(true))
		document.body.append(backdrop)
	}
	return backdrop
}

/** createPopover wires up a trigger button and its panel. */
export function createPopover(trigger: HTMLElement, panel: HTMLElement, opts: PopoverOptions = {}): Popover {
	let isOpen = false
	let locked = false

	if (!panel.id) panel.id = 'popover-' + Math.random().toString(36).slice(2)
	trigger.setAttribute('aria-controls', panel.id)
	trigger.setAttribute('aria-expanded', 'false')
	if (!panel.hasAttribute('tabindex')) panel.tabIndex = -1

	const onDocClick = (ev: MouseEvent) => {
		// the event path, since a click handler may have replaced the target
		const path = ev.composedPath()
		if (!path.includes(panel) && !path.includes(trigger)) p.close(false)
	}
	const onKey = (ev: KeyboardEvent) => {
		if (ev.key === 'Escape') {
			ev.preventDefault()
			p.close(true)
		} else if (ev.key === 'Tab' && narrow.matches) {
			// keep focus in the sheet while the backdrop covers the page
			const els = [...panel.querySelectorAll<HTMLElement>(focusable)].filter((el) => el.getClientRects().length > 0)
			const a = document.activeElement
			const inside = !!a && a !== panel && panel.contains(a)
			if (!els.length) {
				ev.preventDefault()
				panel.focus({preventScroll: true})
			} else if (ev.shiftKey ? !inside || a === els[0] : !inside || a === els[els.length - 1]) {
				ev.preventDefault()
				;(ev.shiftKey ? els[els.length - 1]! : els[0]!).focus()
			}
		}
	}
	const syncSheet = () => {
		const sheet = isOpen && narrow.matches
		getBackdrop().hidden = !sheet
		if (sheet && !locked) lockScroll()
		if (!sheet && locked) unlockScroll()
		locked = sheet
	}

	const p: Popover = {
		trigger,
		panel,
		get isOpen() {
			return isOpen
		},
		open() {
			if (isOpen) return
			if (current && current !== p) current.close(false)
			current = p
			isOpen = true
			panel.hidden = false
			trigger.setAttribute('aria-expanded', 'true')
			syncSheet()
			if (narrow.matches) panel.focus({preventScroll: true})
			// added after the opening click has finished propagating
			setTimeout(() => {
				if (isOpen) document.addEventListener('click', onDocClick)
			})
			document.addEventListener('keydown', onKey)
			narrow.addEventListener('change', syncSheet)
			opts.onChange?.(true)
		},
		close(restoreFocus = false) {
			if (!isOpen) return
			const hadFocus = panel.contains(document.activeElement)
			isOpen = false
			if (current === p) current = null
			panel.hidden = true
			trigger.setAttribute('aria-expanded', 'false')
			syncSheet()
			document.removeEventListener('click', onDocClick)
			document.removeEventListener('keydown', onKey)
			narrow.removeEventListener('change', syncSheet)
			if (restoreFocus || hadFocus) trigger.focus({preventScroll: true})
			opts.onChange?.(false)
		},
		toggle() {
			if (isOpen) p.close(false)
			else p.open()
		},
	}

	trigger.addEventListener('click', (ev) => {
		ev.preventDefault()
		p.toggle()
	})
	panel.addEventListener('click', (ev) => {
		if ((ev.target as HTMLElement).closest('[data-popover-close]')) p.close(true)
	})
	return p
}

/** initPopovers wires up every [data-popover] trigger in root (the attribute value is the panel id) and reveals the triggers. */
export function initPopovers(root: ParentNode = document, opts: PopoverOptions = {}): Popover[] {
	const out: Popover[] = []
	for (const trigger of root.querySelectorAll<HTMLElement>('[data-popover]')) {
		const panel = document.getElementById(trigger.dataset['popover']!)
		if (!panel) continue
		out.push(createPopover(trigger, panel, opts))
		trigger.hidden = false
	}
	return out
}
