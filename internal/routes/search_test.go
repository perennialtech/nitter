// SPDX-License-Identifier: AGPL-3.0-only

package routes

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/perennialtech/nitter/internal/config"
)

func TestHashtagRedirect(t *testing.T) {
	s := &Server{cfg: &config.Config{StaticDir: t.TempDir()}}
	s.searchRoutes()
	for _, tag := range []string{"日本", "go", "a+b", "%E6%97%A5"} {
		t.Run(tag, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/hashtag/"+url.PathEscape(tag), nil)
			w := httptest.NewRecorder()
			s.ServeHTTP(w, r)
			if w.Code != http.StatusSeeOther {
				t.Fatalf("status = %d, want %d", w.Code, http.StatusSeeOther)
			}
			target, err := url.Parse(w.Header().Get("Location"))
			if err != nil {
				t.Fatal(err)
			}
			if target.Path != "/search" || target.Query().Get("f") != "tweets" || target.Query().Get("q") != "#"+tag {
				t.Errorf("redirect = %q, want search for %q", target, "#"+tag)
			}
		})
	}
}

func TestProfileAndRetiredSearchRoutes(t *testing.T) {
	s := &Server{cfg: &config.Config{StaticDir: t.TempDir()}}
	s.searchRoutes()
	for _, tc := range []struct {
		query    string
		status   int
		location string
	}{
		{"q=%40NASA", http.StatusSeeOther, "/NASA"},
		{"f=users&q=NASA", http.StatusSeeOther, "/NASA"},
		{"f=user&q=space%20exploration", http.StatusNotFound, ""},
		{"q=NASA,github", http.StatusSeeOther, "/NASA,github"},
		{"f=users&q=NASA,github", http.StatusSeeOther, "/NASA,github"},
		{"f=lists&q=test", http.StatusNotFound, ""},
		{"f=list&q=test&cursor=abc", http.StatusNotFound, ""},
	} {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/search?"+tc.query, nil))
		if w.Code != tc.status || w.Header().Get("Location") != tc.location {
			t.Errorf("%s: got %d, %q", tc.query, w.Code, w.Header().Get("Location"))
		}
	}
}

func TestRetiredSearchRoutesDoNotFetchResults(t *testing.T) {
	s := &Server{cfg: &config.Config{StaticDir: t.TempDir(), EnableRSSSearch: true}}
	s.searchRoutes()
	s.statusRoutes()
	s.rssRoutes()
	s.timelineRoutes()
	for _, tc := range []struct {
		path string
		code int
	}{
		{"/search?f=media&q=go", 404},
		{"/search?f=users&q=First+Last", 404},
		{"/search?f=tweets&q=go&f-images=on", 400},
		{"/search?q=go&min_faves=5", 400},
		{"/search?q=go&since=2020-01-01", 400},
		{"/search?q=from%3Aalice+filter%3Areplies", 400},
		{"/search/rss?f=media&q=go", 400},
		{"/search/rss?f=lists&q=go", 400},
		{"/alice/search?q=filter%3Aretweets", 400},
		{"/alice/search/rss?f=media&q=go", 400},
		{"/alice/status/20/quotes", 404},
	} {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if w.Code != tc.code {
			t.Errorf("%s: %d, want %d", tc.path, w.Code, tc.code)
		}
	}
}
