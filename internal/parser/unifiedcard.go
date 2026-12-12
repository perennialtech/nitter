// SPDX-License-Identifier: AGPL-3.0-only

package parser

import (
	"encoding/binary"
	"log"
	"math/bits"
	"slices"
	"strconv"

	"github.com/tidwall/gjson"

	"github.com/perennialtech/nitter/internal/formatters"
	"github.com/perennialtech/nitter/internal/types"
)

// textVal decodes the experimental Text type: a string, or {"content": ...}.
func textVal(r gjson.Result) string {
	if r.Type == gjson.String {
		return r.Str
	}
	return jfield(r, "content").Str
}

// table decodes an object as a Nim Table looked up by key (the last
// duplicate key wins).
func table(r gjson.Result) map[string]gjson.Result {
	out := map[string]gjson.Result{}
	r.ForEach(func(k, v gjson.Result) bool {
		out[k.String()] = v
		return true
	})
	return out
}

// nimHash is Nim's hash(string): MurmurHash3 x86_32 with seed 0, with 0
// replaced the way Nim's tables do.
func nimHash(key string) uint32 {
	const (
		c1 = 0xcc9e2d51
		c2 = 0x1b873593
	)
	data := []byte(key)
	var h1 uint32
	n := len(data) / 4
	for i := range n {
		k1 := binary.LittleEndian.Uint32(data[i*4:])
		k1 *= c1
		k1 = bits.RotateLeft32(k1, 15)
		k1 *= c2
		h1 ^= k1
		h1 = bits.RotateLeft32(h1, 13)
		h1 = h1*5 + 0xe6546b64
	}
	var k1 uint32
	tail := data[n*4:]
	for _, t := range slices.Backward(tail) {
		k1 = k1<<8 | uint32(t)
	}
	k1 *= c1
	k1 = bits.RotateLeft32(k1, 15)
	k1 *= c2
	h1 ^= k1
	h1 ^= uint32(len(data))
	h1 ^= h1 >> 16
	h1 *= 0x85ebca6b
	h1 ^= h1 >> 13
	h1 *= 0xc2b2ae35
	h1 ^= h1 >> 16
	if h1 == 0 {
		return 314159265
	}
	return h1
}

// nimTableValues returns an object's values in the order Nim iterates the
// Table[string, T] jsony decodes it into: by hash slot, with linear probing,
// in a table that starts at 32 slots and doubles when two-thirds full. When
// several components set the same card field, the last one in this order
// wins, so JSON order isn't enough.
func nimTableValues(r gjson.Result) []gjson.Result {
	type slot struct {
		hash uint32 // nimHash never returns zero
		key  string
		val  gjson.Result
	}
	data := make([]slot, 32)
	count := 0
	find := func(hash uint32, key string) int {
		mask := len(data) - 1
		i := int(hash) & mask
		for data[i].hash != 0 && data[i].key != key {
			i = (i + 1) & mask
		}
		return i
	}
	r.ForEach(func(k, v gjson.Result) bool {
		key := k.String()
		hash := nimHash(key)
		i := find(hash, key)
		if data[i].hash != 0 {
			data[i].val = v
			return true
		}
		if len(data)*2 < count*3 {
			old := data
			data = make([]slot, len(old)*2)
			for _, s := range old {
				if s.hash != 0 {
					data[find(s.hash, s.key)] = s
				}
			}
			i = find(hash, key)
		}
		data[i] = slot{hash, key, v}
		count++
		return true
	})

	out := make([]gjson.Result, 0, count)
	for _, s := range data {
		if s.hash != 0 {
			out = append(out, s.val)
		}
	}
	return out
}

type unifiedCard struct {
	destinations  map[string]gjson.Result
	mediaEntities map[string]gjson.Result
	appStoreData  map[string]gjson.Result
}

func (c *unifiedCard) parseDestination(id string, result *types.Card) {
	urlData := jpath(c.destinations[id], "data", "urlData")
	result.Dest = jfield(urlData, "vanity").Str
	result.URL = jfield(urlData, "url").Str
}

func (c *unifiedCard) parseDetails(data gjson.Result, result *types.Card) {
	c.parseDestination(jfield(data, "destination").Str, result)

	result.Text = textVal(jfield(data, "title"))
	if result.Text == "" {
		result.Text = textVal(jfield(data, "name"))
	}
}

func (c *unifiedCard) parseMediaDetails(data gjson.Result, result *types.Card) {
	c.parseDestination(jfield(data, "destination").Str, result)

	result.Kind = types.CardSummary
	result.Image = expImageURL(jfield(c.mediaEntities[jfield(data, "mediaId").Str], "mediaUrlHttps").Str)
	result.Text = textVal(jpath(data, "topicDetail", "title"))
	result.Dest = "Topic"
}

func (c *unifiedCard) parseJobDetails(data gjson.Result, result *types.Card) {
	c.parseDestination(jfield(data, "destination").Str, result)

	result.Kind = types.CardJobDetails
	result.Title = textVal(jfield(data, "title"))
	result.Text = jfield(data, "shortDescriptionText").Str
	result.Dest = "@" + toUser(jfield(data, "profileUser")).Username + " · " + jfield(data, "location").Str
}

