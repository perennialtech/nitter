// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tidwall/gjson"

	"github.com/perennialtech/nitter/internal/types"
)

const trendsURL = "https://api.twitter.com/" + restTrends

var trendsCacheTTL = 15 * time.Minute

type trendsEntry struct {
	trends  []types.Trend
	fetched time.Time
	ready   chan struct{}
}

var trendsState = struct {
	sync.Mutex
	cache map[int]*trendsEntry
}{cache: make(map[int]*trendsEntry)}

type trendsFetcher func(ctx context.Context, woeid int) []types.Trend

// fetchTrendsUncached fetches the trends for woeid, or nothing on failure.
// The endpoint needs no account or guest session, so it bypasses the pool
// rather than spending a request from it.
func fetchTrendsUncached(ctx context.Context, woeid int) []types.Trend {
	// FxTwitter offers global trends without geographic selection.
	if woeid == 1 {
		js, err := fxGet(ctx, "trends", "trends", []param{{"count", "50"}}, false)
		if err == nil {
			var trends []types.Trend
			for _, entry := range items(js.Get("trends")) {
				if name := entry.Get("name").Str; name != "" {
					trends = append(trends, types.Trend{Name: name, SearchQuery: name, TweetVolume: -1})
				}
			}
			if len(trends) > 0 {
				return trends
			}
		}
		if ctx.Err() != nil {
			return nil
		}
	}
	h := http.Header{}
	h.Set("authorization", bearerToken)
	h.Set("accept", "*/*")
	h.Set("accept-language", "en-US,en;q=0.9")
	h.Set("user-agent", userAgent)

	resp, err := doRequest(ctx, http.MethodGet, trendsURL+"?id="+strconv.Itoa(woeid), h, "", apiTimeout)
	if err != nil {
		log.Printf("[trends] error fetching woeid %d: %v", woeid, err)
		return nil
	}
	if resp.status != http.StatusOK {
		log.Printf("[trends] fetch failed for woeid %d, status: %d", woeid, resp.status)
		return nil
	}
	if !gjson.Valid(resp.body) {
		log.Printf("[trends] error fetching woeid %d: invalid JSON", woeid)
		return nil
	}
	js := gjson.Parse(resp.body)
	list := items(js)
	if len(list) == 0 || !list[0].Get("trends").Exists() {
		log.Printf("[trends] unexpected response shape for woeid %d", woeid)
		return nil
	}

	var result []types.Trend
	for _, t := range items(list[0].Get("trends")) {
		vol := -1
		if v := t.Get("tweet_volume"); notNull(v) {
			vol = getInt(v)
		}
		nameJs := t.Get("name")
		if !nameJs.Exists() {
			log.Printf("[trends] error fetching woeid %d: trend without a name", woeid)
			return nil
		}
		// cached for trendsCacheTTL; don't pin the response body
		name := strings.Clone(nameJs.Str)
		searchQuery := name
		// take the already decoded query string
		if q := t.Get("query"); q.Type == gjson.String {
			if decoded, err := url.QueryUnescape(q.Str); err == nil {
				searchQuery = strings.Clone(decoded)
			} else {
				searchQuery = strings.Clone(q.Str)
			}
		}
		result = append(result, types.Trend{Name: name, SearchQuery: searchQuery, TweetVolume: vol})
	}
	return result
}

// Trends returns up to maxItems (all if negative) trends for woeid, cached
// for trendsCacheMinutes. A failed refresh is cached too, serving the
// previous trends if there were any.
func Trends(ctx context.Context, woeid, maxItems int) ([]types.Trend, error) {
	return getTrends(ctx, woeid, maxItems, fetchTrendsUncached)
}

func getTrends(ctx context.Context, woeid, maxItems int, fetch trendsFetcher) ([]types.Trend, error) {
	s := &trendsState
	s.Lock()
	entry := s.cache[woeid]
	if entry == nil || !entry.fetched.IsZero() && time.Since(entry.fetched) >= trendsCacheTTL {
		previous := entry
		entry = &trendsEntry{ready: make(chan struct{})}
		s.cache[woeid] = entry
		// Canceled readers can leave while the shared refresh completes.
		go func() {
			fresh := fetch(context.WithoutCancel(ctx), woeid)
			if len(fresh) == 0 && previous != nil {
				fresh = previous.trends
			}
			s.Lock()
			entry.trends = fresh
			entry.fetched = time.Now()
			close(entry.ready)
			s.Unlock()
		}()
	}
	pending := entry.fetched.IsZero()
	s.Unlock()

	if pending {
		select {
		case <-entry.ready:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	n := len(entry.trends)
	if maxItems >= 0 {
		n = min(n, maxItems)
	}
	return entry.trends[:n:n], nil
}
