// SPDX-License-Identifier: AGPL-3.0-only

package parser

import (
	"strconv"
	"strings"
	"time"

	"github.com/tidwall/gjson"

	"github.com/perennialtech/nitter/internal/types"
	"github.com/perennialtech/nitter/internal/utils"
)

// idx returns array element i, or null (Nim's js{i}).
func idx(r gjson.Result, i int) gjson.Result {
	if !r.IsArray() {
		return gjson.Result{}
	}
	return r.Get(strconv.Itoa(i))
}

func isNull(r gjson.Result) bool  { return r.Type == gjson.Null }
func notNull(r gjson.Result) bool { return r.Type != gjson.Null }

// first tries alternate field names in order without scanning the rest
// of a potentially large response after a match.
func first(r gjson.Result, paths ...string) gjson.Result {
	for _, path := range paths {
		if v := r.Get(path); v.Type != gjson.Null {
			return v
		}
	}
	return gjson.Result{}
}

// has reports whether an object has key, even with a null value (Nim's in).
func has(r gjson.Result, key string) bool {
	return r.IsObject() && r.Get(key).Exists()
}

// arr returns the elements of an array, and nothing for any other value.
func arr(r gjson.Result) []gjson.Result {
	if !r.IsArray() {
		return nil
	}
	return r.Array()
}

// length counts array elements or object keys (packedjson's len).
func length(r gjson.Result) int {
	if !r.IsArray() && !r.IsObject() {
		return 0
	}
	n := 0
	r.ForEach(func(_, _ gjson.Result) bool { n++; return true })
	return n
}

func strOr(r gjson.Result, def string) string {
	if r.Type == gjson.String {
		return r.Str
	}
	return def
}

func getInt(r gjson.Result) int { return intOr(r, 0) }

// intOr returns integer JSON numbers; floats count as a different kind.
func intOr(r gjson.Result, def int) int {
	if r.Type != gjson.Number {
		return def
	}
	n, err := strconv.ParseInt(r.Raw, 10, 64)
	if err != nil {
		return def
	}
	return int(n)
}

func getBool(r gjson.Result) bool { return r.Type == gjson.True }

func boolOr(r gjson.Result, def bool) bool {
	switch r.Type {
	case gjson.True:
		return true
	case gjson.False:
		return false
	}
	return def
}

func typeName(r gjson.Result) string {
	return strOr(r.Get("__typename"), r.Get("type").Str)
}

func entryID(e gjson.Result) string {
	return strOr(e.Get("entryId"), e.Get("entry_id").Str)
}

func getTweetResult(js gjson.Result, root string) gjson.Result {
	r := js.Get(root)
	return first(r,
		"content.tweet_results.result",
		"itemContent.tweet_results.result",
		"content.tweetResult.result",
	)
}

