// SPDX-License-Identifier: AGPL-3.0-only

package query

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/perennialtech/nitter/internal/types"
	"github.com/perennialtech/nitter/internal/utils"
)

func addUnique(list *[]string, value string) {
	if value != "" && !slices.Contains(*list, value) {
		*list = append(*list, value)
	}
}

func isISODate(s string) bool {
	if len(s) != 10 || s[4] != '-' || s[7] != '-' {
		return false
	}
	for i := range s {
		if i == 4 || i == 7 {
			continue
		}
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func searchTokens(text string) []string {
	var tokens []string
	start := 0
	quoted := false
	for i := range len(text) {
		switch text[i] {
		case '"':
			quoted = !quoted
		case ' ', '\t', '\n', '\r':
			if !quoted {
				if i > start {
					tokens = append(tokens, text[start:i])
				}
				start = i + 1
			}
		}
	}
	if start < len(text) {
		tokens = append(tokens, text[start:])
	}
	return tokens
}

func containsTerm(haystack, term string) bool {
	if term == "" {
		return true
	}
	startsWord := utils.IsUsernameChar(term[0])
	endsWord := utils.IsUsernameChar(term[len(term)-1])
	for start := 0; start < len(haystack); {
		idx := strings.Index(haystack[start:], term)
		if idx < 0 {
			return false
		}
		pos := start + idx
		var before, after byte
		if pos > 0 {
			before = haystack[pos-1]
		}
		if pos+len(term) < len(haystack) {
			after = haystack[pos+len(term)]
		}
		if (!startsWord || !utils.IsUsernameChar(before)) && (!endsWord || !utils.IsUsernameChar(after)) {
			return true
		}
		start = pos + 1
	}
	return false
}

// HasSearchInput reports whether q carries any user-supplied search terms or filters.
func HasSearchInput(q types.Query) bool {
	return q.Text != "" || len(q.Filters) > 0 || len(q.Excludes) > 0 ||
		len(q.Includes) > 0 || q.Since != "" || q.Until != "" || q.MinLikes != ""
}

// ParseFromUsers extracts valid from:username operators from text, up to limit.
func ParseFromUsers(text string, limit int) []string {
	var users []string
	seen := map[string]struct{}{}
	for _, token := range searchTokens(text) {
		low := strings.ToLower(token)
		if !strings.HasPrefix(low, "from:") {
			continue
		}
		name := strings.TrimPrefix(token[5:], "@")
		if !utils.ValidHandle(name) {
			continue
		}
		key := strings.ToLower(name)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		users = append(users, name)
		if limit > 0 && len(users) >= limit {
			break
		}
	}
	return users
}

// ApplySearchOperators extracts supported inline operators from text into q
// and returns the remaining keyword query text.
func ApplySearchOperators(q *types.Query, text string) string {
	var words []string
	for _, token := range searchTokens(text) {
		op, val, found := strings.Cut(strings.ToLower(token), ":")
		if !found {
			words = append(words, token)
			continue
		}
		switch op {
		case "from":
			continue
		case "-filter":
			if slices.Contains(ValidFilters, val) {
				addUnique(&q.Excludes, val)
			}
		case "filter":
			if slices.Contains(ValidFilters, val) {
				addUnique(&q.Filters, val)
			}
		case "-include":
			addUnique(&q.Excludes, val)
		case "include":
			addUnique(&q.Includes, val)
		case "since":
			if isISODate(val) {
				q.Since = val
			}
		case "until":
			if isISODate(val) {
				q.Until = val
			}
		case "min_faves":
			if utils.ValidateNumber(val) != "" {
				q.MinLikes = val
			}
		default:
			words = append(words, token)
		}
	}
	return strings.Join(words, " ")
}

func writeSearchText(b *strings.Builder, t *types.Tweet, depth int) {
	if depth > 2 {
		return
	}
	b.WriteString(t.Text)
	add := func(text string) {
		b.WriteByte(' ')
		b.WriteString(text)
	}
	if c := t.Card; c != nil {
		add(c.Title)
		add(c.Text)
		add(c.Dest)
		add(c.URL)
	}
	if t.Poll != nil {
		for _, opt := range t.Poll.Options {
			add(opt)
		}
	}
	for _, m := range t.Media {
		switch m.Kind {
		case types.PhotoMedia:
			add(m.Photo.AltText)
		case types.VideoMedia:
			add(m.Video.Title)
			add(m.Video.Description)
		case types.GifMedia:
			add(m.Gif.AltText)
		}
	}
	for _, nested := range []*types.Tweet{t.Retweet, t.Quote} {
		if nested != nil {
			b.WriteByte(' ')
			writeSearchText(b, nested, depth+1)
		}
	}
}

func matchesFilter(t *types.Tweet, filter string, text func() string) bool {
	src := t
	if len(t.Media) == 0 && t.Card == nil && t.Retweet != nil {
		src = t.Retweet
	}
	switch filter {
	case "media", "twimg":
		return len(src.Media) > 0 || src.Card != nil && (src.Card.Image != "" || src.Card.Video != nil)
	case "images":
		return src.HasPhotos() || src.Card != nil && src.Card.Image != ""
	case "videos", "consumer_video":
		return src.HasVideos() || src.HasGifs()
	case "native_video":
		return src.HasVideos()
	case "spaces":
		return src.Card != nil && src.Card.Kind == types.CardAudiospace || strings.Contains(text(), "/i/spaces/")
	case "links":
		return t.Card != nil || strings.Contains(text(), "http://") || strings.Contains(text(), "https://")
	case "news":
		return t.Card != nil && t.Card.URL != ""
	case "quote":
		return t.Quote != nil
	case "mentions":
		return t.Retweet == nil && (strings.Contains(t.Text, "@") || len(t.MediaTags) > 0)
	case "replies":
		return t.ReplyID > 0
	case "retweets", "nativeretweets":
		return t.Retweet != nil
	default:
		return false
	}
}

func matchesToken(haystack, token string) bool {
	if urlPart, ok := strings.CutPrefix(token, "url:"); ok {
		return strings.Contains(haystack, urlPart)
	}
	return containsTerm(haystack, token)
}

// Matcher prepares local search terms once for all the tweets in a page.
func Matcher(q types.Query) func(*types.Tweet) bool {
	var groups [][]string
	var group, excluded []string
	if strings.TrimSpace(q.Text) == "" {
		q.Text = ""
	}
	for _, token := range searchTokens(strings.ToLower(q.Text)) {
		switch {
		case token == "or":
			if len(group) > 0 {
				groups = append(groups, group)
				group = nil
			}
		case len(token) > 1 && token[0] == '-':
			if term := strings.Trim(token[1:], `"`); term != "" {
				excluded = append(excluded, term)
			}
		default:
			group = append(group, strings.Trim(token, `"`))
		}
	}
	if len(group) > 0 {
		groups = append(groups, group)
	}
	media := MediaLinkTerm(q)
	minLikes, likesErr := strconv.Atoi(q.MinLikes)
	return func(t *types.Tweet) bool {
		if t == nil || likesErr == nil && t.Stats.Likes < minLikes {
			return false
		}
		if !t.Time.IsZero() && (len(q.Since) == 10 || len(q.Until) == 10) {
			date := t.Time.UTC().Format(time.DateOnly)
			if len(q.Since) == 10 && date < q.Since || len(q.Until) == 10 && date > q.Until {
				return false
			}
		}

		// A media filter alone needs no text. Other filters share one expansion.
		var haystack string
		text := func() string {
			if haystack == "" {
				var b strings.Builder
				writeSearchText(&b, t, 0)
				haystack = strings.ToLower(b.String())
			}
			return haystack
		}
		matches := func(term string) bool { return matchesToken(text(), term) }
		if media != "" && !matches(media) || slices.ContainsFunc(excluded, matches) {
			return false
		}
		if len(groups) > 0 && !slices.ContainsFunc(groups, func(terms []string) bool {
			for _, term := range terms {
				if !matches(term) {
					return false
				}
			}
			return true
		}) {
			return false
		}
		filter := func(f string) bool { return matchesFilter(t, f, text) }
		if slices.ContainsFunc(q.Excludes, filter) {
			return false
		}
		for _, f := range q.Includes {
			if !filter(f) {
				return false
			}
		}
		if q.Sep == "OR" && len(q.Filters) > 0 {
			return slices.ContainsFunc(q.Filters, filter)
		}
		for _, f := range q.Filters {
			if !filter(f) {
				return false
			}
		}
		return true
	}
}
