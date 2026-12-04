package site_test

import (
	"encoding/json"
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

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

func TestRootStructuredData(t *testing.T) {
	page := fetch(t, "/", "text/html; charset=utf-8")
	_, rest, found := strings.Cut(page, `<script type="application/ld+json">`)
	if !found {
		t.Fatal("the page has no JSON-LD")
	}
	raw, _, _ := strings.Cut(rest, "</script>")
	var data struct {
		Graph []struct {
			Type string `json:"@type"`
			Name string `json:"name"`
			URL  string `json:"url"`
		} `json:"@graph"`
	}
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		t.Fatalf("the JSON-LD does not parse: %v", err)
	}
	var got []string
	for _, node := range data.Graph {
		got = append(got, node.Type+" "+node.Name+" "+node.URL)
	}
	want := []string{"Organization Oxy https://oxy.so/", "WebSite Kaana https://kaana.ai/"}
	if !slices.Equal(got, want) {
		t.Errorf("JSON-LD nodes = %q, want %q", got, want)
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
		"GPTBot", "ClaudeBot", "CCBot", "Google-Extended", "Applebot-Extended", "Bytespider", "meta-externalagent",
	} {
		if !slices.Equal(groups[training], []string{"Disallow: /"}) {
			t.Errorf("%s rules = %q, want it refused", training, groups[training])
		}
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
	} {
		response := serve(request.method, request.path)
		if response.Code != http.StatusTeapot || response.Body.String() != teapot {
			t.Errorf("%s %s = %d %q, want it passed on", request.method, request.path, response.Code, response.Body.String())
		}
		if len(response.Header()) > 1 {
			t.Errorf("%s %s gained headers: %v", request.method, request.path, response.Header())
		}
	}
}
