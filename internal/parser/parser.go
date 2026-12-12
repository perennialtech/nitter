// SPDX-License-Identifier: AGPL-3.0-only

// Package parser turns Twitter GraphQL responses into domain types.
package parser

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tidwall/gjson"

	"github.com/perennialtech/nitter/internal/types"
	"github.com/perennialtech/nitter/internal/utils"
)

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// Missing authors use the explicit unverified value.
func newTweet() *types.Tweet {
	return &types.Tweet{User: emptyUser()}
}

func emptyUser() types.User { return types.User{VerifiedType: types.VerifiedNone} }

func parseVerifiedType(s string, current types.VerifiedType) types.VerifiedType {
	return parseEnum(s, verifiedTypes, current)
}

func parseCommunityNote(js gjson.Result) string {
	subtitle := js.Get("subtitle")
	return expandBirdwatchEntities(subtitle.Get("text").Str, subtitle.Get("entities"))
}

type noteTrans struct {
	translatable, flagged bool
	text, lang            string
}

func parseNoteTrans(note gjson.Result) noteTrans {
	var result noteTrans
	result.flagged = getBool(note.Get("is_community_note_translatable"))
	trans := note.Get("grok_translated_community_note_with_availability")
	if notNull(trans) {
		if !boolOr(trans.Get("is_available"), true) {
			return result
		}
		result.translatable = true
		data := trans.Get("data")
		if boolOr(data.Get("translation_available"), true) {
			if text := data.Get("translation").Str; text != "" {
				result.text = expandNoteTranslation(text, data.Get("rich_text_entities"))
				result.lang = data.Get("source_language").Str
			}
		}
	} else if getBool(note.Get("is_community_note_translatable")) {
		result.translatable = true
	}
	return result
}

func parseNoteTranslation(note gjson.Result, tweet *types.Tweet) {
	trans := parseNoteTrans(note)
	tweet.NoteID = note.Get("rest_id").Str
	tweet.NoteTranslatable = trans.translatable
	tweet.NoteIsTranslatable = trans.flagged
	tweet.NoteTranslation = trans.text
	tweet.NoteTransLang = trans.lang
}

func parseUser(js gjson.Result, id string) types.User {
	if isNull(js) {
		return emptyUser()
	}
	if id == "" {
		id = js.Get("id_str").Str
	}
	result := types.User{
		ID:           id,
		Username:     js.Get("screen_name").Str,
		Fullname:     js.Get("name").Str,
		Location:     js.Get("location").Str,
		Bio:          js.Get("description").Str,
		UserPic:      strings.ReplaceAll(getImageStr(js.Get("profile_image_url_https")), "_normal", ""),
		Banner:       getBanner(js),
		Following:    getInt(js.Get("friends_count")),
		Followers:    getInt(js.Get("followers_count")),
		Tweets:       getInt(js.Get("statuses_count")),
		Likes:        getInt(js.Get("favourites_count")),
		Media:        getInt(js.Get("media_count")),
		Protected:    boolOr(js.Get("protected"), getBool(js.Get("privacy.protected"))),
		JoinDate:     GetTime(js.Get("created_at")),
		VerifiedType: types.VerifiedNone,
	}

	if getBool(js.Get("is_blue_verified")) {
		result.VerifiedType = types.VerifiedBlue
	}

	if vt := js.Get("verified_type"); notNull(vt) {
		result.VerifiedType = parseVerifiedType(vt.Str, result.VerifiedType)
	}

	expandUserEntities(&result, js)
	return result
}

// parseGraphUserNode is parser.nim's internal parseGraphUser, for user
// objects embedded in other responses.
func parseGraphUserNode(js gjson.Result) types.User {
	user := js.Get("user_result.result")
	if isNull(user) {
		user = js.Get("user_results.result")
	}

	if isNull(user) {
		if notNull(js.Get("core")) {
			user = js
		} else {
			return emptyUser()
		}
	}

	result := parseUser(user.Get("legacy"), user.Get("rest_id").Str)

	if result.VerifiedType == types.VerifiedNone && getBool(user.Get("is_blue_verified")) {
		result.VerifiedType = types.VerifiedBlue
	}

	// fallback to support UserMedia/recent GraphQL updates
	if result.Username == "" {
		result.ID = user.Get("rest_id").Str
		result.Username = user.Get("core.screen_name").Str
		result.Fullname = user.Get("core.name").Str
		result.UserPic = strings.ReplaceAll(getImageStr(user.Get("avatar.image_url")), "_normal", "")

		if boolOr(user.Get("is_blue_verified"),
			getBool(user.Get("verification.is_blue_verified"))) {
			result.VerifiedType = types.VerifiedBlue
		}

		if vt := user.Get("verification.verified_type"); notNull(vt) {
			result.VerifiedType = parseVerifiedType(vt.Str, result.VerifiedType)
		}
	}

	// "Parody", "Commentary" or "Fan"; "None" (or missing) when not flagged
	if label := user.Get("parody_commentary_fan_label").Str; label != "" && strings.ToLower(label) != "none" {
		result.ParodyLabel = label
	}
	return result
}

func parseBroadcastUser(bc gjson.Result) types.User {
	user := bc.Get("user_results.result")
	if !user.IsObject() || user.Get("__typename").Str == "UserUnavailable" {
		return emptyUser()
	}
	return parseGraphUserNode(bc)
}

func parsePeriscopeUser(bc gjson.Result) types.User {
	pu := bc.Get("periscope_user")
	if !pu.IsObject() {
		return emptyUser()
	}
	return types.User{
		ID:       pu.Get("rest_id").Str,
		Username: pu.Get("username").Str,
		Fullname: pu.Get("display_name").Str,
		UserPic:  pu.Get("profile_image_url").Str,
	}
}

func ParseBroadcastInfo(js gjson.Result) types.Broadcast {
	bc := js.Get("data.broadcast")
	if isNull(bc) {
		return types.Broadcast{User: emptyUser()}
	}
	result := types.Broadcast{
		Size:               types.MediaSize{Width: getInt(bc.Get("width")), Height: getInt(bc.Get("height"))},
		ID:                 bc.Get("broadcast_id").Str,
		Title:              bc.Get("status").Str,
		State:              strings.ToUpper(bc.Get("state").Str),
		Thumb:              bc.Get("image_url").Str,
		MediaKey:           bc.Get("media_key").Str,
		TotalWatched:       getInt(bc.Get("total_watched")),
		StartTime:          getTimeFromMs(bc.Get("start_time")),
		EndTime:            getTimeFromMs(bc.Get("end_time")),
		ReplayStart:        getInt(bc.Get("edited_replay.start_time")),
		AvailableForReplay: getBool(bc.Get("available_for_replay")),
	}
	result.User = parseBroadcastUser(bc)
	if result.User.Username == "" {
		result.User = parsePeriscopeUser(bc)
	}
	return result
}

func parseSpaceParticipant(js gjson.Result) types.SpaceParticipant {
	return types.SpaceParticipant{
		UserID:      js.Get("user_results.rest_id").Str,
		Username:    js.Get("twitter_screen_name").Str,
		DisplayName: js.Get("display_name").Str,
		AvatarURL:   js.Get("avatar_url").Str,
		IsVerified: getBool(js.Get("is_verified")) ||
			getBool(js.Get("user_results.result.is_blue_verified")),
	}
}

