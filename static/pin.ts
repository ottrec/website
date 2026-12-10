'use strict'
import * as L from 'leaflet'

// Facility map markers: a circle centered on the facility, used by the full
// map (map.ts, styled in map.css) and the category pages' mini-map
// (activitymap.ts, styled in activity.css).

// tooltipHTML escapes a facility name for bindTooltip, which inserts strings
// as HTML.
export const tooltipHTML = (name: string) =>
	name.replace(/[&<>"']/g, (c) => c === '&' ? '&amp;' : c === '<' ? '&lt;' : c === '>' ? '&gt;' : c === '"' ? '&quot;' : '&#39;')

// pinDotHTML is the marker markup: a small circle (.fac-dot), larger when
// starred; exported separately so it can be swapped in place when the starred
// state changes.
export const pinDotHTML = (starred: boolean) =>
	'<span class="fac-dot' + (starred ? ' starred' : '') + '"></span>'

// pinDotIcon builds the marker icon, centered on the facility. The wrapper is
// larger than the dot to give a bigger click target.
export function pinDotIcon(starred: boolean): L.DivIcon {
	return L.divIcon({
		className: 'fac-dot-wrap',
		html: pinDotHTML(starred),
		iconSize: [26, 26],
		iconAnchor: [13, 13],
		popupAnchor: [0, -8],
		tooltipAnchor: [0, -10],
	})
}
