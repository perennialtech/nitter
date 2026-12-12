// SPDX-License-Identifier: AGPL-3.0-only

package parser

import (
	"strconv"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/perennialtech/nitter/internal/types"
	"github.com/perennialtech/nitter/internal/utils"
)

func storyNumber(n gjson.Result) int64 {
	var raw string
	switch n.Type {
	case gjson.Number:
		raw = n.Raw
	case gjson.String:
		raw = strings.ReplaceAll(n.Str, ",", "")
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0
	}
	return max(value, 0)
}

func ParseStoryPage(js gjson.Result, cursor string) (types.StoryPage, bool) {
	stories := js.Get("data.story_topic.stories")
	items := stories.Get("items")
	if !items.IsArray() {
		return types.StoryPage{}, false
	}
	var page types.StoryPage
	for _, item := range arr(items) {
		r := item.Get("trend_results.result")
		id := r.Get("rest_id").Str
		if len(id) > 19 || utils.ValidateNumber(id) == "" {
			continue
		}
		core := r.Get("core")
		page.Stories = append(page.Stories, types.Story{
			ID:        id,
			Title:     core.Get("name").Str,
			Category:  core.Get("category").Str,
			Hook:      core.Get("hook").Str,
			PostCount: storyNumber(r.Get("post_count")),
			CreatedMs: storyNumber(core.Get("created_at_ms")),
		})
	}
	for _, path := range []string{"slice_info.next_cursor", "page_info.end_cursor", "next_cursor"} {
		if next := stories.Get(path).Str; next != "" {
			if next != cursor {
				page.Bottom = next
			}
			break
		}
	}
	return page, true
}

func ParseStoryDetail(js gjson.Result) types.StoryDetail {
	page := js.Get("data.ai_trend_by_rest_id.result.page")
	detail := types.StoryDetail{
		Title:      page.Get("article.title").Str,
		Summary:    page.Get("article.article_text.text").Str,
		Disclaimer: page.Get("disclaimer").Str,
		UpdatedMs:  storyNumber(page.Get("last_updated_at_ms")),
	}
	for _, tab := range arr(page.Get("post_timelines")) {
		id := tab.Get("post_timeline.id").Str
		label := tab.Get("label").Str
		if id != "" && label != "" {
			detail.Timelines = append(detail.Timelines, types.StoryTimeline{ID: id, Label: label})
		}
	}
	return detail
}
