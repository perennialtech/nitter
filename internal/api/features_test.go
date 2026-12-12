// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tidwall/gjson"

	"github.com/perennialtech/nitter/internal/flags"
	"github.com/perennialtech/nitter/internal/types"
)

func TestProfileRSSEndpoints(t *testing.T) {
	addCookieSessions(t, 1)
	for _, tc := range []struct {
		kind types.TimelineKind
		rss  bool
		want string
	}{
		{types.TimelineTweets, false, "1"}, {types.TimelineTweets, true, "13"},
		{types.TimelineReplies, false, "2"}, {types.TimelineReplies, true, "123"},
		{types.TimelineReposts, false, "3"},
	} {
		var calls atomic.Int32
		fakeUpstream(t, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			if r.Host != "api.fxtwitter.com" || r.URL.Path != "/2/profile/id:123/statuses" || r.URL.Query().Get("with_replies") != "true" || r.URL.Query().Get("cursor") != "next+/" {
				t.Errorf("unexpected request %s", r.URL)
			}
			w.Write([]byte(`{"code":200,"cursor":{"bottom":"b"},"results":[{"id":"1","author":{"id":"123"}},{"id":"7","author":{"id":"99"}},{"id":"2","author":{"id":"123"},"replying_to":{"status":"7"}},{"id":"3","author":{"id":"99"},"reposted_by":{"id":"123"}},{"id":"8","author":{"id":"99"},"replying_to":{"status":"2"}}]}`))
		})
		p, err := GraphUserTweets(t.Context(), "123", tc.kind, "next+/", tc.rss)
		var got string
		for _, thread := range p.Tweets.Content {
			got += strconv.FormatInt(thread[0].ID, 10)
		}
		if err != nil || got != tc.want || p.Tweets.Beginning || p.Tweets.Bottom != "b" || calls.Load() != 1 {
			t.Errorf("%+v: ids=%q, timeline=%+v calls=%d err=%v", tc, got, p.Tweets, calls.Load(), err)
		}
	}
}

func TestGraphQLVariables(t *testing.T) {
	if strings.ContainsAny(gqlFeatures, " \n") || !gjson.Valid(gqlFeatures) {
		t.Fatalf("gqlFeatures: %s", gqlFeatures)
	}
	addCookieSessions(t, 1)
	const cursor = `a"},"x":{"`
	want := []string{graphUserReposts, graphUserArticles, graphTweetEditHistory,
		graphCommunityMembers, graphCommunityHashtags, graphListTweets}
	var calls atomic.Int32
	fakeUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Host == "api.fxtwitter.com" {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		op := strings.TrimPrefix(r.URL.Path, "/i/api/graphql/")
		q := r.URL.Query()
		vars := q.Get("variables")
		js := gjson.Parse(vars)
		if !gjson.Valid(vars) || len(js.Map()) == 0 || js.Get("x").Exists() {
			t.Errorf("%s: %s", op, vars)
		}
		switch op {
		case graphCommunityMembers:
			if q.Has("features") || js.Get("cursor").Raw != "null" {
				t.Errorf("members: %s", r.URL)
			}
		case graphTweetEditHistory, graphUserReposts:
			if js.Get("cursor").Exists() {
				t.Errorf("unexpected cursor: %s", vars)
			}
		default:
			if js.Get("cursor").Str != cursor {
				t.Errorf("cursor did not round trip: %s", vars)
			}
		}
		if i := int(calls.Add(1)) - 1; i >= len(want) || want[i] != op {
			t.Errorf("unexpected operation %s at index %d", op, i)
		}
		w.Write([]byte(`{"data":{"user":{"result":{"timeline":{"timeline":{"instructions":[]}}}}}}`))
	})
	ctx := t.Context()
	GraphUserTweets(ctx, "1", types.TimelineReposts, "", false)
	GraphUserTweets(ctx, "1", types.TimelineArticles, cursor, false)
	GraphEditHistory(ctx, "1")
	GraphCommunityMembers(ctx, "1", "")
	GraphCommunityHashtags(ctx, "1", "tag", cursor)
	GraphListTweets(ctx, "1", cursor)
	if n := int(calls.Load()); n != len(want) {
		t.Fatalf("got %d operations, want %d", n, len(want))
	}
	if got := (obj{{"screen_name", `a"b`}}).String(); got != `{"screen_name":"a\"b"}` {
		t.Errorf("user variables: %s", got)
	}
}

