// Package site serves the documents a browser or a search engine asks of
// https://kaana.ai: the one page at the root, robots.txt, the sitemap and the
// logo the page's structured data names.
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
)

// Handler answers GET and HEAD for the documents and hands every other request,
// untouched, to next. The API keeps its own routes, headers, refusals and 404s.
func Handler(next http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /{$}", document("text/html; charset=utf-8", indexHTML))
	mux.Handle("GET /robots.txt", document("text/plain; charset=utf-8", robotsTXT))
	mux.Handle("GET /sitemap.xml", document("application/xml; charset=utf-8", sitemapXML))
	mux.Handle("GET /logo.png", document("image/png", logoPNG))
	mux.Handle("/", next)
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