func ParseAudioSpace(js gjson.Result) types.AudioSpace {
	space := js.Get("data.audioSpace")
	if isNull(space) {
		return types.AudioSpace{Creator: emptyUser()}
	}
	meta := space.Get("metadata")

	result := types.AudioSpace{
		ID:                 meta.Get("rest_id").Str,
		Title:              meta.Get("title").Str,
		State:              strings.ToUpper(meta.Get("state").Str),
		MediaKey:           meta.Get("media_key").Str,
		TotalLiveListeners: getInt(meta.Get("total_live_listeners")),
		TotalReplayWatched: getInt(meta.Get("total_replay_watched")),
		AvailableForReplay: getBool(meta.Get("is_space_available_for_replay")),
	}

	if startedAt := intOr(meta.Get("started_at"), 0); startedAt > 0 {
		result.StartTime = fromUnixMs(int64(startedAt))
	}

	if endedAtStr := meta.Get("ended_at").Str; endedAtStr != "" {
		if endedAt, ok := parseInt(endedAtStr); ok && endedAt > 0 {
			result.EndTime = fromUnixMs(endedAt)
		}
	}

	result.Creator = parseGraphUserNode(meta.Get("creator_results.result"))

	for _, admin := range arr(space.Get("participants.admins")) {
		result.Admins = append(result.Admins, parseSpaceParticipant(admin))
	}

	for _, speaker := range arr(space.Get("participants.speakers")) {
		result.Speakers = append(result.Speakers, parseSpaceParticipant(speaker))
	}
	return result
}

func ParseGraphCommunity(js gjson.Result) types.Community {
	c := js.Get("data.communityResults.result")
	if isNull(c) {
		return types.Community{Creator: emptyUser()}
	}

	return parseCommunity(c)
}

func parseCommunity(c gjson.Result) types.Community {
	banner := c.Get("custom_banner_media.media_info")
	if isNull(banner.Get("original_img_url")) {
		banner = c.Get("default_banner_media.media_info")
	}
	result := types.Community{
		ID:          strOr(c.Get("rest_id"), c.Get("id_str").Str),
		Name:        c.Get("name").Str,
		Description: c.Get("description").Str,
		MemberCount: getInt(c.Get("member_count")),
		JoinPolicy:  c.Get("join_policy").Str,
		Category:    c.Get("primary_community_topic.topic_name").Str,
		Banner:      getImageStr(banner.Get("original_img_url")),
		BannerSize:  imageMediaSize(banner),
		Creator:     parseGraphUserNode(c.Get("creator_results.result")),
	}
	for _, member := range arr(c.Get("members_facepile_results")) {
		if pic := getImageStr(member.Get("result.avatar.image_url")); pic != "" {
			result.Facepiles = append(result.Facepiles, pic)
		}
	}

	if createdMs := intOr(c.Get("created_at"), 0); createdMs > 0 {
		result.CreatedAt = fromUnixMs(int64(createdMs))
	}

	for _, rule := range arr(c.Get("rules")) {
		result.Rules = append(result.Rules, types.CommunityRule{
			Name:        rule.Get("name").Str,
			Description: rule.Get("description").Str,
		})
	}

	for _, item := range arr(c.Get("trending_hashtags_slice.items")) {
		if tag := item.Get("hashtag").Str; tag != "" {
			result.Hashtags = append(result.Hashtags, tag)
		}
	}
	return result
}

func parseListObject(js gjson.Result, owner types.User) types.List {
	banner := js.Get("custom_banner_media.media_info")
	if isNull(banner.Get("original_img_url")) {
		banner = js.Get("default_banner_media.media_info")
	}
	return types.List{
		ID:          js.Get("id_str").Str,
		Name:        js.Get("name").Str,
		Username:    owner.Username,
		UserID:      owner.ID,
		Description: js.Get("description").Str,
		Members:     getInt(js.Get("member_count")),
		Banner:      getImageStr(banner.Get("original_img_url")),
		BannerSize:  imageMediaSize(banner),
	}
}

func ParseGraphList(js gjson.Result) types.List {
	list := js.Get("data.user_by_screen_name.list")
	if isNull(list) {
		list = js.Get("data.list")
	}
	if isNull(list) {
		return types.List{}
	}
	return parseListObject(list, parseGraphUserNode(list))
}

func parseGraphSearchList(js gjson.Result) types.ListSearchResult {
	owner := parseGraphUserNode(js)
	result := types.ListSearchResult{
		List:             parseListObject(js, owner),
		Owner:            owner,
		FollowersContext: js.Get("followers_context").Str,
	}
	for _, url := range arr(js.Get("facepile_urls")) {
		result.Facepiles = append(result.Facepiles, url.Str)
	}
	return result
}

func parsePoll(js gjson.Result) *types.Poll {
	result := &types.Poll{}
	vals := js.Get("binding_values")
	// name format is pollNchoice_*
	if name := js.Get("name").Str; len(name) > 4 {
		for i := int('1'); i <= int(name[4]); i++ {
			choice := "choice" + string([]byte{byte(i)})
			n, _ := parseInt(getStrVal(vals.Get(choice+"_count"), "0"))
			result.Values = append(result.Values, int(n))
			result.Options = append(result.Options, getStrVal(vals.Get(choice+"_label"), ""))
		}
	}

	if end := getDateTime(vals.Get("end_datetime_utc.string_value")); end.After(time.Now()) {
		result.Status = durationLead(time.Until(end))
	} else {
		result.Status = "Final results"
	}

	if len(result.Values) > 0 {
		best := result.Values[0]
		for i, v := range result.Values {
			result.Votes += v
			if v > best {
				best, result.Leader = v, i
			}
		}
	}
	return result
}

// durationLead is the part of Nim's $Duration before the first comma: the
// largest non-zero unit, such as "2 days" or "1 hour".
func durationLead(d time.Duration) string {
	units := []struct {
		name string
		size time.Duration
	}{
		{"week", 7 * 24 * time.Hour}, {"day", 24 * time.Hour}, {"hour", time.Hour},
		{"minute", time.Minute}, {"second", time.Second}, {"millisecond", time.Millisecond},
		{"microsecond", time.Microsecond}, {"nanosecond", time.Nanosecond},
	}
	for _, u := range units {
		if n := int64(d / u.size); n != 0 {
			if n == 1 || n == -1 {
				return itoa(n) + " " + u.name
			}
			return itoa(n) + " " + u.name + "s"
		}
	}
	return "0 nanoseconds"
}

func parseVideoVariants(variants gjson.Result) []types.VideoVariant {
	result := []types.VideoVariant{}
	for _, v := range arr(variants) {
		url := v.Get("url").Str
		contentType := parseVideoType(strOr(v.Get("content_type"), "video/mp4"))
		variant := types.VideoVariant{
			ContentType: contentType,
			Bitrate:     intOr(v.Get("bit_rate"), intOr(v.Get("bitrate"), 0)),
			URL:         url,
		}
		if contentType == types.VideoMp4 {
			variant.Resolution = GetMp4Resolution(url)
		}
		result = append(result, variant)
	}
	return result
}

func legacyMediaSize(js gjson.Result) types.MediaSize {
	return types.MediaSize{Width: getInt(js.Get("original_info.width")), Height: getInt(js.Get("original_info.height"))}
}

