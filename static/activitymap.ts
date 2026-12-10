'use strict'

// Minimal facility map for the category landing pages: markers for the
// facilities offering the activity (starred ones highlighted), no filtering
// (that's what the full /map is for). Progressive enhancement over the
// server-rendered facility list; a noscript fallback links to /map. Marker
// clicks open the facility modal (facilitymodal.ts).

import * as L from 'leaflet'
import {pinDotHTML, pinDotIcon, tooltipHTML} from './pin'
import {tileAttribution, tileSubdomains, tileURL} from './tiles'

interface Fac {
	name: string
	slug: string
	lat: number
	lng: number
}

const el = document.getElementById('activity-map')
const dataEl = document.getElementById('activity-map-data')
if (el && dataEl) {
	const facs = JSON.parse(dataEl.textContent!) as Fac[]

	// theme-aware tiles, matching the full map (navbar override, else the browser
	// preference)
	const darkQuery = window.matchMedia('(prefers-color-scheme: dark)')
	const effectiveDark = () => {
		const cs = document.documentElement.style.colorScheme
		if (cs === 'dark') return true
		if (cs === 'light') return false
		return darkQuery.matches
	}
	const map = L.map(el, {
		maxBounds: [[44.8, -76.6], [45.7, -75.0]],
		maxBoundsViscosity: 1,
		minZoom: 9,
		scrollWheelZoom: false, // don't hijack page scroll in an embedded widget
		dragging: !L.Browser.mobile, // on touch, let a single-finger drag scroll the page
	}).setView([45.4215, -75.6972], 11)

	const tiles = L.tileLayer(tileURL(effectiveDark()), {
		subdomains: tileSubdomains,
		maxZoom: 20,
		attribution: tileAttribution,
	}).addTo(map)
	darkQuery.addEventListener('change', () => tiles.setUrl(tileURL(effectiveDark())))
	window.addEventListener('themechange', () => tiles.setUrl(tileURL(effectiveDark())))

	const starred = (slug: string) => typeof ottrecStarred !== 'undefined' && ottrecStarred.has(slug)
	const markers: {f: Fac; marker: L.Marker}[] = []
	const bounds: L.LatLngTuple[] = []
	for (const f of facs) {
		if (!f.lat && !f.lng) continue
		const marker = L.marker([f.lat, f.lng], {icon: pinDotIcon(starred(f.slug))}).addTo(map)
		markers.push({f, marker})
		marker.bindTooltip(tooltipHTML(f.name), {direction: 'top'})
		// open the facility schedule modal directly (no intermediate popup)
		marker.on('click', () => {
			const open = (window as unknown as {ottrecFacilityModal?: (slug: string) => void}).ottrecFacilityModal
			if (open) open(f.slug)
			else location.href = '/schedules/facility/' + f.slug
		})
		bounds.push([f.lat, f.lng])
	}
	// refit once the page has laid out (the container can still change size
	// while the stylesheets and fonts load)
	const fit = () => {
		if (!bounds.length) return
		map.invalidateSize()
		map.fitBounds(bounds, {padding: [16, 16], maxZoom: 14})
	}
	fit()
	if (document.readyState !== 'complete') window.addEventListener('load', fit, {once: true})

	if (typeof ottrecStarred !== 'undefined') ottrecStarred.onchange(() => {
		for (const {f, marker} of markers) {
			const el = marker.getElement()
			if (el) el.innerHTML = pinDotHTML(starred(f.slug))
		}
	})
}
