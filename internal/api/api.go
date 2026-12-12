// SPDX-License-Identifier: AGPL-3.0-only

// Package api is the client for Twitter's GraphQL and REST APIs, made with
// the account or guest sessions in internal/auth, and for FxTwitter, which
// is tried first wherever it can answer without a session.
package api

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/tidwall/gjson"
	"golang.org/x/net/html"

	"github.com/perennialtech/nitter/internal/flags"
	"github.com/perennialtech/nitter/internal/formatters"
	"github.com/perennialtech/nitter/internal/parser"
	"github.com/perennialtech/nitter/internal/prefs"
	"github.com/perennialtech/nitter/internal/query"
	"github.com/perennialtech/nitter/internal/types"
	"github.com/perennialtech/nitter/internal/utils"
)

// genParams builds the parameters of a GraphQL request.
func genParams(variables, fieldToggles, features string) []param {
	ps := []param{{"variables", variables}, {"features", features}}
	if fieldToggles != "" {
		ps = append(ps, param{"fieldToggles", fieldToggles})
	}
	return ps
}

func gqlURL(endpoint, variables, fieldToggles string) apiURL {
	return apiURL{endpoint: endpoint, params: genParams(variables, fieldToggles, gqlFeatures)}
}

func gqlReq(endpoint, variables, fieldToggles string) apiReq {
	u := gqlURL(endpoint, variables, fieldToggles)
	return apiReq{cookie: u, oauth: u}
}

// cursorParam JSON-escapes the user-supplied cursor so it cannot break out
// of the GraphQL variables object (same input-validation class as the #1411
// media SSRF).
func cursorParam(after string) string {
	if after == "" {
		return ""
	}
	return `"cursor":` + quote(after) + ","
}

func userArticlesURL(id, cursor string) apiReq {
	return gqlReq(graphUserArticles, format(userArticlesVars, id, cursor), userTweetsFieldToggles)
}

func userRepostsURL(id, cursor string) apiReq {
	return gqlReq(graphUserReposts, format(userRepostsVars, id, cursor), userTweetsFieldToggles)
}

func restReq(endpoint string) apiReq {
	u := apiURL{endpoint: endpoint}
	return apiReq{cookie: u, oauth: u}
}

var handlePattern = regexp.MustCompile("^[a-zA-Z0-9_]{1,15}$")

// FxTwitter can serve timelines by ID even when its handle lookup fails.
// X embeds two profile records in the public page. Only the full record
// carries the display name. Read the JSON strings without executing scripts.
func publicProfile(ctx context.Context, handle string) (types.User, error) {
	if !handlePattern.MatchString(handle) {
		return types.User{}, nil
	}
	resp, err := doRequest(ctx, http.MethodGet, "https://x.com/"+handle, http.Header{"User-Agent": {"Nitter"}}, "", apiTimeout)
	if err != nil {
		return types.User{}, err
	}
	if resp.status == http.StatusNotFound {
		return types.User{}, nil
	}
	if resp.status != http.StatusOK {
		return types.User{}, types.ErrUnavailable
	}
	z := html.NewTokenizer(strings.NewReader(resp.body))
	const prefix = `value:"{\"data\":{\"user_result_by_screen_name\":`
	for {
		switch z.Next() {
		case html.ErrorToken:
			return types.User{}, types.ErrUnavailable
		case html.StartTagToken:
			name, _ := z.TagName()
			if string(name) != "script" || z.Next() != html.TextToken {
				continue
			}
			script := string(z.Text())
			for {
				i := strings.Index(script, prefix)
				if i < 0 {
					break
				}
				value := gjson.Parse(script[i+len("value:"):])
				script = script[i+len(prefix):]
				if value.Type != gjson.String {
					continue
				}
				js := gjson.Parse(value.Str)
				u := parser.ParseGraphUser(js)
				if u.Suspended {
					return u, nil
				}
				if u.ID != "" && isDigits(u.ID) && u.Fullname != "" && strings.EqualFold(u.Username, handle) {
					return u, nil
				}
			}
		}
	}
}