func imageMediaSize(js gjson.Result) types.MediaSize {
	return types.MediaSize{
		Width:  getInt(jfield(js, "originalImgWidth")),
		Height: getInt(jfield(js, "originalImgHeight")),
	}
}

func parseVideo(js gjson.Result) types.Video {
	result := types.Video{
		Size:         legacyMediaSize(js),
		Thumb:        getImageStr(js.Get("media_url_https")),
		Available:    true,
		Title:        js.Get("ext_alt_text").Str,
		DurationMs:   getInt(js.Get("video_info.duration_millis")),
		PlaybackType: types.VideoM3u8,
	}

	if status := js.Get("ext_media_availability.status"); notNull(status) {
		if s := status.Str; s != "" && strings.ToLower(s) != "available" {
			result.Available = false
		}
	}

	if title := js.Get("additional_media_info.title"); notNull(title) {
		result.Title = title.Str
	}

	if description := js.Get("additional_media_info.description"); notNull(description) {
		result.Description = description.Str
	}

	result.Variants = parseVideoVariants(js.Get("video_info.variants"))
	return result
}

func photoMedia(p types.Photo) types.Media { return types.Media{Kind: types.PhotoMedia, Photo: p} }
func videoMedia(v types.Video) types.Media { return types.Media{Kind: types.VideoMedia, Video: v} }
func gifMedia(g types.Gif) types.Media     { return types.Media{Kind: types.GifMedia, Gif: g} }

// attributionPath is the path of a video's expanded URL without its
// /video/1 suffix, which links to the tweet the video came from.
func attributionPath(expanded string) string {
	return strings.ReplaceAll(parseNimURI(expanded).path, "/video/1", "")
}

func parseLegacyMediaEntities(js gjson.Result, result *types.Tweet) {
	for _, m := range arr(js.Get("extended_entities.media")) {
		switch typeName(m) {
		case "photo":
			result.Media = append(result.Media, photoMedia(types.Photo{
				Size:    legacyMediaSize(m),
				URL:     getImageStr(m.Get("media_url_https")),
				AltText: m.Get("ext_alt_text").Str,
			}))
		case "video":
			result.Media = append(result.Media, videoMedia(parseVideo(m)))
			if user := m.Get("additional_media_info.source_user"); notNull(user) {
				var u types.User
				if getInt(user.Get("id")) > 0 {
					u = parseUser(user, "")
				} else {
					u = parseGraphUserNode(user)
				}
				result.Attribution = &u
				// Set attribution link from expanded_url (strip /video/N suffix)
				if expanded := m.Get("expanded_url").Str; expanded != "" {
					result.AttributionLink = attributionPath(expanded)
				}
			}
		case "animated_gif":
			result.Media = append(result.Media, gifMedia(types.Gif{
				Size:    legacyMediaSize(m),
				URL:     getImageStr(idx(m.Get("video_info.variants"), 0).Get("url")),
				Thumb:   getImageStr(m.Get("media_url_https")),
				AltText: m.Get("ext_alt_text").Str,
			}))
		}
	}
}

func parseMediaEntities(js gjson.Result, result *types.Tweet) {
	mediaEntities := js.Get("media_entities")
	if isNull(mediaEntities) {
		return
	}
	var parsedMedia []types.Media
	for _, mediaEntity := range arr(mediaEntities) {
		mediaInfo := mediaEntity.Get("media_results.result.media_info")
		if isNull(mediaInfo) {
			continue
		}
		switch typeName(mediaInfo) {
		case "ApiImage":
			parsedMedia = append(parsedMedia, photoMedia(types.Photo{
				Size:    imageMediaSize(mediaInfo),
				URL:     getImageStr(mediaInfo.Get("original_img_url")),
				AltText: mediaInfo.Get("alt_text").Str,
			}))
		case "ApiVideo":
			status := mediaEntity.Get("media_results.result.media_availability_v2.status")
			parsedMedia = append(parsedMedia, videoMedia(types.Video{
				Size:         imageMediaSize(mediaInfo.Get("preview_image")),
				Available:    status.Str == "Available",
				Thumb:        getImageStr(mediaInfo.Get("preview_image.original_img_url")),
				Title:        mediaInfo.Get("alt_text").Str,
				DurationMs:   getInt(mediaInfo.Get("duration_millis")),
				Variants:     parseVideoVariants(mediaInfo.Get("variants")),
				PlaybackType: types.VideoM3u8,
			}))

			// Parse source user for video attribution
			if sourceUser := mediaEntity.Get("source_user_results.result"); notNull(sourceUser) && result.Attribution == nil {
				if expanded := mediaEntity.Get("expanded_url").Str; expanded != "" {
					result.AttributionLink = attributionPath(expanded)
				}
				result.Attribution = &types.User{
					ID:           sourceUser.Get("rest_id").Str,
					Fullname:     sourceUser.Get("core.name").Str,
					UserPic:      strings.ReplaceAll(getImageStr(sourceUser.Get("avatar.image_url")), "_normal", ""),
					VerifiedType: types.VerifiedNone,
				}
			}
		case "ApiGif":
			parsedMedia = append(parsedMedia, gifMedia(types.Gif{
				Size:    imageMediaSize(mediaInfo.Get("preview_image")),
				URL:     getImageStr(idx(mediaInfo.Get("variants"), 0).Get("url")),
				Thumb:   getImageStr(mediaInfo.Get("preview_image.original_img_url")),
				AltText: mediaInfo.Get("alt_text").Str,
			}))
		}
	}

	if n := length(mediaEntities); n > 0 && len(parsedMedia) == n {
		result.Media = parsedMedia
	}
}

func parsePromoVideo(js gjson.Result) types.Video {
	secs, _ := parseInt(getStrVal(js.Get("content_duration_seconds"), "0"))
	result := types.Video{
		Thumb:        getImageVal(js.Get("player_image_large")),
		Available:    true,
		DurationMs:   int(secs) * 1000,
		PlaybackType: types.VideoVmap,
	}

	variant := types.VideoVariant{
		ContentType: types.VideoVmap,
		URL: getStrVal(js.Get("player_hls_url"), getStrVal(js.Get("player_stream_url"),
			getStrVal(js.Get("amplify_url_vmap"), ""))),
	}

	if strings.Contains(variant.URL, "m3u8") {
		variant.ContentType = types.VideoM3u8
		result.PlaybackType = types.VideoM3u8
	}

	result.Variants = append(result.Variants, variant)
	return result
}

func parseBroadcast(js gjson.Result) types.Card {
	image := getImageVal(js.Get("broadcast_thumbnail_large"))
	broadcastURL := getStrVal(js.Get("broadcast_url"), "")
	broadcastID := broadcastURL[strings.LastIndexByte(broadcastURL, '/')+1:]
	streamURL := "/i/broadcasts/" + broadcastID + "/stream"
	return types.Card{
		Kind:  types.CardBroadcast,
		URL:   "/i/broadcasts/" + broadcastID,
		Title: getStrVal(js.Get("broadcaster_display_name"), ""),
		Text:  getStrVal(js.Get("broadcast_title"), ""),
		Image: image,
		Video: &types.Video{
			Thumb:        image,
			Available:    true,
			PlaybackType: types.VideoM3u8,
			Variants:     []types.VideoVariant{{ContentType: types.VideoM3u8, URL: streamURL}},
		},
	}
}

