package fixture

import (
	"github.com/webrpc/benchmarks/gen/webrpcjsonv2"
	"github.com/webrpc/benchmarks/internal/restapi"
)

// WebrpcJSONV2Request maps the fixture request to the generated webrpc type.
func WebrpcJSONV2Request() *webrpcjsonv2.TimelineRequest {
	r := Request()
	return &webrpcjsonv2.TimelineRequest{
		UserId: r.UserID, Cursor: r.Cursor, Limit: r.Limit,
		ExcludeReplies: r.ExcludeReplies, SeenIds: r.SeenIDs,
	}
}

// WebrpcJSONV2Response maps the fixture response to the generated webrpc return values.
func WebrpcJSONV2Response() ([]*webrpcjsonv2.Tweet, string) {
	r := Response()
	out := make([]*webrpcjsonv2.Tweet, len(r.Tweets))
	for i, t := range r.Tweets {
		out[i] = webrpcjsonv2Tweet(t)
	}
	return out, r.NextCursor
}

func webrpcjsonv2Tweet(t *restapi.Tweet) *webrpcjsonv2.Tweet {
	a, m, e := t.Author, t.Metrics, t.Entities
	return &webrpcjsonv2.Tweet{
		Id: t.ID, Text: t.Text, Lang: t.Lang, CreatedAt: t.CreatedAt,
		Author: &webrpcjsonv2.User{
			Id: a.ID, Username: a.Username, Name: a.Name, Description: a.Description,
			ProfileImageUrl: a.ProfileImageURL, Verified: a.Verified,
			FollowersCount: a.FollowersCount, FollowingCount: a.FollowingCount, CreatedAt: a.CreatedAt,
		},
		Metrics: &webrpcjsonv2.Metrics{
			RetweetCount: m.RetweetCount, ReplyCount: m.ReplyCount, LikeCount: m.LikeCount,
			QuoteCount: m.QuoteCount, ImpressionCount: m.ImpressionCount,
		},
		Entities:  &webrpcjsonv2.Entities{Hashtags: e.Hashtags, Mentions: e.Mentions, Urls: e.URLs},
		MediaUrls: t.MediaURLs,
		ReplyToId: t.ReplyToID,
	}
}
