package fixture

import (
	"github.com/webrpc/benchmarks/gen/webrpcjsonv1"
	"github.com/webrpc/benchmarks/internal/restapi"
)

// WebrpcJSONV1Request maps the fixture request to the generated webrpc type.
func WebrpcJSONV1Request() *webrpcjsonv1.TimelineRequest {
	r := Request()
	return &webrpcjsonv1.TimelineRequest{
		UserId: r.UserID, Cursor: r.Cursor, Limit: r.Limit,
		ExcludeReplies: r.ExcludeReplies, SeenIds: r.SeenIDs,
	}
}

// WebrpcJSONV1Response maps the fixture response to the generated webrpc return values.
func WebrpcJSONV1Response() ([]*webrpcjsonv1.Tweet, string) {
	r := Response()
	out := make([]*webrpcjsonv1.Tweet, len(r.Tweets))
	for i, t := range r.Tweets {
		out[i] = webrpcjsonv1Tweet(t)
	}
	return out, r.NextCursor
}

func webrpcjsonv1Tweet(t *restapi.Tweet) *webrpcjsonv1.Tweet {
	a, m, e := t.Author, t.Metrics, t.Entities
	return &webrpcjsonv1.Tweet{
		Id: t.ID, Text: t.Text, Lang: t.Lang, CreatedAt: t.CreatedAt,
		Author: &webrpcjsonv1.User{
			Id: a.ID, Username: a.Username, Name: a.Name, Description: a.Description,
			ProfileImageUrl: a.ProfileImageURL, Verified: a.Verified,
			FollowersCount: a.FollowersCount, FollowingCount: a.FollowingCount, CreatedAt: a.CreatedAt,
		},
		Metrics: &webrpcjsonv1.Metrics{
			RetweetCount: m.RetweetCount, ReplyCount: m.ReplyCount, LikeCount: m.LikeCount,
			QuoteCount: m.QuoteCount, ImpressionCount: m.ImpressionCount,
		},
		Entities:  &webrpcjsonv1.Entities{Hashtags: e.Hashtags, Mentions: e.Mentions, Urls: e.URLs},
		MediaUrls: t.MediaURLs,
		ReplyToId: t.ReplyToID,
	}
}
