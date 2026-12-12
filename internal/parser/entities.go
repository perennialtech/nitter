// SPDX-License-Identifier: AGPL-3.0-only

package parser

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/tidwall/gjson"

	"github.com/perennialtech/nitter/internal/formatters"
	"github.com/perennialtech/nitter/internal/types"
	"github.com/perennialtech/nitter/internal/utils"
)

const (
	unicodeOpen  = "￺"
	unicodeClose = "￻"
	unicodeAmp   = "￹"
	xmlOpen      = "&lt;"
	xmlClose     = "&gt;"
)

var (
	// Nim's re module runs PCRE in byte mode; for these patterns that gives
	// the same output as Go's rune-based matching on valid UTF-8.
	unRegex   = regexp.MustCompile(`(^|[^A-z0-9\-_./?])@([A-z0-9_]{1,15})`)
	unReplace = `${1}<a href="/${2}">@${2}</a>`

	htRegex   = regexp.MustCompile(`(^|[^\w\-_./?])([#$]|＃)([\w_]+)`)
	htReplace = `${1}<a href="/search?f=tweets&q=%23${3}">${2}${3}</a>`

	xmlEscaper = strings.NewReplacer(
		"<", "&lt;", ">", "&gt;", "&", "&amp;", `"`, "&quot;", "'", "&apos;")
	entityEscaper   = strings.NewReplacer("&", unicodeAmp, "<", unicodeOpen, ">", unicodeClose)
	entityUnescaper = strings.NewReplacer(unicodeAmp, "&amp;", unicodeOpen, xmlOpen, unicodeClose, xmlClose)
)

// xmlEscape is Nim's xmltree.escape.
func xmlEscape(s string) string { return xmlEscaper.Replace(s) }

type replaceKind int

const (
	rkRemove replaceKind = iota
	rkURL
	rkHashtag
	rkMention
)

// replaceSlice replaces the runes a..b (inclusive, like a Nim slice).
type replaceSlice struct {
	a, b         int
	kind         replaceKind
	url, display string
}

// cmpSlices is the Nim comparator, which compares x's start with y's end.
func cmpSlices(x, y replaceSlice) int { return cmp.Compare(x.a, y.b) }

// deduplicate drops slices starting where an earlier one does, moving the
// last element into the gap like Nim's seq.del.
func deduplicate(s []replaceSlice) []replaceSlice {
	for i := 0; i < len(s); i++ {
		for j := i + 1; j < len(s); {
			if s[i].a == s[j].a {
				s[j] = s[len(s)-1]
				s = s[:len(s)-1]
			} else {
				j++
			}
		}
	}
	return s
}

func sortSlices(s []replaceSlice) { nimSort(s, cmpSlices) }

// extractSlice reads an entity's [start, end) indices as an inclusive slice.
func extractSlice(js gjson.Result) (int, int) {
	ind := js.Get("indices")
	return getInt(idx(ind, 0)), getInt(idx(ind, 1)) - 1
}

func appendURL(repls []replaceSlice, url string, a, b, end int, hideTwitter, hideArticle bool) []replaceSlice {
	if (hideTwitter && b+1 >= end || hideArticle && strings.Contains(url, "/article/")) && utils.IsTwitterURL(url) {
		if a < end {
			repls = append(repls, replaceSlice{kind: rkRemove, a: a, b: b})
		}
		return repls
	}
	return append(repls, replaceSlice{kind: rkURL, url: url, display: formatters.ShortLink(url), a: a, b: b})
}

// replacedWith renders runes[start:end] with the replacements applied as
// links, skipping replacements whose range doesn't fit the text.
func replacedWith(runes []rune, repls []replaceSlice, start, end int) string {
	return replacedWithText(runes, repls, start, end, func(s string) string { return s })
}

// isLinkable reports whether url is a path or an http(s) URL.
func isLinkable(url string) bool {
	if strings.HasPrefix(url, "/") {
		return true
	}
	scheme, _, ok := strings.Cut(url, ":")
	scheme = strings.ToLower(scheme)
	return ok && (scheme == "http" || scheme == "https")
}

