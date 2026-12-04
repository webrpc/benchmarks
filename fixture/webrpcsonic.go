package fixture

import (
	"github.com/webrpc/benchmarks/gen/webrpcsonic"
	"github.com/webrpc/benchmarks/internal/restapi"
)

// WebrpcSonicRequest maps the fixture request to the generated webrpc type.
func WebrpcSonicRequest() *webrpcsonic.TimelineRequest {
	r := Request()
	return &webrpcsonic.TimelineRequest{
		UserId: r.UserID, Cursor: r.Cursor, Limit: r.Limit,
		ExcludeReplies: r.ExcludeReplies, SeenIds: r.SeenIDs,
	}
}

// WebrpcSonicResponse maps the fixture response to the generated webrpc return values.
func WebrpcSonicResponse() ([]*webrpcsonic.Tweet, string) {
	r := Response()
	out := make([]*webrpcsonic.Tweet, len(r.Tweets))
	for i, t := range r.Tweets {
		out[i] = webrpcsonicTweet(t)
	}
	return out, r.NextCursor
}

func webrpcsonicTweet(t *restapi.Tweet) *webrpcsonic.Tweet {
	a, m, e := t.Author, t.Metrics, t.Entities
	return &webrpcsonic.Tweet{
		Id: t.ID, Text: t.Text, Lang: t.Lang, CreatedAt: t.CreatedAt,
		Author: &webrpcsonic.User{
			Id: a.ID, Username: a.Username, Name: a.Name, Description: a.Description,
			ProfileImageUrl: a.ProfileImageURL, Verified: a.Verified,
			FollowersCount: a.FollowersCount, FollowingCount: a.FollowingCount, CreatedAt: a.CreatedAt,
		},
		Metrics: &webrpcsonic.Metrics{
			RetweetCount: m.RetweetCount, ReplyCount: m.ReplyCount, LikeCount: m.LikeCount,
			QuoteCount: m.QuoteCount, ImpressionCount: m.ImpressionCount,
		},
		Entities:  &webrpcsonic.Entities{Hashtags: e.Hashtags, Mentions: e.Mentions, Urls: e.URLs},
		MediaUrls: t.MediaURLs,
		ReplyToId: t.ReplyToID,
	}
}