var cardImageTypes = []string{"summary_photo_image", "player_image", "promo_image",
	"photo_image_full_size", "thumbnail_image", "thumbnail", "event_thumbnail", "image"}

func parseCard(js, urls gjson.Result) types.Card {
	vals := js.Get("binding_values")
	if isNull(vals) {
		return types.Card{Kind: types.CardAmplify}
	}
	name := js.Get("name").Str
	kind := parseEnum(name[strings.IndexByte(name, ':')+1:], cardKinds, types.CardUnknown)

	if kind == types.CardUnified {
		return ParseUnifiedCard(gjson.Parse(vals.Get("unified_card.string_value").Str))
	}

	result := types.Card{
		Kind:  kind,
		URL:   getCardURL(vals, kind),
		Dest:  getCardDomain(vals, kind),
		Title: getCardTitle(vals, kind),
		Text:  getStrVal(vals.Get("description"), ""),
	}

	if result.URL == "" {
		result.URL = js.Get("url").Str
	}

	switch kind {
	case types.CardPromoVideo, types.CardPromoVideoConvo, types.CardAppPlayer, types.CardVideoDirectMessage:
		v := parsePromoVideo(vals)
		result.Video = &v
		if kind == types.CardAppPlayer {
			result.Text = getStrVal(vals.Get("app_category"), result.Text)
		}
	case types.CardBroadcast:
		result = parseBroadcast(vals)
	case types.CardLiveEvent:
		result.Text = getStrVal(vals.Get("event_title"), "")
	case types.CardPlayer:
		result.URL = getStrVal(vals.Get("player_url"), "")
		if strings.Contains(result.URL, "youtube.com") {
			result.URL = strings.ReplaceAll(result.URL, "/embed/", "/watch?v=")
		}
	case types.CardAudiospace:
		if spaceID := getStrVal(vals.Get("id"), ""); spaceID != "" {
			result.URL = "/i/spaces/" + spaceID
			result.Title = "Twitter Space"
			result.Text = "Click to view Space"
		}
	case types.CardUnknown:
		result.Title = "This card type is not supported."
	}

	for _, typ := range cardImageTypes {
		if img := vals.Get(typ + "_large"); notNull(img) {
			result.Image = getImageVal(img)
			break
		}
	}

	// Nim's `for u in ? urls` returns the card as it is when urls is null.
	if isNull(urls) {
		return result
	}
	for _, u := range arr(urls) {
		if u.Get("url").Str == result.URL {
			result.URL = getExpandedURL(u, result.URL)
			break
		}
	}

	if kind == types.CardVideoDirectMessage || kind == types.CardImageDirectMessage {
		result.URL = ""
	}

	if (kind == types.CardPromoImageConvo || kind == types.CardPromoImageApp ||
		kind == types.CardImageDirectMessage) && result.URL == "" ||
		strings.HasPrefix(result.URL, "card://") {
		result.URL = utils.PicURL(result.Image)
	}
	return result
}

// parseTweetCard handles a tweet's card, which may be a poll, an amplify
// video or an ordinary card.
func parseTweetCard(result *types.Tweet, jsCard, urls gjson.Result) {
	if isNull(jsCard) {
		return
	}
	name := jsCard.Get("name").Str
	switch {
	case strings.Contains(name, "poll"):
		if strings.Contains(name, "image") {
			result.Media = append(result.Media, photoMedia(types.Photo{
				URL: getImageVal(jsCard.Get("binding_values.image_large")),
			}))
		}
		result.Poll = parsePoll(jsCard)
	case name == "amplify":
		result.Media = append(result.Media, videoMedia(parsePromoVideo(jsCard.Get("binding_values"))))
	case name != "" && notNull(jsCard.Get("binding_values")):
		card := parseCard(jsCard, urls)
		result.Card = &card
	}
}

func parseTweet(js, jsCard gjson.Result, replyID int64, hasArticle bool) *types.Tweet {
	if isNull(js) {
		return newTweet()
	}

	var t time.Time
	if notNull(js.Get("created_at")) {
		t = GetTime(js.Get("created_at"))
	} else {
		t = getTimeFromMs(js.Get("created_at_ms"))
	}

	result := &types.Tweet{
		ID:        GetID(js.Get("id_str")),
		ThreadID:  GetID(js.Get("conversation_id_str")),
		ReplyID:   GetID(js.Get("in_reply_to_status_id_str")),
		Text:      js.Get("full_text").Str,
		Time:      t,
		HasThread: notNull(js.Get("self_thread")),
		Available: true,
		Sensitive: getBool(js.Get("possibly_sensitive")),
		User:      types.User{ID: js.Get("user_id_str").Str, VerifiedType: types.VerifiedNone},
		ExpURL:    js.Get("expanded").Str,
		Stats: types.TweetStats{
			Replies:  getInt(js.Get("reply_count")),
			Retweets: getInt(js.Get("retweet_count")),
			Quotes:   getInt(js.Get("quote_count")),
			Likes:    getInt(js.Get("favorite_count")),
			Views:    getInt(js.Get("views_count")),
			Source:   js.Get("source").Str,
		},
	}

	if result.ReplyID == 0 {
		result.ReplyID = replyID
	}

	// fix for pinned threads
	if result.HasThread && result.ThreadID == 0 {
		result.ThreadID = GetID(js.Get("self_thread.id_str"))
	}

	if has(js, "retweeted_status") {
		result.Retweet = newTweet()
	} else if getBool(js.Get("is_quote_status")) {
		q := newTweet()
		q.ID = GetID(js.Get("quoted_status_id_str"))
		result.Quote = q
	}

	// legacy
	if rt := js.Get("retweeted_status_id_str"); notNull(rt) {
		r := newTweet()
		r.ID = GetID(rt)
		r.Sensitive = result.Sensitive
		parseLegacyMediaEntities(js, r)
		result.Retweet = r
		return result
	}

	// graphql
	if rt := js.Get("retweeted_status_result.result"); notNull(rt) {
		// needed due to weird edgecase where the actual tweet data isn't included
		if has(rt, "legacy") || has(rt, "rest_id") {
			retweet := ParseGraphTweet(rt)
			if retweet.ID != 0 || retweet.Text != "" || retweet.User.ID != "" {
				if len(retweet.Media) == 0 {
					outer := newTweet()
					parseLegacyMediaEntities(js, outer)
					retweet.Media = outer.Media
					retweet.Attribution = outer.Attribution
					retweet.AttributionLink = outer.AttributionLink
				}
				retweet.Sensitive = retweet.Sensitive || result.Sensitive
				result.Retweet = retweet
				return result
			}
		}
	}

	if reposts := js.Get("repostedStatusResults"); notNull(reposts) {
		if rt := reposts.Get("result"); notNull(rt) {
			if has(rt, "legacy") || has(rt, "rest_id") {
				retweet := ParseGraphTweet(rt)
				if retweet.ID != 0 || retweet.Text != "" || retweet.User.ID != "" {
					if len(retweet.Media) == 0 {
						outer := newTweet()
						parseLegacyMediaEntities(js, outer)
						retweet.Media = outer.Media
					}
					retweet.Sensitive = retweet.Sensitive || result.Sensitive
					result.Retweet = retweet
					return result
				}
			}
		}
	}

	parseTweetCard(result, jsCard, js.Get("entities.urls"))

	expandTweetEntities(result, js, hasArticle)
	parseLegacyMediaEntities(js, result)

	if jsWithheld := js.Get("withheld_in_countries"); notNull(jsWithheld) {
		withheldInCountries := stringList(jsWithheld)

		// XX - Content is withheld in all countries
		// XY - Content is withheld due to a DMCA request.
		if getBool(js.Get("withheld_copyright")) ||
			len(withheldInCountries) > 0 && (slices.Contains(withheldInCountries, "XX") ||
				slices.Contains(withheldInCountries, "XY") ||
				strings.Contains(result.Text, "withheld")) {
			result.Text = strings.TrimSuffix(result.Text, " Learn more.")
			result.Available = false
		}
	}
	return result
}