// replacedWithText is replacedWith, passing the text outside the
// replacements through text.
func replacedWithText(runes []rune, repls []replaceSlice, start, end int, text func(string) string) string {
	pos := max(0, start)
	var sb strings.Builder
	sb.Grow(len(runes))
	for _, rep := range repls {
		if rep.a < 0 || rep.a > rep.b || rep.b >= len(runes) {
			continue
		}
		if pos < rep.a {
			sb.WriteString(text(string(runes[pos:rep.a])))
		}
		pos = rep.b + 1
		switch rep.kind {
		case rkHashtag:
			if rep.a+1 <= rep.b {
				name := string(runes[rep.a+1 : rep.b+1])
				symbol := string(runes[rep.a])
				sb.WriteString(`<a href="/search?f=tweets&q=%23` + xmlEscape(name) + `">` +
					symbol + name + "</a>")
			}
		case rkMention:
			sb.WriteString(`<a href="` + xmlEscape(rep.url) + `" title="` + xmlEscape(rep.display) +
				`">` + string(runes[rep.a:rep.b+1]) + "</a>")
		case rkURL:
			if isLinkable(rep.url) {
				sb.WriteString(`<a href="` + xmlEscape(rep.url) + `">` + xmlEscape(rep.display) + "</a>")
			} else {
				sb.WriteString(xmlEscape(rep.display))
			}
		}
	}

	if end = min(len(runes), end); pos < end {
		sb.WriteString(text(string(runes[pos:end])))
	}
	return sb.String()
}

func stripTrailing(s string) string { return strings.TrimRight(s, " \t\v\r\n\f") }

func linkUsersAndHashtags(s string) string {
	s = unRegex.ReplaceAllString(s, unReplace)
	return htRegex.ReplaceAllString(s, htReplace)
}

// expandBio renders a profile description, which X sends as plain text
// (unlike tweet text), with its URL entities as links and the mentions and
// hashtags in the text between them linked. xmlEscape's named entities,
// unlike html.EscapeString's "&#39;", give the hashtag pattern nothing to
// match.
func expandBio(bio string, repls []replaceSlice) string {
	runes := []rune(bio)
	repls = deduplicate(repls)
	sortSlices(repls)
	return replacedWithText(runes, repls, 0, len(runes), func(s string) string {
		return linkUsersAndHashtags(xmlEscape(s))
	})
}

func expandUserEntities(user *types.User, js gjson.Result) {
	ent := js.Get("entities")
	if urls := ent.Get("url.urls"); notNull(urls) {
		user.Website = getExpandedURL(idx(urls, 0), "")
	}

	var repls []replaceSlice
	for _, u := range arr(ent.Get("description.urls")) {
		a, b := extractSlice(u)
		repls = appendURL(repls, getExpandedURL(u, ""), a, b, 0, false, false)
	}
	user.Bio = expandBio(user.Bio, repls)
}

// X uses two entity layouts. Only the legacy layout supplies media URLs
// and removes visible mentions from the list of reply recipients.
type entityFields struct {
	urls, hashtags, symbols, mentions string
}

var (
	legacyFields = entityFields{"urls", "hashtags", "symbols", "user_mentions"}
	modernFields = entityFields{"url_entities", "details.hashtag_entities", "details.cashtag_entities", "mention_entities"}
)

func expandTextEntities(tweet *types.Tweet, entities gjson.Result, fields entityFields, text string, start, end int,
	replyTo string, hasRedundantLink, hasArticle bool) {
	var repls []replaceSlice
	for _, u := range arr(entities.Get(fields.urls)) {
		original := u.Get("url").Str
		if original == "" || !strings.Contains(text, original) {
			continue
		}
		a, b := extractSlice(u)
		url := getExpandedURL(u, "")
		repls = appendURL(repls, url, a, b, end, hasRedundantLink, hasArticle)
		if tweet.Card != nil && original == tweet.Card.URL {
			tweet.Card.URL = url
		}
	}
	if fields == legacyFields {
		for _, m := range arr(entities.Get("media")) {
			a, b := extractSlice(m)
			repls = appendURL(repls, getExpandedURL(m, ""), a, b, end, true, false)
		}
	}
	for _, key := range []string{fields.hashtags, fields.symbols} {
		for _, tag := range arr(entities.Get(key)) {
			a, b := extractSlice(tag)
			repls = append(repls, replaceSlice{kind: rkHashtag, a: a, b: b})
		}
	}
	for _, mention := range arr(entities.Get(fields.mentions)) {
		name := mention.Get("screen_name").Str
		a, b := extractSlice(mention)
		i := slices.Index(tweet.Reply, name)

		if a >= start {
			repls = append(repls, replaceSlice{kind: rkMention, a: a, b: b,
				url: "/" + name, display: mention.Get("name").Str})
			if fields == legacyFields && i >= 0 && name != replyTo {
				tweet.Reply = slices.Delete(tweet.Reply, i, i+1)
			}
		} else if i == -1 && tweet.ReplyID != 0 {
			tweet.Reply = append(tweet.Reply, name)
		}
	}

	repls = deduplicate(repls)
	sortSlices(repls)

	tweet.Text = stripTrailing(replacedWith([]rune(text), repls, start, end))
}

