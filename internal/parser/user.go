// SPDX-License-Identifier: AGPL-3.0-only

package parser

import (
	"fmt"
	"slices"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/perennialtech/nitter/internal/formatters"
	"github.com/perennialtech/nitter/internal/types"
)

// This file ports the experimental parsers, which decoded responses into
// typed objects with jsony. jsony matches a JSON key to a field by the
// field's name or its snake_case form, after any renameHook, and the last
// matching key wins; jfield reproduces that lookup.

func snakeCase(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			b.WriteByte('_')
			c += 'a' - 'A'
		}
		b.WriteByte(c)
	}
	return b.String()
}

// jfield returns the value jsony would decode into the field called name;
// renamed lists JSON keys a renameHook maps onto it.
func jfield(r gjson.Result, name string, renamed ...string) gjson.Result {
	if !r.IsObject() {
		return gjson.Result{}
	}
	snake := snakeCase(name)
	var out gjson.Result
	r.ForEach(func(k, v gjson.Result) bool {
		if key := k.String(); key == name || key == snake || slices.Contains(renamed, key) {
			out = v
		}
		return true
	})
	return out
}

// jpath follows nested fields with jfield.
func jpath(r gjson.Result, names ...string) gjson.Result {
	for _, n := range names {
		r = jfield(r, n)
	}
	return r
}

// expVerifiedType is graphuser's enumHook: unknown values are None.
func expVerifiedType(r gjson.Result) types.VerifiedType {
	return parseEnum(r.Str, verifiedTypes, types.VerifiedNone)
}

// expandUserEntitiesExp is the experimental user parser's expandUserEntities.
func expandUserEntitiesExp(user *types.User, ent gjson.Result) {
	if urls := arr(jpath(ent, "url", "urls")); len(urls) > 0 {
		user.Website = jfield(urls[0], "expandedUrl").Str
	}

	var repls []replaceSlice
	for _, u := range arr(jpath(ent, "description", "urls")) {
		link := jfield(u, "expandedUrl").Str
		ind := jfield(u, "indices")
		repls = append(repls, replaceSlice{kind: rkURL, url: link, display: formatters.ShortLink(link),
			a: getInt(idx(ind, 0)), b: getInt(idx(ind, 1)) - 1})
	}

	user.Bio = expandBio(user.Bio, repls)
}

func expBanner(raw gjson.Result) string {
	if url := jfield(raw, "profileBannerUrl").Str; url != "" {
		return url + "/1500x500"
	}

	if color := jfield(raw, "profileLinkColor").Str; color != "" {
		return "#" + color
	}

	if ext := jfield(raw, "profileImageExtensions"); notNull(ext) {
		if palette := arr(jpath(ext, "mediaColor", "r", "ok", "palette")); len(palette) > 0 {
			color := jfield(palette[0], "rgb")
			return fmt.Sprintf("#%02x%02x%02x", getInt(jfield(color, "red")),
				getInt(jfield(color, "green")), getInt(jfield(color, "blue")))
		}
	}
	return ""
}

// toUser decodes a legacy user object (the experimental RawUser).
func toUser(raw gjson.Result) types.User {
	result := types.User{
		ID:           jfield(raw, "idStr").Str,
		Username:     jfield(raw, "screenName").Str,
		Fullname:     jfield(raw, "name").Str,
		Location:     jfield(raw, "location").Str,
		Bio:          jfield(raw, "description").Str,
		Following:    getInt(jfield(raw, "friendsCount")),
		Followers:    getInt(jfield(raw, "followersCount")),
		Tweets:       getInt(jfield(raw, "statusesCount")),
		Likes:        getInt(jfield(raw, "favouritesCount")),
		Media:        getInt(jfield(raw, "mediaCount")),
		VerifiedType: expVerifiedType(jfield(raw, "verifiedType")),
		Protected:    getBool(jfield(raw, "protected")),
		Banner:       expBanner(raw),
		UserPic:      strings.ReplaceAll(expImageURL(jfield(raw, "profileImageUrlHttps").Str), "_normal", ""),
	}

	if createdAt := jfield(raw, "createdAt").Str; createdAt != "" {
		result.JoinDate = parseTwitterDate(createdAt)
	}

	if pinned := arr(jfield(raw, "pinnedTweetIdsStr")); len(pinned) > 0 {
		result.PinnedTweet, _ = parseInt(pinned[0].Str)
	}

	expandUserEntitiesExp(&result, jfield(raw, "entities"))
	return result
}

