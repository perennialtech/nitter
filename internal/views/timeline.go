// SPDX-License-Identifier: AGPL-3.0-only

package views

import (
	"html/template"
	"net/url"
	"slices"
	"strings"

	"github.com/perennialtech/nitter/internal/formatters"
	"github.com/perennialtech/nitter/internal/prefs"
	"github.com/perennialtech/nitter/internal/query"
	"github.com/perennialtech/nitter/internal/types"
	"github.com/perennialtech/nitter/internal/utils"
)

func timelineViewClass(q types.Query) string {
	if q.Kind != types.QueryMedia {
		return "timeline"
	}
	switch q.View {
	case "grid":
		return "timeline media-grid-view"
	case "gallery":
		return "timeline media-gallery-view"
	}
	return "timeline"
}

func getQuery(q types.Query) string {
	var result string
	if kindOf(q) != types.QueryPosts {
		result = query.URL(q)
	}
	if result != "" {
		result += "&"
	}
	return result
}

// RenderToTop renders the scroll-to-top link; focus is its href ("#" in Nim).
func RenderToTop(focus string) template.HTML {
	return exec("toTop", focus)
}

// RenderNewer renders the "Load newest" link.
func RenderNewer(q types.Query, path, focus string) template.HTML {
	return renderNewer(q, path, focus, "")
}

func renderNewer(q types.Query, path, focus, extra string) template.HTML {
	u := ""
	if s := strings.TrimSuffix(extra+query.URL(q), "&"); s != "" {
		u = "?" + s
	}
	if focus != "" {
		path = strings.ReplaceAll(path, "#m", focus)
	}
	return exec("newer", path+u)
}

// RenderMore renders the "Load more" link.
func RenderMore(q types.Query, cursor, focus, extra string) template.HTML {
	return exec("more", "?"+extra+getQuery(q)+"cursor="+utils.PercentEncode(cursor)+focus)
}

func renderThread(thread types.Tweets, p *prefs.Prefs, path string, bigThumb bool) template.HTML {
	sorted := slices.Clone(thread)
	slices.SortStableFunc(sorted, func(a, b *types.Tweet) int {
		switch {
		case a.ID < b.ID:
			return -1
		case a.ID > b.ID:
			return 1
		}
		return 0
	})
	var items []template.HTML
	for i, t := range sorted {
		// thread has a gap, display "more replies" link
		if i > 0 && t.ReplyID != sorted[i-1].ID {
			items = append(items, exec("moreRepliesThread", formatters.TweetLink(t, true)))
		}
		header := ""
		if t.Pinned || t.Retweet != nil {
			header = "with-header "
		}
		items = append(items, RenderTweet(t, p, path, TweetOpts{
			Class: header + "thread", Index: i, Last: i == len(thread)-1, BigThumb: bigThumb,
		}))
	}
	return exec("thread", items)
}

func renderUser(u types.User, p *prefs.Prefs) template.HTML {
	return exec("user", map[string]any{
		"U": u, "P": p, "AvatarClass": avatarClass(p),
		"Bio": template.HTML(formatters.ReplaceURLs(u.Bio, p, "")),
	})
}

type resultsData struct {
	Newer, ToTop, More, Footer template.HTML
	Items                      []template.HTML
}

func timelineResults[T any](r types.Result[T], path string, render func(T) template.HTML) resultsData {
	var d resultsData
	if !r.Beginning {
		d.Newer = RenderNewer(r.Query, path, "")
	}
	switch {
	case len(r.Content) > 0:
		for _, it := range r.Content {
			d.Items = append(d.Items, render(it))
		}
		if r.Bottom != "" {
			d.More = RenderMore(r.Query, r.Bottom, "", "")
		}
		d.ToTop = RenderToTop("#")
	case r.Beginning:
		d.Footer = exec("noneFound", nil)
	default:
		d.Footer = exec("noMore", nil)
	}
	return d
}

// RenderTimelineUsers renders a list of users.
func RenderTimelineUsers(results types.UsersTimeline, p *prefs.Prefs, path string) template.HTML {
	return exec("timelineResults", timelineResults(results, path, func(u types.User) template.HTML {
		return renderUser(u, p)
	}))
}

func RenderTimelineCommunities(results types.Result[types.Community], p *prefs.Prefs, path string) template.HTML {
	return exec("timelineResults", timelineResults(results, path, func(c types.Community) template.HTML {
		return exec("communitySearchCard", map[string]any{
			"C": c, "P": p, "URL": "/i/communities/" + c.ID,
			"Members": "· " + p.Numbers().Int(c.MemberCount) + " members",
		})
	}))
}

func filterThreads(threads []types.Tweets, p *prefs.Prefs) []types.Tweets {
	var retweets []int64
	var result []types.Tweets
	for _, thread := range threads {
		if len(thread) == 1 {
			t := thread[0]
			var retweetID int64
			if t.Retweet != nil {
				retweetID = t.Retweet.ID
			}
			if slices.Contains(retweets, retweetID) || slices.Contains(retweets, t.ID) ||
				t.Pinned && p.HidePins {
				continue
			}
			if retweetID != 0 {
				retweets = append(retweets, retweetID)
			}
		}
		result = append(result, thread)
	}
	return result
}

// RenderTimelineTweets renders a timeline. pinned may be nil.
func RenderTimelineTweets(results types.Timeline, p *prefs.Prefs, path string, pinned *types.Tweet) template.HTML {
	return renderTimelineTweets(results, p, path, pinned, "")
}

// extra carries non-search pagination parameters, with a trailing ampersand.
func renderTimelineTweets(results types.Timeline, p *prefs.Prefs, path string, pinned *types.Tweet, extra string) template.HTML {
	d := map[string]any{"Class": timelineViewClass(results.Query)}
	if !results.Beginning {
		u, err := url.Parse(path)
		newerPath := path
		if err == nil {
			newerPath = u.EscapedPath()
		}
		d["Newer"] = renderNewer(results.Query, newerPath, "", extra)
	}
	if !p.HidePins && pinned != nil {
		d["Pinned"] = RenderTweet(pinned, p, path, TweetOpts{})
	}

	if len(results.Content) == 0 {
		if results.Failed {
			// Leave out empty-state messages when the underlying fetch failed.
		} else if !results.Beginning {
			d["Footer"] = exec("noMore", nil)
		} else if results.Bottom != "" {
			d["More"] = RenderMore(results.Query, results.Bottom, "", extra)
		} else {
			d["Footer"] = exec("noneFound", nil)
		}
		return exec("timelineTweets", d)
	}

	filtered := filterThreads(results.Content, p)
	bigThumb := false
	if results.Query.View == "gallery" {
		bigThumb = p.GallerySize == "Large"
		gal := "gallery-masonry"
		if p.CompactGallery {
			gal = "gallery-masonry compact"
		}
		d["Gallery"] = gal
		d["ColSize"] = strings.ToLower(p.GallerySize)
	}
	var items []template.HTML
	for _, thread := range filtered {
		if len(thread) == 1 {
			items = append(items, RenderTweet(thread[0], p, path, TweetOpts{BigThumb: bigThumb}))
		} else {
			items = append(items, renderThread(thread, p, path, bigThumb))
		}
	}
	d["Items"] = items

	if results.Bottom != "" {
		d["More"] = RenderMore(results.Query, results.Bottom, "", extra)
	} else {
		d["Footer"] = exec("noMore", nil)
	}
	d["ToTop"] = RenderToTop("#")
	return exec("timelineTweets", d)
}
