// Package fixture builds the one seeded, neutral payload every contender serves.
package fixture

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"sync"
	"time"

	"github.com/webrpc/benchmarks/internal/restapi"
)

const (
	NumSeenIDs = 50
	NumTweets  = 20
)

var words = strings.Fields(`the a of to and in is for on with new just about today people really time world
	great still launch build data team open source code ship fast release first look update thread
	thoughts people using working better latest small tools simple make week project talk community
	free read more watch live join story notes design cloud system latency network service client
	server bench result faster slower hard easy real day night week year morning`)

var (
	once sync.Once
	req  *restapi.TimelineRequest
	resp *restapi.TimelineResponse
)

func build() {
	r := rand.New(rand.NewPCG(0x7765627270630001, 0x62656e63686d6b01))
	base := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)

	id := func() string { return fmt.Sprintf("%d", 1_800_000_000_000_000_000+r.Int64N(100_000_000_000_000_000)) }
	sentence := func(n int) string {
		w := make([]string, n)
		for i := range w {
			w[i] = words[r.IntN(len(words))]
		}
		return strings.Join(w, " ")
	}
	handle := func() string { return words[r.IntN(len(words))] + words[r.IntN(len(words))] + fmt.Sprint(r.IntN(1000)) }

	req = &restapi.TimelineRequest{
		UserID:         id(),
		Cursor:         "c_" + id(),
		Limit:          NumTweets,
		ExcludeReplies: false,
		SeenIDs:        make([]string, NumSeenIDs),
	}
	for i := range req.SeenIDs {
		req.SeenIDs[i] = id()
	}

	resp = &restapi.TimelineResponse{NextCursor: "c_" + id()}
	for i := 0; i < NumTweets; i++ {
		h := handle()
		author := &restapi.User{
			ID:              id(),
			Username:        h,
			Name:            strings.ToUpper(words[r.IntN(len(words))][:1]) + sentence(1) + " " + sentence(1),
			Description:     sentence(3),
			ProfileImageURL: "https://img.example.com/p/" + h + "/a.jpg",
			Verified:        r.IntN(4) == 0,
			FollowersCount:  r.Int64N(5_000_000),
			FollowingCount:  r.Int64N(5_000),
			CreatedAt:       base.AddDate(-r.IntN(12), -r.IntN(12), -r.IntN(28)),
		}
		t := &restapi.Tweet{
			ID:        id(),
			Text:      sentence(3),
			Lang:      "en",
			CreatedAt: base.Add(-time.Duration(i) * 7 * time.Minute),
			Author:    author,
			Metrics: &restapi.Metrics{
				RetweetCount:    r.Int64N(10_000),
				ReplyCount:      r.Int64N(2_000),
				LikeCount:       r.Int64N(100_000),
				QuoteCount:      r.Int64N(1_000),
				ImpressionCount: r.Int64N(10_000_000),
			},
			Entities: &restapi.Entities{
				Hashtags: []string{sentence(1), sentence(1)},
				Mentions: []string{handle()},
				URLs:     []string{"https://t.example.com/" + fmt.Sprintf("%x", r.Uint64())},
			},
			MediaURLs: []string{
				"https://media.example.com/img/" + fmt.Sprintf("%x", r.Uint64()) + ".jpg",
			},
		}
		if i%4 == 1 {
			rt := id()
			t.ReplyToID = &rt
		}
		resp.Tweets = append(resp.Tweets, t)
	}
}

// Request returns the shared, read-only request payload.
func Request() *restapi.TimelineRequest { once.Do(build); return req }

// Response returns the shared, read-only response payload.
func Response() *restapi.TimelineResponse { once.Do(build); return resp }