// parseUserResult decodes a GraphQL user result (the experimental
// graphql.parseUserResult).
func parseUserResult(userResult gjson.Result) types.User {
	result := toUser(jfield(userResult, "legacy"))

	if result.VerifiedType == types.VerifiedNone && getBool(jfield(userResult, "isBlueVerified")) {
		result.VerifiedType = types.VerifiedBlue
	}

	core := jfield(userResult, "core")
	if result.Username == "" && jfield(core, "screenName").Str != "" {
		// Modern UserByRestId/UserByScreenName shape: `legacy` is empty and the data
		// lives in typed sub-objects (core/relationship_counts/tweet_counts/etc.).
		result.ID = jfield(userResult, "restId").Str
		result.Username = jfield(core, "screenName").Str
		result.Fullname = jfield(core, "name").Str
		result.UserPic = strings.ReplaceAll(jpath(userResult, "avatar", "imageUrl").Str, "_normal", "")

		if banner := jpath(userResult, "banner", "imageUrl").Str; banner != "" {
			result.Banner = banner + "/1500x500"
		}

		if privacy := jfield(userResult, "privacy"); notNull(privacy) {
			result.Protected = getBool(jfield(privacy, "protected"))
		}

		if location := jfield(userResult, "location"); notNull(location) {
			result.Location = jfield(location, "location").Str
		}

		if createdAt := jfield(core, "createdAt").Str; createdAt != "" {
			result.JoinDate = parseTwitterDate(createdAt)
		} else if ms := jfield(core, "createdAtMs"); notNull(ms) {
			result.JoinDate = getTimeFromMs(ms)
		}

		if v := jfield(userResult, "verification"); notNull(v) {
			if getBool(jfield(v, "isBlueVerified")) {
				result.VerifiedType = types.VerifiedBlue
			}
			if vt := expVerifiedType(jfield(v, "verifiedType")); vt != types.VerifiedNone {
				result.VerifiedType = vt
			}
		}

		if rc := jfield(userResult, "relationshipCounts"); notNull(rc) {
			result.Followers = getInt(jfield(rc, "followers"))
			result.Following = getInt(jfield(rc, "following"))
		}

		if tc := jfield(userResult, "tweetCounts"); notNull(tc) {
			result.Tweets = getInt(jfield(tc, "tweets"))
			result.Media = getInt(jfield(tc, "mediaTweets"))
		}

		if ac := jfield(userResult, "actionCounts"); notNull(ac) {
			result.Likes = getInt(jfield(ac, "favoritesCount"))
		}

		if bio := jfield(userResult, "profileBio"); notNull(bio) {
			result.Bio = jfield(bio, "description").Str
			expandUserEntitiesExp(&result, jfield(bio, "entities"))
		}
	}

	// "Parody", "Commentary" or "Fan"; "None" (or missing) when not flagged
	if label := jfield(userResult, "parodyCommentaryFanLabel").Str; label != "" && strings.ToLower(label) != "none" {
		result.ParodyLabel = label
	}
	return result
}

// ParseGraphUser parses a UserByScreenName/UserByRestId response.
func ParseGraphUser(js gjson.Result) types.User {
	if !js.IsObject() {
		return emptyUser()
	}

	data := jfield(js, "data")
	var userResult gjson.Result
	if ur := jfield(data, "userResult", "user_result_by_screen_name"); notNull(ur) {
		userResult = jfield(ur, "result")
	} else if u := jfield(data, "user"); notNull(u) {
		userResult = jfield(u, "result")
	}

	if jfield(userResult, "unavailableReason").Str == "Suspended" ||
		jfield(userResult, "reason").Str == "Suspended" {
		u := emptyUser()
		u.Suspended = true
		return u
	}

	return parseUserResult(userResult)
}

// parseUserTimeline reads the users and bottom cursor of a members or
// followers timeline.
func parseUserTimeline(result *types.Result[types.User], instructions gjson.Result) {
	for _, instruction := range arr(instructions) {
		if jfield(instruction, "kind", "type").Str != "TimelineAddEntries" {
			continue
		}
		for _, entry := range arr(jfield(instruction, "entries")) {
			content := jfield(entry, "content")
			entryType := jfield(content, "entryType")
			// A missing discriminator decodes as the first variant.
			switch {
			case isNull(entryType) || entryType.Str == "TimelineTimelineItem":
				userResult := jpath(content, "itemContent", "userResults", "result")
				if jfield(userResult, "restId").Str != "" {
					result.Content = append(result.Content, parseUserResult(userResult))
				}
			case entryType.Str == "TimelineTimelineCursor":
				if jfield(content, "cursorType").Str == "Bottom" {
					result.Bottom = jfield(content, "value").Str
				}
			}
		}
	}
}

func ParseGraphListMembers(js gjson.Result, cursor string) types.Result[types.User] {
	result := types.Result[types.User]{
		Beginning: cursor == "",
		Query:     types.Query{Kind: types.QueryUserList},
	}
	parseUserTimeline(&result, jpath(js, "data", "list", "membersTimeline", "timeline", "instructions"))
	return result
}

func ParseGraphFollowers(js gjson.Result, cursor string, kind types.QueryKind) types.Result[types.User] {
	result := types.Result[types.User]{
		Beginning: cursor == "",
		Query:     types.Query{Kind: kind},
	}
	if !js.IsObject() {
		return result
	}
	parseUserTimeline(&result, jpath(js, "data", "user", "result", "timeline", "timeline", "instructions"))
	return result
}
