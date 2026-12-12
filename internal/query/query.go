// SPDX-License-Identifier: AGPL-3.0-only

// Package query parses community and profile searches and builds their links.
package query

import (
	"net/url"
	"slices"
	"strings"

	"github.com/perennialtech/nitter/internal/types"
	"github.com/perennialtech/nitter/internal/utils"
)

var MediaViews = []string{"timeline", "grid", "gallery"}

// Search rejects stale filter links before they can show unfiltered results.
func Search(params url.Values, name string) (types.Query, bool) {
	for key := range params {
		if strings.HasPrefix(key, "f-") || strings.HasPrefix(key, "e-") || strings.HasPrefix(key, "i-") ||
			key == "since" || key == "until" || key == "min_faves" || key == "view" {
			return types.Query{}, false
		}
	}
	q := types.Query{Kind: types.QueryKind(params.Get("f")), Text: strings.TrimSpace(params.Get("q"))}
	switch q.Kind {
	case "", "live", types.QueryTweets:
		q.Kind = types.QueryTweets
	case types.QueryTop, types.QueryCommunitySearch, types.QueryCommunities, types.QueryCommunitiesLatest:
		if name != "" {
			return types.Query{}, false
		}
	default:
		return types.Query{}, false
	}
	if name != "" {
		q.FromUser = strings.Split(name, ",")
	}
	for _, word := range searchTokens(q.Text) {
		op, value, ok := strings.Cut(strings.TrimPrefix(strings.ToLower(word), "-"), ":")
		if !ok {
			continue
		}
		switch op {
		case "filter", "include", "since", "until", "min_faves", "min_retweets", "min_replies", "place", "conversation_id", "quoted_tweet_id", "url", "max_id", "to", "lang":
			return types.Query{}, false
		case "from":
			handle := strings.TrimPrefix(value, "@")
			if (q.Kind != types.QueryTweets && q.Kind != types.QueryCommunitiesLatest) || name != "" || strings.HasPrefix(word, "-") || !utils.ValidHandle(handle) {
				return types.Query{}, false
			}
			if !slices.Contains(q.FromUser, handle) {
				q.FromUser = append(q.FromUser, handle)
			}
		}
	}
	return q, true
}

func Media(name, view string) types.Query {
	return types.Query{Kind: types.QueryMedia, FromUser: []string{name}, View: view}
}

func Articles(name string) types.Query {
	return types.Query{Kind: types.QueryArticles, FromUser: []string{name}}
}

func Replies(name string) types.Query {
	return types.Query{Kind: types.QueryReplies, FromUser: []string{name}}
}

func Reposts(name string) types.Query {
	return types.Query{Kind: types.QueryReposts, FromUser: []string{name}}
}

// URL preserves the active tab and search text across pagination.
func URL(q types.Query) string {
	switch q.Kind {
	case types.QueryMedia:
		if q.View != "" {
			return "view=" + utils.EncodeURL(q.View)
		}
	case types.QueryTweets, types.QueryTop, types.QueryCommunitySearch, types.QueryCommunities, types.QueryCommunitiesLatest:
		result := "f=" + string(q.Kind)
		if q.Text != "" {
			result += "&q=" + utils.EncodeURL(q.Text)
		}
		return result
	}
	return ""
}