func textRange(r gjson.Result) (int, int) {
	return getInt(idx(r, 0)), getInt(idx(r, 1))
}

func expandTweetEntities(tweet *types.Tweet, js gjson.Result, hasArticle bool) {
	entities := js.Get("entities")
	if isNull(entities) {
		return
	}
	start, end := textRange(js.Get("display_text_range"))
	hasQuote := getBool(js.Get("is_quote_status"))
	hasJobCard := tweet.Card != nil && tweet.Card.Kind == types.CardJobDetails

	replyTo := ""
	if tweet.ReplyID != 0 {
		if reply := js.Get("in_reply_to_screen_name"); notNull(reply) {
			replyTo = reply.Str
			tweet.Reply = append(tweet.Reply, replyTo)
		}
	}

	expandTextEntities(tweet, entities, legacyFields, tweet.Text, start, end, replyTo,
		hasQuote || hasJobCard, hasArticle)
}

func expandTweetEntitiesV2(tweet *types.Tweet, js gjson.Result, hasArticle bool) {
	start, end := textRange(js.Get("details.display_text_range"))
	hasQuote := has(js, "quoted_tweet_results")
	hasJobCard := tweet.Card != nil && tweet.Card.Kind == types.CardJobDetails
	hasAttribution := tweet.Attribution != nil

	expandTextEntities(tweet, js, modernFields, tweet.Text, start, end, "",
		hasQuote || hasJobCard || hasAttribution, hasArticle)
}

var (
	noteEscaper   = strings.NewReplacer("<", unicodeOpen, ">", unicodeClose)
	noteUnescaper = strings.NewReplacer(unicodeOpen, xmlOpen, unicodeClose, xmlClose)
)

func expandNoteTweetEntities(tweet *types.Tweet, js gjson.Result) {
	entities := js.Get("entity_set")
	if isNull(entities) {
		return
	}
	text := noteEscaper.Replace(js.Get("text").Str)
	hasAttribution := tweet.Attribution != nil

	expandTextEntities(tweet, entities, legacyFields, text, 0, utf8.RuneCountInString(text), "",
		hasAttribution, false)

	tweet.Text = noteUnescaper.Replace(tweet.Text)
}

// localizeExternalLink returns "" for anything but an http(s) URL with a
// host, and otherwise points t.co and Twitter links at this instance.
func localizeExternalLink(url string) string {
	target := parseNimURI(url)
	scheme := strings.ToLower(target.scheme)
	if (scheme != "http" && scheme != "https") || target.hostname == "" {
		return ""
	}

	const tco = "https://t.co/"
	if strings.HasPrefix(url, tco) {
		return "/t.co/" + url[len(tco):]
	}
	return utils.LocalizeTwitterLink(url)
}

func escapeEntityText(text string) string   { return entityEscaper.Replace(text) }
func unescapeEntityText(html string) string { return entityUnescaper.Replace(html) }

func getIndex(js gjson.Result) int {
	index := -1
	if js.Type == gjson.String {
		n, ok := parseInt(js.Str)
		if !ok {
			return -1
		}
		index = int(n)
	} else {
		index = intOr(js, -1)
	}
	return max(index, -1)
}

