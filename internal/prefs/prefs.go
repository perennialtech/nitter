// SPDX-License-Identifier: AGPL-3.0-only

// Package prefs defines the user preferences stored in cookies, their
// defaults, and the [Preferences] overrides from nitter.conf.
package prefs

import (
	"net"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/perennialtech/nitter/internal/config"
)

type Kind int

const (
	Checkbox Kind = iota
	Select
	Input
)

type Pref struct {
	Name        string
	Label       string
	Kind        Kind
	Default     string
	Options     []string
	Placeholder string
	index       int
	// Doc adds to Label in nitter.example.conf, where the label alone
	// doesn't say what the preference does.
	Doc string
}

func (p Pref) withDoc(doc string) Pref {
	p.Doc = doc
	return p
}

type Category struct {
	Name  string
	Prefs []Pref
}

func checkbox(name string, def bool, label string) Pref {
	return Pref{Name: name, Label: label, Kind: Checkbox, Default: strconv.FormatBool(def)}
}

func sel(name, def, label string, options ...string) Pref {
	return Pref{Name: name, Label: label, Kind: Select, Default: def, Options: options}
}

func input(name, def, label, placeholder string) Pref {
	return Pref{Name: name, Label: label, Kind: Input, Default: def, Placeholder: placeholder}
}

// Categories lists every preference in the order the settings page shows them.
// Theme options come from the stylesheets in public/css/themes, so the
// theme preference has none here.
var Categories = []Category{
	{"Display", []Pref{
		sel("theme", "Nitter", "Theme").withDoc("The name of a stylesheet in " +
			"css/themes under staticDir, as the settings page lists it, such as " +
			"Nitter, Twitter Dark or Catppuccin Mocha."),
		checkbox("infiniteScroll", false, "Infinite scrolling (experimental, requires JavaScript)"),
		checkbox("stickyProfile", true, "Make profile sidebar stick to top"),
		checkbox("stickyNav", true, "Keep navbar fixed to top"),
		checkbox("bidiSupport", false, "Support bidirectional text (makes clicking on tweets harder)"),
		checkbox("hideTweetStats", false, "Hide tweet stats (replies, retweets, likes)"),
		checkbox("hideTweetSource", false, "Hide tweet source (iPhone, Android, etc.)"),
		checkbox("abbreviateStats", false, "Abbreviate tweet stats").withDoc(
			"For example, 1.2M instead of 1,200,000."),
		checkbox("hideBanner", false, "Hide profile banner"),
		checkbox("hidePins", false, "Hide pinned tweets"),
		checkbox("hideReplies", false, "Hide tweet replies"),
		checkbox("hideRelated", true, "Hide related tweets under replies"),
		checkbox("hideCommunityNotes", false, "Hide community notes"),
		checkbox("autoTranslate", false, "Auto translate tweets if available").withDoc(
			"Shows translations without clicking \"See translation\". Not offered with guestAuth."),
		checkbox("squareAvatars", false, "Square profile pictures"),
	}},
	{"Media", []Pref{
		checkbox("mp4Playback", true, "Enable mp4 video playback (only for gifs)"),
		checkbox("hlsPlayback", false, "Enable HLS video streaming (requires JavaScript)"),
		checkbox("proxyVideos", true, "Proxy video streaming through the server (might be slow)").withDoc(
			"When off, browsers load videos from Twitter's servers directly."),
		checkbox("directMedia", false, "Load Twitter images and videos directly").withDoc(
			"Bypasses the Nitter proxy for twimg.com media. Twitter's media servers can see the viewer's IP address."),
		checkbox("disableVideoPreload", false, "Disable video preloading").withDoc(
			"Ask the browser to load video only on playback. GIFs set to autoplay still begin immediately."),
		checkbox("muteVideos", false, "Mute videos by default"),
		checkbox("autoplayGifs", true, "Autoplay gifs"),
		checkbox("compactGallery", false, "Compact media gallery (no profile info or text)"),
		sel("gallerySize", "Medium", "Gallery column size", "Small", "Medium", "Large"),
		sel("mediaView", "Timeline", "Default media view", "Timeline", "Grid", "Gallery"),
	}},
	{"Link replacements (blank to disable)", []Pref{
		input("replaceTwitter", "", "Twitter -> Nitter", "Nitter hostname").withDoc(
			"Host name that links to twitter.com, x.com and t.co in tweets are " +
				"rewritten to, such as nitter.net. Empty leaves them as they are."),
		input("replaceYouTube", "", "YouTube -> Piped/Invidious", "Piped hostname").withDoc(
			"Host name of a Piped or Invidious instance that YouTube links are " +
				"rewritten to. Empty leaves them as they are."),
		input("replaceReddit", "", "Reddit -> Teddit/Libreddit", "Teddit hostname").withDoc(
			"Host name of a Teddit or Libreddit instance that Reddit links are " +
				"rewritten to. Empty leaves them as they are."),
	}},
}