// flattenLegacyCard turns a GraphQL card's {"legacy": {"binding_values":
// [{"key", "value"}]}} into the legacy {"binding_values": {key: value}} shape.
func flattenLegacyCard(jsCard gjson.Result) gjson.Result {
	legacyCard := jsCard.Get("legacy")
	if isNull(legacyCard) {
		return jsCard
	}
	bindingArray := legacyCard.Get("binding_values")
	if !bindingArray.IsArray() {
		return jsCard
	}
	raw := func(r gjson.Result) string {
		if r.Raw == "" {
			return "null"
		}
		return r.Raw
	}
	var b strings.Builder
	b.WriteString(`{"name":` + raw(legacyCard.Get("name")) + `,"url":` + raw(legacyCard.Get("url")) +
		`,"binding_values":{`)
	for i, item := range arr(bindingArray) {
		if i > 0 {
			b.WriteByte(',')
		}
		key, _ := json.Marshal(item.Get("key").Str)
		b.Write(key)
		b.WriteByte(':')
		b.WriteString(raw(item.Get("value")))
	}
	b.WriteString("}}")
	return gjson.Parse(b.String())
}

func ParseGraphTweet(js gjson.Result) *types.Tweet {
	if isNull(js) {
		return newTweet()
	}

	switch typeName(js) {
	case "TweetUnavailable":
		return newTweet()
	case "TweetTombstone":
		if text := first(js, "tombstone.richText", "tombstone.text"); notNull(text) {
			t := newTweet()
			t.Text = getTombstone(text)
			return t
		}
		return newTweet()
	case "TweetPreviewDisplay":
		t := newTweet()
		t.Text = "You're unable to view this Tweet because it's only available to the Subscribers of the account owner."
		return t
	case "TweetWithVisibilityResults":
		return ParseGraphTweet(js.Get("tweet"))
	}

	if !has(js, "legacy") && !has(js, "rest_id") {
		return newTweet()
	}

	jsCard := flattenLegacyCard(first(js, "card", "tweet_card", "legacy.tweet_card"))

	var replyID int64
	if restID := js.Get("reply_to_results.rest_id"); notNull(restID) {
		replyID = GetID(restID)
	}

	hasArticle := js.Get("article.article_results.result.title").Str != ""

	var result *types.Tweet
	if has(js, "details") {
		result = &types.Tweet{
			ID:        GetID(js.Get("rest_id")),
			Available: true,
			Text:      js.Get("details.full_text").Str,
			Time:      getTimeFromMs(js.Get("details.created_at_ms")),
			ReplyID:   GetID(js.Get("reply_to_results.rest_id")),
			IsAd:      getBool(js.Get("content_disclosure.advertising_disclosure.is_paid_promotion")),
			IsAI:      getBool(js.Get("content_disclosure.ai_generated_disclosure.has_ai_generated_media")),
			User:      emptyUser(),
			Stats: types.TweetStats{
				Replies:  getInt(js.Get("counts.reply_count")),
				Retweets: getInt(js.Get("counts.retweet_count")),
				Quotes:   getInt(js.Get("counts.quote_count")),
				Likes:    getInt(js.Get("counts.favorite_count")),
			},
		}

		parseTweetCard(result, jsCard, js.Get("url_entities"))

		parseMediaEntities(js, result)
		if result.Attribution == nil {
			parseLegacyMediaEntities(js.Get("legacy"), result)
		}

		expandTweetEntitiesV2(result, js, hasArticle)

		// Strip video source URL from text (for videos from other tweets)
		for _, m := range arr(js.Get("media_entities")) {
			if has(m, "source_status_id_str") {
				if mediaURL := m.Get("url").Str; mediaURL != "" {
					if i := strings.LastIndex(result.Text, mediaURL); i >= 0 {
						result.Text = strings.Trim(result.Text[:i], " \t\v\r\n\f")
					}
					break
				}
			}
		}
	} else {
		result = parseTweet(js.Get("legacy"), jsCard, replyID, hasArticle)
		result.ID = GetID(js.Get("rest_id"))
	}

	if artNode := js.Get("article.article_results.result"); notNull(artNode) {
		if artTitle := artNode.Get("title").Str; artTitle != "" {
			result.ArticlePreview = &types.ArticlePreview{
				Title:       artTitle,
				PreviewText: artNode.Get("preview_text").Str,
				CoverImage: getImageStr(first(artNode,
					"cover_media_results.result.media_info.original_img_url",
					"cover_media.media_info.original_img_url",
				)),
				TweetID: result.ID,
			}
		}
	}

	result.User = parseGraphUserNode(js.Get("core"))

	if len(result.Reply) == 0 {
		if replyTo := js.Get("reply_to_user_results.result.core.screen_name"); notNull(replyTo) {
			result.Reply = []string{replyTo.Str}
		}
	}

	if count := js.Get("views.count"); notNull(count) {
		n, _ := parseInt(strOr(count, "0"))
		result.Stats.Views = int(n)
	}

	if source := js.Get("source"); notNull(source) {
		result.Stats.Source = source.Str
	}

	if noteTweet := js.Get("note_tweet.note_tweet_results.result"); notNull(noteTweet) {
		expandNoteTweetEntities(result, noteTweet)
	}

	hasAiDisclosure := getBool(js.Get("content_disclosure.ai_generated_disclosure.has_ai_generated_media"))

	hasGrokPost := false
	for _, media := range arr(js.Get("legacy.entities.media")) {
		if media.Get("grok_post_id").Str != "" {
			hasGrokPost = true
			break
		}
	}

	result.IsAI = hasAiDisclosure || hasGrokPost

	parseMediaEntities(js, result)

	// Hide card if it's redundant with attribution (same video shown via embed)
	if result.Attribution != nil && result.Card != nil {
		if utils.IsTwitterURL(result.Card.URL) {
			cardPath := attributionPath(result.Card.URL)
			if cardPath != "" && cardPath == result.AttributionLink {
				result.Card.Kind = types.CardHidden
			}
		}
	}

	if reposts := js.Get("legacy.repostedStatusResults"); notNull(reposts) {
		if rt := reposts.Get("result"); notNull(rt) {
			if has(rt, "legacy") || has(rt, "rest_id") {
				result.Retweet = ParseGraphTweet(rt)
			}
		}
	}

	if quoted := js.Get("quoted_status_result.result"); notNull(quoted) {
		result.Quote = ParseGraphTweet(quoted)
	}

	if quoted := js.Get("quotedPostResults"); notNull(quoted) {
		if has(quoted, "result") {
			result.Quote = ParseGraphTweet(quoted.Get("result"))
		} else {
			q := newTweet()
			q.ID = GetID(js.Get("legacy.quoted_status_id_str"))
			result.Quote = q
		}
	}

	if result.Quote != nil && !result.Quote.Available {
		if expanded := js.Get("legacy.quoted_status_permalink.expanded").Str; expanded != "" {
			if utils.IsTwitterURL(expanded) {
				result.Quote.ExpURL = utils.LocalizeTwitterLink(expanded)
			}
			if result.Quote.Text == "" {
				if username := utils.ExtractUsername(expanded); username != "" {
					result.Quote.Text = "This post from @" + username + " is unavailable."
				}
			}
		}
	}

	for _, id := range arr(js.Get("edit_control.edit_control_initial.edit_tweet_ids")) {
		n, _ := parseInt(id.Str)
		result.History = append(result.History, n)
	}

	if birdwatch := js.Get("birdwatch_pivot"); notNull(birdwatch) {
		result.Note = parseCommunityNote(birdwatch)
		parseNoteTranslation(birdwatch.Get("note"), result)
	}

	if trans := js.Get("grok_translated_post_with_availability"); notNull(trans) {
		if boolOr(trans.Get("is_available"), true) {
			result.Translatable = true
			if data := trans.Get("data"); notNull(data) {
				if text := data.Get("translation").Str; text != "" {
					result.Translation = expandTranslation(text, data.Get("entities"))
					result.TransLang = data.Get("source_language").Str
				}
			}
		}
	}

	result.IsTranslatable = getBool(js.Get("is_translatable"))
	result.HasBirdwatch = getBool(js.Get("has_birdwatch_notes")) || notNull(js.Get("birdwatch_pivot"))

	if community := js.Get("community_results.result"); notNull(community) {
		id := strOr(community.Get("id_str"), community.Get("rest_id").Str)
		if id != "" && strings.Trim(id, "0123456789") == "" {
			result.CommunityID = id
			result.CommunityName = community.Get("name").Str
		}
	}
	return result
}

