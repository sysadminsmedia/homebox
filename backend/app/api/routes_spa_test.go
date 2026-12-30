package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

// testBase is the sub-path used across the sub-path tests in this package.
const testBase = "/homebox/"

const testIndexHTML = `<html><head><title>Homebox</title></head><body>` +
	`<script>window.__NUXT__={config:{app:{baseURL:"/",buildId:"x"}}}</script></body></html>`

func testSPAFS() fstest.MapFS {
	return fstest.MapFS{
		"static/public/index.html":   {Data: []byte(testIndexHTML)},
		"static/public/_nuxt/app.js": {Data: []byte("console.log(1)")},
	}
}

func TestNotFoundHandler(t *testing.T) {
	type want struct {
		code     int
		location string
		body     string // substring the body must contain
		index    bool   // body must be the patched index.html
	}
	cases := []struct {
		base, path string
		want       want
	}{
		{testBase, "/", want{code: http.StatusFound, location: testBase}},
		{testBase, "/homebox", want{code: http.StatusFound, location: testBase}},
		{testBase, "/?token=abc", want{code: http.StatusFound, location: testBase + "?token=abc"}},
		{testBase, "/homebox?token=abc", want{code: http.StatusFound, location: testBase + "?token=abc"}},
		{testBase, "/other", want{code: http.StatusNotFound}},
		{testBase, "/_nuxt/app.js", want{code: http.StatusNotFound}},
		{testBase, "/homebox/_nuxt/app.js", want{code: http.StatusOK, body: "console.log(1)"}},
		{testBase, testBase, want{code: http.StatusOK, index: true}},
		{testBase, "/homebox/items/123", want{code: http.StatusOK, index: true}},
		{testBase, "/homebox/index.html", want{code: http.StatusOK, index: true}},
		{testBase, "/homebox/_nuxt", want{code: http.StatusOK, index: true}},
		{"/", "/", want{code: http.StatusOK, index: true}},
		{"/", "/index.html", want{code: http.StatusOK, index: true}},
		{"/", "/items/123", want{code: http.StatusOK, index: true}},
		{"/", "/_nuxt/app.js", want{code: http.StatusOK, body: "console.log(1)"}},
	}

	for _, tc := range cases {
		t.Run(tc.base+" "+tc.path, func(t *testing.T) {
			h := notFoundHandler(testSPAFS(), tc.base)
			w := httptest.NewRecorder()
			if err := h(w, httptest.NewRequest(http.MethodGet, tc.path, nil)); err != nil {
				t.Fatalf("handler error: %v", err)
			}

			if w.Code != tc.want.code {
				t.Fatalf("code = %d, want %d", w.Code, tc.want.code)
			}
			if tc.want.location != "" && w.Header().Get("Location") != tc.want.location {
				t.Errorf("Location = %q, want %q", w.Header().Get("Location"), tc.want.location)
			}
			body := w.Body.String()
			if tc.want.body != "" && !strings.Contains(body, tc.want.body) {
				t.Errorf("body = %q, want it to contain %q", body, tc.want.body)
			}
			if tc.want.index {
				for _, s := range []string{
					`<head><base href="` + tc.base + `">`,
					`window.__HOMEBOX_BASE__="` + tc.base + `"`,
					`baseURL:"` + tc.base + `"`,
				} {
					if !strings.Contains(body, s) {
						t.Errorf("index body missing %q: %s", s, body)
					}
				}
				if ct := w.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
					t.Errorf("Content-Type = %q", ct)
				}
				if cc := w.Header().Get("Cache-Control"); cc != "no-cache" {
					t.Errorf("Cache-Control = %q", cc)
				}
			}
		})
	}
}