type Prefs struct {
	Theme               string
	InfiniteScroll      bool
	StickyProfile       bool
	StickyNav           bool
	BidiSupport         bool
	HideTweetStats      bool
	HideTweetSource     bool
	AbbreviateStats     bool
	HideBanner          bool
	HidePins            bool
	HideReplies         bool
	HideRelated         bool
	HideCommunityNotes  bool
	AutoTranslate       bool
	SquareAvatars       bool
	Mp4Playback         bool
	HlsPlayback         bool
	ProxyVideos         bool
	DirectMedia         bool
	DisableVideoPreload bool
	MuteVideos          bool
	AutoplayGifs        bool
	CompactGallery      bool
	GallerySize         string
	MediaView           string
	ReplaceTwitter      string
	ReplaceYouTube      string
	ReplaceReddit       string

	numberFormat *NumberFormat
}

// All holds the settings in display order. Bind each cookie name to its
// exported Go field once, before handling requests.
var All []*Pref

// Defaults are the preferences for a visitor with no cookies.
var Defaults Prefs

func init() {
	for _, category := range Categories {
		for i := range category.Prefs {
			pref := &category.Prefs[i]
			name := strings.ToUpper(pref.Name[:1]) + pref.Name[1:]
			field, ok := reflect.TypeFor[Prefs]().FieldByName(name)
			kind := reflect.String
			if pref.Kind == Checkbox {
				kind = reflect.Bool
			}
			if !ok || field.Type.Kind() != kind {
				panic("invalid preference field: " + name)
			}
			pref.index = field.Index[0]
			All = append(All, pref)
		}
	}
	if err := Init(&config.Config{}); err != nil {
		panic(err)
	}
}

func (pref *Pref) field(p *Prefs) reflect.Value {
	return reflect.ValueOf(p).Elem().Field(pref.index)
}

// Init sets Defaults from the built-in values and the config overrides.
func Init(cfg *config.Config) error {
	var p Prefs
	for _, pref := range All {
		v := cfg.Preferences[pref.Name]
		if v == "" {
			v = pref.Default
		}
		if pref.Kind == Checkbox {
			b, err := config.ParseBool(v)
			if err != nil {
				return err
			}
			pref.field(&p).SetBool(b)
		} else {
			pref.field(&p).SetString(v)
		}
	}
	Defaults = p
	return nil
}

var hostnamePattern = regexp.MustCompile(`^[\pL\pN](?:[\pL\pN-]*[\pL\pN])?(?:\.[\pL\pN](?:[\pL\pN-]*[\pL\pN])?)*\.?$`)

func validReplacementHost(value string) bool {
	if value == "" {
		return true
	}
	u, err := url.Parse("https://" + value)
	if err != nil || u.Host != value || strings.HasSuffix(value, ":") {
		return false
	}
	if strings.HasPrefix(value, "[") {
		return net.ParseIP(u.Hostname()) != nil
	}
	return hostnamePattern.MatchString(u.Hostname())
}

func (p *Prefs) apply(values map[string]string) {
	if len(values) == 0 {
		return
	}
	for _, pref := range All {
		v, ok := values[pref.Name]
		if !ok {
			continue
		}
		switch pref.Kind {
		case Checkbox:
			pref.field(p).SetBool(v == "on" || v == "true" || v == "1")
		case Input:
			if validReplacementHost(v) {
				pref.field(p).SetString(v)
			}
		case Select:
			if pref.Name == "theme" || slices.Contains(pref.Options, v) {
				pref.field(p).SetString(v)
			}
		}
	}
}

// Parse builds a visitor's preferences from their cookies, overridden by
// any preference passed as a query parameter.
func Parse(cookies, params map[string]string) Prefs {
	p := Defaults
	p.apply(cookies)
	p.apply(params)
	if params["tr"] == "0" {
		p.AutoTranslate = false
	}
	return p
}

// Value returns the form and cookie representation of a preference.
func (pref *Pref) Value(p *Prefs) string {
	f := pref.field(p)
	if pref.Kind != Checkbox {
		return f.String()
	}
	if f.Bool() {
		return "on"
	}
	return ""
}

// Encode lists the preferences that differ from Defaults as name=value
// pairs, the format of the ?prefs= parameter.
func (p *Prefs) Encode() string {
	var pairs []string
	for _, pref := range All {
		if v := pref.Value(p); v != pref.Value(&Defaults) {
			pairs = append(pairs, pref.Name+"="+v)
		}
	}
	return strings.Join(pairs, ",")
}

// IsDefault reports whether the form value should remove the cookie.
func (pref *Pref) IsDefault(val string) bool {
	switch pref.Kind {
	case Checkbox:
		return (val == "on") == pref.field(&Defaults).Bool()
	case Select:
		if pref.Name != "theme" && !slices.Contains(pref.Options, val) {
			return true
		}
	}
	return val == pref.Value(&Defaults)
}