func getConvSection(js gjson.Result) string {
	details := first(js,
		"item.client_event_info.details",
		"item.clientEventInfo.details",
	)
	return first(details,
		"conversation_details.conversation_section",
		"conversationDetails.conversationSection",
	).Str

}

func parseGraphThread(js gjson.Result) (thread types.Chain, self bool) {
	checkedSection := false
	for _, t := range arr(js.Get("content.items")) {
		entryID := entryID(t)
		switch {
		case strings.Contains(entryID, "tweet-") && !strings.Contains(entryID, "promoted"):
			if !checkedSection {
				checkedSection = true
				if getConvSection(t) == "RelatedTweet" {
					thread.Related = true
				}
			}

			if tweet := getTweetResult(t, "item"); notNull(tweet) {
				thread.Content = append(thread.Content, ParseGraphTweet(tweet))

				tweetDisplayType := first(t,
					"item.content.tweet_display_type",
					"item.itemContent.tweetDisplayType",
				)
				if tweetDisplayType.Str == "SelfThread" {
					self = true
				}
			} else {
				placeholder := newTweet()
				placeholder.ID = ParseID(entryID)
				thread.Content = append(thread.Content, placeholder)
			}
		case strings.Contains(entryID, "cursor-showmore"):
			thread.Cursor = t.Get("item.content.value").Str
			thread.HasMore = true
		}
	}
	return thread, self
}

func ParseGraphTweetResult(js gjson.Result) *types.Tweet {
	if tweet := js.Get("data.tweet_result.result"); notNull(tweet) {
		return ParseGraphTweet(tweet)
	}
	return nil
}

func ParseGraphConversation(js gjson.Result, tweetID string) *types.Conversation {
	result := &types.Conversation{Replies: types.Result[types.Chain]{Beginning: true}}

	instructions := first(js,
		"data.timelineResponse.instructions",
		"data.timeline_response.instructions",
		"data.threaded_conversation_with_injections_v2.instructions",
	)

	for _, i := range arr(instructions) {
		if typeName(i) != "TimelineAddEntries" {
			continue
		}
		for _, e := range arr(i.Get("entries")) {
			entryID := entryID(e)
			switch {
			case strings.HasPrefix(entryID, "tweet-"):
				if tweetResult := getTweetResult(e, "content"); notNull(tweetResult) {
					tweet := ParseGraphTweet(tweetResult)

					if !tweet.Available {
						tweet.ID = ParseID(entryID)
					}

					if strings.HasSuffix(entryID, tweetID) {
						result.Tweet = tweet
					} else {
						result.Before.Content = append(result.Before.Content, tweet)
					}
				} else if !strings.HasSuffix(entryID, tweetID) {
					placeholder := newTweet()
					placeholder.ID = ParseID(entryID)
					result.Before.Content = append(result.Before.Content, placeholder)
				}
			case strings.HasPrefix(entryID, "conversationthread"),
				strings.HasPrefix(entryID, "tweetdetailrelatedtweets"):
				thread, self := parseGraphThread(e)
				if self {
					result.After = thread
				} else if len(thread.Content) > 0 {
					result.Replies.Content = append(result.Replies.Content, thread)
				}
			case strings.HasPrefix(entryID, "tombstone"):
				content := first(e, "content.content", "content.itemContent")
				tweet := newTweet()
				tweet.ID = ParseID(entryID)
				tweet.Text = getTombstone(content.Get("tombstoneInfo.richText"))

				if itoa(tweet.ID) == tweetID {
					result.Tweet = tweet
				} else {
					result.Before.Content = append(result.Before.Content, tweet)
				}
			case strings.HasPrefix(entryID, "cursor-bottom"):
				result.Replies.Bottom = first(e,
					"content.value",
					"content.content.value",
					"content.itemContent.value",
				).Str

			}
		}
	}
	return result
}

func ParseGraphEditHistory(js gjson.Result, tweetID string) types.EditHistory {
	var result types.EditHistory
	instructions := js.Get("data.tweet_result_by_rest_id.result.edit_history_timeline.timeline.instructions")

	for _, i := range arr(instructions) {
		if typeName(i) != "TimelineAddEntries" {
			continue
		}
		for _, e := range arr(i.Get("entries")) {
			switch entryID(e) {
			case "latestTweet":
				if item := idx(e.Get("content.items"), 0); notNull(item) {
					if tweetResult := getTweetResult(item, "item"); notNull(tweetResult) {
						result.Latest = ParseGraphTweet(tweetResult)
					}
				}
			case "staleTweets":
				for _, item := range arr(e.Get("content.items")) {
					if tweetResult := getTweetResult(item, "item"); notNull(tweetResult) {
						result.History = append(result.History, ParseGraphTweet(tweetResult))
					}
				}
			}
		}
	}
	return result
}

func extractTweetsFromModuleItems(items gjson.Result) []*types.Tweet {
	var result []*types.Tweet
	for _, item := range arr(items) {
		if tweetResult := getTweetResult(item, "item"); notNull(tweetResult) {
			tweet := ParseGraphTweet(tweetResult)
			if !tweet.Available {
				tweet.ID = ParseID(entryID(item))
			}
			result = append(result, tweet)
		}
	}
	return result
}

