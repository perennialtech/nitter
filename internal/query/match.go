// SPDX-License-Identifier: AGPL-3.0-only

package query

import (
	"slices"
	"strings"

	"github.com/perennialtech/nitter/internal/types"
	"github.com/perennialtech/nitter/internal/utils"
)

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
	return func(t *types.Tweet) bool {
		if t == nil {
			return false
		}
		if q.Kind == types.QueryMedia {
			src := t
			if len(t.Media) == 0 && t.Card == nil && t.Retweet != nil {
				src = t.Retweet
			}
			if len(src.Media) == 0 && (src.Card == nil || src.Card.Image == "" && src.Card.Video == nil) {
				return false
			}
		}
		if len(groups) == 0 && len(excluded) == 0 {
			return true
		}
		var b strings.Builder
		writeSearchText(&b, t, 0)
		text := strings.ToLower(b.String())
		for _, term := range excluded {
			if containsTerm(text, term) {
				return false
			}
		}
		return len(groups) == 0 || slices.ContainsFunc(groups, func(terms []string) bool {
			for _, term := range terms {
				if !containsTerm(text, term) {
					return false
				}
			}
			return true
		})
	}
}
