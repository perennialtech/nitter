// SPDX-License-Identifier: AGPL-3.0-only

package config

import (
	"cmp"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Option couples a config key to the field and default used by the
// loader and the example generator.
type Option struct {
	Section, Key, Doc string
	Default           any
	set               func(*Config, string) error
}

func option[T string | int | bool](section, key string, field func(*Config) *T, def T, doc string) Option {
	return Option{Section: section, Key: key, Doc: doc, Default: def,
		set: func(c *Config, v string) (err error) {
			dst := field(c)
			*dst = def
			if v == "" {
				return nil
			}
			switch ptr := any(dst).(type) {
			case *string:
				*ptr = v
			case *int:
				*ptr, err = strconv.Atoi(v)
			case *bool:
				*ptr, err = ParseBool(v)
			}
			return err
		}}
}

func (o Option) Literal() string {
	if s, ok := o.Default.(string); ok {
		return Quote(s)
	}
	return fmt.Sprint(o.Default)
}

var quoteEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\t", `\t`)

// Quote writes a double-quoted value that Parse can read back.
func Quote(s string) string { return `"` + quoteEscaper.Replace(s) + `"` }

// sectionDocs describes the sections in Options, in file order.
// [Preferences] is documented by package prefs.
var sectionDocs = []struct{ Name, Doc string }{
	{"Server", "How Nitter listens, and the public address it puts in links."},
	{"Cache", "How long API results stay cached in memory, and how much memory the cache may use."},
	{"Config", "Upstream requests, sessions and the features the instance offers."},
}

// rssFeed defines a per-feed RSS switch, which enableRSS overrides.
func rssFeed(key string, field func(*Config) *bool, feeds string) Option {
	return option("Config", key, field, true, "Serve "+feeds+".")
}

// Options lists every nitter.conf key outside [Preferences], in the order
// nitter.example.conf shows them.
var Options = []Option{
	option("Server", "hostname", func(c *Config) *string { return &c.Hostname }, "nitter.net",
		"Public host and optional port for absolute links, such as nitter.example.com or "+
			"localhost:8080."),
	option("Server", "title", func(c *Config) *string { return &c.Title }, "Nitter",
		"Instance name, shown in page titles, the navbar, RSS feeds, OpenSearch and oEmbed."),
	option("Server", "address", func(c *Config) *string { return &c.Address }, "0.0.0.0",
		"Listen on all interfaces (0.0.0.0) or only on this host (127.0.0.1). The health "+
			"check uses this address, or 127.0.0.1 for wildcard addresses."),
	option("Server", "port", func(c *Config) *int { return &c.Port }, 8080,
		"Local HTTP port. The health check uses the same port."),
	option("Server", "https", func(c *Config) *bool { return &c.UseHTTPS }, true,
		"Use HTTPS for public links and mark preference cookies Secure. Nitter serves plain "+
			"HTTP behind your proxy. Turn this off for plain HTTP sites so browsers keep the "+
			"cookies."),
	option("Server", "staticDir", func(c *Config) *string { return &c.StaticDir }, "./public",
		"Static files, including css/themes and md/about.md. Relative paths start at the "+
			"working directory."),

	option("Cache", "listMinutes", func(c *Config) *int { return &c.ListCacheTime }, 120,
		"Minutes to cache list and community details and moderators. This setting excludes "+
			"timelines."),
	option("Cache", "rssMinutes", func(c *Config) *int { return &c.RssCacheTime }, 10,
		"Minutes to cache each generated feed."),
	option("Cache", "userTweetsMinutes", func(c *Config) *int { return &c.UserTweetsCacheTime }, 0,
		"Minutes to cache each profile timeline page, including pages used for RSS. Zero "+
			"disables this cache."),
	option("Cache", "maxMegabytes", func(c *Config) *int { return &c.CacheMaxMB }, 128,
		"Shared cache capacity in MiB of compressed entries and keys. Must be positive. "+
			"Entries can expire early when the cache fills."),

	option("Config", "hmacKey", func(c *Config) *string { return &c.HmacKey }, "secretkey",
		"Set a unique secret with openssl rand -hex 32. It signs proxied video URLs and "+
			"translation requests. The default allows forged signatures and disables on-demand "+
			"translation. Changing the key invalidates existing video links, including those in "+
			"cached feeds."),
	option("Config", "base64Media", func(c *Config) *bool { return &c.Base64Media }, false,
		"Generate base64 paths for proxied media (/pic/enc/ and /video/enc/). Nitter accepts "+
			"both base64 and percent-encoded paths."),
	option("Config", "enableRSS", func(c *Config) *bool { return &c.EnableRSS }, true,
		"Turn off to disable all feeds. Disabled feeds return HTTP 403 and have no links on the site."),
	rssFeed("enableRSSUserTweets", func(c *Config) *bool { return &c.EnableRSSUserTweets }, "/<user>/rss"),
	rssFeed("enableRSSUserReplies", func(c *Config) *bool { return &c.EnableRSSUserReplies }, "/<user>/with_replies/rss"),
	rssFeed("enableRSSUserReposts", func(c *Config) *bool { return &c.EnableRSSUserReposts }, "/<user>/reposts/rss"),
	rssFeed("enableRSSUserMedia", func(c *Config) *bool { return &c.EnableRSSUserMedia }, "/<user>/media/rss"),
	rssFeed("enableRSSUserArticles", func(c *Config) *bool { return &c.EnableRSSUserArticles }, "/<user>/articles/rss"),
	rssFeed("enableRSSSearch", func(c *Config) *bool { return &c.EnableRSSSearch }, "community searches at /search/rss and profile searches at /<user>/search/rss"),
	rssFeed("enableRSSList", func(c *Config) *bool { return &c.EnableRSSList }, "/i/lists/<id>/rss and /<user>/lists/<slug>/rss"),
	option("Config", "enableRSSCommunityNotes", func(c *Config) *bool { return &c.EnableRSSCommunityNotes }, true,
		"Serve the feed at /i/communitynotes/rss. When off or with guestAuth, it returns 403."),
	option("Config", "enableTrends", func(c *Config) *bool { return &c.EnableTrends }, false,
		"Show two tabs of trending topics on the homepage. No session is needed."),
	option("Config", "enableTrendsPages", func(c *Config) *bool { return &c.EnableTrendsPages }, false,
		"Link to /i/trends and serve news and story pages. Only geographic trends work "+
			"without a session. Guest mode hides the News tab and /i/trending."),
	option("Config", "trendsTab1Name", func(c *Config) *string { return &c.TrendsTab1Name }, "United States",
		"Label of the first trends tab, which is shown when the homepage loads."),
	option("Config", "trendsTab1Woeid", func(c *Config) *int { return &c.TrendsTab1Woeid }, 23424977,
		"Location ID for the first tab. See the README for country WOEIDs. Use 1 for "+
			"worldwide."),
	option("Config", "trendsTab2Name", func(c *Config) *string { return &c.TrendsTab2Name }, "Worldwide",
		"Label of the second trends tab."),
	option("Config", "trendsTab2Woeid", func(c *Config) *int { return &c.TrendsTab2Woeid }, 1,
		"Location ID for the second tab."),
	option("Config", "trendsCacheMinutes", func(c *Config) *int { return &c.TrendsCacheMinutes }, 15,
		"Minutes to keep each place's trends, the first news page and story details before fetching them again."),
	option("Config", "trendsMaxItems", func(c *Config) *int { return &c.TrendsMaxItems }, 15,
		"Maximum topics per tab. A negative value shows every result."),
	option("Config", "enableDebug", func(c *Config) *bool { return &c.EnableDebug }, false,
		"Expose account details, pending requests and rate limits at /.sessions. Keep this "+
			"off on public instances. The summary at /.health is always available."),
	option("Config", "showCommunityNotesNav", func(c *Config) *bool { return &c.ShowCommunityNotesNav }, true,
		"Link to community notes in the navbar. Guest mode hides this link."),
	option("Config", "showRetweetTime", func(c *Config) *bool { return &c.ShowRetweetTime }, true,
		"Show when a tweet was retweeted, linked to the retweet, next to \"user retweeted\"."),
	option("Config", "enableTranslation", func(c *Config) *bool { return &c.EnableTranslation }, true,
		"Show translations that X supplies for posts and community notes."),
	option("Config", "onDemandTranslation", func(c *Config) *bool { return &c.OnDemandTranslation }, false,
		"Offer Grok translations when X supplies none. Requires enableTranslation, a unique "+
			"hmacKey and active cookie sessions with guestAuth off."),
	option("Config", "onDemandTranslationLang", func(c *Config) *string { return &c.OnDemandTranslationLang }, "en",
		"Language code onDemandTranslation translates into, such as en, de or pt-BR."),
	option("Config", "guestAuth", func(c *Config) *bool { return &c.GuestAuth }, false,
		"Skip the sessions file and use NITTER_GUEST_BEARER_TOKEN to request guest tokens. "+
			"Nitter hides pages guests cannot load, including community notes."),
	option("Config", "guestPoolSize", func(c *Config) *int { return &c.GuestPoolSize }, 1,
		"Guest tokens to keep activated at once with guestAuth. Less than 1 means 1."),
	option("Config", "apiProxy", func(c *Config) *string { return &c.APIProxy }, "",
		"Address of a nitter-proxy instance, such as localhost:7000, that "+
			"forwards Twitter API requests: https://api.x.com/... is requested as "+
			"http://localhost:7000/api.x.com/.... Requests to the 1.1 REST API go "+
			"directly. http:// is assumed without a scheme. Empty sends everything directly."),
	option("Config", "disableTid", func(c *Config) *bool { return &c.DisableTid }, false,
		"Don't generate the x-client-transaction-id header, and authenticate "+
			"cookie sessions with the bearer token that doesn't need it. Try this "+
			"if cookie sessions fail."),
	option("Config", "maxConcurrentReqs", func(c *Config) *int { return &c.MaxConcurrentReqs }, 2,
		"Concurrent requests per session. At capacity, account requests fail and guest "+
			"requests wait. Values below 1 select 2."),
	option("Config", "maxRetries", func(c *Config) *int { return &c.MaxRetries }, 1,
		"Total attempts for a rate-limited session request. Use 1 for a single attempt. Zero "+
			"or less makes every session request fail."),
	option("Config", "retryDelayMs", func(c *Config) *int { return &c.RetryDelayMs }, 150,
		"Milliseconds to wait before retrying a rate-limited request."),
	option("Config", "apiTimeoutMs", func(c *Config) *int { return &c.APITimeoutMs }, 15000,
		"Upstream deadline in milliseconds, including the response body. The minimum is 1000."),
}

// EnvVar is one environment variable Nitter reads. cmd/genconfig writes
// nitter.example.env from EnvVars.
type EnvVar struct {
	Name string
	// Default is used when the variable is unset or empty.
	Default string
	Doc     string
	// Secret marks values that grant access and must be kept private.
	Secret bool
	// Stdlib marks the standard variables Go's standard library reads
	// itself, rather than Nitter through Value.
	Stdlib bool
}

// Value is the variable's value, or Default when it is unset or empty.
func (e EnvVar) Value() string {
	return cmp.Or(os.Getenv(e.Name), e.Default)
}

var (
	ConfFile = EnvVar{Name: "NITTER_CONF_FILE", Default: "./nitter.conf",
		Doc: "Path of the config file, relative to the working directory. nitter " +
			"healthcheck reads it too, to find the port."}
	SessionsFile = EnvVar{Name: "NITTER_SESSIONS_FILE", Default: "./sessions.jsonl",
		Doc: "Path of the account sessions file, with one JSON session per line " +
			"(see the README). It must not end in .json. It isn't read with guestAuth."}
	GuestBearerToken = EnvVar{Name: "NITTER_GUEST_BEARER_TOKEN", Secret: true,
		Doc: "Bearer token that guest requests authenticate with, without the " +
			"\"Bearer \" prefix. Required when guestAuth is on, and ignored otherwise."}

	// Every outbound client uses http.ProxyFromEnvironment, which reads
	// these.
	httpsProxy = EnvVar{Name: "HTTPS_PROXY", Stdlib: true,
		Doc: "Proxy for HTTPS requests, which is every request to X, FxTwitter " +
			"and twimg media, as a URL such as http://127.0.0.1:3128 or " +
			"socks5://127.0.0.1:1080; http:// is assumed without a scheme. Put " +
			"credentials in it as user:password@, and keep it secret then. " +
			"https_proxy works too. Empty sends requests directly."}
	httpProxy = EnvVar{Name: "HTTP_PROXY", Stdlib: true,
		Doc: "Proxy for plain HTTP requests, such as those to a non-local apiProxy, " +
			"in the same form as HTTPS_PROXY. http_proxy works too."}
	noProxy = EnvVar{Name: "NO_PROXY", Stdlib: true,
		Doc: "Comma-separated hosts, domains (.example.com), IP addresses and " +
			"CIDR ranges to reach without the proxy; * matches everything. Requests " +
			"to localhost and loopback addresses never use the proxy. no_proxy works too."}
)

// EnvVars lists every environment variable Nitter reads.
var EnvVars = []EnvVar{ConfFile, SessionsFile, GuestBearerToken, httpsProxy, httpProxy, noProxy}
