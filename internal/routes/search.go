// SPDX-License-Identifier: AGPL-3.0-only
package routes

import (
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/perennialtech/nitter/internal/api"
	"github.com/perennialtech/nitter/internal/cache"
	"github.com/perennialtech/nitter/internal/query"
	"github.com/perennialtech/nitter/internal/types"
	"github.com/perennialtech/nitter/internal/utils"
	"github.com/perennialtech/nitter/internal/views"
)

func multipleHandles(q string) bool {
	handles := strings.Split(q, ",")
	return len(handles) > 1 && !slices.ContainsFunc(handles, func(h string) bool { return !query.IsHandle(h) })
}

func (s *Server) searchRoutes() {
	s.get("/search/?", func(c *ctx) error {
		q := c.param("q")
		if len(q) > 500 {
			return c.fail(http.StatusBadRequest, "Search input too long.")
		}
		if path := utils.PastedTwitterLink(q); path != "" {
			return c.redirect(path)
		}
		ctx, p := c.r.Context(), c.prefs()
		title := "Search"
		if q != "" {
			title += " (" + q + ")"
		}

		mode := c.param("f")
		handle, mentioned := strings.CutPrefix(strings.TrimSpace(q), "@")
		if mode == "users" || mode == "user" {
			if query.IsHandle(handle) {
				return c.redirect("/" + handle)
			}
			if multipleHandles(q) {
				return c.redirect("/" + q)
			}
			return c.fail(http.StatusNotFound, "Enter an exact handle to open a profile.")
		}
		sq, ok := query.Search(c.query, "")
		if !ok {
			if mode == "list" || mode == "lists" || mode == "media" {
				return c.fail(http.StatusNotFound, "This search is unavailable.")
			}
			return c.fail(http.StatusBadRequest, "Search community posts or use from:handle with a keyword.")
		}
		if (mode == "" || mentioned && sq.Kind == types.QueryTweets) && c.cursor() == "" {
			if query.IsHandle(handle) {
				if mentioned {
					return c.redirect("/" + handle)
				}
				if id, err := cache.UserID(ctx, handle); err == nil && id != "" && id != "suspended" {
					return c.redirect("/" + handle)
				}
			} else if multipleHandles(q) {
				return c.redirect("/" + q)
			}
		}
		if s.cfg.GuestAuth && len(sq.FromUser) == 0 {
			return c.fail(http.StatusNotFound, "Community search requires account sessions.")
		}
		var body template.HTML
		var empty bool
		var rss string
		path := c.r.URL.EscapedPath()
		if sq.Kind == types.QueryCommunitySearch {
			results, err := api.GraphCommunitySearch(ctx, sq, c.cursor())
			if err != nil {
				return err
			}
			empty = len(results.Content) == 0
			body = views.RenderTimelineCommunities(results, p, path)
		} else {
			tweets, err := searchTweets(ctx, sq, c.cursor())
			if err != nil {
				return err
			}
			empty = len(tweets.Content) == 0
			body = views.RenderTimelineTweets(tweets, p, path, nil)
			if s.cfg.EnableRSSSearch && sq.Text != "" {
				rss = "/search/rss?" + query.URL(sq)
			}
		}
		if c.param("scroll") != "" {
			if empty {
				return c.status(http.StatusNoContent)
			}
			return c.html(http.StatusOK, string(body))
		}
		if sq.Text == "" {
			body = ""
		}
		return c.page(views.RenderSearchResults(sq, body), views.PageOpts{TitleText: title, RSS: rss})
	})

	s.get("/hashtag/@hash", func(c *ctx) error {
		tag, _ := url.PathUnescape(c.param("hash"))
		return c.redirect("/search?f=tweets&q=" + utils.EncodeURL("#"+tag))
	})

	s.get("/opensearch", func(c *ctx) error {
		u := s.cfg.URLPrefix() + "/search?f=tweets&q="
		return c.text(http.StatusOK, "application/opensearchdescription+xml",
			views.GenerateOpenSearchXML(s.cfg.Title, s.cfg.Hostname, u))
	})
}
