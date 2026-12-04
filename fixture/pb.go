package fixture

import (
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/webrpc/benchmarks/gen/pb"
)

// PBRequest maps the fixture request to the protobuf type.
func PBRequest() *pb.TimelineRequest {
	r := Request()
	return &pb.TimelineRequest{
		UserId: r.UserID, Cursor: r.Cursor, Limit: r.Limit,
		ExcludeReplies: r.ExcludeReplies, SeenIds: r.SeenIDs,
	}
}

// PBResponse maps the fixture response to the protobuf type.
func PBResponse() *pb.TimelineResponse {
	r := Response()
	out := &pb.TimelineResponse{NextCursor: r.NextCursor, Tweets: make([]*pb.Tweet, len(r.Tweets))}
	for i, t := range r.Tweets {
		a, m, e := t.Author, t.Metrics, t.Entities
		out.Tweets[i] = &pb.Tweet{
			Id: t.ID, Text: t.Text, Lang: t.Lang, CreatedAt: timestamppb.New(t.CreatedAt),
			Author: &pb.User{
				Id: a.ID, Username: a.Username, Name: a.Name, Description: a.Description,
				ProfileImageUrl: a.ProfileImageURL, Verified: a.Verified,
				FollowersCount: a.FollowersCount, FollowingCount: a.FollowingCount,
				CreatedAt: timestamppb.New(a.CreatedAt),
			},
			Metrics: &pb.Metrics{
				RetweetCount: m.RetweetCount, ReplyCount: m.ReplyCount, LikeCount: m.LikeCount,
				QuoteCount: m.QuoteCount, ImpressionCount: m.ImpressionCount,
			},
			Entities:  &pb.Entities{Hashtags: e.Hashtags, Mentions: e.Mentions, Urls: e.URLs},
			MediaUrls: t.MediaURLs,
			ReplyToId: t.ReplyToID,
		}
	}
	return out
}
