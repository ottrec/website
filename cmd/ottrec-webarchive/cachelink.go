package main

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	htmlpkg "html"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/ottrec/scraper/cachelink"
	"golang.org/x/net/html"
)

// Cachelinks (see [cachelink]) name a page of a version, or a collapse
// section, table, row or cell of a facility page. They are served at the root
// and redirect to the page, with the id of the element as the fragment. The
// ids are set by sanitize.

// linkPage is the text of everything in a facility page a cachelink can name.
// The elements are counted like the scraper's extractFacilityPage finds them.
type linkPage struct {
	// sections[0] is the place node outside any collapse section, followed by
	// the collapse sections in document order. It is empty for a page without a
	// place node.
	sections []linkSection
}

type linkSection struct {
	label  string // text of the section button
	tables []linkTable
}

type linkTable struct {
	caption string     // text of the first caption, if any
	rows    [][]string // text of the cells of each row
}

// walkLinks finds everything in a page a cachelink can name. If visit is not
// nil, it is called with each element and what names it. An element can be
// visited more than once (a row of a nested table belongs to both tables).
func walkLinks(doc *html.Node, visit func(cachelink.Tail, *html.Node)) linkPage {
	if visit == nil {
		visit = func(cachelink.Tail, *html.Node) {}
	}

	main := findAll(doc, func(n *html.Node) bool { return attr(n, "id") == mainID })
	if len(main) != 1 {
		return linkPage{}
	}
	nodes := findAll(main[0], func(n *html.Node) bool {
		class := strings.Fields(attr(n, "class"))
		return slices.Contains(class, "node") && slices.Contains(class, "node--type-place")
	})
	if len(nodes) != 1 {
		return linkPage{}
	}
	node := nodes[0]

	buttons := findAll(node, func(n *html.Node) bool {
		_, ok := attrOK(n, "data-target")
		return ok && attr(n, "role") == "button" && attr(n, "data-toggle") == "collapse"
	})

	var (
		p       = linkPage{sections: make([]linkSection, 1+len(buttons))}
		content = map[*html.Node]bool{} // the content of each section
	)
	for i, btn := range buttons {
		t := cachelink.Tail{Level: cachelink.LevelSection, Section: i + 1}
		visit(t, btn)
		p.sections[t.Section].label = linkText(btn)

		// the content is named by an id selector, and has to be the only match
		id, ok := strings.CutPrefix(attr(btn, "data-target"), "#")
		if !ok || !isCSSName(id) {
			continue
		}
		c := findAll(node, func(n *html.Node) bool { return attr(n, "id") == id })
		if len(c) != 1 {
			continue
		}
		content[c[0]] = true
		p.sections[t.Section].tables = walkLinkTables(t, findAll(c[0], isTag("table")), visit)
	}

	// last, so an element also in a section is named by the section
	t := cachelink.Tail{Level: cachelink.LevelSection}
	visit(t, node)
	p.sections[0].tables = walkLinkTables(t, findAll(node, func(n *html.Node) bool {
		if n.Type != html.ElementNode || n.Data != "table" {
			return false
		}
		for a := n.Parent; a != nil && a != node; a = a.Parent {
			if content[a] {
				return false
			}
		}
		return true
	}), visit)
	return p
}

// walkLinkTables walks the tables of the section t names.
func walkLinkTables(t cachelink.Tail, tables []*html.Node, visit func(cachelink.Tail, *html.Node)) []linkTable {
	out := make([]linkTable, len(tables))
	for i, table := range tables {
		t.Level, t.Table = cachelink.LevelTable, i
		visit(t, table)
		if c := findAll(table, isTag("caption")); len(c) != 0 {
			out[i].caption = linkText(c[0])
		}
		for r, row := range findAll(table, isTag("tr")) {
			t.Level, t.Row = cachelink.LevelRow, r
			visit(t, row)
			var cells []string
			for c, cell := range findAll(row, isTag("th", "td")) {
				t.Level, t.Cell = cachelink.LevelCell, c
				visit(t, cell)
				cells = append(cells, linkText(cell))
			}
			out[i].rows = append(out[i].rows, cells)
		}
	}
	return out
}

// fields returns the content fields of what t names in the page at the given
// escaped url path, one per level, for [cachelink.Content]: the path, the
// section label, the table caption, the first cell of the row, and the cell of
// the first row at the same index. It fails if t names nothing in the page.
func (p linkPage) fields(path string, t cachelink.Tail) ([]string, bool) {
	f := []string{path}
	if !t.Valid() {
		return nil, false
	}
	if t.Level == cachelink.LevelPage {
		return f, true
	}

	if t.Section >= len(p.sections) {
		return nil, false
	}
	sec := p.sections[t.Section]
	if f = append(f, sec.label); t.Level == cachelink.LevelSection {
		return f, true
	}

	if t.Table >= len(sec.tables) {
		return nil, false
	}
	table := sec.tables[t.Table]
	if f = append(f, table.caption); t.Level == cachelink.LevelTable {
		return f, true
	}

	if t.Row >= len(table.rows) {
		return nil, false
	}
	row := table.rows[t.Row]
	if f = append(f, cellText(row, 0)); t.Level == cachelink.LevelRow {
		return f, true
	}

	if t.Cell >= len(row) {
		return nil, false
	}
	return append(f, cellText(table.rows[0], t.Cell)), true
}