// GraphUser fetches a profile by username.
func GraphUser(ctx context.Context, username string) (types.User, error) {
	if username == "" {
		return types.User{}, nil
	}
	u, err := fxUser(ctx, username)
	if !fxFailed(err) {
		return u, err
	}
	return publicProfile(ctx, username)
}

func isDigits(s string) bool {
	for _, c := range []byte(s) {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// GraphUserByID fetches a profile by user ID.
func GraphUserByID(ctx context.Context, id string) (types.User, error) {
	if id == "" || !isDigits(id) {
		return types.User{}, nil
	}
	u, err := fxUser(ctx, "id:"+id)
	if !fxFailed(err) {
		return u, err
	}
	// FxTwitter can still resolve the author of a numeric timeline when
	// the profile request itself returns a spurious 404.
	tl, err := fxUserTimeline(ctx, id, "statuses", 20, "", param{"with_replies", "true"})
	if err != nil {
		return types.User{}, err
	}
	for _, thread := range tl.Content {
		if t := thread[0]; t.Retweet == nil && handlePattern.MatchString(t.User.Username) {
			return t.User, nil
		}
	}
	return types.User{}, types.ErrUnavailable
}

// AboutAccount supplements the profile with FxTwitter's account metadata.
func AboutAccount(ctx context.Context, u types.User) (types.AccountInfo, error) {
	info := types.AccountInfo{Username: u.Username, Fullname: u.Fullname, UserPic: u.UserPic,
		JoinDate: u.JoinDate, VerifiedType: u.VerifiedType, Suspended: u.Suspended}
	if u.ID == "" || u.Suspended {
		return info, nil
	}
	js, err := fxGet(ctx, "profile/about", "profile/id:"+u.ID+"/about", nil, false)
	if err != nil {
		return info, err
	}
	a := js.Get("about_account")
	info.BasedIn = getStr(a.Get("based_in"))
	info.Source = getStr(a.Get("source"))
	info.UsernameChanges = getInt(a.Get("username_changes.count"))
	info.LastUsernameChange = parser.GetTime(a.Get("username_changes.last_changed_at"))
	return info, nil
}

// BroadcastInfo fetches a live broadcast.
func BroadcastInfo(ctx context.Context, id string) (types.Broadcast, error) {
	if id == "" {
		return types.Broadcast{}, nil
	}
	req := gqlReq(graphBroadcast, obj{{"id", id}}.String(), "")
	req.preferActive = true
	js, err := fetch(ctx, req)
	if err != nil {
		return types.Broadcast{}, err
	}
	return parser.ParseBroadcastInfo(js), nil
}

func fetchBroadcastPlaylist(ctx context.Context, mediaKey string) (string, error) {
	if mediaKey == "" {
		return "", nil
	}
	u := apiURL{endpoint: restBroadcastsShow, params: []param{{"ids", mediaKey}}}
	js, err := fetch(ctx, apiReq{cookie: u, oauth: u, preferActive: true})
	if err != nil {
		return "", err
	}
	bc := js.Get("broadcasts").Map()[mediaKey]
	if playlist := getStr(bc.Get("playlist_url")); playlist != "" {
		return playlist, nil
	}
	return getStr(bc.Get("hls_url")), nil
}

// BroadcastStream fetches the playback URL of a broadcast or space's media
// key, falling back to the broadcasts/show playlist endpoint if needed.
func BroadcastStream(ctx context.Context, mediaKey string) (string, error) {
	if mediaKey == "" {
		return "", nil
	}
	u := apiURL{endpoint: restLiveStream + mediaKey, params: []param{{"client", "web"}}}
	js, err := fetch(ctx, apiReq{cookie: u, oauth: u, preferActive: true})
	if err == nil {
		for _, path := range []string{
			"source.noRedirectPlaybackUrl",
			"source.location",
			"source.hls_url",
			"source.hlsUrl",
			"source.playbackUrl",
		} {
			if stream := getStr(js.Get(path)); stream != "" {
				return stream, nil
			}
		}
	}
	playlist, perr := fetchBroadcastPlaylist(ctx, mediaKey)
	if perr == nil && playlist != "" {
		return playlist, nil
	}
	if err != nil {
		return "", err
	}
	return "", perr
}

// AudioSpace fetches a space.
func AudioSpace(ctx context.Context, id string) (types.AudioSpace, error) {
	if id == "" {
		return types.AudioSpace{}, nil
	}
	variables := obj{
		{"id", id},
		{"isMetatagsQuery", false},
		{"withReplays", true},
		{"withListeners", true},
	}.String()
	js, err := fetch(ctx, gqlReq(graphAudioSpace, variables, ""))
	if err != nil {
		return types.AudioSpace{}, err
	}
	return parser.ParseAudioSpace(js), nil
}

// GraphUserTweets keeps the web tabs separate while RSS includes reposts
// and the replies feed includes ordinary posts.
func GraphUserTweets(ctx context.Context, id string, kind types.TimelineKind, after string,
	rss bool) (types.Profile, error) {
	if id == "" {
		return types.Profile{}, nil
	}
	var req apiReq
	switch kind {
	case types.TimelineArticles:
		tl, err := fxUserTimeline(ctx, id, "articles", 20, after)
		if !fxFailed(err) {
			return types.Profile{Tweets: tl}, err
		}
		req = userArticlesURL(id, cursorParam(after))
	case types.TimelineMedia:
		tl, err := fxUserTimeline(ctx, id, "media", 100, after)
		return types.Profile{Tweets: tl}, err
	default:
		// The replies-inclusive feed also works when the default feed is down.
		tl, err := fxUserTimeline(ctx, id, "statuses", 20, after, param{"with_replies", "true"})
		if fxFailed(err) && kind == types.TimelineTweets && after == "" {
			tl, err = fxUserTimeline(ctx, id, "statuses", 20, "")
		}
		if err == nil {
			tl.Content = slices.DeleteFunc(tl.Content, func(thread types.Tweets) bool {
				t := thread[0]
				switch kind {
				case types.TimelineReplies:
					return !rss && !flags.GuestAuth && (t.Retweet != nil || t.ReplyID == 0)
				case types.TimelineReposts:
					return t.Retweet == nil
				default:
					return t.ReplyID != 0 || (!rss && t.Retweet != nil)
				}
			})
			if kind != types.TimelineReposts || len(tl.Content) > 0 || after != "" {
				return types.Profile{Tweets: tl}, nil
			}
		} else if kind != types.TimelineReposts || ctx.Err() != nil || after != "" {
			return types.Profile{}, err
		}
		req = userRepostsURL(id, cursorParam(after))
	}
	var profile types.Profile
	_, err := fetchValidated(ctx, req, func(js gjson.Result) error {
		var err error
		profile, err = parseProfileTimeline(js, after)
		return err
	})
	if err != nil {
		return types.Profile{}, err
	}
	return profile, nil
}

func parseProfileTimeline(js gjson.Result, after string) (types.Profile, error) {
	user := js.Get("data.user.result")
	if !notNull(user) {
		user = js.Get("data.user_result.result")
	}
	protected := getBool(user.Get("privacy.protected")) || getBool(user.Get("legacy.protected")) ||
		getStr(user.Get("reason")) == "Protected" || getStr(user.Get("unavailable_reason")) == "Protected"

	errs := items(js.Get("errors"))
	if js.IsArray() {
		errs = items(js)
	}
	for _, e := range errs {
		code := types.ErrorCode(e.Get("code").Int())
		switch {
		case code == types.ErrProtectedUser:
			protected = true
		case code == types.ErrNull || !containsAny(errorsToSkip, code):
			return types.Profile{}, types.ErrRateLimited
		}
	}
	if protected {
		return types.Profile{
			User:   types.User{Protected: true},
			Tweets: types.Timeline{Beginning: after == ""},
		}, nil
	}
	if !parser.HasGraphTimelineInstructions(js) {
		return types.Profile{}, types.ErrRateLimited
	}
	return parser.ParseGraphTimeline(js, after), nil
}

// GraphCommunity fetches a community.
func GraphCommunity(ctx context.Context, id string) (types.Community, error) {
	if id == "" {
		return types.Community{}, nil
	}
	js, err := fetch(ctx, gqlReq(graphCommunity, obj{{"communityId", id}}.String(), ""))
	if err != nil {
		return types.Community{}, err
	}
	return parser.ParseGraphCommunity(js), nil
}

func communityTimeline(ctx context.Context, req apiReq, after string) (types.Timeline, error) {
	js, err := fetch(ctx, req)
	if err != nil {
		return types.Timeline{}, err
	}
	return parser.ParseGraphCommunityTimeline(js, after), nil
}

// GraphCommunityTweets fetches a page of a community's posts, ranked by
// rankingMode.
func GraphCommunityTweets(ctx context.Context, id, rankingMode, after string) (types.Timeline, error) {
	if id == "" {
		return types.Timeline{}, nil
	}
	vars := format(communityTweetsVars, id, cursorParam(after), rankingMode)
	return communityTimeline(ctx, gqlReq(graphCommunityTweets, vars, ""), after)
}

// GraphCommunityMedia fetches a page of a community's media posts.
func GraphCommunityMedia(ctx context.Context, id, after string) (types.Timeline, error) {
	if id == "" {
		return types.Timeline{}, nil
	}
	vars := format(communityMediaVars, id, cursorParam(after))
	return communityTimeline(ctx, gqlReq(graphCommunityMedia, vars, ""), after)
}

// communitySliceReq is a community member request, which takes no features.
func communitySliceReq(endpoint, variables string) apiReq {
	u := apiURL{endpoint: endpoint, params: []param{{"variables", variables}}}
	return apiReq{cookie: u, oauth: u}
}

func communityMembers(ctx context.Context, endpoint, id, after string) (types.Result[types.User], error) {
	cursor := "null"
	if after != "" {
		cursor = quote(after)
	}
	js, err := fetch(ctx, communitySliceReq(endpoint, format(communityMembersVars, id, cursor)))
	if err != nil {
		return types.Result[types.User]{}, err
	}
	return parser.ParseGraphCommunityMembers(js, after), nil
}

// GraphCommunityMembers fetches a page of a community's members.
func GraphCommunityMembers(ctx context.Context, id, after string) (types.Result[types.User], error) {
	if id == "" {
		return types.Result[types.User]{}, nil
	}
	return communityMembers(ctx, graphCommunityMembers, id, after)
}

// GraphCommunityModerators fetches a community's moderators.
func GraphCommunityModerators(ctx context.Context, id string) (types.Result[types.User], error) {
	if id == "" {
		return types.Result[types.User]{}, nil
	}
	return communityMembers(ctx, graphCommunityModerators, id, "")
}

// GraphCommunityHashtags fetches a page of a community's posts with hashtag.
func GraphCommunityHashtags(ctx context.Context, id, hashtag, after string) (types.Timeline, error) {
	if id == "" || hashtag == "" {
		return types.Timeline{}, nil
	}
	safeTag := strings.NewReplacer(`"`, "", `\`, "").Replace(hashtag)
	vars := format(communityHashtagsVars, id, cursorParam(after), safeTag)
	return communityTimeline(ctx, gqlReq(graphCommunityHashtags, vars, ""), after)
}

// GraphListTweets fetches a page of a list's timeline.
func GraphListTweets(ctx context.Context, id, after string) (types.Timeline, error) {
	if id == "" {
		return types.Timeline{}, nil
	}
	js, err := fetch(ctx, gqlReq(graphListTweets, format(restIdVars, id, cursorParam(after), "20"), ""))
	if err != nil {
		return types.Timeline{}, err
	}
	return parser.ParseGraphTimeline(js, after).Tweets, nil
}

// GraphListBySlug fetches the list slug owned by the user name.
func GraphListBySlug(ctx context.Context, name, slug string) (types.List, error) {
	vars := obj{{"screenName", name}, {"listSlug", slug}}.String()
	js, err := fetch(ctx, gqlReq(graphListBySlug, vars, ""))
	if err != nil {
		return types.List{}, err
	}
	return parser.ParseGraphList(js), nil
}

// GraphList fetches a list by ID.
func GraphList(ctx context.Context, id string) (types.List, error) {
	js, err := fetch(ctx, gqlReq(graphListById, obj{{"listId", id}}.String(), ""))
	if err != nil {
		return types.List{}, err
	}
	return parser.ParseGraphList(js), nil
}

// GraphListMembers fetches a page of a list's members.
func GraphListMembers(ctx context.Context, list types.List, after string) (types.Result[types.User], error) {
	if list.ID == "" {
		return types.Result[types.User]{}, nil
	}
	vars := obj{
		{"listId", list.ID},
		{"withBirdwatchPivots", false},
		{"withDownvotePerspective", false},
		{"withReactionsMetadata", false},
		{"withReactionsPerspective", false},
	}
	if after != "" {
		vars = vars.with("cursor", after)
	}
	js, err := fetchRawJSON(ctx, gqlReq(graphListMembers, vars.String(), ""))
	if err != nil {
		return types.Result[types.User]{}, err
	}
	return parser.ParseGraphListMembers(js, after), nil
}

// GraphFollowers fetches a page of a user's followers.
func GraphFollowers(ctx context.Context, userID, after string) (types.Result[types.User], error) {
	return fxConnections(ctx, userID, types.QueryFollowers, 20, after)
}

// GraphFollowing fetches a page of the users a user follows.
func GraphFollowing(ctx context.Context, userID, after string) (types.Result[types.User], error) {
	return fxConnections(ctx, userID, types.QueryFollowing, 20, after)
}

// TweetByRestID fetches a single post for embeds and thread fallbacks.
func TweetByRestID(ctx context.Context, id string) (*types.Tweet, error) {
	if id == "" || !isDigits(id) {
		return nil, nil
	}
	js, err := fxGet(ctx, "status", "status/"+id, nil, false)
	if err == nil {
		if tweet := parseFxTweet(js.Get("status")); tweet.ID != 0 {
			return tweet, nil
		}
	} else if !fxFailed(err) {
		return nil, err
	}
	js, err = fetch(ctx, gqlReq(graphTweetResult, obj{{"rest_id", id}}.String(), ""))
	if err != nil {
		return nil, err
	}
	return parser.ParseGraphTweetResult(js), nil
}

func conversation(ctx context.Context, id, after string, mode types.RankingMode) (*types.Conversation, error) {
	if id == "" || !isDigits(id) {
		return nil, nil
	}
	conv, err := fxConversation(ctx, id, mode, after)
	if !fxFailed(err) {
		return conv, err
	}
	if after != "" {
		return nil, err
	}
	t, err := TweetByRestID(ctx, id)
	if err != nil || t == nil {
		return nil, err
	}
	return &types.Conversation{Tweet: t, Replies: types.Result[types.Chain]{Beginning: true}}, nil
}

// Replies fetches the page of replies to tweet id after the cursor.
func Replies(ctx context.Context, id, after string, mode types.RankingMode) (types.Result[types.Chain], error) {
	conv, err := conversation(ctx, id, after, mode)
	if err != nil {
		return types.Result[types.Chain]{}, err
	}
	var replies types.Result[types.Chain]
	if conv != nil {
		replies = conv.Replies
	}
	replies.Beginning = after == ""
	return replies, nil
}

// Tweet fetches a tweet's conversation; with a cursor, its replies are the
// page after it.
func Tweet(ctx context.Context, id, after string, mode types.RankingMode) (*types.Conversation, error) {
	conv, err := conversation(ctx, id, "", mode)
	if err != nil || conv == nil || after == "" {
		return conv, err
	}
	if conv.Replies, err = Replies(ctx, id, after, mode); err != nil {
		return nil, err
	}
	return conv, nil
}

// GraphEditHistory fetches a tweet's edits.
func GraphEditHistory(ctx context.Context, id string) (types.EditHistory, error) {
	if id == "" {
		return types.EditHistory{}, nil
	}
	js, err := fetch(ctx, gqlReq(graphTweetEditHistory, format(tweetEditHistoryVars, id), ""))
	if err != nil {
		return types.EditHistory{}, err
	}
	return parser.ParseGraphEditHistory(js, id), nil
}

// GraphRetweeters fetches a page of the users who reposted a tweet.
func GraphRetweeters(ctx context.Context, id, after string) (types.UsersTimeline, error) {
	if id == "" {
		return types.UsersTimeline{}, nil
	}
	res, err := fxReposters(ctx, id, 20, after)
	if !fxFailed(err) {
		return res, err
	}
	js, err := fetch(ctx, gqlReq(graphRetweeters, format(reactorsVars, id, cursorParam(after)), ""))
	if err != nil {
		return types.UsersTimeline{}, err
	}
	return parser.ParseGraphRetweetersTimeline(js, after), nil
}

// GraphBirdwatchNotes fetches the community notes on a tweet.
func GraphBirdwatchNotes(ctx context.Context, id string) (types.BirdwatchNotes, error) {
	if id == "" {
		return types.BirdwatchNotes{}, nil
	}
	js, err := fetch(ctx, gqlReq(graphBirdwatchNotes, format(birdwatchNotesVars, id), ""))
	if err != nil {
		return types.BirdwatchNotes{}, err
	}
	return parser.ParseBirdwatchNotes(js), nil
}

// GraphBirdwatchHistory fetches a page of the notes by a contributor alias.
func GraphBirdwatchHistory(ctx context.Context, alias, after string) (types.BirdwatchHistory, error) {
	if alias == "" {
		return types.BirdwatchHistory{}, nil
	}
	vars := obj{{"count", 10}, {"alias", alias}}
	if after != "" {
		vars = vars.with("cursor", after)
	}
	js, err := fetch(ctx, gqlReq(graphBirdwatchContributorNotes, vars.String(), ""))
	if err != nil {
		return types.BirdwatchHistory{}, err
	}
	return parser.ParseBirdwatchHistory(js), nil
}

// GraphBirdwatchOneNote fetches a community note.
func GraphBirdwatchOneNote(ctx context.Context, noteID string) (types.BirdwatchSingleNote, error) {
	if noteID == "" {
		return types.BirdwatchSingleNote{}, nil
	}
	js, err := fetch(ctx, gqlReq(graphBirdwatchOneNote, format(birdwatchOneNoteVars, noteID), ""))
	if err != nil {
		return types.BirdwatchSingleNote{}, err
	}
	return parser.ParseBirdwatchOneNote(js), nil
}

// GraphBirdwatchGlobalTimeline fetches the posts with recent community notes.
func GraphBirdwatchGlobalTimeline(ctx context.Context) (types.Timeline, error) {
	js, err := fetch(ctx, gqlReq(graphBirdwatchGlobalTimeline, birdwatchGlobalTimelineVars, ""))
	if err != nil {
		return types.Timeline{}, err
	}
	return parser.ParseBirdwatchGlobalTimeline(js), nil
}

// GraphTweetSearch fetches a page of tweets matching q. A cursor of the form
// "maxid:<id>" pages back from that tweet instead.
func GraphTweetSearch(ctx context.Context, q types.Query, after string) (types.Timeline, error) {
	// workaround for #1372
	maxID := ""
	if rest, ok := strings.CutPrefix(after, "maxid:"); ok {
		maxID = utils.ValidateNumber(rest)
	}

	rawQuery := query.Param(q, maxID)
	if rawQuery == "" || rawQuery == query.EmptyQuery {
		return types.Timeline{Query: q, Beginning: true}, nil
	}

	var product string
	switch {
	case q.Kind == types.QueryTop:
		product = "Top"
	// profile media feeds (RSS, multi-user timelines) must stay chronological
	case q.Kind == types.QueryMedia && !q.ProfileMedia && query.MediaLinkTerm(q) == "":
		product = "Media"
	default:
		product = "Latest"
	}

	cursor := ""
	if maxID == "" {
		cursor = after
	}

	var result types.Timeline
	fromFx := false
	// https://docs.fxembed.com/api/twitter/operations/2search/ caps q at 512
	if len(rawQuery) <= 512 {
		tl, err := fxSearch(ctx, rawQuery, strings.ToLower(product), 20, cursor)
		if !fxFailed(err) {
			if err != nil {
				return types.Timeline{}, err
			}
			result, fromFx = tl, true
		}
	}

	if !fromFx {
		if len(q.FromUser) > 0 || len(query.ParseFromUsers(q.Text, 1)) > 0 {
			// Let the timeline cache apply from: queries to real profile posts.
			return types.Timeline{}, types.ErrUnavailable
		}
		endpoint := graphCommunityLatest
		if product == "Top" {
			endpoint = graphCommunityTop
		}
		text := strings.Join(strings.Fields(strings.ReplaceAll(rawQuery, "include:nativeretweets", "")), " ")
		js, err := communitySearch(ctx, endpoint, "rawQuery", text, cursor)
		if err != nil {
			return types.Timeline{}, err
		}
		result = parser.ParseGraphSearchTweets(js, after)
		result.CommunityOnly = true
	}
	result.Query = q

	// when no more items are available the API just returns the last page in
	// full. this detects that and clears the page instead.
	prefix := min(64, len(after), len(result.Bottom))
	if prefix > 0 && maxID == "" && after[:prefix] == result.Bottom[:prefix] {
		result.Content = nil
	}
	return result, nil
}

// GraphUserSearch fetches a page of users matching q.Text.
func GraphUserSearch(ctx context.Context, q types.Query, after string) (types.Result[types.User], error) {
	if n := len(q.Text); n >= 1 && n <= 512 {
		res, err := fxUserSearch(ctx, q.Text, 20, after)
		if !fxFailed(err) {
			res.Query = q
			return res, err
		}
	}
	if q.Text == "" {
		return types.Result[types.User]{Query: q, Beginning: true}, nil
	}
	res := types.Result[types.User]{Query: q, Beginning: after == ""}
	handle := strings.TrimPrefix(strings.TrimSpace(q.Text), "@")
	if after != "" || !handlePattern.MatchString(handle) {
		return res, types.ErrUnavailable
	}
	u, err := GraphUser(ctx, handle)
	if err == nil && u.ID != "" {
		res.Content = []types.User{u}
	}
	return res, err
}

// PhotoRail fetches the recent photos shown on a profile.
func PhotoRail(ctx context.Context, id string) (types.PhotoRail, error) {
	if id == "" {
		return nil, nil
	}
	media, err := fxUserTimeline(ctx, id, "media", 16, "")
	if err != nil {
		return nil, err
	}
	return parser.ParseGraphPhotoRailFromTweets(media.Content), nil
}

// GraphArticle fetches the rich text and media attached to a post.
func GraphArticle(ctx context.Context, id string) (*types.Article, error) {
	if id == "" || !isDigits(id) {
		return nil, nil
	}
	js, err := fxGet(ctx, "status", "status/"+id, nil, false)
	if err != nil {
		return nil, err
	}
	raw := js.Get("status")
	t := parseFxTweet(raw)
	return parser.ParseFxArticle(raw.Get("article"), t), nil
}

// noRedirectClient shares httpClient's connections but returns redirects
// instead of following them.
func noRedirectClient() *http.Client {
	c := *httpClient
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &c
}

// Resolve returns where a short link such as t.co redirects to, rewritten
// for p, or "" if it doesn't redirect.
func Resolve(ctx context.Context, link string, p *prefs.Prefs) (string, error) {
	reqCtx, cancel := context.WithTimeout(ctx, apiTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodHead, link, nil)
	if err != nil {
		return "", err
	}
	resp, err := noRedirectClient().Do(req)
	if err != nil {
		return "", requestError(ctx, reqCtx, err)
	}
	resp.Body.Close()
	location := resp.Header.Get("Location")
	if location == "" {
		return "", nil
	}
	return formatters.ReplaceURLs(location, p, ""), nil
}
