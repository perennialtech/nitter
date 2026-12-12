// SPDX-License-Identifier: AGPL-3.0-only

package views

import (
	"fmt"
	"html/template"
	"strings"

	"github.com/perennialtech/nitter/internal/flags"
	"github.com/perennialtech/nitter/internal/prefs"
	"github.com/perennialtech/nitter/internal/types"
)

func renderPrefs(p *prefs.Prefs, themes []string) template.HTML {
	var out strings.Builder
	add := func(h template.HTML) { out.WriteString(string(h)) }
	for _, c := range prefs.Categories {
		add(exec("legend", c.Name))
		for _, pref := range c.Prefs {
			if pref.Name == "autoTranslate" && flags.GuestAuth {
				continue
			}
			switch pref.Kind {
			case prefs.Checkbox:
				label := pref.Label
				if pref.Name == "abbreviateStats" {
					const example = 1_200_000
					numbers := p.Numbers()
					label = fmt.Sprintf("%s (%s instead of %s)", label,
						formatStat(example, true, numbers), numbers.Int(example))
				}
				add(genCheckbox(pref.Name, label, pref.Value(p) == "on"))
			case prefs.Input:
				add(genInput(pref.Name, pref.Label, pref.Value(p), pref.Placeholder, "", true))
			case prefs.Select:
				options := pref.Options
				if pref.Name == "theme" {
					options = themes
				}
				add(genSelect(pref.Name, pref.Label, pref.Value(p), options))
			}
		}
	}
	return template.HTML(out.String())
}

// RenderPreferences renders the settings page. themes are the theme
// names derived from public/css/themes (see the preferences route).
func RenderPreferences(p *prefs.Prefs, path string, themes []string, prefsURL string) template.HTML {
	return exec("preferences", map[string]any{
		"Path":     path,
		"Prefs":    renderPrefs(p, themes),
		"PrefsURL": prefsURL,
		"Reset":    buttonReferer("/resetprefs", "Reset preferences", path, "pref-reset", "post"),
	})
}

func renderTrendsList(trends []types.Trend, p *prefs.Prefs) template.HTML {
	return exec("trendsList", map[string]any{"Trends": trends, "Numbers": p.Numbers()})
}

// RenderTrendsTabs renders the two trend location tabs.
func RenderTrendsTabs(tab1Name string, tab1 []types.Trend, tab2Name string, tab2 []types.Trend, p *prefs.Prefs) template.HTML {
	return exec("trendsTabs", map[string]any{
		"Tab1Name": tab1Name, "Tab1": renderTrendsList(tab1, p),
		"Tab2Name": tab2Name, "Tab2": renderTrendsList(tab2, p),
	})
}

// RenderHomeBody renders the home page with search and trends.
func RenderHomeBody(tab1Name string, tab1 []types.Trend, tab2Name string, tab2 []types.Trend,
	search template.HTML, p *prefs.Prefs) template.HTML {
	return exec("homeBody", map[string]any{
		"Search": search, "Trends": RenderTrendsTabs(tab1Name, tab1, tab2Name, tab2, p),
	})
}
