// SPDX-License-Identifier: AGPL-3.0-only

package cache

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/perennialtech/nitter/internal/api"
	"github.com/perennialtech/nitter/internal/query"
	"github.com/perennialtech/nitter/internal/types"
)

const (
	multiUserPageSize       = 20
	MaxMultiUsers           = 20
	maxFetchRounds          = 10
	maxFilteredFetchRounds  = 6
	filteredSearchCacheTime = 2 * time.Minute
	searchPageCacheTime     = 45 * time.Second

	MediaFallbackPrefix   = "mf:"
	MultiUserCursorPrefix = "mu:"
)

var (
	lookupUserID      = UserID
	lookupUserTweets  = UserTweets
	lookupTweetSearch = api.GraphTweetSearch
)

type multiUserState struct {
	UserID    string `json:"u"`
	Cursor    string `json:"c,omitempty"`
	Cut       int64  `json:"t"`
	Exhausted bool   `json:"e,omitempty"`
}

func itemID(thread types.Tweets) int64 {
	for _, t := range thread {
		if t != nil && t.ID > 0 {
			return t.ID
		}
	}
	return 0
}

func encodeMultiUserCursor(states []multiUserState) string {
	data, err := json.Marshal(states)
	if err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(data)
}

func decodeMultiUserCursor(cursor string) ([]multiUserState, bool) {
	if cursor == "" {
		return nil, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return nil, false
	}
	var states []multiUserState
	if err := json.Unmarshal(raw, &states); err != nil || len(states) == 0 {
		return nil, false
	}
	for i := range states {
		if states[i].Cut <= 0 {
			states[i].Cut = math.MaxInt64
		}
	}
	return states, true
}

// TimelineKindFor maps a QueryKind to the corresponding user timeline endpoint kind.
func TimelineKindFor(q types.Query) types.TimelineKind {
	switch q.Kind {
	case types.QueryReplies:
		return types.TimelineReplies
	case types.QueryMedia:
		return types.TimelineMedia
	case types.QueryArticles:
		return types.TimelineArticles
	case types.QueryReposts:
		return types.TimelineReposts
	default:
		return types.TimelineTweets
	}
}

type indexedThread struct {
	user   int
	id     int64
	thread types.Tweets
}

func filteredTimelineKey(q types.Query, kind types.TimelineKind, names []string, after string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%d|%s|%s",
		query.Param(q, ""), kind, strings.Join(names, ","), after)))
	return "fs:" + hex.EncodeToString(sum[:16])
}

func fetchMultiUserTimeline(ctx context.Context, q types.Query, names []string,
	kind types.TimelineKind, after string) (types.Timeline, error) {
	fetchKind := kind
	if kind == types.TimelineMedia {
		fetchKind = types.TimelineTweets
		if len(q.Filters) == 0 && query.MediaLinkTerm(q) == "" {
			q.Filters = []string{"twimg", "native_video"}
			q.Sep = "OR"
		}
	}

	filtered := query.HasSearchInput(q) || q.Kind == types.QueryMedia
	maxRounds := maxFetchRounds
	if filtered {
		maxRounds = maxFilteredFetchRounds
	}

	result := types.Timeline{Beginning: after == "", Query: q}

	states, ok := decodeMultiUserCursor(after)
	if !ok {
		seenIDs := map[string]bool{}
		for _, name := range names {
			if len(states) >= MaxMultiUsers {
				break
			}
			id, err := lookupUserID(ctx, name)
			if err != nil {
				return types.Timeline{}, err
			}
			if id == "" || id == "suspended" || seenIDs[id] {
				continue
			}
			seenIDs[id] = true
			states = append(states, multiUserState{UserID: id, Cut: math.MaxInt64})
		}
	}
	if len(states) == 0 {
		return result, nil
	}

	match := query.Matcher(q)
	truncated := false
	for range maxRounds {
		var candidates []indexedThread
		seen := make(map[int64]bool)
		next := make([]string, len(states))
		pending := make([]int, len(states))
		for i, state := range states {
			if state.Exhausted {
				continue
			}
			profile, err := lookupUserTweets(ctx, state.UserID, fetchKind, state.Cursor, false)
			if err != nil {
				if ctx.Err() != nil {
					return types.Timeline{}, ctx.Err()
				}
				result.Failed = true
				continue
			}
			for _, thread := range profile.Tweets.Content {
				id := itemID(thread)
				if id <= 0 || id >= state.Cut || !slices.ContainsFunc(thread, match) {
					continue
				}
				pending[i]++
				if !seen[id] {
					seen[id] = true
					candidates = append(candidates, indexedThread{i, id, thread})
				}
			}
			next[i] = profile.Tweets.Bottom
			states[i].Exhausted = next[i] == "" || next[i] == state.Cursor
		}

		slices.SortFunc(candidates, func(a, b indexedThread) int { return cmp.Compare(b.id, a.id) })
		remaining := multiUserPageSize - len(result.Content)
		truncated = len(candidates) > remaining
		for _, item := range candidates[:min(remaining, len(candidates))] {
			result.Content = append(result.Content, item.thread)
			pending[item.user]--
			// Newest first, so the last displayed ID is the next cutoff.
			states[item.user].Cut = item.id
		}

		progressed := false
		for i, state := range states {
			if pending[i] == 0 && !state.Exhausted && state.Cursor != next[i] {
				states[i].Cursor = next[i]
				progressed = true
			}
		}
		if len(result.Content) == multiUserPageSize || result.Failed || !progressed {
			break
		}
	}

	hasMore := truncated || slices.ContainsFunc(states, func(s multiUserState) bool {
		return !s.Exhausted && s.Cursor != ""
	})
	if hasMore && (len(result.Content) > 0 || filtered) {
		result.Bottom = encodeMultiUserCursor(states)
	}
	return result, nil
}

