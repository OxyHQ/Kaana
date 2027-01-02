package site_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/OxyHQ/Kaana/internal/site"
)

const teapot = "next handler"

// serve answers one request through the site in front of a handler that is
// recognisable by its status, so "served here" and "passed on" cannot look alike.
func serve(method, target string) *httptest.ResponseRecorder {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
		_, _ = io.WriteString(w, teapot)
	})
	recorder := httptest.NewRecorder()
	site.Handler(next).ServeHTTP(recorder, httptest.NewRequest(method, target, nil))
	return recorder
}

func fetch(t *testing.T, path, contentType string) string {
	t.Helper()
	response := serve(http.MethodGet, path)
	if response.Code != http.StatusOK {
		t.Fatalf("GET %s = %d, want 200", path, response.Code)
	}
	if got := response.Header().Get("Content-Type"); got != contentType {
		t.Fatalf("GET %s Content-Type = %q, want %q", path, got, contentType)
	}
	if head := serve(http.MethodHead, path); head.Code != http.StatusOK || head.Header().Get("Content-Type") != contentType {
		t.Fatalf("HEAD %s = %d %q, want 200 %q", path, head.Code, head.Header().Get("Content-Type"), contentType)
	}
	return response.Body.String()
}

func TestRootIsAnIndexablePage(t *testing.T) {
	page := fetch(t, "/", "text/html; charset=utf-8")

	for _, once := range []string{
		"<title>",
		`<meta name="description" content="`,
		`<meta name="robots" content="index, follow">`,
		`<link rel="canonical" href="https://kaana.ai/">`,
		`<meta property="og:type" content="website">`,
		`<meta property="og:title" content="`,
		`<meta property="og:description" content="`,
		`<meta property="og:url" content="https://kaana.ai/">`,
		`<meta name="twitter:card" content="summary">`,
		`<meta name="twitter:title" content="`,
		`<meta name="twitter:description" content="`,
		"<h1",
	} {
		if count := strings.Count(page, once); count != 1 {
			t.Errorf("the page has %d of %q, want exactly 1", count, once)
		}
	}
	for _, link := range []string{
		`href="https://github.com/OxyHQ/Kaana"`,
		`href="https://console.oxy.so"`,
		`href="https://oxy.so/developers/docs/kaana/"`,
	} {
		if !strings.Contains(page, link) {
			t.Errorf("the page does not link %s", link)
		}
	}
	for _, hidden := range []string{"noindex", "display:none", "display: none", "hidden", "aggregateRating"} {
		if strings.Contains(page, hidden) {
			t.Errorf("the page contains %q", hidden)
		}
	}

	_, body, found := strings.Cut(page, "<body>")
	if !found {
		t.Fatal("the page has no <body>")
	}
	visible := regexp.MustCompile(`<[^>]*>`).ReplaceAllString(body, " ")
	if words := len(strings.Fields(visible)); words < 150 {
		t.Errorf("the page has %d visible words, want at least 150", words)
	}
}

// The title, og:title and twitter:title are one string: a share card must not
// say something other than the tab does.
func TestRootTitlesAgree(t *testing.T) {
	const title = "Kaana by Oxy: one AI inference API for many providers"
	page := fetch(t, "/", "text/html; charset=utf-8")
	for _, want := range []string{
		"<title>" + title + "</title>",
		`<meta property="og:title" content="` + title + `">`,
		`<meta name="twitter:title" content="` + title + `">`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page does not contain %s", want)
		}
	}
}