// tails iterates over everything p has for a cachelink to name, other than the
// page itself.
func (p linkPage) tails(yield func(cachelink.Tail) bool) {
	for s, sec := range p.sections {
		t := cachelink.Tail{Level: cachelink.LevelSection, Section: s}
		if !yield(t) {
			return
		}
		for i, table := range sec.tables {
			t.Level, t.Table = cachelink.LevelTable, i
			if !yield(t) {
				return
			}
			for r, row := range table.rows {
				t.Level, t.Row = cachelink.LevelRow, r
				if !yield(t) {
					return
				}
				for c := range row {
					t.Level, t.Cell = cachelink.LevelCell, c
					if !yield(t) {
						return
					}
				}
			}
		}
	}
}

func cellText(row []string, i int) string {
	if i < len(row) {
		return row[i]
	}
	return ""
}

// setLinkID sets the id of an element to what a cachelink's fragment names it
// by. An element keeps the id it already has, from the page or from an earlier
// call.
func setLinkID(t cachelink.Tail, n *html.Node) {
	id := t.ID()
	if id == "" {
		return
	}
	for i, a := range n.Attr {
		if a.Namespace == "" && a.Key == "id" {
			if a.Val == "" {
				n.Attr[i].Val = id
			}
			return
		}
	}
	n.Attr = append(n.Attr, html.Attribute{Key: "id", Val: id})
}

// findAll returns the element descendants of n matching fn, in document order.
func findAll(n *html.Node, fn func(*html.Node) bool) []*html.Node {
	var out []*html.Node
	for d := range n.Descendants() {
		if d.Type == html.ElementNode && fn(d) {
			out = append(out, d)
		}
	}
	return out
}

// isTag matches elements by tag name.
func isTag(tags ...string) func(*html.Node) bool {
	return func(n *html.Node) bool {
		return n.Type == html.ElementNode && slices.Contains(tags, n.Data)
	}
}

// attrOK gets an attribute value, and whether the attribute is there at all.
func attrOK(n *html.Node, key string) (string, bool) {
	for _, a := range n.Attr {
		if a.Namespace == "" && a.Key == key {
			return a.Val, true
		}
	}
	return "", false
}

// isCSSName reports whether s can follow "#" in a css selector as it is.
func isCSSName(s string) bool {
	for i := range len(s) {
		switch c := s[i]; {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_', c >= 0x80:
		default:
			return false
		}
	}
	return s != ""
}

// linkText is the text content of n: every text node under it, including the
// ones texts leaves out. Only the ASCII letters and digits of it are used.
func linkText(n *html.Node) string {
	var b strings.Builder
	for d := range n.Descendants() {
		if d.Type == html.TextNode {
			b.WriteString(d.Data)
		}
	}
	return b.String()
}

// cachelinkPath returns the cachelink a request is for. A path is one if it is
// a single segment of at least 10 characters [cachelink.Parse] accepts,
// starting with the type character, without a query. Stamps are all digits and
// hosts have a dot, so neither is one.
func cachelinkPath(u *url.URL) (string, bool) {
	const minLen = 10 // a link to a page

	code := strings.TrimPrefix(u.EscapedPath(), "/")
	if len(code) < minLen || (code[0] != 'c' && code[0] != 'C') || u.RawQuery != "" || u.ForceQuery {
		return "", false
	}
	for i := range len(code) {
		switch c := code[i]; {
		case c == 'u', c == 'U': // not in the alphabet
			return "", false
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		default:
			return "", false
		}
	}
	return code, true
}

// linkEntry is what resolving a cachelink needs from a cache entry.
type linkEntry struct {
	url  *url.URL // nil if it is not a stored response
	html bool     // a 200 html response, the only kind a link can name anything in
	page linkPage
}

// linkEntry reads a cache entry of a commit for resolving cachelinks to it.
func (s *server) linkEntry(ctx context.Context, hash string, te treeEntry) (linkEntry, error) {
	return s.links.get(ctx, te.oid, func(string) (linkEntry, error) {
		buf, err := s.cat(ctx, hash, te.name)
		if err != nil {
			return linkEntry{}, err
		}
		req, resp, body, err := parseEntry(buf)
		if err != nil {
			return linkEntry{}, nil
		}
		e := linkEntry{url: req.URL}
		if !entryMetaOf(req, resp, body).HTML {
			return e, nil
		}
		doc, err := html.Parse(bytes.NewReader(body))
		if err != nil {
			return e, nil
		}
		e.html, e.page = true, walkLinks(doc, nil)
		return e, nil
	})
}

