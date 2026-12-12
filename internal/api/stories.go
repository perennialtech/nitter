// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"fmt"

	"github.com/perennialtech/nitter/internal/parser"
	"github.com/perennialtech/nitter/internal/types"
)

func GraphStories(ctx context.Context, cursor string) (types.StoryPage, error) {
	vars := obj{{"rest_id", "For You"}, {"limit", 25}}
	if cursor != "" {
		vars = vars.with("cursor", cursor)
	}
	u := apiURL{endpoint: graphStoryTopic, params: genParams(vars.String(), "", "{}")}
	js, err := fetch(ctx, apiReq{cookie: u, oauth: u})
	if err != nil {
		return types.StoryPage{}, err
	}
	page, ok := parser.ParseStoryPage(js, cursor)
	if !ok {
		return page, fmt.Errorf("%w: missing story list", types.ErrInternal)
	}
	return page, nil
}

func GraphStoryDetail(ctx context.Context, id string) (types.StoryDetail, error) {
	vars := obj{
		{"trendId", id}, {"includePromotedContent", false}, {"withBirdwatchNotes", false},
		{"withVoice", false}, {"withCommunity", false},
	}
	js, err := fetch(ctx, gqlReq(graphAiTrend, vars.String(), ""))
	if err != nil {
		return types.StoryDetail{}, err
	}
	return parser.ParseStoryDetail(js), nil
}