// onDemandFlags turns on-demand translation on for a test, with an empty
// cache.
func onDemandFlags(t *testing.T) {
	onDemand.Lock()
	clear(onDemand.cache)
	onDemand.Unlock()
	old, lang := flags.OnDemandTranslation, flags.OnDemandTranslationLang
	flags.OnDemandTranslation, flags.OnDemandTranslationLang = true, "en"
	t.Cleanup(func() { flags.OnDemandTranslation, flags.OnDemandTranslationLang = old, lang })
}

func TestTranslationCoalescing(t *testing.T) {
	onDemandFlags(t)
	gate := make(chan struct{})
	var posts atomic.Int32
	post := func(ctx context.Context, id, lang, contentType string) (string, error) {
		if id != "123" || lang != "en" || contentType != "POST" {
			t.Errorf("posted %s %s %s", id, lang, contentType)
		}
		posts.Add(1)
		<-gate
		return `data: {"result":{"text":"translated","source_language":"ja"}}`, nil
	}

	var wg sync.WaitGroup
	results := make([]bool, 2)
	for i := range results {
		wg.Go(func() {
			ok, err := translateOnDemand(context.Background(), "123", false, post)
			results[i] = ok && err == nil
		})
	}
	time.Sleep(30 * time.Millisecond)
	if posts.Load() != 1 {
		t.Fatalf("duplicate in-flight translations must be coalesced, got %d posts", posts.Load())
	}
	close(gate)
	wg.Wait()
	if !results[0] || !results[1] {
		t.Fatalf("results %v", results)
	}
	if ok, _ := translateOnDemand(context.Background(), "123", false, post); !ok || posts.Load() != 1 {
		t.Fatal("cached translation must avoid another upstream POST")
	}

	tweet := &types.Tweet{ID: 123, IsTranslatable: true}
	ApplyOnDemandCache(tweet)
	if tweet.Translation != "translated" || tweet.TransLang != "ja" || tweet.TransTarget != "en" || !tweet.Translatable {
		t.Fatalf("cached translation not applied: %+v", tweet)
	}
}

func TestTranslationFailureIsCoalescedAndNegativelyCached(t *testing.T) {
	onDemandFlags(t)
	gate := make(chan struct{})
	var posts atomic.Int32
	post := func(ctx context.Context, id, lang, contentType string) (string, error) {
		if contentType != "COMMUNITY_NOTE" {
			t.Errorf("content type %s", contentType)
		}
		posts.Add(1)
		<-gate
		return "", errors.New("mock upstream failure")
	}

	var wg sync.WaitGroup
	var succeeded atomic.Int32
	for range 2 {
		wg.Go(func() {
			if ok, _ := translateOnDemand(context.Background(), "456", true, post); ok {
				succeeded.Add(1)
			}
		})
	}
	time.Sleep(30 * time.Millisecond)
	close(gate)
	wg.Wait()
	if succeeded.Load() != 0 || posts.Load() != 1 {
		t.Fatalf("succeeded %d, posts %d", succeeded.Load(), posts.Load())
	}
	if ok, _ := translateOnDemand(context.Background(), "456", true, post); ok || posts.Load() != 1 {
		t.Fatal("failed translations must be briefly negative-cached")
	}
}

func TestParseGrokTranslation(t *testing.T) {
	g := parseGrokTranslation("data: {\"result\":{\"text\":\"a \",\"source_language\":\"ja\"}}\r\n" +
		"not json\n" +
		`{"result":{"text":"b","source_language":"fr","rich_text_entities":[{"ref":{"url":"https://t.co/x","expanded_url":"https://e.org"}}]}}`)
	if g.text != "a b" || g.lang != "ja" || len(g.links) != 1 || g.links[0].Expanded != "https://e.org" {
		t.Fatalf("%+v", g)
	}
}

func resetTrends() {
	trendsState.Lock()
	clear(trendsState.cache)
	trendsState.Unlock()
}

func TestTrendsShareRefreshesAndCacheFailures(t *testing.T) {
	resetTrends()
	gate := make(chan struct{})
	var requests atomic.Int32
	fetch := func(ctx context.Context, woeid int) []types.Trend {
		if woeid != 23424977 {
			t.Errorf("woeid %d", woeid)
		}
		requests.Add(1)
		<-gate
		return nil
	}

	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			if trends, err := getTrends(context.Background(), 23424977, 10, fetch); err != nil || len(trends) != 0 {
				t.Errorf("got %v, %v", trends, err)
			}
		})
	}
	time.Sleep(30 * time.Millisecond)
	if requests.Load() != 1 {
		t.Fatalf("concurrent requests must share a refresh, got %d", requests.Load())
	}
	close(gate)
	wg.Wait()
	if trends, _ := getTrends(context.Background(), 23424977, 10, fetch); len(trends) != 0 || requests.Load() != 1 {
		t.Fatal("a failed refresh must be cached")
	}
}

