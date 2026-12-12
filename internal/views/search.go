// SPDX-License-Identifier: AGPL-3.0-only

package views

import (
	"html/template"
	"strings"
	"unicode"

	"github.com/perennialtech/nitter/internal/flags"
	"github.com/perennialtech/nitter/internal/prefs"
	"github.com/perennialtech/nitter/internal/query"
	"github.com/perennialtech/nitter/internal/types"
)

// RenderSearch renders the home page search bar.
func RenderSearch() template.HTML {
	return exec("search", nil)
}

type tab struct{ Class, Href, Text string }

// RenderProfileTabs renders the tabs above a profile timeline.
func RenderProfileTabs(q types.Query, username string) template.HTML {
	link := "/" + username
	tabs := []tab{{tabClass(q, types.QueryPosts), link, "Tweets"}}
	if flags.GuestAuth {
		tabs = append(tabs, tab{tabClass(q, types.QueryReplies) + " wide", link + "/with_replies", "Tweets & Replies"})
	} else {
		tabs = append(tabs, tab{tabClass(q, types.QueryReplies), link + "/with_replies", "Replies"})
		tabs = append(tabs, tab{tabClass(q, types.QueryReposts), link + "/reposts", "Retweets"})
	}
	tabs = append(tabs, tab{tabClass(q, types.QueryMedia), link + "/media", "Media"})
	if len(q.FromUser) == 1 {
		tabs = append(tabs, tab{tabClass(q, types.QueryArticles), link + "/articles", "Articles"})
	}
	tabs = append(tabs, tab{tabClass(q, types.QueryTweets), link + "/search", "Search"})
	return exec("tabs", map[string]any{"Class": "tab", "Tabs": tabs})
}

func mediaViewURL(q types.Query, view string) string {
	q.View = view
	return "?" + query.URL(q)
}

// RenderMediaViewTabs renders the profile media layout selector.
func RenderMediaViewTabs(q types.Query) template.HTML {
	current := q.View
	if current == "" {
		current = "timeline"
	}
	var tabs []tab
	for _, view := range query.MediaViews {
		tabs = append(tabs, tab{activeTab(current == view), mediaViewURL(q, view), capitalize(view)})
	}
	return exec("tabs", map[string]any{"Class": "tab media-view-tabs", "Tabs": tabs})
}

// RenderSearchResults labels the actual scope of the results, including
// subsequent pages reached through a cursor link.
func RenderSearchResults(q types.Query, body template.HTML) template.HTML {
	placeholder := "Search community posts…"
	if q.Kind == types.QueryCommunitySearch {
		placeholder = "Search communities…"
	}
	scoped := len(q.FromUser) > 0
	if scoped {
		placeholder = "Search recent profile posts…"
	}
	parts := []template.HTML{exec("timelineHeader", searchForm(q, "/search", placeholder))}
	if !scoped {
		link := func(kind types.QueryKind) string {
			return "?" + query.URL(types.Query{Kind: kind, Text: q.Text})
		}
		top := q.Kind == types.QueryTop || q.Kind == types.QueryCommunities
		discover := q.Kind == types.QueryCommunitySearch
		tabs := []tab{
			{activeTab(!top && !discover), link(types.QueryCommunitiesLatest), "Latest posts"},
			{activeTab(top), link(types.QueryCommunities), "Top posts"},
			{activeTab(discover), link(types.QueryCommunitySearch), "Communities"},
		}
		parts = append(parts, exec("tabs", map[string]any{"Class": "tab search-tabs", "Tabs": tabs}))
		if !discover {
			parts = append(parts, exec("timelineHeader", "Showing posts from communities only."))
		}
	}
	return exec("container", map[string]any{"Class": "timeline-container", "Parts": append(parts, body)})
}

func searchForm(q types.Query, action, placeholder string) template.HTML {
	return exec("searchForm", map[string]string{"Action": action, "Kind": string(q.Kind), "Placeholder": placeholder, "Value": q.Text})
}

// RenderTweetSearch renders a profile or a combined timeline.
func RenderTweetSearch(results types.Timeline, p *prefs.Prefs, path string, pinned *types.Tweet) template.HTML {
	q := results.Query
	user := strings.Join(q.FromUser, ",")
	var parts []template.HTML
	if len(q.FromUser) > 1 {
		parts = append(parts, exec("timelineHeader", strings.Join(q.FromUser, " | ")))
	}
	if len(q.FromUser) > 0 && (q.Kind != types.QueryMedia || q.View != "gallery") {
		parts = append(parts, RenderProfileTabs(q, user))
	}
	if q.Kind == types.QueryMedia && len(q.FromUser) == 1 {
		parts = append(parts, RenderMediaViewTabs(q))
	}
	if q.Kind == types.QueryTweets {
		parts = append(parts, exec("timelineHeader", searchForm(q, "/"+user+"/search", "Search recent posts…")))
	}
	if q.Kind != types.QueryTweets || q.Text != "" || len(results.Content) > 0 {
		parts = append(parts, RenderTimelineTweets(results, p, path, pinned))
	}
	return exec("container", map[string]any{"Class": "timeline-container", "Parts": parts})
}

func RenderRetweeters(results types.UsersTimeline, p *prefs.Prefs) template.HTML {
	return exec("container", map[string]any{"Class": "timeline-container", "Parts": []template.HTML{
		exec("timelineHeader", "Retweets"), RenderTimelineUsers(results, p, ""),
	}})
}

func RenderRetweetersUnavailable() template.HTML {
	return exec("container", map[string]any{"Class": "timeline-container", "Parts": []template.HTML{
		exec("timelineHeader", "Retweets"), exec("timelineNone", "Retweets aren't available in guest mode."),
	}})
}

// capitalize is Nim's unicode.capitalize: the first rune in upper case.
func capitalize(s string) string {
	for i, r := range s {
		return string(unicode.ToUpper(r)) + s[i+len(string(r)):]
	}
	return s
}
