// Package routes contains handlers.
package routes

import (
	"bytes"
	"iter"
	"net/http"
	"strconv"
	"time"

	"github.com/pgaskin/xmlwriter"
)

func commonMiddleware(next http.Handler) http.Handler {
	// TODO: request ID, etc
	return next
}

func iterPrev[T any](seq iter.Seq[T]) iter.Seq2[T, T] {
	return func(yield func(T, T) bool) {
		var x T
		for y := range seq {
			if !yield(x, y) {
				return
			}
			x = y
		}
	}
}

func iterLimit[T any](seq iter.Seq[T], n int) iter.Seq[T] {
	if n < 0 {
		return seq
	}
	return func(yield func(T) bool) {
		var i int
		for v := range seq {
			if !yield(v) {
				return
			}
			if i++; i >= n {
				break
			}
		}
	}
}

func reqScheme(r *http.Request) string {
	switch v := r.Header.Get("X-Forwarded-Proto"); v {
	case "http", "https":
		return v
	}
	if r.TLS != nil {
		return "https"
	}
	return "http"
}

const sitemapNS xmlwriter.NS = "http://www.sitemaps.org/schemas/sitemap/0.9"

// sitemapEntry is a sitemap url with its last modification date (YYYY-MM-DD,
// or empty to omit it).
type sitemapEntry struct {
	Loc     string
	LastMod string
}

// sitemapEntriesXML renders a sitemap for the provided entries.
func sitemapEntriesXML(entries []sitemapEntry) ([]byte, error) {
	var b bytes.Buffer
	x := xmlwriter.New(&b)
	x.Indent("\t")
	x.DefaultProcInst()
	x.Start(sitemapNS, "urlset", sitemapNS.Bind(""))
	for _, e := range entries {
		x.Start(nil, "url")
		x.Start(nil, "loc")
		x.Text(false, e.Loc)
		x.End(false)
		if e.LastMod != "" {
			x.Start(nil, "lastmod")
			x.Text(false, e.LastMod)
			x.End(false)
		}
		x.End(false)
	}
	x.End(false)
	if err := x.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

type serverTiming []serverTimingEntry

type serverTimingEntry struct {
	name string
	dur  time.Duration
}

func (st *serverTiming) Add(name string, dur time.Duration) {
	*st = append(*st, serverTimingEntry{name, dur})
}

func (st serverTiming) String() string {
	var b []byte
	for i, e := range st {
		if i > 0 {
			b = append(b, ", "...)
		}
		b = append(b, e.name...)
		b = append(b, ";dur="...)
		b = strconv.AppendFloat(b, float64(e.dur.Microseconds())/1000, 'f', 3, 64)
	}
	return string(b)
}
