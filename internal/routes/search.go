// SPDX-License-Identifier: AGPL-3.0-only
package routes

import (
	"errors"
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

func searchUsername(s string) bool {
	return len(s) > 0 && len(s) <= 15 && allIn(s, isUsernameChar)
}

func multipleHandles(q string) bool {
	handles := strings.Split(q, ",")
	return len(handles) > 1 && !slices.ContainsFunc(handles, func(h string) bool { return !searchUsername(h) })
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

		sq := query.Init(c.query, "")
		switch c.param("f") {
		case "":
			// Leave phrases and unmatched names on post search, which can
			// fall back to community posts when FxTwitter is unavailable.
			if len(sq.Filters) != 0 || len(sq.Excludes) != 0 || sq.Since != "" ||
				sq.Until != "" || sq.MinLikes != "" || c.cursor() != "" {
				break
			}
			if q == "" {
				sq.Kind = types.QueryUsers
				break
			}
			handle, mentioned := strings.CutPrefix(strings.TrimSpace(q), "@")
			if searchUsername(handle) {
				if mentioned {
					return c.redirect("/" + handle)
				}
				if id, err := cache.UserID(ctx, handle); err == nil && id != "" && id != "suspended" {
					return c.redirect("/" + handle)
				}
			} else if multipleHandles(q) {
				return c.redirect("/" + q)
			}
		case "user":
			sq.Kind = types.QueryUsers
		case "list", "lists":
			return c.fail(http.StatusNotFound, "List search is unavailable.")
		}
		// media searches support view modes, defaulting like /user/media
		if sq.Kind == types.QueryMedia {
			sq.View = c.mediaView(p)
		}

		switch sq.Kind {
		case types.QueryCommunitySearch, types.QueryCommunities, types.QueryCommunitiesLatest:
			if s.cfg.GuestAuth {
				return c.fail(http.StatusNotFound, "Community search requires account sessions")
			}
			return c.communitySearch(sq, title)
		case types.QueryUsers:
			if multipleHandles(q) {
				return c.redirect("/" + q)
			}
			users, err := api.GraphUserSearch(ctx, sq, c.cursor())
			if errors.Is(err, types.ErrUnavailable) {
				return c.fail(http.StatusServiceUnavailable, "People search is unavailable. Try an exact handle or search posts.")
			}
			if err != nil {
				return err
			}
			return c.page(views.RenderUserSearch(users, p), views.PageOpts{TitleText: title})
		case types.QueryTweets, types.QueryTop, types.QueryMedia:
			tweets, err := searchTweets(ctx, sq, c.cursor())
			if err != nil {
				return err
			}
			var rss string
			if s.cfg.EnableRSSSearch {
				rss = "/search/rss?" + query.URL(sq)
			}
			return c.page(views.RenderTweetSearch(tweets, p, c.fullPath(), nil),
				views.PageOpts{TitleText: title, RSS: rss})
		}
		return c.fail(http.StatusNotFound, "Invalid search")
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

func (c *ctx) communitySearch(q types.Query, title string) error {
	ctx, after, p := c.r.Context(), c.cursor(), c.prefs()
	path := c.r.URL.EscapedPath()
	var body template.HTML
	var empty bool
	if q.Kind == types.QueryCommunitySearch {
		results, err := api.GraphCommunitySearch(ctx, q, after)
		if err != nil {
			return err
		}
		body = views.RenderTimelineCommunities(results, p, path)
		empty = len(results.Content) == 0
	} else {
		results, err := api.GraphCommunityPostSearch(ctx, q, after)
		if err != nil {
			return err
		}
		body = views.RenderTimelineTweets(results, p, path, nil)
		empty = len(results.Content) == 0
	}
	if c.param("scroll") != "" {
		if empty {
			return c.status(http.StatusNoContent)
		}
		return c.html(http.StatusOK, string(body))
	}
	return c.page(views.RenderCommunitySearch(q, body), views.PageOpts{TitleText: title})
}
