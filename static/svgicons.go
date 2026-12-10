package static

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// Stroke icons are 24x24 SVGs in icons/{name}.svg, drawn with
// stroke="currentColor" (and fill="currentColor" for solid parts) so they take
// the text color. They are used three ways, each failing loudly on unknown
// names:
//
//   - inline in templates, via [SVGIcon] (the svgIcon templ components)
//   - as a mask image in stylesheets, via svg-icon(name), which compileCSS
//     expands to a data: URL (e.g. mask: svg-icon(star) center / contain
//     no-repeat, with background: currentColor)
//   - inline in scripts, by importing ./icons/{name}.svg as a string (see
//     icons.ts)

// svgIconAttrs are the attributes shared by every icon file's root element.
// Inline icons are rendered with these plus the icon class.
const svgIconAttrs = `viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"`

// SVGIcon returns the inline <svg> markup for a stroke icon, with the icon
// class plus any extra classes. It is hidden from assistive technology; label
// the surrounding control instead. It panics if the icon does not exist.
func SVGIcon(name string, class ...string) string {
	body, err := svgIconBody(name)
	if err != nil {
		panic(err)
	}
	cls := "icon"
	if len(class) != 0 {
		cls += " " + strings.Join(class, " ")
	}
	return `<svg class="` + cls + `" aria-hidden="true" focusable="false" width="1em" height="1em" ` + svgIconAttrs + `>` + body + `</svg>`
}

// SVGIconNames returns the names of the available stroke icons, sorted.
func SVGIconNames() []string {
	icons, err := svgIcons()
	if err != nil {
		panic(err)
	}
	return slices.Sorted(maps.Keys(icons))
}

// svgIconBody returns the child elements of an icon's root <svg>.
func svgIconBody(name string) (string, error) {
	icons, err := svgIcons()
	if err != nil {
		return "", err
	}
	body, ok := icons[name]
	if !ok {
		return "", fmt.Errorf("svg icon %q does not exist (add icons/%s.svg)", name, name)
	}
	return body, nil
}

// svgIconDataURL returns a CSS url() for an icon as a standalone SVG image.
// Characters which would end the url() token or the data URL are
// percent-encoded.
func svgIconDataURL(name string) (string, error) {
	body, err := svgIconBody(name)
	if err != nil {
		return "", err
	}
	svg := `<svg xmlns="http://www.w3.org/2000/svg" ` + svgIconAttrs + `>` + body + `</svg>`
	var b strings.Builder
	b.WriteString(`url("data:image/svg+xml,`)
	for _, c := range []byte(svg) {
		switch c {
		case '%', '"', '\'', '<', '>', '#', '(', ')', '\\':
			fmt.Fprintf(&b, "%%%02X", c)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteString(`")`)
	return b.String(), nil
}

var cssSVGIconRef = regexp.MustCompile(`svg-icon\(([a-z0-9-]+)\)`)

// expandCSSSVGIcons replaces svg-icon(name) references with data: URLs.
// Unknown names are a compile error. It must run before [expandCSSIcons],
// whose icon(name) pattern would otherwise match the tail of svg-icon(name).
func expandCSSSVGIcons(data []byte) ([]byte, error) {
	var rerr error
	out := replaceOutsideCSSComments(data, cssSVGIconRef, func(m []byte) []byte {
		u, err := svgIconDataURL(string(cssSVGIconRef.FindSubmatch(m)[1]))
		if err != nil {
			rerr = err
			return m
		}
		return []byte(u)
	})
	return out, rerr
}

// svgIcons loads every icons/*.svg, mapping the name to the markup inside the
// root element after checking the file against the conventions above.
var svgIcons = sync.OnceValues(func() (map[string]string, error) {
	files, err := fs.Glob(res, "icons/*.svg")
	if err != nil {
		return nil, err
	}
	icons := make(map[string]string, len(files))
	for _, fn := range files {
		data, err := res.ReadFile(fn)
		if err != nil {
			return nil, err
		}
		body, err := parseSVGIcon(data)
		if err != nil {
			return nil, fmt.Errorf("svg icon %s: %w", fn, err)
		}
		name := strings.TrimSuffix(path.Base(fn), ".svg")
		if !svgIconName.MatchString(name) {
			return nil, fmt.Errorf("svg icon %s: name must be lowercase kebab-case", fn)
		}
		icons[name] = body
	}
	return icons, nil
})

var svgIconName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// parseSVGIcon checks that data is a well-formed icon file and returns the
// markup inside its root element. The root must have exactly the attributes in
// svgIconAttrs (plus xmlns), and child elements may only paint with
// currentColor.
func parseSVGIcon(data []byte) (string, error) {
	data = bytes.TrimSpace(data)
	open, rest, ok := bytes.Cut(data, []byte(">"))
	if !ok || !bytes.HasPrefix(open, []byte("<svg ")) || !bytes.HasSuffix(rest, []byte("</svg>")) {
		return "", errors.New("must be a single <svg> element")
	}
	if want := `<svg xmlns="http://www.w3.org/2000/svg" ` + svgIconAttrs; string(open) != want {
		return "", fmt.Errorf("root element must be %s>", want)
	}
	body := string(bytes.TrimSuffix(rest, []byte("</svg>")))
	if strings.Contains(body, "<svg") {
		return "", errors.New("nested <svg>")
	}

	d := xml.NewDecoder(bytes.NewReader(data))
	var depth int
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", fmt.Errorf("malformed: %w", err)
		}
		switch tok := tok.(type) {
		case xml.StartElement:
			depth++
			if depth == 1 {
				continue
			}
			switch tok.Name.Local {
			case "path", "circle", "ellipse", "rect", "line", "polyline", "polygon", "g":
			default:
				return "", fmt.Errorf("unsupported element <%s>", tok.Name.Local)
			}
			for _, a := range tok.Attr {
				switch a.Name.Local {
				case "fill", "stroke":
					if a.Value != "currentColor" && a.Value != "none" {
						return "", fmt.Errorf("<%s %s=%q> must use currentColor", tok.Name.Local, a.Name.Local, a.Value)
					}
				case "style", "class", "id":
					return "", fmt.Errorf("<%s> must not have a %s attribute", tok.Name.Local, a.Name.Local)
				}
			}
		case xml.EndElement:
			depth--
		}
	}
	if depth != 0 {
		return "", errors.New("unbalanced elements")
	}
	return body, nil
}

// replaceOutsideCSSComments is [regexp.Regexp.ReplaceAllFunc], skipping
// matches inside /* */ comments (so they can mention the functions).
func replaceOutsideCSSComments(data []byte, re *regexp.Regexp, fn func([]byte) []byte) []byte {
	var out []byte
	for len(data) != 0 {
		code, comment, ok := bytes.Cut(data, []byte("/*"))
		out = append(out, re.ReplaceAllFunc(code, fn)...)
		if !ok {
			break
		}
		comment, data, ok = bytes.Cut(comment, []byte("*/"))
		out = append(out, "/*"...)
		out = append(out, comment...)
		if ok {
			out = append(out, "*/"...)
		}
	}
	return out
}
