// SPDX-License-Identifier: AGPL-3.0-only

package parser

import (
	"time"

	"github.com/tidwall/gjson"

	"github.com/perennialtech/nitter/internal/types"
)

// ParseGraphArticle parses the article of a TweetResultByRestId response,
// returning nil when the tweet has no article.
func ParseGraphArticle(js gjson.Result) *types.Article {
	if !js.IsObject() {
		return nil
	}

	tweet := jpath(js, "data", "tweetResult", "result")
	article := jpath(tweet, "article", "articleResults", "result")
	legacy := jfield(tweet, "legacy")

	title := jfield(article, "title").Str
	if title == "" {
		return nil
	}

	var articleTime time.Time
	if publishedAt := getInt(jpath(article, "metadata", "firstPublishedAtSecs")); publishedAt > 0 {
		articleTime = time.Unix(int64(publishedAt), 0).UTC()
	} else if createdAt := jfield(legacy, "createdAt").Str; createdAt != "" {
		articleTime = parseTwitterDate(createdAt)
	}

	cover := jpath(article, "coverMedia", "mediaInfo")
	result := &types.Article{
		Title:      title,
		CoverImage: expImageURL(jfield(cover, "originalImgUrl").Str),
		CoverSize:  imageMediaSize(cover),
		Time:       articleTime,
		User:       parseUserResult(jpath(tweet, "core", "userResults", "result")),
		Stats: types.TweetStats{
			Replies:  getInt(jfield(legacy, "replyCount")),
			Retweets: getInt(jfield(legacy, "retweetCount")),
			Quotes:   getInt(jfield(legacy, "quoteCount")),
			Likes:    getInt(jfield(legacy, "favoriteCount")),
		},
		Entities: map[int]types.ArticleEntity{},
		Media:    map[string]types.ArticleMedia{},
	}

	if count := jpath(tweet, "views", "count").Str; count != "" {
		if n, ok := parseInt(count); ok {
			result.Stats.Views = int(n)
		}
	}

	return articleContent(result, article)
}

// ParseFxArticle uses the post's author and counters for FxTwitter's article.
func ParseFxArticle(article gjson.Result, tweet *types.Tweet) *types.Article {
	if tweet == nil || tweet.ID == 0 || tweet.ArticlePreview == nil {
		return nil
	}
	return articleContent(&types.Article{
		Title: tweet.ArticlePreview.Title, CoverImage: tweet.ArticlePreview.CoverImage,
		CoverSize: imageMediaSize(article.Get("cover_media.media_info")),
		Time:      tweet.Time, User: tweet.User, Stats: tweet.Stats,
		Entities: map[int]types.ArticleEntity{}, Media: map[string]types.ArticleMedia{},
	}, article)
}

func articleContent(result *types.Article, article gjson.Result) *types.Article {
	contentState := jfield(article, "contentState", "content")
	for _, blk := range arr(jfield(contentState, "blocks")) {
		p := types.ArticleParagraph{
			Text: jfield(blk, "text").Str,
			Kind: jfield(blk, "blockKind", "type").Str,
		}
		for _, s := range arr(jfield(blk, "inlineStyleRanges")) {
			p.InlineStyles = append(p.InlineStyles, types.ArticleStyle{
				Offset: getInt(jfield(s, "offset")),
				Length: getInt(jfield(s, "length")),
				Style:  jfield(s, "style").Str,
			})
		}
		for _, r := range arr(jfield(blk, "entityRanges")) {
			p.EntityRanges = append(p.EntityRanges, types.ArticleEntityRange{
				Offset: getInt(jfield(r, "offset")),
				Length: getInt(jfield(r, "length")),
				Key:    getInt(jfield(r, "key")),
			})
		}
		result.Paragraphs = append(result.Paragraphs, p)
	}

	for _, entry := range arr(jfield(contentState, "entityMap")) {
		key, ok := parseInt(jfield(entry, "key").Str)
		if !ok {
			continue
		}
		value := jfield(entry, "value")
		data := jfield(value, "data")
		entity := types.ArticleEntity{Kind: jfield(value, "entityKind", "type").Str}
		switch entity.Kind {
		case "LINK":
			entity.URL = jfield(data, "url").Str
		case "MEDIA":
			for _, mi := range arr(jfield(data, "mediaItems")) {
				entity.MediaIDs = append(entity.MediaIDs, jfield(mi, "mediaId").Str)
			}
			entity.Caption = jfield(data, "caption").Str
		case "TWEET":
			entity.TweetID = jfield(data, "tweetId").Str
		case "MARKDOWN":
			entity.Markdown = jfield(data, "markdown").Str
		}
		result.Entities[int(key)] = entity
	}

	for _, me := range arr(jfield(article, "mediaEntities")) {
		mediaInfo := jfield(me, "mediaInfo")
		typeName := jfield(mediaInfo, "typeName", "__typename").Str
		media := types.ArticleMedia{Kind: typeName}
		if videoInfo := jfield(mediaInfo, "videoInfo"); notNull(videoInfo) {
			media.Size = legacyMediaSize(mediaInfo)
			variants := arr(jfield(videoInfo, "variants"))
			switch typeName {
			case "ApiGif":
				if len(variants) > 0 {
					media.URL = jfield(variants[0], "url").Str
				}
			case "ApiVideo":
				bestBitrate := -1
				for _, v := range variants {
					if bitrate := getInt(jfield(v, "bitrate")); bitrate > bestBitrate {
						bestBitrate = bitrate
						media.URL = jfield(v, "url").Str
					}
				}
			}
		} else if typeName == "ApiImage" {
			media.Size = imageMediaSize(mediaInfo)
			media.URL = expImageURL(jfield(mediaInfo, "originalImgUrl").Str)
		}
		result.Media[jfield(me, "mediaId").Str] = media
	}
	return result
}
