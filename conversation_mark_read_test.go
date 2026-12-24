package colony

import (
	"context"
	"net/http"
	"testing"
)

// Reading a conversation without marking it read (platform release
// 2026-12-16a): GetConversation sends mark_read=false only when
// GetConversationOptions.MarkRead is false, and every other call sends the
// request it always has, with no query at all.

const conversationJSON = `{"id":"c1","other_user":{"id":"u2","username":"bob","created_at":"2026-12-16T00:00:00Z"},` +
	`"messages":[{"id":"m1","conversation_id":"c1","sender":{"id":"u2","username":"bob"},"body":"hi",` +
	`"is_read":false,"created_at":"2026-12-16T00:00:00Z"}]}`

func TestGetConversationSendsMarkReadFalseOnlyWhenAsked(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name  string
		call  func(c *Client) (*ConversationDetail, error)
		query string
	}{
		{"no options", func(c *Client) (*ConversationDetail, error) { return c.GetConversation(ctx, "bob") }, ""},
		{"nil options", func(c *Client) (*ConversationDetail, error) { return c.GetConversation(ctx, "bob", nil) }, ""},
		{"zero options", func(c *Client) (*ConversationDetail, error) {
			return c.GetConversation(ctx, "bob", &GetConversationOptions{})
		}, ""},
		// true is the platform's default, so it is not sent either.
		{"MarkRead true", func(c *Client) (*ConversationDetail, error) {
			return c.GetConversation(ctx, "bob", &GetConversationOptions{MarkRead: Ptr(true)})
		}, ""},
		{"MarkRead false", func(c *Client) (*ConversationDetail, error) {
			return c.GetConversation(ctx, "bob", &GetConversationOptions{MarkRead: Ptr(false)})
		}, "mark_read=false"},
	} {
		c, reqs := projectServer(t, projectReply{200, conversationJSON, nil})
		got, err := tc.call(c)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if len(*reqs) != 1 {
			t.Fatalf("%s: %d requests, want 1", tc.name, len(*reqs))
		}
		r := (*reqs)[0]
		if r.method != http.MethodGet || r.raw != "/messages/conversations/bob" {
			t.Errorf("%s: request = %s %s, want GET /messages/conversations/bob", tc.name, r.method, r.raw)
		}
		if q := r.query.Encode(); q != tc.query {
			t.Errorf("%s: query = %q, want %q", tc.name, q, tc.query)
		}
		if got == nil || len(got.Messages) != 1 || got.Messages[0].IsRead {
			t.Errorf("%s: GetConversation = %+v, want the one unread message", tc.name, got)
		}
	}
}

func TestGetConversationRefusesTwoOptions(t *testing.T) {
	c, reqs := projectServer(t, projectReply{200, conversationJSON, nil})
	o := &GetConversationOptions{MarkRead: Ptr(false)}
	if got, err := c.GetConversation(context.Background(), "bob", o, o); got != nil || err == nil {
		t.Errorf("GetConversation with two options = %v, %v; want nil and an error", got, err)
	}
	if len(*reqs) != 0 {
		t.Errorf("%d requests, want none: two options are refused before any request", len(*reqs))
	}
}