// The entity graph is shared across Oxy's sites: the Oxy node is identical on
// each of them, and a product names it only by @id.
func TestRootStructuredData(t *testing.T) {
	page := fetch(t, "/", "text/html; charset=utf-8")
	_, rest, found := strings.Cut(page, `<script type="application/ld+json">`)
	if !found {
		t.Fatal("the page has no JSON-LD")
	}
	raw, _, _ := strings.Cut(rest, "</script>")
	if !strings.Contains(raw, `"parentOrganization":{"@id":"https://oxy.so/#organization"}`) {
		t.Error("the JSON-LD does not name Oxy as the parent by @id")
	}
	var data struct {
		Graph []map[string]any `json:"@graph"`
	}
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		t.Fatalf("the JSON-LD does not parse: %v", err)
	}
	nodes := make(map[string]map[string]any)
	var ids []string
	for _, node := range data.Graph {
		id, _ := node["@id"].(string)
		ids = append(ids, id)
		nodes[id] = node
		for _, unbacked := range []string{"offers", "price", "aggregateRating"} {
			if _, present := node[unbacked]; present {
				t.Errorf("%s states %q", id, unbacked)
			}
		}
	}
	const oxy, brand = "https://oxy.so/#organization", "https://kaana.ai/#organization"
	const website, app = "https://kaana.ai/#website", "https://kaana.ai/#app"
	if want := []string{oxy, brand, website, app}; !slices.Equal(ids, want) {
		t.Fatalf("JSON-LD nodes = %q, want %q", ids, want)
	}

	wantOxy := map[string]any{
		"@type": "Organization", "@id": oxy, "name": "Oxy",
		"legalName": "Oxy Platforms, Inc.", "url": "https://oxy.so/",
	}
	if !reflect.DeepEqual(nodes[oxy], wantOxy) {
		t.Errorf("the Oxy node = %v, want %v", nodes[oxy], wantOxy)
	}
	for _, reference := range []struct{ node, field, target string }{
		{brand, "parentOrganization", oxy},
		{website, "publisher", brand},
		{app, "publisher", oxy},
		{app, "brand", brand},
	} {
		want := map[string]any{"@id": reference.target}
		if got := nodes[reference.node][reference.field]; !reflect.DeepEqual(got, want) {
			t.Errorf("%s %s = %v, want %v", reference.node, reference.field, got, want)
		}
	}
	wantSameAs := []any{"https://github.com/OxyHQ/Kaana", "https://oxy.so/apps/kaana/"}
	if got := nodes[brand]["sameAs"]; !reflect.DeepEqual(got, wantSameAs) {
		t.Errorf("sameAs = %v, want %v", got, wantSameAs)
	}
	wantLogo := map[string]any{
		"@type": "ImageObject", "url": "https://kaana.ai/logo.png", "width": 512.0, "height": 512.0,
	}
	if got := nodes[brand]["logo"]; !reflect.DeepEqual(got, wantLogo) {
		t.Errorf("logo = %v, want %v", got, wantLogo)
	}
}

func TestLogoIsTheSizeTheStructuredDataStates(t *testing.T) {
	config, err := png.DecodeConfig(strings.NewReader(fetch(t, "/logo.png", "image/png")))
	if err != nil {
		t.Fatalf("the logo is not a PNG: %v", err)
	}
	if config.Width != 512 || config.Height != 512 {
		t.Errorf("the logo is %dx%d, want 512x512", config.Width, config.Height)
	}
}