// IDs may contain separators after any digit, including the last one.
func parseInt(s string) (int64, bool) {
	if strings.Contains(s, "_") {
		if strings.HasPrefix(s, "_") || strings.HasPrefix(s, "+_") || strings.HasPrefix(s, "-_") {
			return 0, false
		}
		s = strings.ReplaceAll(s, "_", "")
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

// ParseID returns the number after the last '-' of an entry ID such as
// "tweet-123", or the whole string's value, and 0 if it isn't a number.
func ParseID(id string) int64 {
	if start := strings.LastIndexByte(id, '-'); start >= 0 {
		id = id[start+1:]
	}
	n, _ := parseInt(id)
	return n
}

// GetID reads an ID given as a JSON string or integer.
func GetID(js gjson.Result) int64 {
	switch js.Type {
	case gjson.String:
		return ParseID(js.Str)
	case gjson.Number:
		return int64(intOr(js, 0))
	}
	return 0
}

// Only accept fixed-width dates, without fractional seconds.
func parseTimeLayout(s, layout string) time.Time {
	if len(s) != len(layout) {
		return time.Time{}
	}
	t, err := time.Parse(layout, s)
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}

const (
	isoLayout     = "2006-01-02T15:04:05Z"
	twitterLayout = "Mon Jan 02 15:04:05 +0000 2006"
)

func parseTwitterDate(s string) time.Time { return parseTimeLayout(s, twitterLayout) }

func getDateTime(js gjson.Result) time.Time { return parseTimeLayout(js.Str, isoLayout) }

// GetTime parses Twitter's "Wed Dec 19 20:20:32 +0000 2007" dates.
func GetTime(js gjson.Result) time.Time { return parseTwitterDate(js.Str) }

func fromUnixMs(ms int64) time.Time { return time.Unix(ms/1000, 0).UTC() }

func getTimeFromMs(js gjson.Result) time.Time {
	ms := intOr(js, 0)
	if ms == 0 {
		return time.Time{}
	}
	return fromUnixMs(int64(ms))
}

func getStrVal(js gjson.Result, def string) string {
	return strOr(js.Get("string_value"), def)
}

// imageStr strips the scheme and then the pbs.twimg.com host.
func imageStr(s string) string {
	s = strings.TrimPrefix(s, utils.HTTPS)
	return strings.TrimPrefix(s, utils.Twimg)
}

// expImageURL is the experimental parsers' getImageUrl, which strips the
// host before the scheme and so only ever removes the scheme from a full
// https://pbs.twimg.com/ URL.
func expImageURL(s string) string {
	s = strings.TrimPrefix(s, utils.Twimg)
	return strings.TrimPrefix(s, utils.HTTPS)
}

func getImageStr(js gjson.Result) string { return imageStr(js.Str) }

func getImageVal(js gjson.Result) string { return getImageStr(js.Get("image_value.url")) }

func getExpandedURL(js gjson.Result, fallback string) string {
	return strOr(js.Get("expanded_url"), strOr(js.Get("url"), fallback))
}

func getCardURL(js gjson.Result, kind types.CardKind) string {
	result := getStrVal(js.Get("website_url"), "")
	if kind == types.CardPromoVideoConvo {
		result = getStrVal(js.Get("thank_you_url"), result)
	}
	if strings.HasPrefix(result, "card://") {
		result = ""
	}
	return result
}

func getCardDomain(js gjson.Result, kind types.CardKind) string {
	result := getStrVal(js.Get("vanity_url"), js.Get("domain").Str)
	if kind == types.CardPromoVideoConvo {
		result = getStrVal(js.Get("thank_you_vanity_url"), result)
	}
	return result
}

func getCardTitle(js gjson.Result, kind types.CardKind) string {
	result := getStrVal(js.Get("title"), "")
	switch kind {
	case types.CardPromoVideoConvo:
		result = getStrVal(js.Get("thank_you_text"), result)
	case types.CardLiveEvent:
		result = getStrVal(js.Get("event_category"), "")
	case types.CardVideoDirectMessage, types.CardImageDirectMessage:
		result = getStrVal(js.Get("cta1"), "")
	}
	return result
}

func getBanner(js gjson.Result) string {
	if url := getImageStr(js.Get("profile_banner_url")); url != "" {
		return url + "/1500x500"
	}
	if color := js.Get("profile_link_color").Str; color != "" {
		return "#" + color
	}
	// use primary color from profile picture color histogram
	if p := js.Get("profile_image_extensions.mediaColor.r.ok.palette"); notNull(p) && length(p) > 0 {
		pal := idx(p, 0).Get("rgb")
		return "#" + nimToHex(getInt(pal.Get("red"))) +
			nimToHex(getInt(pal.Get("green"))) + nimToHex(getInt(pal.Get("blue")))
	}
	return ""
}

// nimToHex is Nim's toHex(x, 2): the low byte as two upper-case digits.
func nimToHex(x int) string {
	const digits = "0123456789ABCDEF"
	return string([]byte{digits[(x>>4)&0xF], digits[x&0xF]})
}

func getTombstone(js gjson.Result) string {
	return strings.TrimSuffix(js.Get("text").Str, " Learn more")
}

// GetMp4Resolution parses the height out of a URL like
// https://video.twimg.com/ext_tw_video/<id>/pu/vid/720x1280/<random>.mp4,
// returning 0 when it can't (e.g. m3u8/non-mp4 video).
func GetMp4Resolution(url string) int {
	const vidSep = "/vid/"
	vidIdx := strings.Index(url, vidSep) + len(vidSep)
	resIdx := 0
	if vidIdx <= len(url) {
		if i := strings.IndexByte(url[vidIdx:], 'x'); i >= 0 {
			resIdx = vidIdx + i + 1
		}
	}
	end := strings.IndexByte(url[resIdx:], '/')
	if end < 0 {
		// Nim raises a range defect here; there's no resolution either way.
		return 0
	}
	n, ok := parseInt(url[resIdx : resIdx+end])
	if !ok {
		return 0
	}
	return int(n)
}

// nimNormalize is Nim's nimIdentNormalize, which parseEnum compares with:
// the first character as is, then the rest lower-cased without underscores.
func nimNormalize(s string) string {
	if s == "" {
		return s
	}
	b := make([]byte, 1, len(s))
	b[0] = s[0]
	for i := 1; i < len(s); i++ {
		c := s[i]
		if c == '_' {
			continue
		}
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		b = append(b, c)
	}
	return string(b)
}

func parseEnum[T ~string](s string, values []T, def T) T {
	for _, v := range values {
		if string(v) == s {
			return v
		}
	}
	n := nimNormalize(s)
	for _, v := range values {
		if nimNormalize(string(v)) == n {
			return v
		}
	}
	return def
}

var verifiedTypes = []types.VerifiedType{
	types.VerifiedNone, types.VerifiedBlue, types.VerifiedBusiness, types.VerifiedGovernment,
}

var cardKinds = []types.CardKind{
	types.CardAmplify, types.CardApp, types.CardAppPlayer, types.CardPlayer,
	types.CardSummary, types.CardSummaryLarge, types.CardPromoWebsite,
	types.CardPromoVideo, types.CardPromoVideoConvo, types.CardPromoImageConvo,
	types.CardPromoImageApp, types.CardStoreLink, types.CardLiveEvent,
	types.CardBroadcast, types.CardPeriscope, types.CardUnified, types.CardMoment,
	types.CardMessageMe, types.CardVideoDirectMessage, types.CardImageDirectMessage,
	types.CardAudiospace, types.CardNewsletterPublication, types.CardJobDetails,
	types.CardHidden, types.CardUnknown,
}

var videoTypes = []types.VideoType{types.VideoM3u8, types.VideoMp4, types.VideoVmap}

// parseVideoType maps a content type to its VideoType. Nim raises on unknown
// types; the raw value is kept instead.
func parseVideoType(s string) types.VideoType {
	return parseEnum(s, videoTypes, types.VideoType(s))
}

// nimURI holds the parts of Nim's lenient uri.parseUri the parser relies on.
// Go's net/url rejects some URLs Nim accepts and decodes the path, so the
// relevant subset is reimplemented.
type nimURI struct {
	scheme, hostname, path string
}

func parseNimURI(uri string) nimURI {
	var u nimURI
	if i := strings.IndexAny(uri, "?#"); i >= 0 {
		uri = uri[:i]
	}
	i := 0
	for i < len(uri) && isSchemeChar(uri[i]) {
		i++
	}
	if i < len(uri) && uri[i] == ':' {
		u.scheme, uri = uri[:i], uri[i+1:]
	}
	if authority, ok := strings.CutPrefix(uri, "//"); ok {
		host, _, _ := strings.Cut(authority, "/")
		u.hostname = authorityHost(host)
		uri = authority[len(host):]
	}
	if strings.EqualFold(u.scheme, "mailto") {
		u.hostname = authorityHost(uri)
	} else {
		u.path = uri
	}
	return u
}

func isSchemeChar(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
		c == '+' || c == '-' || c == '.'
}

// authorityHost follows Nim's parseAuthority to find the hostname.
func authorityHost(authority string) string {
	if !strings.ContainsAny(authority, "@:[]") {
		return authority
	}
	var host []byte
	inPort, inIPv6 := false, false
	for i := 0; i < len(authority); i++ {
		switch c := authority[i]; c {
		case '@':
			host = host[:0]
			inPort = false
		case ':':
			if inIPv6 {
				host = append(host, c)
			} else {
				inPort = true
			}
		case '[':
			inIPv6 = true
		case ']':
			inIPv6 = false
		default:
			if !inPort {
				host = append(host, c)
			}
		}
	}
	return string(host)
}

// nimSort is Nim's algorithm.sort, a bottom-up merge sort. It's reproduced
// because the entity comparator (start of one slice against the end of the
// other) is inconsistent for overlapping slices, so the resulting order
// depends on the algorithm.
func nimSort[T any](a []T, cmp func(x, y T) int) {
	n := len(a)
	b := make([]T, n/2)
	for s := 1; s < n; s *= 2 {
		for m := n - 1 - s; m >= 0; m -= s * 2 {
			nimMerge(a, b, max(m-s+1, 0), m, m+s, cmp)
		}
	}
}

func nimMerge[T any](a, b []T, lo, m, hi int, cmp func(x, y T) int) {
	if cmp(a[m], a[m+1]) <= 0 {
		return
	}
	copy(b, a[lo:m+1])
	i, j, k := 0, m+1, lo
	for k < j && j <= hi {
		if cmp(b[i], a[j]) <= 0 {
			a[k] = b[i]
			i++
		} else {
			a[k] = a[j]
			j++
		}
		k++
	}
	for k < j {
		a[k] = b[i]
		k++
		i++
	}
}