func extractListsFromItems(items gjson.Result) []types.ListSearchResult {
	var result []types.ListSearchResult
	for _, item := range arr(items) {
		if listJs := item.Get("item.itemContent.list"); notNull(listJs) {
			if r := parseGraphSearchList(listJs); r.List.ID != "" {
				result = append(result, r)
			}
		}
	}
	return result
}

func extractTweetsFromEntry(e gjson.Result) []*types.Tweet {
	if tweetResult := getTweetResult(e, "content"); notNull(tweetResult) {
		tweet := ParseGraphTweet(tweetResult)
		if !tweet.Available {
			tweet.ID = ParseID(entryID(e))
		}
		if context := e.Get("content.itemContent.socialContext"); tweet.Available &&
			tweet.Retweet == nil && context.Get("contextType").Str == "Community" {
			if tweet.CommunityID == "" {
				link := strings.TrimRight(context.Get("landingUrl.url").Str, "/")
				id := link[strings.LastIndex(link, "/")+1:]
				if id != "" && strings.Trim(id, "0123456789") == "" {
					tweet.CommunityID = id
				}
			}
			if tweet.CommunityID != "" && tweet.CommunityName == "" {
				tweet.CommunityName = context.Get("text").Str
			}
		}
		return []*types.Tweet{tweet}
	}
	return extractTweetsFromModuleItems(e.Get("content.items"))
}

// addSingles appends each tweet as its own timeline entry.
func addSingles(content []types.Tweets, tweets []*types.Tweet) []types.Tweets {
	for _, t := range tweets {
		content = append(content, types.Tweets{t})
	}
	return content
}

// ParseGraphTimeline distinguishes a valid empty timeline from a missing one.
func ParseGraphTimeline(js gjson.Result, after string) (types.Profile, bool) {
	instructions := first(js,
		"data.list.timeline_response.timeline.instructions",
		"data.user.result.timeline.timeline.instructions",
		"data.user_result.result.timeline_response.timeline.instructions",
	)
	result := types.Profile{
		User:        emptyUser(),
		Tweets:      types.Timeline{Beginning: after == ""},
		AccountInfo: types.AccountInfo{VerifiedType: types.VerifiedNone},
	}

	for _, i := range arr(instructions) {
		if moduleItems := i.Get("moduleItems"); notNull(moduleItems) {
			result.Tweets.Content = addSingles(result.Tweets.Content, extractTweetsFromModuleItems(moduleItems))
			continue
		}

		if entries := i.Get("entries"); notNull(entries) {
			for _, e := range arr(entries) {
				entryID := entryID(e)
				switch {
				case strings.HasPrefix(entryID, "tweet"), strings.HasPrefix(entryID, "profile-grid"):
					result.Tweets.Content = addSingles(result.Tweets.Content, extractTweetsFromEntry(e))
				case strings.Contains(entryID, "-conversation-"), strings.HasPrefix(entryID, "homeConversation"):
					thread, _ := parseGraphThread(e)
					result.Tweets.Content = append(result.Tweets.Content, thread.Content)
				case strings.HasPrefix(entryID, "cursor-bottom"):
					result.Tweets.Bottom = e.Get("content.value").Str
				}
			}
		}

		if after == "" && typeName(i) == "TimelinePinEntry" {
			if tweets := extractTweetsFromEntry(i.Get("entry")); len(tweets) > 0 {
				tweet := tweets[0]
				tweet.Pinned = true
				result.Pinned = tweet
			}
		}
	}
	return result, instructions.IsArray()
}

// ParseGraphPhotoRailFromTweets extracts up to 16 gallery photos from timeline threads.
func ParseGraphPhotoRailFromTweets(threads []types.Tweets) types.PhotoRail {
	result := types.PhotoRail{}
	for _, thread := range threads {
		for _, t := range thread {
			if photo := ExtractGalleryPhoto(t); photo.URL != "" {
				result = append(result, photo)
				if len(result) == 16 {
					return result
				}
			}
		}
	}
	return result
}

func ParseGraphRetweetersTimeline(js gjson.Result, after string) types.UsersTimeline {
	result := types.UsersTimeline{Beginning: after == ""}

	instructions := js.Get("data.retweeters_timeline.timeline.instructions")

	for _, instruction := range arr(instructions) {
		if typeName(instruction) != "TimelineAddEntries" {
			continue
		}
		for _, e := range arr(instruction.Get("entries")) {
			switch e.Get("content.entryType").Str {
			case "TimelineTimelineItem":
				if userRes := e.Get("content.itemContent.user_results.result"); notNull(userRes) {
					result.Content = append(result.Content, parseGraphUserNode(userRes))
				}
			case "TimelineTimelineCursor":
				if e.Get("content.cursorType").Str == "Bottom" {
					result.Bottom = e.Get("content.value").Str
				}
			}
		}
	}
	return result
}

func stringList(js gjson.Result) []string {
	var out []string
	for _, t := range arr(js) {
		out = append(out, t.Str)
	}
	return out
}

func parseBirdwatchNote(note gjson.Result, classification string, misleading bool) types.BirdwatchNote {
	trans := parseNoteTrans(note)
	return types.BirdwatchNote{
		ID:             note.Get("rest_id").Str,
		Text:           note.Get("data_v1.summary.text").Str,
		Helpful:        note.Get("rating_status").Str == "CurrentlyRatedHelpful",
		Misleading:     misleading,
		CreatedAt:      getTimeFromMs(note.Get("created_at")),
		AuthorAlias:    note.Get("birdwatch_profile.alias").Str,
		Classification: classification,
		MisleadingTags: stringList(note.Get("data_v1.misleading_tags")),
		HelpfulTags:    stringList(note.Get("helpful_tags")),
		DecidedBy:      note.Get("decided_by").Str,
		Translatable:   trans.translatable,
		IsTranslatable: trans.flagged,
		Translation:    trans.text,
		TransLang:      trans.lang,
	}
}

func ParseBirdwatchNotes(js gjson.Result) types.BirdwatchNotes {
	var result types.BirdwatchNotes
	tweetResult := js.Get("data.tweet_result_by_rest_id.result")
	if isNull(tweetResult) {
		return result
	}

	extractNotes := func(bucket gjson.Result, misleading bool) {
		for _, note := range arr(bucket.Get("notes")) {
			result.Notes = append(result.Notes,
				parseBirdwatchNote(note, note.Get("data_v1.classification").Str, misleading))
		}
	}

	// misleading notes first, then not-misleading, per each bucket's own order
	extractNotes(tweetResult.Get("misleading_birdwatch_notes"), true)
	extractNotes(tweetResult.Get("not_misleading_birdwatch_notes"), false)
	return result
}

