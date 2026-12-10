'use strict'
// Half-hour time <select>s used in place of <input type=time>. Option values
// are minutes from midnight, from 4am to 11:30pm, after the select's own empty
// option for no bound.

const FIRST = 4 * 60, LAST = 23 * 60 + 30, STEP = 30

// label formats minutes like "5:00pm", always with the minutes so the options
// line up.
function label(mins: number): string {
	const h = Math.floor(mins / 60) % 24
	return (h % 12 || 12) + ':' + String(mins % 60).padStart(2, '0') + (h < 12 ? 'am' : 'pm')
}

/** fillTimeSelect adds the half-hour options. */
export function fillTimeSelect(sel: HTMLSelectElement) {
	for (let m = FIRST; m <= LAST; m += STEP) sel.add(new Option(label(m), String(m)))
}

/** timeSelectValue returns the selected time in minutes, or null for no bound. */
export function timeSelectValue(sel: HTMLSelectElement): number | null {
	return sel.value === '' ? null : Number(sel.value)
}

/**
 * setTimeSelect selects a time in minutes, or null for no bound. A time
 * without an option (e.g., from an older URL) gets one added in order, and a
 * previously added one is removed once another time is set.
 */
export function setTimeSelect(sel: HTMLSelectElement, mins: number | null) {
	const v = mins === null ? '' : String(mins)
	for (const o of [...sel.options]) if ('extra' in o.dataset && o.value !== v) o.remove()
	if (mins !== null && ![...sel.options].some((o) => o.value === v)) {
		const o = new Option(label(mins), v)
		o.dataset['extra'] = ''
		sel.add(o, [...sel.options].find((x) => x.value !== '' && Number(x.value) > mins) ?? null)
	}
	sel.value = v
}
