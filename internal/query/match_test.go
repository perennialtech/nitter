// SPDX-License-Identifier: AGPL-3.0-only

package query

import (
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/perennialtech/nitter/internal/types"
)

func TestSearchScope(t *testing.T) {
	text := `from:@Alice from:bob from:alice "hello world" -spam`
	want := []string{"alice", "bob"}
	if got, ok := Search(url.Values{"q": {text}}, ""); !ok || !slices.Equal(got.FromUser, want) {
		t.Errorf("authors %v", got.FromUser)
	}
	if got := Keywords(text); got != `"hello world" -spam` {
		t.Errorf("keywords %q", got)
	}
	for _, input := range []string{"f=media", "f=lists", "f=users", "f-images=on", "e-replies=on", "since=2000-01-01", "until=2099-01-01", "min_faves=1", "view=spaces", "q=filter:media", "q=quoted_tweet_id:20", "q=from:NASA+filter:replies", "q=from:github+filter:nativeretweets", "q=conversation_id:20", "q=from:", "q=from:bad@name"} {
		params, err := url.ParseQuery(input)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"", "alice"} {
			if q, ok := Search(params, name); ok {
				t.Errorf("%q for %q accepted as %+v", input, name, q)
			}
		}
	}
	for _, kind := range []types.QueryKind{types.QueryTweets, types.QueryTop, types.QueryCommunities, types.QueryCommunitiesLatest, types.QueryCommunitySearch} {
		q := types.Query{Kind: kind, Text: "c++ & 日本"}
		params, err := url.ParseQuery(URL(q))
		got, ok := Search(params, "")
		if err != nil || !ok || got.Kind != kind || got.Text != q.Text {
			t.Errorf("wrong round trip %+v -> %+v: %v", q, got, err)
		}
	}
}

func TestMatchesQuery(t *testing.T) {
	tweet := &types.Tweet{
		ID:      10,
		Text:    "Launching Go 1.27 today! https://example.com/news @gopher",
		Time:    time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC),
		Stats:   types.TweetStats{Likes: 50},
		Media:   []types.Media{{Kind: types.PhotoMedia, Photo: types.Photo{URL: "a.jpg", AltText: "release chart"}}},
		Card:    &types.Card{Kind: types.CardSummary, URL: "https://example.com/news", Title: "Release Notes"},
		ReplyID: 0,
	}

	if !MatchesQuery(tweet, types.Query{Text: "go"}) {
		t.Fatal("expected word-boundary match for 'go'")
	}
	if MatchesQuery(tweet, types.Query{Text: "launch"}) {
		t.Fatal("expected 'launch' not to match substring of 'Launching'")
	}
	if !MatchesQuery(tweet, types.Query{Text: `"release chart"`}) {
		t.Fatal("expected alt text match")
	}
	if !MatchesQuery(tweet, types.Query{Text: "rust OR go -python"}) {
		t.Fatal("expected OR group with exclusion to match")
	}
	if MatchesQuery(tweet, types.Query{Text: "go -today"}) {
		t.Fatal("expected excluded term to reject tweet")
	}
	if !MatchesQuery(tweet, types.Query{Kind: types.QueryMedia}) || MatchesQuery(&types.Tweet{Text: "text"}, types.Query{Kind: types.QueryMedia}) {
		t.Fatal("wrong media fallback")
	}
	// Retweet media fallback
	rt := &types.Tweet{
		ID: 20,
		Retweet: &types.Tweet{
			ID:    19,
			Media: []types.Media{{Kind: types.VideoMedia, Video: types.Video{Title: "clip"}}},
		},
	}
	if !MatchesQuery(rt, types.Query{Kind: types.QueryMedia, Text: "clip"}) {
		t.Fatal("expected video in repost to match the media timeline")
	}
}