func ParseBirdwatchHistory(js gjson.Result) types.BirdwatchHistory {
	var result types.BirdwatchHistory
	profile := js.Get("data.birdwatch_profile_by_alias")
	if isNull(profile) {
		return result
	}

	result.Alias = profile.Get("alias").Str
	result.Bottom = profile.Get("notes_slice.slice_info.next_cursor").Str

	for _, note := range arr(profile.Get("notes_slice.notes")) {
		tweetResult := note.Get("tweet_results.result")
		result.Notes = append(result.Notes, types.BirdwatchHistoryNote{
			ID:             note.Get("rest_id").Str,
			Text:           note.Get("data_v1.summary.text").Str,
			Helpful:        note.Get("rating_status").Str == "CurrentlyRatedHelpful",
			Classification: note.Get("data_v1.classification").Str,
			CreatedAt:      getTimeFromMs(note.Get("created_at")),
			TweetID:        GetID(tweetResult.Get("rest_id")),
			TweetUsername:  tweetResult.Get("core.user_results.result.core.screen_name").Str,
		})
	}
	return result
}

func ParseBirdwatchOneNote(js gjson.Result) types.BirdwatchSingleNote {
	var result types.BirdwatchSingleNote
	note := js.Get("data.birdwatch_note_by_rest_id")
	if isNull(note) {
		return result
	}

	classification := note.Get("data_v1.classification").Str
	result.Note = parseBirdwatchNote(note, classification,
		classification == "MisinformedOrPotentiallyMisleading")
	result.TweetID = GetID(note.Get("tweet_results.result.rest_id"))
	return result
}

func sortNewestFirst(tl *types.Timeline) {
	newest := func(thread types.Tweets) int64 {
		var n int64
		for _, t := range thread {
			n = max(n, t.ID)
		}
		return n
	}
	nimSort(tl.Content, func(a, b types.Tweets) int {
		x, y := newest(b), newest(a)
		switch {
		case x < y:
			return -1
		case x > y:
			return 1
		}
		return 0
	})
}

// parseNoteTimeline reads the tweet entries of a birdwatch timeline.
func parseNoteTimeline(instructions gjson.Result) types.Timeline {
	result := types.Timeline{Beginning: true}
	for _, i := range arr(instructions) {
		if entries := i.Get("entries"); notNull(entries) {
			for _, e := range arr(entries) {
				if strings.HasPrefix(entryID(e), "tweet") {
					for _, tweet := range extractTweetsFromEntry(e) {
						tweet.HasBirdwatch = true
						result.Content = append(result.Content, types.Tweets{tweet})
					}
				}
			}
		}
	}
	sortNewestFirst(&result)
	return result
}

func ParseBirdwatchGlobalTimeline(js gjson.Result) types.Timeline {
	return parseNoteTimeline(js.Get(
		"data.viewer.birdwatch_home_page.body.initialTimeline.timeline.timeline.instructions"))
}

// Searches can return standalone entries or a module of related items.
func parseGraphSearch[T any](js gjson.Result, after string,
	entry func(e gjson.Result, entryID string) []T, module func(items gjson.Result) []T) types.Result[T] {
	result := types.Result[T]{Beginning: after == ""}

	instructions := first(js,
		"data.search.timeline_response.timeline.instructions",
		"data.search_by_raw_query.search_timeline.timeline.instructions",
		"data.search_by_raw_query.communities_posts_search_page.timeline.instructions",
		"data.search_by_raw_query.communities_latest_posts_search_page.timeline.instructions",
	)

	for _, instruction := range arr(instructions) {
		switch typeName(instruction) {
		case "TimelineAddEntries":
			for _, e := range arr(instruction.Get("entries")) {
				entryID := entryID(e)
				result.Content = append(result.Content, entry(e, entryID)...)

				if strings.HasPrefix(entryID, "cursor-bottom") {
					result.Bottom = e.Get("content.value").Str
				}
			}
		case "TimelineAddToModule":
			if module != nil {
				result.Content = append(result.Content, module(instruction.Get("moduleItems"))...)
			}
		case "TimelineReplaceEntry":
			if strings.HasPrefix(instruction.Get("entry_id_to_replace").Str, "cursor-bottom") {
				result.Bottom = instruction.Get("entry.content.value").Str
			}
		}
	}
	return result
}

func singles(tweets []*types.Tweet) []types.Tweets { return addSingles(nil, tweets) }

func ParseGraphSearchTweets(js gjson.Result, after string) types.Timeline {
	return parseGraphSearch(js, after,
		func(e gjson.Result, entryID string) []types.Tweets {
			if strings.HasPrefix(entryID, "tweet") || strings.HasPrefix(entryID, "search-grid") {
				return singles(extractTweetsFromEntry(e))
			}
			return nil
		},
		func(items gjson.Result) []types.Tweets {
			return singles(extractTweetsFromModuleItems(items))
		})
}

func ParseGraphSearchUsers(js gjson.Result, after string) types.Result[types.User] {
	return parseGraphSearch(js, after,
		func(e gjson.Result, entryID string) []types.User {
			if strings.HasPrefix(entryID, "user") {
				if userRes := e.Get("content.itemContent"); notNull(userRes) {
					return []types.User{parseGraphUserNode(userRes)}
				}
			}
			return nil
		}, nil)
}

func ParseGraphSearchLists(js gjson.Result, after string) types.Result[types.ListSearchResult] {
	return parseGraphSearch(js, after,
		func(e gjson.Result, entryID string) []types.ListSearchResult {
			if strings.HasPrefix(entryID, "list-search") {
				return extractListsFromItems(e.Get("content.items"))
			}
			return nil
		},
		extractListsFromItems)
}

func ParseGraphCommunityTimeline(js gjson.Result, after string) types.Timeline {
	result := types.Timeline{Beginning: after == ""}

	communityResult := js.Get("data.communityResults.result")
	instructions := first(communityResult,
		"ranked_community_timeline.timeline.instructions",
		"community_media_timeline.timeline.instructions",
		"community_filtered_timeline.timeline.instructions",
	)

	for _, i := range arr(instructions) {
		if entries := i.Get("entries"); notNull(entries) {
			for _, e := range arr(entries) {
				entryID := entryID(e)
				switch {
				case strings.HasPrefix(entryID, "tweet"), strings.HasPrefix(entryID, "profile-grid"),
					strings.HasPrefix(entryID, "communities-grid"):
					result.Content = addSingles(result.Content, extractTweetsFromEntry(e))
				case strings.HasPrefix(entryID, "cursor-bottom"):
					result.Bottom = e.Get("content.value").Str
				}
			}
		}

		if after == "" && typeName(i) == "TimelinePinEntry" {
			tweets := extractTweetsFromEntry(i.Get("entry"))
			for _, tweet := range tweets {
				tweet.Pinned = true
			}
			// Nim's insert puts all pinned tweets in one entry at the top.
			if len(tweets) > 0 {
				result.Content = append([]types.Tweets{tweets}, result.Content...)
			}
		}
	}
	return result
}

func ParseGraphCommunityMembers(js gjson.Result, after string) types.Result[types.User] {
	result := types.Result[types.User]{Beginning: after == ""}

	r := js.Get("data.communityResults.result")
	slice := r.Get("moderators_slice")
	if notNull(r.Get("members_slice")) {
		slice = r.Get("members_slice")
	}
	for _, item := range arr(slice.Get("items_results")) {
		if user := parseGraphUserNode(item.Get("result")); user.Username != "" {
			result.Content = append(result.Content, user)
		}
	}

	if cursor := slice.Get("slice_info.next_cursor").Str; cursor != "" {
		result.Bottom = cursor
	}
	return result
}