// Browsers request /favicon.ico whether or not a page links an icon, so it must
// be a real icon file: an ICO directory whose every entry is a PNG of the size
// it declares, filled edge to edge by the colour mark (never the white margin
// or the wordmark around it in logo.png).
func TestFaviconIsAnIconOfTheKaanaMark(t *testing.T) {
	ico := []byte(fetch(t, "/favicon.ico", "image/vnd.microsoft.icon"))
	if len(ico) < 6 || binary.LittleEndian.Uint16(ico[0:2]) != 0 || binary.LittleEndian.Uint16(ico[2:4]) != 1 {
		t.Fatalf("/favicon.ico does not start with an icon header: % x", ico[:min(len(ico), 6)])
	}
	count := int(binary.LittleEndian.Uint16(ico[4:6]))
	var sizes []int
	for i := range count {
		entry := ico[6+16*i : 22+16*i]
		width, height := int(entry[0]), int(entry[1])
		length, offset := int(binary.LittleEndian.Uint32(entry[8:12])), int(binary.LittleEndian.Uint32(entry[12:16]))
		if offset+length > len(ico) {
			t.Fatalf("entry %d runs past the end of the file", i)
		}
		frame, err := png.Decode(bytes.NewReader(ico[offset : offset+length]))
		if err != nil {
			t.Fatalf("entry %d is not a PNG: %v", i, err)
		}
		if bounds := frame.Bounds(); bounds.Dx() != width || bounds.Dy() != height {
			t.Errorf("entry %d declares %dx%d but is %dx%d", i, width, height, bounds.Dx(), bounds.Dy())
		}
		for _, corner := range []image.Point{{0, 0}, {width - 1, 0}, {0, height - 1}, {width - 1, height - 1}} {
			if r, g, b, a := frame.At(corner.X, corner.Y).RGBA(); a != 0xffff || (r == 0xffff && g == 0xffff && b == 0xffff) {
				t.Errorf("entry %d is not filled edge to edge by the mark: corner %v is blank", i, corner)
			}
		}
		sizes = append(sizes, width)
	}
	if want := []int{16, 32, 48}; !slices.Equal(sizes, want) {
		t.Errorf("/favicon.ico holds sizes %v, want %v", sizes, want)
	}
}

// The page links the icon by a URL that carries the first 12 hex digits of the
// file's SHA-256, so a browser that was once refused /favicon.ico (and keeps the
// refusal for up to four hours) asks for a URL it has never seen. Regenerate the
// icon and this fails until the hash in index.html moves with it.
func TestRootLinksTheFaviconByContentVersion(t *testing.T) {
	page := fetch(t, "/", "text/html; charset=utf-8")
	sum := sha256.Sum256([]byte(fetch(t, "/favicon.ico", "image/vnd.microsoft.icon")))
	version := hex.EncodeToString(sum[:])[:12]
	want := `<link rel="icon" href="/favicon.ico?v=` + version + `" sizes="16x16 32x32 48x48">`
	if strings.Count(page, want) != 1 {
		t.Errorf("the page does not link its icon exactly once as %s", want)
	}
	if strings.Count(page, "/favicon.ico") != 1 {
		t.Error("the page names /favicon.ico other than through its one versioned link")
	}
	versioned := serve(http.MethodGet, "/favicon.ico?v="+version)
	if versioned.Code != http.StatusOK || versioned.Header().Get("Content-Type") != "image/vnd.microsoft.icon" {
		t.Errorf("GET /favicon.ico?v=%s = %d %q, want the icon", version, versioned.Code, versioned.Header().Get("Content-Type"))
	}
}

// The page is one file: a stylesheet or script fetched from elsewhere can be
// missing, blocked or stale while the HTML is fine, and the page then renders
// unstyled. Its only style is inline, ahead of the body.
func TestRootIsSelfContained(t *testing.T) {
	page := fetch(t, "/", "text/html; charset=utf-8")
	head, body, found := strings.Cut(page, "<body>")
	if !found {
		t.Fatal("the page has no <body>")
	}
	for _, external := range []string{`rel="stylesheet"`, `<script src`, `@import`, "url(", "<iframe", "<img"} {
		if strings.Contains(page, external) {
			t.Errorf("the page depends on something outside itself: %q", external)
		}
	}
	if strings.Count(head, "<style>") != 1 || !strings.Contains(head, "</style>") {
		t.Error("the page does not carry exactly one inline <style> in its head")
	}
	if !strings.Contains(body, "<main>\n<h1>") {
		t.Error("the body does not open with <main> and the h1")
	}
}