// expandBirdwatchEntities links a community note's text using its entities,
// falling back to linkifying bare URLs.
func expandBirdwatchEntities(text string, entities gjson.Result) string {
	if !entities.IsArray() {
		return formatters.LinkifyBirdwatchURLs(text)
	}

	runes := []rune(escapeEntityText(text))
	var repls []replaceSlice

	for _, entity := range arr(entities) {
		fromIdx := getIndex(first(entity, "fromIndex", "from_index"))
		toIdx := getIndex(first(entity, "toIndex", "to_index"))
		url := localizeExternalLink(entity.Get("ref.url").Str)
		if url != "" && fromIdx >= 0 && toIdx > fromIdx && toIdx <= len(runes) {
			repls = append(repls, replaceSlice{kind: rkURL, a: fromIdx, b: toIdx - 1,
				url: url, display: string(runes[fromIdx:toIdx])})
		}
	}

	if len(repls) == 0 {
		return formatters.LinkifyBirdwatchURLs(text)
	}

	sortSlices(repls)
	return unescapeEntityText(replacedWith(runes, repls, 0, len(runes)))
}

func indexSlice(js gjson.Result) (int, int) {
	ind := js.Get("indices")
	return getIndex(idx(ind, 0)), getIndex(idx(ind, 1)) - 1
}

// expandTranslation links the entities of a Grok post translation.
func expandTranslation(text string, entities gjson.Result) string {
	runes := []rune(escapeEntityText(text))
	var repls []replaceSlice

	for _, u := range arr(entities.Get("urls")) {
		url := u.Get("expanded_url").Str
		if href := localizeExternalLink(url); href != "" {
			a, b := indexSlice(u)
			repls = append(repls, replaceSlice{kind: rkURL, a: a, b: b, url: href,
				display: strOr(u.Get("display_url"), formatters.ShortLink(url))})
		}
	}

	for _, key := range []string{"hashtags", "symbols"} {
		for _, tag := range arr(entities.Get(key)) {
			a, b := indexSlice(tag)
			repls = append(repls, replaceSlice{kind: rkHashtag, a: a, b: b})
		}
	}

	for _, mention := range arr(entities.Get("user_mentions")) {
		if name := mention.Get("screen_name").Str; name != "" {
			a, b := indexSlice(mention)
			repls = append(repls, replaceSlice{kind: rkMention, a: a, b: b,
				url: "/" + name, display: mention.Get("name").Str})
		}
	}

	repls = deduplicate(repls)
	sortSlices(repls)
	return unescapeEntityText(stripTrailing(replacedWith(runes, repls, 0, len(runes))))
}

// expandNoteTranslation links the entities of a Grok community note translation.
func expandNoteTranslation(text string, entities gjson.Result) string {
	runes := []rune(escapeEntityText(text))
	var repls []replaceSlice

	for _, e := range arr(entities) {
		fromIdx := getIndex(e.Get("from_index"))
		toIdx := getIndex(e.Get("to_index"))
		r := e.Get("ref")
		url := localizeExternalLink(strOr(r.Get("expanded_url"), r.Get("url").Str))
		if url != "" && fromIdx >= 0 && toIdx > fromIdx && fromIdx < len(runes) {
			repls = append(repls, replaceSlice{kind: rkURL, a: fromIdx, b: toIdx - 1, url: url,
				display: strOr(r.Get("display_url"), string(runes[fromIdx:min(toIdx, len(runes))]))})
		}
	}

	sortSlices(repls)
	return unescapeEntityText(replacedWith(runes, repls, 0, len(runes)))
}

// GrokLink is a link reported alongside an on-demand Grok translation.
type GrokLink struct {
	URL      string
	Expanded string
}

// ExpandGrokTranslation links every occurrence of each reported URL in an
// on-demand translation.
func ExpandGrokTranslation(text string, links []GrokLink) string {
	runes := []rune(escapeEntityText(text))
	var repls []replaceSlice
	seen := map[string]bool{}

	for _, link := range links {
		if link.URL == "" || seen[link.URL] {
			continue
		}
		target := link.Expanded
		if target == "" {
			target = link.URL
		}
		href := localizeExternalLink(target)
		if href == "" {
			continue
		}
		seen[link.URL] = true

		urlLen := utf8.RuneCountInString(link.URL)
		for offset := 0; ; {
			i := strings.Index(text[offset:], link.URL)
			if i < 0 {
				break
			}
			i += offset
			start := utf8.RuneCountInString(text[:i])
			repls = append(repls, replaceSlice{kind: rkURL, a: start, b: start + urlLen - 1,
				url: href, display: target})
			offset = i + len(link.URL)
		}
	}

	// An expanded source URL can be a prefix of another reported URL.
	nimSort(repls, func(a, b replaceSlice) int {
		if c := cmp.Compare(a.a, b.a); c != 0 {
			return c
		}
		return cmp.Compare(b.b, a.b)
	})
	var disjoint []replaceSlice
	for _, r := range repls {
		if len(disjoint) == 0 || r.a > disjoint[len(disjoint)-1].b {
			disjoint = append(disjoint, r)
		}
	}
	return unescapeEntityText(replacedWith(runes, disjoint, 0, len(runes)))
}