func (c *unifiedCard) parseAppDetails(data gjson.Result, result *types.Card) {
	app := idx(c.appStoreData[jfield(data, "appId").Str], 0)

	id := jfield(app, "id").Str
	switch kind := strOr(jfield(app, "kind", "type"), "android_app"); kind {
	case "iphone_app", "ipad_app":
		result.URL = "https://itunes.apple.com/app/id" + id
	default:
		if kind != "android_app" {
			log.Printf("ERROR: Unknown enum value (AppType): %s", kind)
		}
		result.URL = "http://play.google.com/store/apps/details?id=" + id
	}

	result.Text = textVal(jfield(app, "title"))
	result.Dest = textVal(jfield(app, "category"))
}

// jsonyVariants decodes video variants into types.VideoVariant fields
// directly, as jsony does: a missing content type is the enum's first value
// and the resolution isn't computed.
func jsonyVariants(r gjson.Result) []types.VideoVariant {
	var out []types.VideoVariant
	for _, v := range arr(r) {
		contentType := types.VideoM3u8
		if ct := jfield(v, "contentType"); ct.Type == gjson.String {
			contentType = parseVideoType(ct.Str)
		}
		out = append(out, types.VideoVariant{
			ContentType: contentType,
			URL:         jfield(v, "url").Str,
			Bitrate:     getInt(jfield(v, "bitrate")),
			Resolution:  getInt(jfield(v, "resolution")),
		})
	}
	return out
}

func (c *unifiedCard) parseMedia(kind string, data gjson.Result, result *types.Card) {
	mediaID := jfield(data, "id").Str
	if kind == "swipeable_media" {
		mediaID = jfield(idx(jfield(data, "mediaList"), 0), "id").Str
	}

	rMedia := c.mediaEntities[mediaID]
	switch mediaType := strOr(jfield(rMedia, "kind", "type"), "photo"); mediaType {
	case "video":
		videoInfo := jfield(rMedia, "videoInfo")
		result.Kind = types.CardPromoVideo
		result.Video = &types.Video{
			Available:    true,
			Thumb:        expImageURL(jfield(rMedia, "mediaUrlHttps").Str),
			DurationMs:   getInt(jfield(videoInfo, "durationMillis")),
			Variants:     jsonyVariants(jfield(videoInfo, "variants")),
			PlaybackType: types.VideoM3u8,
		}
	case "model3d":
		result.Title = "Unsupported 3D model ad"
	default:
		if mediaType != "photo" {
			log.Printf("ERROR: Unknown enum value (MediaType): %s", mediaType)
		}
		result.Kind = types.CardSummaryLarge
		result.Image = expImageURL(jfield(rMedia, "mediaUrlHttps").Str)
	}
}

func (c *unifiedCard) parseGrokShare(data gjson.Result, result *types.Card) {
	result.Kind = types.CardSummaryLarge

	c.parseDestination(jfield(data, "destination").Str, result)
	result.Dest = "Answer by Grok"

	for _, msg := range arr(jfield(data, "conversationPreview")) {
		switch jfield(msg, "sender").Str {
		case "USER":
			result.Title = formatters.Shorten(jfield(msg, "message").Str, 70)
		case "AGENT":
			result.Text = formatters.Shorten(jfield(msg, "message").Str, 500)
		}
	}
}

// ParseUnifiedCard parses the JSON in a unified_card binding value.
func ParseUnifiedCard(js gjson.Result) types.Card {
	result := types.Card{Kind: types.CardAmplify}
	card := unifiedCard{
		destinations:  table(jfield(js, "destinationObjects")),
		mediaEntities: table(jfield(js, "mediaEntities")),
		appStoreData:  table(jfield(js, "appStoreData")),
	}

	for _, component := range nimTableValues(jfield(js, "componentObjects")) {
		kind := strOr(jfield(component, "kind", "type"), "details")
		data := jfield(component, "data")
		switch kind {
		case "details", "community_details", "twitter_list_details":
			card.parseDetails(data, &result)
			if kind != "details" {
				label := "List"
				if kind == "community_details" {
					label = "Community"
				}
				result.Dest = label + " · " + strconv.Itoa(getInt(jfield(data, "memberCount"))) + " Members"
			}
		case "app_store_details":
			card.parseAppDetails(data, &result)
		case "media_with_details_horizontal":
			card.parseMediaDetails(data, &result)
		case "media", "swipeable_media":
			card.parseMedia(kind, data, &result)
		case "grok_share":
			card.parseGrokShare(data, &result)
		case "job_details":
			card.parseJobDetails(data, &result)
		case "commerce_drop_details":
			result.Kind = types.CardHidden
		case "button_group":
		default:
			log.Printf("ERROR: Unknown enum value (ComponentType): %s", kind)
			log.Printf("ERROR: Unknown component type: %s", js.Raw)
		}
	}
	return result
}