func TestRootSaysWhatKaanaIsWithoutScript(t *testing.T) {
	page := fetch(t, "/", "text/html; charset=utf-8")
	_, body, found := strings.Cut(page, "<body>")
	if !found {
		t.Fatal("the page has no <body>")
	}
	text := strings.Join(strings.Fields(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(body, "")), " ")
	if length := utf8.RuneCountInString(text); length < 3000 {
		t.Errorf("the page has %d characters of text, want at least 3000", length)
	}
	for _, heading := range []string{
		"<h2>What is Kaana?</h2>",
		"<h2>Who is Kaana for?</h2>",
		"<h2>How do you sign in and get an API key?</h2>",
		"<h2>Which platforms can you use Kaana from?</h2>",
		"<h2>Where is the Kaana source code?</h2>",
	} {
		if !strings.Contains(body, heading) {
			t.Errorf("the page has no %s", heading)
		}
	}
	_, footer, found := strings.Cut(body, "<footer>")
	if !found {
		t.Fatal("the page has no <footer>")
	}
	for _, line := range []string{
		`Kaana is made by <a href="https://oxy.so/">Oxy</a>.`,
		`<a href="https://mention.org/">Mention</a>`,
		`<a href="https://oxy.so/">Built by Oxy</a>`,
		`<a href="https://oxy.so/transparency/legal/privacy/">Privacy</a>`,
		`<a href="https://oxy.so/transparency/legal/health-privacy/">Consumer Health Data Privacy</a>`,
		`<a href="https://oxy.so/transparency/legal/terms/">Terms</a>`,
		`<a href="https://github.com/OxyHQ/Kaana">Source code</a>`,
	} {
		if !strings.Contains(footer, line) {
			t.Errorf("the footer lacks %s", line)
		}
	}
}

func TestSitemapListsOnlyThePage(t *testing.T) {
	body := fetch(t, "/sitemap.xml", "application/xml; charset=utf-8")
	var sitemap struct {
		XMLName xml.Name `xml:"http://www.sitemaps.org/schemas/sitemap/0.9 urlset"`
		URLs    []struct {
			Location     string `xml:"loc"`
			LastModified string `xml:"lastmod"`
		} `xml:"url"`
	}
	if err := xml.Unmarshal([]byte(body), &sitemap); err != nil {
		t.Fatalf("the sitemap does not parse: %v", err)
	}
	if len(sitemap.URLs) != 1 || sitemap.URLs[0].Location != "https://kaana.ai/" {
		t.Fatalf("the sitemap lists %+v, want only https://kaana.ai/", sitemap.URLs)
	}
	modified, err := time.Parse(time.DateOnly, sitemap.URLs[0].LastModified)
	if err != nil {
		t.Fatalf("lastmod is not a date: %v", err)
	}
	if modified.After(time.Now()) {
		t.Errorf("lastmod %s is in the future", sitemap.URLs[0].LastModified)
	}
}

// robotsGroups reads robots.txt into the rules that apply to each user agent.
func robotsGroups(body string) map[string][]string {
	groups := make(map[string][]string)
	var agents []string
	ruled := false
	for _, line := range strings.Split(body, "\n") {
		field, value, found := strings.Cut(line, ":")
		if !found || strings.HasPrefix(line, "#") {
			continue
		}
		value = strings.TrimSpace(value)
		switch field {
		case "User-agent":
			if ruled {
				agents, ruled = nil, false
			}
			agents = append(agents, value)
		case "Sitemap":
		default:
			ruled = true
			for _, agent := range agents {
				groups[agent] = append(groups[agent], field+": "+value)
			}
		}
	}
	return groups
}

