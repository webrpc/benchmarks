// Package restapi holds the hand-written JSON types for the plain-REST contender.
// Field names match the webrpc JSON so all contenders speak the same shape.
package restapi

import "time"

type User struct {
	ID              string    `json:"id"`
	Username        string    `json:"username"`
	Name            string    `json:"name"`
	Description     string    `json:"description"`
	ProfileImageURL string    `json:"profileImageUrl"`
	Verified        bool      `json:"verified"`
	FollowersCount  int64     `json:"followersCount"`
	FollowingCount  int64     `json:"followingCount"`
	CreatedAt       time.Time `json:"createdAt"`
}

type Metrics struct {
	RetweetCount    int64 `json:"retweetCount"`
	ReplyCount      int64 `json:"replyCount"`
	LikeCount       int64 `json:"likeCount"`
	QuoteCount      int64 `json:"quoteCount"`
	ImpressionCount int64 `json:"impressionCount"`
}

type Entities struct {
	Hashtags []string `json:"hashtags"`
	Mentions []string `json:"mentions"`
	URLs     []string `json:"urls"`
}

type Tweet struct {
	ID        string    `json:"id"`
	Text      string    `json:"text"`
	Lang      string    `json:"lang"`
	CreatedAt time.Time `json:"createdAt"`
	Author    *User     `json:"author"`
	Metrics   *Metrics  `json:"metrics"`
	Entities  *Entities `json:"entities"`
	MediaURLs []string  `json:"mediaUrls"`
	ReplyToID *string   `json:"replyToId,omitempty"`
}

type TimelineRequest struct {
	UserID         string   `json:"userId"`
	Cursor         string   `json:"cursor"`
	Limit          int32    `json:"limit"`
	ExcludeReplies bool     `json:"excludeReplies"`
	SeenIDs        []string `json:"seenIds"`
}

type TimelineResponse struct {
	Tweets     []*Tweet `json:"tweets"`
	NextCursor string   `json:"nextCursor"`
}