func TestTrendsServeStaleAndCap(t *testing.T) {
	resetTrends()
	saveSettings(t)
	trendsCacheTTL = 0
	woeid := 1
	fresh := []types.Trend{{Name: "a"}, {Name: "b"}, {Name: "c"}}
	ok := true
	fetch := func(ctx context.Context, woeid int) []types.Trend {
		if ok {
			return fresh
		}
		return nil
	}
	if got, _ := getTrends(context.Background(), woeid, 2, fetch); len(got) != 2 || got[1].Name != "b" {
		t.Fatalf("got %v", got)
	}
	ok = false
	if got, _ := getTrends(context.Background(), woeid, -1, fetch); len(got) != 3 {
		t.Fatalf("a failed refresh must serve the previous trends, got %v", got)
	}
}

func TestFetchTrends(t *testing.T) {
	fakeUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Host == "api.fxtwitter.com" {
			if r.URL.Path != "/2/trends" {
				t.Errorf("unexpected fx path %s", r.URL)
			}
			w.WriteHeader(503)
			return
		}
		if r.Host != "api.twitter.com" || r.URL.Path != "/1.1/trends/place.json" || r.URL.RawQuery != "id=1" ||
			r.Header.Get("Authorization") != bearerToken {
			t.Errorf("request %s %s %v", r.Host, r.URL, r.Header)
		}
		w.Write([]byte(`[{"trends":[{"name":"#Go","query":"%23Go+lang","tweet_volume":1200},
			{"name":"Nim","tweet_volume":null}]}]`))
	})
	got := fetchTrendsUncached(context.Background(), 1)
	want := []types.Trend{{Name: "#Go", SearchQuery: "#Go lang", TweetVolume: 1200}, {Name: "Nim", SearchQuery: "Nim", TweetVolume: -1}}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("got %+v", got)
	}
}

// formatAPIStats lists the counts, largest first.
func formatAPIStats() string {
	stats.Lock()
	defer stats.Unlock()
	return formatAPIStatsLocked()
}

func resetAPIStats() {
	stats.Lock()
	defer stats.Unlock()
	clear(stats.calls)
	stats.fxPeakPerMinute = 0
}

func TestAPIStats(t *testing.T) {
	resetAPIStats()
	recordCall("fx", "profile", "ok")
	recordCall("fx", "profile", "ok")
	recordCall("sessions", "UserTweets", "limited")
	if got := formatAPIStats(); got != "fx profile ok=2, sessions UserTweets limited=1" {
		t.Fatalf("got %q", got)
	}
	recordFxMinute(7)
	if got := formatAPIStats(); !strings.HasSuffix(got, "; fx peak/min=7") {
		t.Fatalf("got %q", got)
	}
	resetAPIStats()
}

func TestCommunityPostSearchRequests(t *testing.T) {
	addCookieSessions(t, 1)
	for _, tc := range []struct {
		kind types.QueryKind
		op   string
	}{
		{types.QueryTweets, graphCommunityLatest}, {types.QueryTop, graphCommunityTop},
		{types.QueryCommunitiesLatest, graphCommunityLatest}, {types.QueryCommunities, graphCommunityTop},
	} {
		var calls atomic.Int32
		q := types.Query{Kind: tc.kind, Text: "space & science"}
		fakeUpstream(t, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			vars := gjson.Parse(r.URL.Query().Get("variables"))
			if r.Host != "x.com" || !strings.HasSuffix(r.URL.Path, tc.op) || vars.Get("rawQuery").String() != q.Text || vars.Get("cursor").String() != "same" {
				t.Errorf("unexpected request %s %s", r.Host, r.URL)
			}
			w.Write([]byte(`{"data":{"search_by_raw_query":{"communities_posts_search_page":{"timeline":{"instructions":[{"type":"TimelineAddEntries","entries":[{"entryId":"cursor-bottom-1","content":{"value":"same"}}]}]}}}}}`))
		})
		empty, err := GraphCommunityPostSearch(t.Context(), types.Query{Kind: tc.kind}, "")
		if err != nil || !empty.Beginning || len(empty.Content) != 0 || calls.Load() != 0 {
			t.Fatalf("empty query fetched: %v", err)
		}
		page, err := GraphCommunityPostSearch(t.Context(), q, "same")
		if err != nil || page.Bottom != "" || len(page.Content) != 0 || page.Query.Text != q.Text || calls.Load() != 1 {
			t.Fatalf("repeated cursor: %+v err %v, %d calls", page, err, calls.Load())
		}
	}
}