// slotVersion finds the first version committed in the time slot of a
// cachelink.
func (s *view) slotVersion(h cachelink.Head) (int, bool) {
	i, _ := slices.BinarySearchFunc(s.versions, h.Time, func(v version, t time.Time) int {
		return v.Time.Compare(t)
	})
	if i < len(s.versions) && s.versions[i].Time.Before(h.NextSlot()) {
		return i, true
	}
	return 0, false
}

// serveCachelink redirects a cachelink to what it names. Nothing is guessed: a
// link which doesn't parse is a 400, and one naming a version, entry or element
// which isn't there is a 404, as is one whose check character doesn't match
// the content. A link to a page resolves for any stored response; a link into
// one needs a 200 html response.
func (s *view) serveCachelink(w http.ResponseWriter, r *http.Request, code string) {
	ctx := r.Context()
	w.Header().Set("Cache-Control", "no-store")

	link, err := cachelink.Parse(code)
	if err != nil {
		s.serveError(w, r, len(s.versions)-1, false, nil, pageRef{}, http.StatusBadRequest, err.Error())
		return
	}

	cur, ok := s.slotVersion(link.Head)
	if !ok {
		s.serveError(w, r, len(s.versions)-1, false, nil, pageRef{}, http.StatusNotFound,
			"cachelink: no version in the 2 minutes from "+link.Head.Time.Format("2006-01-02 15:04"))
		return
	}
	fail := func(status int, msg string) {
		s.serveError(w, r, cur, true, nil, pageRef{}, status, msg)
	}

	t, err := s.tree(ctx, s.versions[cur].Hash)
	if err != nil {
		fail(status(err), err.Error())
		return
	}
	names := make([]string, len(t.entries))
	for i, te := range t.entries {
		names[i] = te.name
	}
	name, ok := cachelink.LookupKey(names, link.Head.Page)
	if !ok {
		fail(http.StatusNotFound, fmt.Sprintf("cachelink: no cache entry %d at this version", link.Head.Page))
		return
	}
	i, _ := slices.BinarySearchFunc(t.entries, name, func(te treeEntry, name string) int {
		return strings.Compare(te.name, name)
	})

	e, err := s.linkEntry(ctx, s.versions[cur].Hash, t.entries[i])
	if err != nil {
		fail(status(err), err.Error())
		return
	}
	if e.url == nil {
		fail(http.StatusNotFound, "cachelink: cache entry "+name+" is not a stored response")
		return
	}
	var (
		u    = e.url
		sum  = sha1.Sum([]byte(u.String()))
		ref  = pageRef{Name: name, Key: hex.EncodeToString(sum[:])}
		page = s.pageURL(cur, true, u)
		id   = link.Tail.ID()
	)

	// a link to the page only needs the entry, whatever was stored for it
	if !e.html && link.Tail.Level != cachelink.LevelPage {
		s.serveErrorActs(w, r, cur, true, u, ref, http.StatusNotFound, "cachelink: "+id+" is in an entry which is not a page", "",
			`<a class="__cx-btn" href="`+htmlpkg.EscapeString(page)+`" rel="nofollow">Entry</a>`)
		return
	}
	fields, ok := e.page.fields(u.EscapedPath(), link.Tail)
	if !ok {
		s.serveErrorActs(w, r, cur, true, u, ref, http.StatusNotFound, "cachelink: nothing at "+id+" in this page", "",
			`<a class="__cx-btn" href="`+htmlpkg.EscapeString(page)+`" rel="nofollow">Page</a>`)
		return
	}
	to := page
	if id != "" {
		to += "#" + id
	}

	if !link.Verify(cachelink.Content(fields...)) {
		var b strings.Builder
		b.WriteString(`<dl class="__ce-dl">`)
		for i, f := range fields {
			text := htmlpkg.EscapeString(strings.Join(strings.Fields(f), " "))
			if i == 0 {
				text = `<a href="` + htmlpkg.EscapeString(page) + `" rel="nofollow">` + htmlpkg.EscapeString(u.Host+u.RequestURI()) + `</a>`
			}
			fmt.Fprintf(&b, `<dt>%s</dt><dd>%s</dd>`, [...]string{"Page", "Section", "Table", "Row", "Column"}[i], text)
		}
		b.WriteString(`</dl>`)
		s.serveErrorActs(w, r, cur, true, u, ref, http.StatusNotFound,
			"Verification failed for cachelink checksum.", b.String(),
			`<a class="__cx-btn" href="`+htmlpkg.EscapeString(to)+`" rel="nofollow">Open anyway</a>`)
		return
	}

	http.Redirect(w, r, to, http.StatusFound)
}