// ExtractGalleryPhoto picks a tweet's first media thumbnail, or its card
// image, for the profile photo rail.
func ExtractGalleryPhoto(t *types.Tweet) types.GalleryPhoto {
	source := t
	if len(source.Media) == 0 && source.Retweet != nil {
		source = source.Retweet
	}
	url := ""
	if len(source.Media) > 0 {
		url = source.Media[0].Thumb()
	} else if source.Card != nil {
		url = source.Card.Image
	}
	return types.GalleryPhoto{URL: url, TweetID: itoa(t.ID)}
}

// ExpandFxText expands FxTwitter's raw_text, which is X's full_text
// (HTML-escaped) with its entities as facets, indexed in code points like
// X's, so it expands the same way.
func ExpandFxText(tweet *types.Tweet, rawText gjson.Result, replyTo string, hideTwitter, hideArticle bool) {
	text := rawText.Get("text").Str
	start, end := textRange(rawText.Get("display_text_range"))
	hasCard := tweet.Card != nil

	if replyTo != "" {
		tweet.Reply = append(tweet.Reply, replyTo)
	}

	var repls []replaceSlice
	for _, f := range arr(rawText.Get("facets")) {
		a, b := extractSlice(f)
		switch f.Get("type").Str {
		case "url":
			original := f.Get("original").Str
			url := strOr(f.Get("replacement"), original)
			repls = appendURL(repls, url, a, b, end, hideTwitter, hideArticle)
			if hasCard && original == tweet.Card.URL {
				tweet.Card.URL = url
			}
		case "hashtag", "cashtag", "symbol":
			repls = append(repls, replaceSlice{kind: rkHashtag, a: a, b: b})
		case "mention":
			name := f.Get("original").Str
			i := slices.Index(tweet.Reply, name)
			if a >= start {
				repls = append(repls, replaceSlice{kind: rkMention, a: a, b: b, url: "/" + name})
				if i > -1 && name != replyTo {
					tweet.Reply = slices.Delete(tweet.Reply, i, i+1)
				}
			} else if i == -1 && tweet.ReplyID != 0 {
				tweet.Reply = append(tweet.Reply, name)
			}
		}
	}

	repls = deduplicate(repls)
	sortSlices(repls)

	tweet.Text = stripTrailing(replacedWith([]rune(text), repls, start, end))
}

// ExpandFxBio expands FxTwitter's raw_description into user.Bio.
func ExpandFxBio(user *types.User, raw gjson.Result) {
	var repls []replaceSlice
	for _, f := range arr(raw.Get("facets")) {
		if f.Get("type").Str == "url" {
			url := strOr(f.Get("replacement"), f.Get("original").Str)
			a, b := extractSlice(f)
			repls = append(repls, replaceSlice{kind: rkURL, url: url,
				display: formatters.ShortLink(url), a: a, b: b})
		}
	}
	user.Bio = expandBio(raw.Get("text").Str, repls)
}

// ExpandFxNote renders an FxTwitter community note as HTML.
func ExpandFxNote(note gjson.Result) string {
	text := note.Get("text").Str
	runes := []rune(escapeEntityText(text))
	var repls []replaceSlice
	for _, f := range arr(note.Get("facets")) {
		a, b := extractSlice(f)
		if f.Get("type").Str == "url" && a >= 0 && b < len(runes) {
			url := localizeExternalLink(strOr(f.Get("replacement"), f.Get("original").Str))
			display := ""
			if a <= b {
				display = string(runes[a : b+1])
			}
			repls = append(repls, replaceSlice{kind: rkURL, a: a, b: b, url: url, display: display})
		}
	}

	if len(repls) == 0 {
		return formatters.LinkifyBirdwatchURLs(text)
	}

	sortSlices(repls)
	return unescapeEntityText(replacedWith(runes, repls, 0, len(runes)))
}
