'use strict'
import {quickMatch, quickTarget, quickTokens, type QuickTarget, type QuickToken} from './quickfilter'

// Homepage search typeahead. The server renders a plain GET form submitting
// the text to /today as f-q; this adds a suggestion listbox (categories,
// facilities, other activities, plus search links) driven by the
// home-search-data JSON island (see templates/home.go homeSearchJSON).

interface HomeSearchData {
	c: [slug: string, name: string, terms: string, count: number][]
	f: [slug: string, name: string, region: string][]
	a: string[]
}

interface Item {
	href: string
	label: string
	meta: string
	strong?: boolean
	target: QuickTarget
}

const LIMITS = {cat: 4, fac: 5, act: 5}

const form = document.getElementById('home-search') as HTMLFormElement | null
const input = document.getElementById('home-search-input') as HTMLInputElement | null
const pop = document.getElementById('home-search-pop')
const island = document.getElementById('home-search-data')

if (form && input && pop && island) {
	const data = JSON.parse(island.textContent!) as HomeSearchData
	const locations = (n: number) => (n === 1 ? '1 location' : n + ' locations')

	const cats: Item[] = data.c.map(([slug, name, terms, count]) => ({
		href: '/schedules/' + slug,
		label: name,
		meta: locations(count),
		strong: true,
		target: quickTarget(name + ' ' + terms),
	}))
	const facs: Item[] = data.f.map(([slug, name, region]) => ({
		href: '/schedules/facility/' + slug,
		label: name,
		meta: region,
		target: quickTarget(name + ' ' + region),
	}))
	const acts: Item[] = data.a.map((name) => ({
		href: '/schedules?q=' + encodeURIComponent(name),
		label: name,
		meta: 'Schedules →',
		target: quickTarget(name),
	}))

	const list = document.createElement('div')
	list.id = 'home-search-list'
	list.className = 'home-search-list'
	list.setAttribute('role', 'listbox')
	list.setAttribute('aria-label', 'Suggestions')
	pop.append(list)

	input.setAttribute('role', 'combobox')
	input.setAttribute('aria-autocomplete', 'list')
	input.setAttribute('aria-controls', list.id)
	input.setAttribute('aria-expanded', 'false')

	let options: HTMLAnchorElement[] = []
	let active = -1

	// prefix and substring hits rank above typo-tolerant ones, which are only
	// shown when a group has no other hits
	const score = (t: QuickTarget, tokens: QuickToken[]) =>
		tokens.every((tok) => t.text.includes(tok.t)) ? (t.text.startsWith(tokens[0]!.t) ? 0 : 1) : 2
	const search = (items: Item[], tokens: QuickToken[], limit: number) => {
		const hits = items
			.filter((it) => quickMatch(it.target, tokens))
			.map((it, i) => ({it, i, s: score(it.target, tokens)}))
			.sort((a, b) => a.s - b.s || a.i - b.i)
		const exact = hits.filter((x) => x.s < 2)
		return (exact.length ? exact : hits).slice(0, limit).map((x) => x.it)
	}

	const option = (href: string, cls: string) => {
		const a = document.createElement('a')
		a.href = href
		a.className = cls
		a.id = 'home-search-opt-' + options.length
		a.tabIndex = -1
		a.setAttribute('role', 'option')
		a.setAttribute('aria-selected', 'false')
		options.push(a)
		return a
	}

	const group = (label: string, items: Item[]) => {
		if (!items.length) return
		const g = document.createElement('div')
		g.setAttribute('role', 'group')
		const lbl = document.createElement('div')
		lbl.className = 'home-search-group'
		lbl.id = 'home-search-group-' + list.childElementCount
		lbl.setAttribute('role', 'presentation')
		lbl.textContent = label
		g.setAttribute('aria-labelledby', lbl.id)
		g.append(lbl)
		for (const it of items) {
			const a = option(it.href, 'home-search-opt')
			const name = document.createElement('span')
			name.className = 'home-search-name' + (it.strong ? ' strong' : '')
			name.textContent = it.label
			a.append(name)
			if (it.meta) {
				const meta = document.createElement('span')
				meta.className = 'home-search-meta'
				meta.textContent = it.meta
				a.append(meta)
			}
			g.append(a)
		}
		list.append(g)
	}

	const setActive = (i: number) => {
		options[active]?.setAttribute('aria-selected', 'false')
		options[active]?.classList.remove('active')
		active = i
		const opt = options[active]
		if (opt) {
			opt.setAttribute('aria-selected', 'true')
			opt.classList.add('active')
			opt.scrollIntoView({block: 'nearest'})
			input.setAttribute('aria-activedescendant', opt.id)
		} else {
			input.removeAttribute('aria-activedescendant')
		}
	}

	const close = () => {
		pop.hidden = true
		input.setAttribute('aria-expanded', 'false')
		setActive(-1)
	}

	const render = () => {
		const q = input.value.trim()
		list.replaceChildren()
		options = []
		active = -1
		input.removeAttribute('aria-activedescendant')
		const tokens = quickTokens(q)
		if (!tokens.length) {
			close()
			return
		}
		group('Categories', search(cats, tokens, LIMITS.cat))
		group('Facilities', search(facs, tokens, LIMITS.fac))
		group('More activities', search(acts, tokens, LIMITS.act))

		const foot = document.createElement('div')
		foot.className = 'home-search-foot'
		foot.setAttribute('role', 'group')
		foot.setAttribute('aria-label', 'Search')
		const today = option('/today?' + new URLSearchParams({'f-q': q}).toString(), 'home-search-go primary')
		today.textContent = 'Search “' + q + '” on Today →'
		const sched = option('/schedules?' + new URLSearchParams({q}).toString(), 'home-search-go')
		sched.textContent = 'All schedules →'
		foot.append(today, sched)
		list.append(foot)

		pop.hidden = false
		input.setAttribute('aria-expanded', 'true')
	}

	input.addEventListener('input', render)
	input.addEventListener('focus', () => {
		if (pop.hidden && input.value.trim()) render()
	})
	input.addEventListener('keydown', (ev) => {
		if (ev.isComposing) return
		switch (ev.key) {
		case 'ArrowDown':
		case 'ArrowUp': {
			if (pop.hidden) {
				if (!input.value.trim()) return
				render()
			}
			ev.preventDefault()
			const n = options.length
			if (!n) return
			const step = ev.key === 'ArrowDown' ? 1 : -1
			// wraps through -1 (back to the input)
			setActive(((active + 1 + step + n + 1) % (n + 1)) - 1)
			break
		}
		case 'Enter': {
			const opt = options[active]
			if (!pop.hidden && opt) {
				ev.preventDefault()
				location.href = opt.href
			}
			break
		}
		case 'Escape':
			if (!pop.hidden) {
				ev.preventDefault()
				close()
			}
			break
		}
	})
	// keep focus in the input while clicking an option
	pop.addEventListener('mousedown', (ev) => ev.preventDefault())
	document.addEventListener('pointerdown', (ev) => {
		if (!pop.hidden && !form.contains(ev.target as Node)) close()
	})
	form.addEventListener('focusout', (ev) => {
		if (!form.contains(ev.relatedTarget as Node | null)) close()
	})
}