func TestRobotsAllowsSearchAndRefusesTraining(t *testing.T) {
	body := fetch(t, "/robots.txt", "text/plain; charset=utf-8")
	if !strings.Contains(body, "\nSitemap: https://kaana.ai/sitemap.xml\n") {
		t.Error("robots.txt does not name the sitemap")
	}
	groups := robotsGroups(body)

	// Everyone else, /v1 included, is allowed.
	want := []string{"Content-Signal: search=yes,ai-train=no,use=reference", "Allow: /"}
	if !slices.Equal(groups["*"], want) {
		t.Errorf("the * group = %q, want %q", groups["*"], want)
	}
	for _, training := range []string{
		"GPTBot", "ClaudeBot", "CCBot", "Applebot-Extended", "Bytespider", "meta-externalagent",
	} {
		if !slices.Equal(groups[training], []string{"Disallow: /"}) {
			t.Errorf("%s rules = %q, want it refused", training, groups[training])
		}
	}
	if !slices.Equal(groups["Google-Extended"], []string{"Allow: /"}) {
		t.Errorf("Google-Extended rules = %q, want it allowed", groups["Google-Extended"])
	}
	// Search engines and agents fetching because a person asked have no group
	// of their own, so the * group is what governs them.
	for _, welcome := range []string{
		"Googlebot", "Bingbot", "OAI-SearchBot", "ChatGPT-User", "Claude-SearchBot", "Claude-User", "PerplexityBot", "Perplexity-User",
	} {
		if rules, named := groups[welcome]; named {
			t.Errorf("%s has its own group %q", welcome, rules)
		}
	}
}

func TestEveryOtherRequestIsPassedOn(t *testing.T) {
	for _, request := range []struct{ method, path string }{
		{http.MethodGet, "/v1"},
		{http.MethodGet, "/v1/"},
		{http.MethodGet, "/v1/models"},
		{http.MethodPost, "/v1/chat/completions"},
		{http.MethodPost, "/internal/v1/inference"},
		{http.MethodGet, "/livez"},
		{http.MethodGet, "/llms.txt"},
		{http.MethodGet, "/docs"},
		{http.MethodGet, "/index.html"},
		{http.MethodGet, "/robots.txt/"},
		{http.MethodPost, "/"},
		{http.MethodOptions, "/"},
		{http.MethodPost, "/sitemap.xml"},
		{http.MethodPost, "/logo.png"},
		{http.MethodPost, "/favicon.ico"},
		{http.MethodGet, "/favicon.ico/"},
	} {
		response := serve(request.method, request.path)
		if response.Code != http.StatusTeapot || response.Body.String() != teapot {
			t.Errorf("%s %s = %d %q, want it passed on", request.method, request.path, response.Code, response.Body.String())
		}
		if got := response.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s %s Cache-Control = %q, want no-store", request.method, request.path, got)
		}
		if len(response.Header()) > 2 {
			t.Errorf("%s %s gained headers beyond Cache-Control: %v", request.method, request.path, response.Header())
		}
	}
}

// Cloudflare stores a response for a path with a static extension whatever its
// status, and tells browsers to keep it for four hours, when the origin says
// nothing about caching: the API's bare 404 for /favicon.ico outlived the fix
// that served it. Whatever next answers is therefore uncacheable unless next
// says otherwise.
func TestWhatIsPassedOnIsNotCachedUnlessItsHandlerSaysSo(t *testing.T) {
	bare := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	cacheable := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=60")
		_, _ = io.WriteString(w, "ok")
	})
	for _, extension := range []string{"/favicon.ico/", "/apple-touch-icon.png", "/site.webmanifest", "/sw.js", "/main.css", "/nope"} {
		recorder := httptest.NewRecorder()
		site.Handler(bare).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, extension, nil))
		if recorder.Code != http.StatusNotFound {
			t.Fatalf("GET %s = %d, want the handler's 404", extension, recorder.Code)
		}
		if got := recorder.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("GET %s Cache-Control = %q, want no-store", extension, got)
		}
	}
	recorder := httptest.NewRecorder()
	site.Handler(cacheable).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/v1/models", nil))
	if got := recorder.Header().Get("Cache-Control"); got != "public, max-age=60" {
		t.Errorf("a handler's own Cache-Control became %q", got)
	}
}

// The documents are the only answers served for caching.
func TestTheDocumentsAreCacheable(t *testing.T) {
	for _, path := range []string{"/", "/robots.txt", "/sitemap.xml", "/logo.png", "/favicon.ico"} {
		if got := serve(http.MethodGet, path).Header().Get("Cache-Control"); got != "public, max-age=3600" {
			t.Errorf("GET %s Cache-Control = %q, want public, max-age=3600", path, got)
		}
	}
}
