// SPDX-License-Identifier: AGPL-3.0-only

package routes

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/perennialtech/nitter/internal/cache"
	"github.com/perennialtech/nitter/internal/config"
	"github.com/perennialtech/nitter/internal/query"
	"github.com/perennialtech/nitter/internal/types"
)

func TestProfileSearchFeedQueries(t *testing.T) {
	for _, keyword := range []string{"launch", "election"} {
		c := ctx{query: url.Values{"q": {keyword}}}
		search := c.timelineQuery("search", "alice", "")
		if got := query.URL(search); got != "f=tweets&q="+keyword || search.FromUser[0] != "alice" {
			t.Errorf("profile RSS key %q", got)
		}
		c.query.Set("f", "media")
		if c.timelineQuery("search", "alice", "").Kind != "" {
			t.Error("retired search accepted")
		}
		media := c.timelineQuery("media", "alice", "")
		if media.Kind != types.QueryMedia || query.URL(media) != "" {
			t.Errorf("profile media feed %+v", media)
		}
	}
}

func TestCommunityNotesRssCacheVariants(t *testing.T) {
	cfg := &config.Config{
		CacheMaxMB: 1, RssCacheTime: 1, EnableRSSCommunityNotes: true, EnableTranslation: true,
	}
	cache.Init(cfg)
	s := &Server{cfg: cfg}
	s.rssRoutes()

	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/i/communitynotes/new/rss", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("unsupported notes feed status %d", w.Code)
	}
	for _, tt := range []struct{ tab, path string }{
		{"helpful", "/i/communitynotes/rss"},
	} {
		t.Run(tt.tab, func(t *testing.T) {
			base := "communitynotes:" + tt.tab
			for _, suffix := range []string{"", ":tr"} {
				_, err := cache.Rss(context.Background(), base+suffix, func() (types.Rss, error) {
					return types.Rss{Feed: base + suffix, Cursor: "123"}, nil
				})
				if err != nil {
					t.Fatal(err)
				}
			}

			for _, request := range []struct {
				query, suffix string
				enabled       bool
			}{
				{"", "", true},
				{"?tr=1", ":tr", true},
				{"?tr=0", "", true},
				{"?tr=1", "", false},
			} {
				cfg.EnableTranslation = request.enabled
				w := httptest.NewRecorder()
				s.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tt.path+request.query, nil))
				if want := base + request.suffix; w.Code != http.StatusOK || w.Body.String() != want {
					t.Errorf("%s (translation %t): status = %d, body = %q, want 200 and %q",
						tt.path+request.query, request.enabled, w.Code, w.Body.String(), want)
				}
			}
		})
	}
}

func TestRssMediaPreferenceCacheVariants(t *testing.T) {
	cfg := &config.Config{CacheMaxMB: 1, RssCacheTime: 1, EnableRSSUserTweets: true}
	cache.Init(cfg)
	s := &Server{cfg: cfg}
	s.rssRoutes()
	for _, key := range []string{"twitter:jack", "direct:twitter:jack"} {
		_, err := cache.Rss(context.Background(), key, func() (types.Rss, error) {
			return types.Rss{Feed: key, Cursor: "123"}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, tt := range []struct {
		query, cookie, want string
	}{
		{"", "on", "direct:twitter:jack"},
		{"", "", "twitter:jack"},
		{"?directMedia=on", "", "direct:twitter:jack"},
		{"?directMedia=false", "on", "twitter:jack"},
	} {
		r := httptest.NewRequest(http.MethodGet, "/jack/rss"+tt.query, nil)
		if tt.cookie != "" {
			r.AddCookie(&http.Cookie{Name: "directMedia", Value: tt.cookie})
		}
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != http.StatusOK || w.Body.String() != tt.want {
			t.Errorf("RSS with query %q and cookie %q: status = %d, body = %q, want 200 and %q",
				tt.query, tt.cookie, w.Code, w.Body.String(), tt.want)
		}
		if got := w.Header().Get("Vary"); got != "Cookie" {
			t.Errorf("RSS Vary = %q, want Cookie", got)
		}
	}
}

func TestFeedCursorOnSinglePage(t *testing.T) {
	tl := types.Timeline{Content: []types.Tweets{{{ID: 789}}, {{ID: 456}}}}
	if got := feedCursor(tl); got != "456" {
		t.Fatalf("missing last post identifier, got %q", got)
	}
	tl.Bottom = "next"
	if got := feedCursor(tl); got != "next" {
		t.Fatalf("lost cursor %q", got)
	}
	if got := feedCursor(types.Timeline{}); got != "" {
		t.Fatalf("unexpected empty feed cursor %q", got)
	}
}
