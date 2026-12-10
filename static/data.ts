'use strict'
export {}

// data.ottrec.ca enhancements: copy buttons, the history page's version URL
// builder, snapshot filter, and "use" buttons. Each part no-ops if its markup
// is absent; without JS, the buttons stay hidden and the builder shows the
// static list of version spec forms.

// copy buttons: data-copy holds the text, or data-copy-from the id of the
// element holding it
async function copyText(text: string) {
	try {
		await navigator.clipboard.writeText(text)
		return true
	} catch {
		return false
	}
}

for (const btn of document.querySelectorAll<HTMLButtonElement>('button.copy-btn')) {
	if (!navigator.clipboard) continue
	const label = btn.textContent ?? ''
	let timer = 0
	btn.hidden = false
	btn.addEventListener('click', async () => {
		const from = btn.dataset['copyFrom']
		const text = from ? document.getElementById(from)?.textContent ?? '' : btn.dataset['copy'] ?? ''
		const ok = await copyText(text)
		btn.textContent = ok ? 'Copied' : 'Copy failed'
		btn.classList.toggle('copied', ok)
		clearTimeout(timer)
		timer = window.setTimeout(() => {
			btn.textContent = label
			btn.classList.remove('copied')
		}, 1500)
	})
}

// version URL builder

type Mode = 'date' | 'month' | 'latest-n' | 'latest' | 'id'

const builder = document.getElementById('builder')
const form = document.getElementById('builder-form')
const builderAPI = builder && form ? initBuilder(builder, form) : null

function initBuilder(builder: HTMLElement, form: HTMLElement) {
	const base = builder.dataset['base'] ?? ''
	const latestID = builder.dataset['latestId'] ?? ''
	const latestDate = builder.dataset['latestDate'] ?? ''
	const modes = [...form.querySelectorAll<HTMLButtonElement>('button[data-mode]')]
	const fields = [...form.querySelectorAll<HTMLElement>('[data-for]')]
	const input = (id: string) => document.getElementById(id) as HTMLInputElement
	const date = input('b-date')
	const month = input('b-month')
	const n = input('b-n')
	const id = input('b-id')
	const chip = document.getElementById('builder-spec')
	const curl = document.getElementById('builder-curl')
	const links = [...form.querySelectorAll<HTMLAnchorElement>('a[data-template]')]
	let mode: Mode = 'date'

	const spec = (): string => {
		switch (mode) {
			case 'latest':
				return 'latest'
			case 'latest-n': {
				const v = Math.max(1, Math.trunc(Number(n.value)) || 1)
				return 'latest-' + v
			}
			case 'date':
				return date.value.trim() || latestDate
			case 'month':
				return month.value.trim() || latestDate.slice(0, 7)
			case 'id':
				return id.value.trim().toUpperCase() || latestID
		}
	}

	const update = () => {
		const s = encodeURIComponent(spec())
		for (const a of links) a.href = (a.dataset['template'] ?? '').replace('{}', s)
		if (chip) {
			chip.textContent = 'spec = ' + decodeURIComponent(s)
			chip.hidden = false
		}
		if (curl) curl.textContent = `curl -H "User-Agent: my-app/1.0 (+https://example.com; contact@example.com)" -L "${base}/export/${s}.json" -o ottrec.json`
	}

	const setMode = (m: Mode) => {
		mode = m
		for (const b of modes) b.setAttribute('aria-pressed', String(b.dataset['mode'] === m))
		for (const f of fields) f.hidden = f.dataset['for'] !== m
		update()
	}

	for (const b of modes) b.addEventListener('click', () => setMode(b.dataset['mode'] as Mode))
	for (const el of [date, month, n, id]) el.addEventListener('input', update)

	document.getElementById('builder-static')?.remove()
	form.hidden = false
	setMode(mode)

	return {
		useID(v: string) {
			id.value = v
			setMode('id')
			builder.scrollIntoView({behavior: 'smooth', block: 'start'})
			id.focus({preventScroll: true})
		},
	}
}

// snapshot filter and "use" buttons

const table = document.querySelector<HTMLTableElement>('#snapshots .hist-table')
if (table) {
	const rows = [...table.querySelectorAll<HTMLTableRowElement>('tbody tr[data-search]')]
	const search = document.getElementById('hist-search') as HTMLInputElement | null
	const count = document.getElementById('snapshots-count')
	const empty = document.getElementById('hist-empty')

	if (search) {
		search.closest('label')!.hidden = false
		search.addEventListener('input', () => {
			const q = search.value.trim().toLowerCase()
			let shown = 0
			for (const tr of rows) {
				const match = !q || (tr.dataset['search'] ?? '').includes(q)
				tr.hidden = !match
				if (match) shown++
			}
			if (count) count.textContent = q ? `(${shown} of ${rows.length})` : `(${rows.length})`
			if (empty) {
				empty.hidden = shown !== 0
				empty.firstElementChild!.textContent = `No snapshots matching “${search.value.trim()}”.`
			}
		})
	}

	if (builderAPI) {
		for (const btn of table.querySelectorAll<HTMLButtonElement>('button[data-use-id]')) {
			btn.hidden = false
			btn.setAttribute('aria-label', 'Show ' + btn.dataset['useId'] + ' in the URL builder')
			btn.addEventListener('click', () => builderAPI.useID(btn.dataset['useId'] ?? ''))
		}
	}
}
