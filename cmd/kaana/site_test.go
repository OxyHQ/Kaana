package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/OxyHQ/Kaana/internal/contract"
	"github.com/OxyHQ/Kaana/internal/publicapi"
	"github.com/OxyHQ/Kaana/internal/realtime"
)

// The root documents sit in front of the API on one listener. This holds the
// composed handler to both halves, with the public API on and off.
func TestRootDocumentsLeaveTheAPIAlone(t *testing.T) {
	stub := func(body string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) })
	}
	internal := http.NewServeMux()
	internal.Handle("GET /livez", stub("live"))

	for _, enabled := range []bool{true, false} {
		public := publicAPI{}
		if enabled {
			public = publicAPI{server: &publicapi.Server{}, reconciliation: stub("reconciliation")}
		}
		handler := rootHandler(stub("peer"), public, internal)
		get := func(path string) *httptest.ResponseRecorder {
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
			return recorder
		}

		for path, contentType := range map[string]string{
			"/":            "text/html; charset=utf-8",
			"/robots.txt":  "text/plain; charset=utf-8",
			"/sitemap.xml": "application/xml; charset=utf-8",
			"/logo.png":    "image/png",
			"/favicon.ico": "image/vnd.microsoft.icon",
		} {
			if response := get(path); response.Code != http.StatusOK || response.Header().Get("Content-Type") != contentType {
				t.Errorf("enabled=%v GET %s = %d %q, want 200 %q", enabled, path, response.Code, response.Header().Get("Content-Type"), contentType)
			}
		}
		for path, body := range map[string]string{"/livez": "live", realtime.PeerPath: "peer"} {
			if response := get(path); response.Code != http.StatusOK || response.Body.String() != body {
				t.Errorf("enabled=%v GET %s = %d %q, want 200 %q", enabled, path, response.Code, response.Body.String(), body)
			}
		}
		if response := get("/no-such-page"); response.Code != http.StatusNotFound || response.Body.String() != "404 page not found\n" {
			t.Errorf("enabled=%v an unknown path = %d %q, want the plain 404", enabled, response.Code, response.Body.String())
		}

		for _, path := range []string{"/no-such-page", "/apple-touch-icon.png", "/no-such.ico"} {
			if got := get(path).Header().Get("Cache-Control"); got != "no-store" {
				t.Errorf("enabled=%v GET %s Cache-Control = %q, want no-store: the edge stores a 404 for a static extension otherwise", enabled, path, got)
			}
		}

		api := get("/v1/")
		if !enabled {
			if api.Code != http.StatusNotFound {
				t.Errorf("GET /v1/ with the public API off = %d, want 404", api.Code)
			}
			continue
		}
		if api.Code != http.StatusBadRequest || api.Header().Get("Content-Type") != "application/json" ||
			api.Header().Get(publicapi.HeaderContractVersion) != contract.ContractVersion ||
			api.Header().Get(publicapi.HeaderRequestID) == "" ||
			!strings.Contains(api.Body.String(), "GET /v1/ is not an endpoint of https://kaana.ai/v1") {
			t.Errorf("GET /v1/ = %d %v %q, want the public API's own refusal", api.Code, api.Header(), api.Body.String())
		}
		if response := get("/internal/v1/settlements"); response.Body.String() != "reconciliation" {
			t.Errorf("GET /internal/v1/settlements = %d %q, want the reconciliation read", response.Code, response.Body.String())
		}
	}
}
