// SPDX-License-Identifier: AGPL-3.0-only

package prefs

import (
	"slices"
	"testing"

	"github.com/perennialtech/nitter/internal/config"
)

func TestParseLinkReplacements(t *testing.T) {
	valid := []string{
		"", "nitter.example", "Piped.Example:8443", "my-instance.example.",
		"localhost:8080", "127.0.0.1:8080", "[::1]:8080", "日本.example",
	}
	invalid := []string{
		`"><img src=x onerror=alert(1)>`, `example.com" onmouseover="alert(1)`,
		"https://example.com", "//example.com", "example.com/path", "example.com/",
		"example.com?x=y", "example.com#fragment", "user@example.com",
		"example.com&x=y", "example.com'", "example.com%22", "example.com\\path",
		"example.com\n", " example.com", "example.com:bad", "example.com:",
		".example.com", "example..com", "-example.com", "example-.com",
	}
	for _, name := range []string{"replaceTwitter", "replaceYouTube", "replaceReddit"} {
		t.Run(name, func(t *testing.T) {
			i := slices.IndexFunc(All, func(p *Pref) bool { return p.Name == name })
			pref := All[i]
			for _, source := range []string{"cookie", "query"} {
				for _, value := range append(valid, invalid...) {
					values := map[string]string{name: value}
					var p Prefs
					if source == "cookie" {
						p = Parse(values, nil)
					} else {
						p = Parse(nil, values)
					}
					want := pref.Value(&Defaults)
					if slices.Contains(valid, value) {
						want = value
					}
					if got := pref.Value(&p); got != want {
						t.Errorf("%s %q = %q, want %q", source, value, got, want)
					}
				}
			}
			cookies := map[string]string{name: "saved.example:8443"}
			p := Parse(cookies, map[string]string{name: invalid[0]})
			if got := pref.Value(&p); got != cookies[name] {
				t.Errorf("invalid query overwrote saved hostname: %q", got)
			}
			p = Parse(cookies, map[string]string{name: ""})
			if got := pref.Value(&p); got != "" {
				t.Errorf("blank query did not disable replacement: %q", got)
			}
		})
	}
}

func TestPreferenceOverrides(t *testing.T) {
	old := Defaults
	t.Cleanup(func() { Defaults = old })
	if err := Init(&config.Config{Preferences: map[string]string{"theme": "Black", "stickyNav": "no", "hideReplies": "yes"}}); err != nil {
		t.Fatal(err)
	}
	p := Parse(map[string]string{"theme": "Midnight", "stickyNav": "on"}, map[string]string{"theme": "Dracula", "hideReplies": ""})
	if p.Theme != "Dracula" || !p.StickyNav || p.HideReplies {
		t.Fatalf("preference precedence: %+v", p)
	}
	if got := p.Encode(); got != "theme=Dracula,stickyNav=on,hideReplies=" {
		t.Fatalf("encoded preferences: %q", got)
	}
	for _, pref := range All {
		if pref.IsDefault(pref.Value(&p)) != (pref.Value(&p) == pref.Value(&Defaults)) {
			t.Errorf("inconsistent default for %s", pref.Name)
		}
	}
}
