// Stroke icon files imported by scripts (import star from './icons/star.svg')
// are bundled as their SVG source text (see internal/esbuild LocalFS).
declare module '*.svg' {
	const svg: string
	export default svg
}