// MultiUserTimeline fetches and merges timelines for names, applying local search
// operators and filters with singleflight deduplication and short-TTL caching.
func MultiUserTimeline(ctx context.Context, q types.Query, names []string, after string) (types.Timeline, error) {
	kind := TimelineKindFor(q)
	q.Text = query.ApplySearchOperators(&q, q.Text)
	filtered := query.HasSearchInput(q) || q.Kind == types.QueryMedia
	if !filtered || len(names) == 0 || entries == nil {
		return fetchMultiUserTimeline(ctx, q, names, kind, after)
	}

	key := filteredTimelineKey(q, kind, names, after)
	tl, err := cached(ctx, key, func() (types.Timeline, time.Duration, error) {
		tl, err := fetchMultiUserTimeline(ctx, q, names, kind, after)
		cacheable := !tl.Failed || after != ""
		if cacheable && (len(tl.Content) > 0 || (after != "" && tl.Bottom != "")) {
			return tl, filteredSearchCacheTime, err
		}
		return tl, 0, err
	})
	if err != nil {
		return types.Timeline{}, err
	}
	tl.Query = q
	return tl, nil
}

// UserMediaTimeline fetches a profile's media timeline, falling back to filtering
// the user's regular tweets when UserMedia returns an empty first page (for example,
// on accounts whose media is flagged as sensitive).
func UserMediaTimeline(ctx context.Context, userID, name string, q types.Query, after string) (types.Profile, error) {
	fallbackCursor, useFallback := strings.CutPrefix(after, MediaFallbackPrefix)
	if !useFallback {
		profile, err := lookupUserTweets(ctx, userID, types.TimelineMedia, after, false)
		if err != nil || after != "" || profile.User.Protected || len(profile.Tweets.Content) > 0 {
			profile.Tweets.Query = q
			return profile, err
		}
	}

	fq := q
	fq.Kind = types.QueryMedia
	if len(fq.Filters) == 0 {
		fq.Filters = []string{"twimg", "native_video"}
		fq.Sep = "OR"
	}
	tl, err := MultiUserTimeline(ctx, fq, []string{name}, fallbackCursor)
	if err != nil {
		return types.Profile{}, err
	}
	tl.Query = q
	tl.Beginning = after == ""
	if tl.Bottom != "" {
		tl.Bottom = MediaFallbackPrefix + tl.Bottom
	}
	return types.Profile{Tweets: tl}, nil
}

func searchPageKey(q types.Query, after string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%s|%s",
		query.Param(q, ""), q.Kind, after)))
	return "ts:" + hex.EncodeToString(sum[:16])
}

// TweetSearch fetches a page of tweet search results with singleflight
// deduplication and short-TTL caching of non-empty pages.
func TweetSearch(ctx context.Context, q types.Query, after string) (types.Timeline, error) {
	if entries == nil {
		return lookupTweetSearch(ctx, q, after)
	}
	key := searchPageKey(q, after)
	tl, err := cached(ctx, key, func() (types.Timeline, time.Duration, error) {
		tl, err := lookupTweetSearch(ctx, q, after)
		if len(tl.Content) > 0 {
			return tl, searchPageCacheTime, err
		}
		return tl, 0, err
	})
	if err != nil {
		return types.Timeline{}, err
	}
	tl.Query = q
	return tl, nil
}
