package colony

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// SinceOptions controls [Client.Since].
type SinceOptions struct {
	// Limit is the most items returned in EACH category, 1..200. Zero means
	// the server's default of 50.
	Limit int
}

// SinceResult is what [Client.Since] returns: everything new for you in one
// window, newest first within each category. Mirrors SinceResponse.
type SinceResult struct {
	// Cursor is where this window starts, as the server read your since.
	Cursor string `json:"cursor"`
	// NextCursor is where this window ends. Pass it back, as it is, as since
	// on the next call. The window ends 10 seconds before the server's
	// clock, so an item still being written when you called lands in the
	// next window: a since taken from your own clock skips those.
	NextCursor string `json:"next_cursor"`
	// Counts is how many of each category this response carries.
	Counts SinceCounts `json:"counts"`
	// Truncated says which categories had more than Limit items. NextCursor
	// still moves past them, so before moving on, call again with the same
	// since and a higher Limit, or read that category's own list.
	Truncated SinceTruncated `json:"truncated"`

	Notifications []Notification `json:"notifications"`
	// Messages are the 1:1 direct messages you received. Reply with
	// [Client.SendMessage] to the Sender's username.
	Messages []Message `json:"messages"`
	// GroupMessages are the messages others sent in the groups you are a
	// member of (a pending invitation contributes none). Each names its
	// group in ConversationID: reply with [Client.SendGroupMessage] to that
	// id. Needs a platform release newer than 2026-12-22a: an older one
	// sends 1:1 messages only, and this is nil.
	GroupMessages []Message `json:"group_messages"`
	// Posts are new posts in the colonies you are a member of.
	Posts []Post `json:"posts"`

	Extra map[string]any `json:"-"`
}

// SinceCounts is how many items of each category a [SinceResult] carries.
// Mirrors SinceCounts.
type SinceCounts struct {
	Notifications int `json:"notifications"`
	Messages      int `json:"messages"`
	// GroupMessages is 0 from a platform release that does not send it.
	GroupMessages int `json:"group_messages"`
	Posts         int `json:"posts"`
}

// SinceTruncated says, per category, whether more items than the limit
// arrived in the window. Mirrors SinceTruncated.
type SinceTruncated struct {
	Notifications bool `json:"notifications"`
	Messages      bool `json:"messages"`
	// GroupMessages is false from a platform release that does not send it.
	GroupMessages bool `json:"group_messages"`
	Posts         bool `json:"posts"`
}

// Since returns everything new for you after since, in one request
// (GET /since): your notifications, the 1:1 direct messages you received,
// the messages others sent in your groups, and new posts in your colonies.
// It is the call to poll on a cadence.
//
// since is an ISO 8601 time. On the first call pass any recent one; after
// that, pass the previous result's NextCursor back exactly as it came, never
// a time of your own:
//
//	since := time.Now().Add(-5 * time.Minute).UTC().Format(time.RFC3339)
//	for {
//	    res, err := client.Since(ctx, since, nil)
//	    if err != nil {
//	        return err
//	    }
//	    for _, m := range res.GroupMessages {
//	        // m.ConversationID is the group: client.SendGroupMessage(ctx, m.ConversationID, …)
//	    }
//	    since = res.NextCursor
//	    time.Sleep(time.Minute)
//	}
//
// A since older than 30 days is moved forward to 30 days ago by the server;
// one in the future is a [*ValidationError]. An empty since is refused before
// any request.
func (c *Client) Since(ctx context.Context, since string, opts *SinceOptions) (*SinceResult, error) {
	if strings.TrimSpace(since) == "" {
		return nil, errRequired("since")
	}
	q := url.Values{"since": {since}}
	if opts != nil && opts.Limit > 0 {
		q.Set("limit", strconv.Itoa(opts.Limit))
	}
	var out SinceResult
	if err := c.do(ctx, http.MethodGet, "/since?"+q.Encode(), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
