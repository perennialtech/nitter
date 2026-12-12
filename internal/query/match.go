// SPDX-License-Identifier: AGPL-3.0-only

package query

import (
	"strings"

	"github.com/perennialtech/nitter/internal/types"
)

func isWordChar(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '_'
}

func IsHandle(name string) bool {
	if len(name) == 0 || len(name) > 15 {
		return false
	}
	for i := 0; i < len(name); i++ {
		if !isWordChar(name[i]) {
			return false
		}
	}
	return true
}

func searchTokens(text string) []string {
	var tokens []string
	var cur strings.Builder
	quoted := false
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c == '"' {
			quoted = !quoted
			cur.WriteByte(c)
		} else if !quoted && (c == ' ' || c == '\t' || c == '\n' || c == '\r') {
			if cur.Len() > 0 {
				tokens = append(tokens, cur.String())
				cur.Reset()
			}
		} else {
			cur.WriteByte(c)
		}
	}
	if cur.Len() > 0 {
		tokens = append(tokens, cur.String())
	}
	return tokens
}

func cleanTerm(token string) string {
	return strings.Trim(token, `"`)
}

func containsTerm(haystack, term string) bool {
	if term == "" {
		return true
	}
	startsWord := isWordChar(term[0])
	endsWord := isWordChar(term[len(term)-1])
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
		if (!startsWord || !isWordChar(before)) && (!endsWord || !isWordChar(after)) {
			return true
		}
		start = pos + 1
	}
	return false
}

// Keywords leaves quoted phrases intact when removing the author restriction.
func Keywords(text string) string {
	var terms []string
	for _, word := range searchTokens(text) {
		if !strings.HasPrefix(strings.ToLower(word), "from:") {
			terms = append(terms, word)
		}
	}
	return strings.Join(terms, " ")
}

func effectiveMediaTweet(t *types.Tweet) *types.Tweet {
	if len(t.Media) == 0 && t.Card == nil && t.Retweet != nil {
		return t.Retweet
	}
	return t
}

func hasMedia(t *types.Tweet) bool {
	src := effectiveMediaTweet(t)
	return len(src.Media) > 0 || (src.Card != nil && (src.Card.Image != "" || src.Card.Video != nil))
}

func tweetSearchText(t *types.Tweet, depth int) string {
	if t == nil || depth > 2 {
		return ""
	}
	var b strings.Builder
	b.WriteString(t.Text)
	if t.Card != nil {
		b.WriteByte(' ')
		b.WriteString(t.Card.Title)
		b.WriteByte(' ')
		b.WriteString(t.Card.Text)
		b.WriteByte(' ')
		b.WriteString(t.Card.Dest)
		b.WriteByte(' ')
		b.WriteString(t.Card.URL)
	}
	if t.Poll != nil {
		for _, opt := range t.Poll.Options {
			b.WriteByte(' ')
			b.WriteString(opt)
		}
	}
	for _, m := range t.Media {
		switch m.Kind {
		case types.PhotoMedia:
			b.WriteByte(' ')
			b.WriteString(m.Photo.AltText)
		case types.VideoMedia:
			b.WriteByte(' ')
			b.WriteString(m.Video.Title)
			b.WriteByte(' ')
			b.WriteString(m.Video.Description)
		case types.GifMedia:
			b.WriteByte(' ')
			b.WriteString(m.Gif.AltText)
		}
	}
	if t.Retweet != nil {
		b.WriteByte(' ')
		b.WriteString(tweetSearchText(t.Retweet, depth+1))
	}
	if t.Quote != nil {
		b.WriteByte(' ')
		b.WriteString(tweetSearchText(t.Quote, depth+1))
	}
	return b.String()
}

func matchesSearchText(t *types.Tweet, text string) bool {
	if strings.TrimSpace(text) == "" {
		return true
	}
	haystack := strings.ToLower(tweetSearchText(t, 0))
	groups := [][]string{{}}
	var excluded []string
	for _, token := range searchTokens(text) {
		low := strings.ToLower(token)
		if low == "or" {
			groups = append(groups, nil)
		} else if len(token) > 1 && token[0] == '-' {
			excluded = append(excluded, strings.ToLower(cleanTerm(token[1:])))
		} else {
			groups[len(groups)-1] = append(groups[len(groups)-1], strings.ToLower(cleanTerm(token)))
		}
	}

	hasPositive := false
	matched := false
	for _, group := range groups {
		if len(group) == 0 {
			continue
		}
		hasPositive = true
		allMatch := true
		for _, term := range group {
			if !containsTerm(haystack, term) {
				allMatch = false
				break
			}
		}
		if allMatch {
			matched = true
			break
		}
	}
	if hasPositive && !matched {
		return false
	}

	for _, term := range excluded {
		if term != "" && containsTerm(haystack, term) {
			return false
		}
	}
	return true
}

// MatchesQuery filters the profile posts already fetched from FxTwitter.
func MatchesQuery(tweet *types.Tweet, q types.Query) bool {
	return tweet != nil && (q.Kind != types.QueryMedia || hasMedia(tweet)) && matchesSearchText(tweet, q.Text)
}
