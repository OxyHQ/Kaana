// Package site serves the documents a browser or a search engine asks of
// https://kaana.ai: the one page at the root, robots.txt, the sitemap, the logo
// the page's structured data names and the favicon browsers request by default.
//
// They are static files built into the binary. Nothing here reads a request
// beyond its method and path, so no caller, credential or prompt can reach them.
package site

import (
	_ "embed"
	"net/http"
	"strconv"
)

var (
	//go:embed static/index.html
	indexHTML []byte
	//go:embed static/robots.txt
	robotsTXT []byte
	// The sitemap's lastmod is the day index.html last changed: move both
	// together.
	//go:embed static/sitemap.xml
	sitemapXML []byte
	// docs/assets/kaana-logo.svg, unaltered, centred on a white 512x512 square:
	// search engines want a raster logo.
	//go:embed static/logo.png
	logoPNG []byte
	// The colour mark of logo.png at 16, 32 and 48 pixels, derived by
	// gen_favicon.go: browsers ask for /favicon.ico whether or not a page links
	// an icon. index.html links it as /favicon.ico?v=<first 12 hex of its
	// SHA-256>; the tests hold the two together.
	//go:embed static/favicon.ico
	faviconICO []byte
)

//go:generate go run gen_favicon.go

// Handler answers GET and HEAD for the documents and hands every other request
// to next. The API keeps its own routes, headers, refusals and 404s.
//
// One header is defaulted on what next answers: Cache-Control: no-store, which
// next may replace. Cloudflare caches a response for a path that ends in a
// static extension (/favicon.ico, /apple-touch-icon.png) whatever its status,
// and gives the browser max-age=14400 for it, when the origin says nothing
// about caching. Before the favicon existed, the API's bare 404 for it was kept
// that way at the edge and in browsers for four hours after the fix had
// shipped. An answer that is not a document must never be stored unless its
// handler says it may.
func Handler(next http.Handler) http.Handler {
	passOn := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
	mux := http.NewServeMux()
	mux.Handle("GET /{$}", document("text/html; charset=utf-8", indexHTML))
	mux.Handle("GET /robots.txt", document("text/plain; charset=utf-8", robotsTXT))
	mux.Handle("GET /sitemap.xml", document("application/xml; charset=utf-8", sitemapXML))
	mux.Handle("GET /logo.png", document("image/png", logoPNG))
	mux.Handle("GET /favicon.ico", document("image/vnd.microsoft.icon", faviconICO))
	mux.Handle("/", passOn)
	return mux
}

func document(contentType string, body []byte) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		header := w.Header()
		header.Set("Content-Type", contentType)
		header.Set("Content-Length", strconv.Itoa(len(body)))
		header.Set("Cache-Control", "public, max-age=3600")
		header.Set("X-Content-Type-Options", "nosniff")
		// A write fails only when the reader has gone, and there is nobody
		// left to tell.
		_, _ = w.Write(body)
	})
}
