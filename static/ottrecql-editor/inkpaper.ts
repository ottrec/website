import { Extension } from "@codemirror/state"
import { EditorView } from "@codemirror/view"
import { HighlightStyle, syntaxHighlighting } from "@codemirror/language"
import { tags as t } from "@lezer/highlight"

// Ink & Paper CodeMirror theme. The colours come from the site's CSS custom
// properties (website.css), which inherit into the component's shadow root and
// already switch with the colour scheme; the fallbacks are the light values for
// pages without them. The light and dark variants only differ in the dark flag,
// which selects CodeMirror's matching base styles.

const v = (name: string, fallback: string) => `var(--${name}, ${fallback})`

const c = {
    fg: v('foreground', '#121211'),
    muted: v('muted-foreground', '#5C5C57'),
    card: v('card', '#FFFFFF'),
    hover: v('bg-hover', '#E5E5DD'),
    border: v('border', '#D8D8D0'),
    borderCard: v('border-card', '#D4D4CC'),
    active: v('bg-active', '#DCEAF8'),
    fgActive: v('fg-active', '#0B4B8C'),
    link: v('link', '#0B5CAD'),
    error: v('error', '#B91C1C'),
    tintError: v('tint-error', '#FEE2E2'),
    warning: v('warning', '#B45309'),
    success: v('success', '#166534'),
    shadow: v('shadow-pop', '0 8px 24px rgba(0, 0, 0, .12)'),
    radius: v('r-card', '.375rem'),
    mono: v('font-mono', 'ui-monospace, monospace'),
    sans: v('font-sans', 'system-ui, sans-serif'),
}

function makeTheme(dark: boolean): Extension {
    const theme = EditorView.theme({
        "&": {
            color: c.fg,
        },
        ".cm-scroller": {
            fontFamily: c.mono,
            lineHeight: "1.5",
        },
        ".cm-content": {
            caretColor: c.fg,
        },
        ".cm-cursor, .cm-dropCursor": {
            borderLeftColor: c.fg,
        },
        "&.cm-focused .cm-selectionBackground, & .cm-line::selection, & .cm-selectionLayer .cm-selectionBackground, .cm-content ::selection": {
            background: c.active + " !important",
        },
        "& .cm-selectionMatch": {
            backgroundColor: c.hover,
        },
        "&.cm-focused .cm-matchingBracket": {
            backgroundColor: c.hover,
            outline: `1px solid ${c.borderCard}`,
        },
        "&.cm-focused .cm-nonmatchingBracket": {
            backgroundColor: c.tintError,
            color: c.error,
        },
        ".cm-placeholder": {
            color: c.muted,
        },
        // tooltips (completion, signature help, lint) as popover cards
        ".cm-tooltip": {
            backgroundColor: c.card,
            color: c.fg,
            border: `1px solid ${c.borderCard}`,
            borderRadius: c.radius,
            boxShadow: c.shadow,
            fontFamily: c.sans,
            overflow: "hidden",
        },
        ".cm-tooltip.cm-tooltip-autocomplete > ul": {
            fontFamily: c.mono,
            fontSize: "12.5px",
            padding: "3px",
        },
        ".cm-tooltip.cm-tooltip-autocomplete > ul > li": {
            padding: "2px 8px",
            borderRadius: "3px",
        },
        ".cm-tooltip.cm-tooltip-autocomplete > ul > li[aria-selected]": {
            backgroundColor: c.active,
            color: c.fgActive,
        },
        ".cm-completionDetail": {
            color: c.muted,
            fontStyle: "normal",
            marginLeft: "1em",
        },
        ".cm-tooltip-autocomplete ul li[aria-selected] .cm-completionDetail": {
            color: c.fgActive,
        },
        ".cm-completionMatchedText": {
            textDecoration: "none",
            fontWeight: "600",
        },
        ".cm-completionInfo": {
            backgroundColor: c.card,
            border: `1px solid ${c.borderCard}`,
            borderRadius: c.radius,
            boxShadow: c.shadow,
        },
        ".cm-tooltip-section:not(:first-child)": {
            borderTop: `1px solid ${c.border}`,
        },
        // lint errors: a wavy underline in the error ink, and the message in
        // a card with an error edge
        ".cm-lintRange-error": {
            backgroundImage: "none",
            textDecoration: `underline wavy ${c.error}`,
            textDecorationSkipInk: "none",
            textUnderlineOffset: "3px",
        },
        ".cm-tooltip-lint": {
            padding: "0",
        },
        ".cm-diagnostic": {
            padding: "6px 10px",
            fontSize: "12.5px",
            lineHeight: "1.45",
        },
        ".cm-diagnostic-error": {
            borderLeft: `3px solid ${c.error}`,
        },
    }, { dark })

    const highlight = HighlightStyle.define([
        { tag: t.function(t.variableName), color: c.link, fontWeight: "600" },
        { tag: t.string, color: c.success },
        { tag: [t.number, t.special(t.number), t.special(t.string), t.atom], color: c.warning },
        { tag: t.operator, color: c.fg, fontWeight: "600" },
        { tag: [t.paren, t.punctuation], color: c.muted },
        { tag: t.invalid, color: c.error },
    ])

    return [theme, syntaxHighlighting(highlight)]
}

export const inkPaperLight: Extension = makeTheme(false)
export const inkPaperDark: Extension = makeTheme(true)
