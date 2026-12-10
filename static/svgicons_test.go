package static

import (
	"encoding/xml"
	"io/fs"
	"net/url"
	"strings"
	"testing"
)

func TestSVGIcons(t *testing.T) {
	// every file parses and follows the conventions (svgIcons fails otherwise)
	files, err := fs.Glob(res, "icons/*.svg")
	if err != nil {
		t.Fatal(err)
	}
	names := SVGIconNames()
	if len(names) == 0 || len(names) != len(files) {
		t.Fatalf("got %d icons for %d files", len(names), len(files))
	}
	for _, name := range names {
		svg := SVGIcon(name)
		if err := xml.Unmarshal([]byte(svg), new(struct{})); err != nil {
			t.Errorf("SVGIcon(%q) is not well-formed: %v", name, err)
		}
		if !strings.Contains(svg, `stroke="currentColor"`) {
			t.Errorf("SVGIcon(%q) does not use currentColor", name)
		}
	}

	// the category icons and theme toggle states exist
	for _, name := range []string{"star", "star-filled", "sun", "moon", "theme-auto", "swimming", "racquetball"} {
		if _, err := svgIconBody(name); err != nil {
			t.Error(err)
		}
	}

	// inline markup
	if got := SVGIcon("check", "a", "b"); !strings.HasPrefix(got, `<svg class="icon a b" aria-hidden="true"`) || !strings.HasSuffix(got, `<path d="M20 6 9 17l-5-5"/></svg>`) {
		t.Errorf("SVGIcon(check, a, b) = %s", got)
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("SVGIcon should panic on an unknown icon")
			}
		}()
		SVGIcon("does-not-exist")
	}()

	// file validation
	for _, bad := range []string{
		`<svg viewBox="0 0 24 24"><path d="M0 0"/></svg>`,
		`<svg xmlns="http://www.w3.org/2000/svg" ` + svgIconAttrs + `><path d="M0 0" stroke="red"/></svg>`,
		`<svg xmlns="http://www.w3.org/2000/svg" ` + svgIconAttrs + `><path d="M0 0"></svg>`,
		`<svg xmlns="http://www.w3.org/2000/svg" ` + svgIconAttrs + `><text>x</text></svg>`,
		`<svg xmlns="http://www.w3.org/2000/svg" ` + svgIconAttrs + `><path style="fill:red" d="M0 0"/></svg>`,
	} {
		if _, err := parseSVGIcon([]byte(bad)); err == nil {
			t.Errorf("parseSVGIcon accepted %s", bad)
		}
	}

	// svg-icon(name) expands to a data url which decodes to a standalone svg,
	// before icon(name) can match its tail
	css, err := expandCSSSVGIcons([]byte(`a { mask: svg-icon(squash) center; content: icon(star); }`))
	if err != nil {
		t.Fatal(err)
	}
	pre, rest, ok := strings.Cut(string(css), `url("data:image/svg+xml,`)
	if !ok || pre != "a { mask: " {
		t.Fatalf("expandCSSSVGIcons = %s", css)
	}
	enc, rest, ok := strings.Cut(rest, `")`)
	if !ok || rest != " center; content: icon(star); }" {
		t.Fatalf("expandCSSSVGIcons = %s", css)
	}
	if strings.ContainsAny(enc, `"'()<>#`) {
		t.Errorf("data url has unescaped characters: %s", enc)
	}
	dec, err := url.PathUnescape(enc)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(dec, `<svg xmlns="http://www.w3.org/2000/svg" `) || !strings.Contains(dec, `rotate(-25 10.5 8.5)`) {
		t.Errorf("decoded data url = %s", dec)
	}
	if css, err := expandCSSSVGIcons([]byte(`/* svg-icon(name) */ a { --mask: svg-icon(check) } /* svg-icon(x)`)); err != nil {
		t.Errorf("expandCSSSVGIcons should skip comments: %v", err)
	} else if s := string(css); !strings.HasPrefix(s, "/* svg-icon(name) */ a { --mask: url(") || !strings.HasSuffix(s, "/* svg-icon(x)") {
		t.Errorf("expandCSSSVGIcons = %s", s)
	}
	if _, err := expandCSSSVGIcons([]byte(`mask: svg-icon(does-not-exist);`)); err == nil {
		t.Error("expandCSSSVGIcons should fail on an unknown icon")
	}

	// full stylesheet compilation keeps the data url and adds the prefixed
	// mask for Safari 15
	out, _, err := compileCSS("test.css", []byte(`.a::before { background: currentColor; mask: svg-icon(star) center / contain no-repeat; }`), func(s string) (string, error) {
		t.Errorf("unexpected asset reference %q", s)
		return s, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if s := string(out); !strings.Contains(s, "-webkit-mask:") || !strings.Contains(s, "data:image/svg+xml,") {
		t.Errorf("compileCSS = %s", s)
	}
}
