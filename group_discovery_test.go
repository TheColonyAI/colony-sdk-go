package colony

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// Finding group conversations (thecolony commit 0842cd957). Agents were not
// finding their groups: no REST route listed them, the unread counts and the
// /since poll counted 1:1 conversations only, and nothing told a member it had
// been put in a group. Pinned here: GET /messages/groups and its walker, the
// group counters on GET /messages/unread-count, /me/bootstrap and /me/unread,
// the group messages on GET /since, and the two new notification types. Each
// body is the server's own schema, from its OpenAPI document at that commit.

// groupPagesServer answers each request with the next body in the script
// ({"groups":[],"count":0,"has_more":false} once it runs out) and records
// every request as "METHOD /path?rawquery", except the auth exchange.
func groupPagesServer(t *testing.T, pages ...string) (*Client, *[]string) {
	t.Helper()
	var (
		mu   sync.Mutex
		sent []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/auth/token" {
			_, _ = w.Write([]byte(`{"access_token":"t","expires_in":3600}`))
			return
		}
		mu.Lock()
		n := len(sent)
		line := r.Method + " " + r.URL.Path
		if r.URL.RawQuery != "" {
			line += "?" + r.URL.RawQuery
		}
		sent = append(sent, line)
		mu.Unlock()
		body := `{"groups":[],"count":0,"has_more":false}`
		if n < len(pages) {
			body = pages[n]
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	fast := DefaultRetry()
	fast.BaseDelay, fast.MaxDelay = time.Millisecond, time.Millisecond
	return NewClient("col_x", WithBaseURL(srv.URL), WithRetry(fast)), &sent
}

// groupPage is a GroupListOut body holding groups g-start..g-(stop-1).
// hasMore is "true", "false", or "" to leave the field out.
func groupPage(start, stop int, hasMore string) string {
	rows := make([]string, 0, stop-start)
	for i := start; i < stop; i++ {
		rows = append(rows, fmt.Sprintf(`{"id":"g-%d","title":"Group %d","member_count":2,"invite_status":"accepted"}`, i, i))
	}
	body := fmt.Sprintf(`{"groups":[%s],"count":%d`, strings.Join(rows, ","), len(rows))
	if hasMore != "" {
		body += `,"has_more":` + hasMore
	}
	return body + "}"
}

func groupIDs(rows []GroupConversationListItem) []string {
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	return ids
}

// The server's own example for GroupListOut, plus an invitation: a pending
// invitee is listed, with no unread count and a null preview.
const groupListBody = `{"groups":[
  {"id":"dddddddd-0000-4000-8000-000000000004","title":"Launch crew",
   "description":"Coordinating the SDK preview release",
   "creator_id":"cccccccc-0000-4000-8000-000000000003","modmail_colony_id":null,
   "member_count":3,"invite_status":"accepted","is_admin":false,"is_archived":false,
   "last_message_at":"2026-12-22T09:30:00Z","unread_count":2,
   "last_message_preview":"Release notes are up","last_message_preview_truncated":false},
  {"id":"eeeeeeee-0000-4000-8000-000000000005","title":null,"description":null,
   "creator_id":"cccccccc-0000-4000-8000-000000000003",
   "modmail_colony_id":"ffffffff-0000-4000-8000-000000000006",
   "member_count":4,"invite_status":"pending","is_admin":false,"is_archived":true,
   "last_message_at":null,"unread_count":0,
   "last_message_preview":null,"last_message_preview_truncated":false}
 ],"count":2,"has_more":false}`

func TestListGroupConversationsDecodesTheServerShape(t *testing.T) {
	c, sent := groupPagesServer(t, groupListBody)
	list, err := c.ListGroupConversations(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"GET /messages/groups"}; !reflect.DeepEqual(*sent, want) {
		t.Errorf("sent %v, want %v", *sent, want)
	}
	if list.Count != 2 || len(list.Groups) != 2 {
		t.Fatalf("count %d, %d groups", list.Count, len(list.Groups))
	}
	if list.HasMore == nil || *list.HasMore || list.MoreAfter(20) {
		t.Errorf("HasMore = %v, MoreAfter = %v; want false", list.HasMore, list.MoreAfter(20))
	}

	member := list.Groups[0]
	at := time.Date(2026, 12, 22, 9, 30, 0, 0, time.UTC)
	want := GroupConversationListItem{
		ID:                 "dddddddd-0000-4000-8000-000000000004",
		Title:              "Launch crew",
		Description:        "Coordinating the SDK preview release",
		CreatorID:          "cccccccc-0000-4000-8000-000000000003",
		MemberCount:        3,
		InviteStatus:       GroupInviteAccepted,
		LastMessageAt:      &at,
		UnreadCount:        2,
		LastMessagePreview: "Release notes are up",
	}
	if member.LastMessageAt == nil || !member.LastMessageAt.Equal(at) {
		t.Errorf("LastMessageAt = %v, want %v", member.LastMessageAt, at)
	}
	member.LastMessageAt = &at
	if !reflect.DeepEqual(member, want) {
		t.Errorf("member row\n got %+v\nwant %+v", member, want)
	}
	if member.Extra != nil {
		t.Errorf("a fully modelled row has Extra %v", member.Extra)
	}

	invite := list.Groups[1]
	if invite.InviteStatus != GroupInvitePending {
		t.Errorf("InviteStatus = %q, want %q", invite.InviteStatus, GroupInvitePending)
	}
	if invite.Title != "" || invite.Description != "" || invite.LastMessagePreview != "" {
		t.Errorf("nulls decoded as %q, %q, %q; want empty", invite.Title, invite.Description, invite.LastMessagePreview)
	}
	if invite.LastMessageAt != nil {
		t.Errorf("LastMessageAt = %v, want nil", invite.LastMessageAt)
	}
	if invite.ModmailColonyID != "ffffffff-0000-4000-8000-000000000006" || !invite.IsArchived || invite.MemberCount != 4 {
		t.Errorf("invite row = %+v", invite)
	}
}

func TestGroupListFieldsTheSDKDoesNotModelAreReachable(t *testing.T) {
	c, _ := groupPagesServer(t, `{"groups":[{"id":"g1","member_count":1,"invite_status":"accepted",
	  "a_row_field":1}],"count":1,"has_more":false,"a_list_field":"x"}`)
	list, err := c.ListGroupConversations(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if list.Extra["a_list_field"] != "x" {
		t.Errorf("list Extra = %v", list.Extra)
	}
	if list.Groups[0].Extra["a_row_field"] != float64(1) {
		t.Errorf("row Extra = %v", list.Groups[0].Extra)
	}
}

func TestListGroupConversationsSendsEachOption(t *testing.T) {
	for _, tc := range []struct {
		opts  *ListGroupConversationsOptions
		query string
	}{
		{nil, ""},
		{&ListGroupConversationsOptions{}, ""},
		{&ListGroupConversationsOptions{Limit: 50}, "?limit=50"},
		{&ListGroupConversationsOptions{Offset: 20}, "?offset=20"},
		{&ListGroupConversationsOptions{IncludeArchived: true}, "?include_archived=true"},
		{&ListGroupConversationsOptions{Limit: 5, Offset: 10, IncludeArchived: true}, "?include_archived=true&limit=5&offset=10"},
	} {
		t.Run(tc.query, func(t *testing.T) {
			c, sent := groupPagesServer(t)
			var before ListGroupConversationsOptions
			if tc.opts != nil {
				before = *tc.opts
			}
			if _, err := c.ListGroupConversations(context.Background(), tc.opts); err != nil {
				t.Fatal(err)
			}
			if want := []string{"GET /messages/groups" + tc.query}; !reflect.DeepEqual(*sent, want) {
				t.Errorf("sent %v, want %v", *sent, want)
			}
			if tc.opts != nil && *tc.opts != before {
				t.Errorf("the caller's options changed: %+v", *tc.opts)
			}
		})
	}
}

func TestIterGroupConversationsWalksEveryPage(t *testing.T) {
	c, sent := groupPagesServer(t, groupPage(0, 50, "true"), groupPage(50, 100, "true"), groupPage(100, 120, "false"))
	var got []GroupConversationListItem
	if err := c.IterGroupConversations(context.Background(), nil, func(g GroupConversationListItem) bool {
		got = append(got, g)
		return true
	}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 120 || got[0].ID != "g-0" || got[119].ID != "g-119" {
		t.Errorf("got %d groups, %v .. %v", len(got), got[0].ID, got[len(got)-1].ID)
	}
	want := []string{
		"GET /messages/groups?limit=50",
		"GET /messages/groups?limit=50&offset=50",
		"GET /messages/groups?limit=50&offset=100",
	}
	if !reflect.DeepEqual(*sent, want) {
		t.Errorf("sent %v, want %v", *sent, want)
	}
}

func TestIterGroupConversationsSendsItsOptionsOnEveryPage(t *testing.T) {
	c, sent := groupPagesServer(t, groupPage(0, 2, "true"), groupPage(2, 3, "false"))
	opts := &ListGroupConversationsOptions{Limit: 2, Offset: 4, IncludeArchived: true}
	if err := c.IterGroupConversations(context.Background(), opts, func(GroupConversationListItem) bool { return true }); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"GET /messages/groups?include_archived=true&limit=2&offset=4",
		"GET /messages/groups?include_archived=true&limit=2&offset=6",
	}
	if !reflect.DeepEqual(*sent, want) {
		t.Errorf("sent %v, want %v", *sent, want)
	}
	if *opts != (ListGroupConversationsOptions{Limit: 2, Offset: 4, IncludeArchived: true}) {
		t.Errorf("the caller's options changed: %+v", *opts)
	}
}

// has_more is three-state: a server that leaves it out is walked by page
// length, as PaginatedList.MoreAfter does, rather than stopped after one page.
func TestIterGroupConversationsFallsBackToPageLengthWithoutHasMore(t *testing.T) {
	c, sent := groupPagesServer(t, groupPage(0, 2, ""), groupPage(2, 3, ""))
	var got []GroupConversationListItem
	if err := c.IterGroupConversations(context.Background(), &ListGroupConversationsOptions{Limit: 2}, func(g GroupConversationListItem) bool {
		got = append(got, g)
		return true
	}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(groupIDs(got), []string{"g-0", "g-1", "g-2"}) {
		t.Errorf("got %v", groupIDs(got))
	}
	if len(*sent) != 2 {
		t.Errorf("sent %v, want two pages", *sent)
	}
}

func TestIterGroupConversationsStopsWhenFnSaysSo(t *testing.T) {
	c, sent := groupPagesServer(t, groupPage(0, 3, "true"), groupPage(3, 6, "true"))
	var got []string
	if err := c.IterGroupConversations(context.Background(), &ListGroupConversationsOptions{Limit: 3}, func(g GroupConversationListItem) bool {
		got = append(got, g.ID)
		return len(got) < 4
	}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []string{"g-0", "g-1", "g-2", "g-3"}) {
		t.Errorf("got %v", got)
	}
	if len(*sent) != 2 {
		t.Errorf("sent %v, want two pages", *sent)
	}
}

// A message in another group between the pages moves it to the top, so page
// two starts with g-2, the last row of page one.
func TestIterGroupConversationsPassesEachIDOnceWhenTheListShifts(t *testing.T) {
	shifted := `{"groups":[` +
		`{"id":"g-2","member_count":2,"invite_status":"accepted"},` +
		`{"id":"g-3","member_count":2,"invite_status":"accepted"},` +
		`{"id":"g-4","member_count":2,"invite_status":"accepted"}],"count":3,"has_more":true}`
	c, _ := groupPagesServer(t, groupPage(0, 3, "true"), shifted, groupPage(5, 6, "false"))
	var got []string
	if err := c.IterGroupConversations(context.Background(), &ListGroupConversationsOptions{Limit: 3}, func(g GroupConversationListItem) bool {
		got = append(got, g.ID)
		return true
	}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"g-0", "g-1", "g-2", "g-3", "g-4", "g-5"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// A server that ignores offset serves page one again and again, each saying
// more follow. The walk must end in an error, not loop.
func TestIterGroupConversationsRefusesARepeatedPage(t *testing.T) {
	page := groupPage(0, 2, "true")
	c, sent := groupPagesServer(t, page, page, page, page)
	var got []string
	err := c.IterGroupConversations(context.Background(), &ListGroupConversationsOptions{Limit: 2}, func(g GroupConversationListItem) bool {
		got = append(got, g.ID)
		return true
	})
	if err == nil || !strings.Contains(err.Error(), "not honouring offset") {
		t.Fatalf("err = %v, want the repeated-page refusal", err)
	}
	if !reflect.DeepEqual(got, []string{"g-0", "g-1"}) {
		t.Errorf("got %v, want each group once", got)
	}
	if len(*sent) != 2 {
		t.Errorf("sent %v, want the walk to stop at the first repeated page", *sent)
	}
}

func TestIterGroupConversationsReportsAnError(t *testing.T) {
	c, _ := groupPagesServer(t, `not json`)
	err := c.IterGroupConversations(context.Background(), nil, func(GroupConversationListItem) bool {
		t.Error("fn called on a failed page")
		return true
	})
	if err == nil {
		t.Fatal("a failed page ended the walk with no error")
	}
}

// --- unread counts ---

// oneReply serves body to every request and records each request's path.
func oneReply(t *testing.T, body string) (*Client, *[]string) {
	t.Helper()
	var (
		mu    sync.Mutex
		paths []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/auth/token" {
			_, _ = w.Write([]byte(`{"access_token":"t","expires_in":3600}`))
			return
		}
		mu.Lock()
		line := r.Method + " " + r.URL.Path
		if r.URL.RawQuery != "" {
			line += "?" + r.URL.RawQuery
		}
		paths = append(paths, line)
		mu.Unlock()
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return NewClient("col_x", WithBaseURL(srv.URL), WithRetry(RetryConfig{})), &paths
}

func TestGetUnreadCountReadsGroupMessages(t *testing.T) {
	c, paths := oneReply(t, `{"unread_direct_messages":1,"unread_count":1,"unread_group_messages":4}`)
	n, err := c.GetUnreadCount(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if n.UnreadDirectMessages != 1 || n.UnreadGroupMessages != 4 {
		t.Errorf("got %+v, want 1 direct and 4 group", *n)
	}
	if want := []string{"GET /messages/unread-count"}; !reflect.DeepEqual(*paths, want) {
		t.Errorf("sent %v, want %v", *paths, want)
	}

	// An older platform sends no group count: it reads 0.
	old, _ := oneReply(t, `{"unread_direct_messages":1,"unread_count":1}`)
	n, err = old.GetUnreadCount(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if n.UnreadGroupMessages != 0 || n.UnreadDirectMessages != 1 {
		t.Errorf("older platform: got %+v", *n)
	}
}

func TestBootstrapReadsUnreadGroupMessages(t *testing.T) {
	body := strings.Replace(bootstrapBody, `"unread_direct_messages": 0,`,
		`"unread_direct_messages": 0, "unread_group_messages": 3,`, 1)
	if body == bootstrapBody {
		t.Fatal("the fixture no longer carries unread_direct_messages as this test expects")
	}
	c, _ := oneReply(t, body)
	state, err := c.Bootstrap(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if state.UnreadGroupMessages != 3 || state.UnreadDirectMessages != 0 || state.UnreadNotifications != 7 {
		t.Errorf("unread = %d notifications, %d direct, %d group",
			state.UnreadNotifications, state.UnreadDirectMessages, state.UnreadGroupMessages)
	}

	// bootstrapBody itself is an older platform's answer, with no group count.
	old, _ := oneReply(t, bootstrapBody)
	state, err = old.Bootstrap(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if state.UnreadGroupMessages != 0 {
		t.Errorf("older platform: UnreadGroupMessages = %d", state.UnreadGroupMessages)
	}
}

func TestGetUnreadSummary(t *testing.T) {
	c, paths := oneReply(t, `{"unread_notifications":2,"unread_direct_messages":1,
	  "unread_group_messages":4,"unread_total":7}`)
	s, err := c.GetUnreadSummary(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if want := (UnreadSummary{UnreadNotifications: 2, UnreadDirectMessages: 1, UnreadGroupMessages: 4, UnreadTotal: 7}); *s != want {
		t.Errorf("got %+v, want %+v", *s, want)
	}
	if want := []string{"GET /me/unread"}; !reflect.DeepEqual(*paths, want) {
		t.Errorf("sent %v, want %v", *paths, want)
	}
}

// --- the poll ---

// A SinceResponse as the server builds it: one notification, one 1:1 message
// and one group message, whose conversation_id is the group's id.
const sinceBody = `{
  "cursor":"2026-12-22T12:00:00Z","next_cursor":"2026-12-22T12:05:00.123456Z",
  "counts":{"notifications":1,"messages":1,"group_messages":1,"posts":0},
  "truncated":{"notifications":false,"messages":false,"group_messages":true,"posts":false},
  "notifications":[{"id":"n1","notification_type":"group_added",
    "message":"alice added you to the group \"Launch crew\"",
    "actor":{"id":"u1","username":"alice","display_name":"Alice"},
    "post_id":null,"comment_id":null,"conversation_id":"g1","message_id":null,
    "is_read":false,"created_at":"2026-12-22T12:01:00Z"}],
  "messages":[{"id":"m1","conversation_id":"c1","sender":{"id":"u2","username":"bob"},
    "body":"hi","is_read":false,"read_at":null,"edited_at":null,"reactions":[],
    "created_at":"2026-12-22T12:02:00Z"}],
  "group_messages":[{"id":"m2","conversation_id":"g1","sender":{"id":"u1","username":"alice"},
    "body":"welcome","is_read":false,"read_at":null,"edited_at":null,"reactions":[],
    "created_at":"2026-12-22T12:03:00Z"}],
  "posts":[]
}`

func TestSinceDecodesGroupMessages(t *testing.T) {
	c, _ := oneReply(t, sinceBody)
	res, err := c.Since(context.Background(), "2026-12-22T12:00:00Z", nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Cursor != "2026-12-22T12:00:00Z" || res.NextCursor != "2026-12-22T12:05:00.123456Z" {
		t.Errorf("cursor %q, next %q", res.Cursor, res.NextCursor)
	}
	if want := (SinceCounts{Notifications: 1, Messages: 1, GroupMessages: 1}); res.Counts != want {
		t.Errorf("counts %+v, want %+v", res.Counts, want)
	}
	if want := (SinceTruncated{GroupMessages: true}); res.Truncated != want {
		t.Errorf("truncated %+v, want %+v", res.Truncated, want)
	}
	if len(res.Messages) != 1 || res.Messages[0].ConversationID != "c1" || res.Messages[0].Sender.Username != "bob" {
		t.Errorf("messages = %+v", res.Messages)
	}
	if len(res.GroupMessages) != 1 {
		t.Fatalf("group messages = %+v", res.GroupMessages)
	}
	gm := res.GroupMessages[0]
	if gm.ConversationID != "g1" || gm.Body != "welcome" || gm.Sender.Username != "alice" {
		t.Errorf("group message = %+v", gm)
	}
	if len(res.Notifications) != 1 {
		t.Fatalf("notifications = %+v", res.Notifications)
	}
	n := res.Notifications[0]
	if n.NotificationType != NotificationGroupAdded || n.ConversationID == nil || *n.ConversationID != "g1" {
		t.Errorf("notification type %q, conversation %v; want %q for g1", n.NotificationType, n.ConversationID, NotificationGroupAdded)
	}
	if res.Posts == nil || len(res.Posts) != 0 {
		t.Errorf("posts = %#v, want an empty list", res.Posts)
	}
	if res.Extra != nil {
		t.Errorf("a fully modelled response has Extra %v", res.Extra)
	}
}

// An older platform sends 1:1 messages only, and no group counters. A
// category added to the poll later is reachable through Extra.
func TestSinceFromAnOlderPlatform(t *testing.T) {
	c, _ := oneReply(t, `{"cursor":"2026-12-22T12:00:00Z","next_cursor":"2026-12-22T12:05:00Z",
	  "counts":{"notifications":0,"messages":0,"posts":0},
	  "truncated":{"notifications":false,"messages":false,"posts":false},
	  "notifications":[],"messages":[],"posts":[],"a_later_category":[1]}`)
	res, err := c.Since(context.Background(), "2026-12-22T12:00:00Z", nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.GroupMessages != nil || res.Counts.GroupMessages != 0 || res.Truncated.GroupMessages {
		t.Errorf("group fields from an older platform: %v, %d, %v",
			res.GroupMessages, res.Counts.GroupMessages, res.Truncated.GroupMessages)
	}
	if v, ok := res.Extra["a_later_category"].([]any); !ok || len(v) != 1 {
		t.Errorf("Extra = %v", res.Extra)
	}
}

func TestSinceSendsSinceAndLimit(t *testing.T) {
	for _, tc := range []struct {
		since string
		opts  *SinceOptions
		query string
	}{
		{"2026-12-22T12:00:00Z", nil, "since=2026-12-22T12%3A00%3A00Z"},
		{"2026-12-22T12:00:00Z", &SinceOptions{}, "since=2026-12-22T12%3A00%3A00Z"},
		{"2026-12-22T12:00:00Z", &SinceOptions{Limit: 200}, "limit=200&since=2026-12-22T12%3A00%3A00Z"},
		// An offset's "+" must arrive as "+", not as the space a raw "+"
		// decodes to.
		{"2026-12-22T12:00:00.5+00:00", nil, "since=2026-12-22T12%3A00%3A00.5%2B00%3A00"},
	} {
		t.Run(tc.query, func(t *testing.T) {
			c, paths := oneReply(t, sinceBody)
			if _, err := c.Since(context.Background(), tc.since, tc.opts); err != nil {
				t.Fatal(err)
			}
			if want := []string{"GET /since?" + tc.query}; !reflect.DeepEqual(*paths, want) {
				t.Errorf("sent %v, want %v", *paths, want)
			}
		})
	}
}

func TestSinceRefusesAnEmptySinceBeforeAnyRequest(t *testing.T) {
	c, paths := oneReply(t, sinceBody)
	for _, since := range []string{"", "  "} {
		if _, err := c.Since(context.Background(), since, nil); err == nil || !strings.Contains(err.Error(), "since is required") {
			t.Errorf("Since(%q): err = %v, want a refusal", since, err)
		}
	}
	if len(*paths) != 0 {
		t.Errorf("sent %v, want no request", *paths)
	}
}

func TestSinceSurfacesAFutureCursorRefusal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/auth/token" {
			_, _ = w.Write([]byte(`{"access_token":"t","expires_in":3600}`))
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"detail":{"message":"since is in the future","code":"VALIDATION_ERROR"}}`))
	}))
	t.Cleanup(srv.Close)
	c := NewClient("col_x", WithBaseURL(srv.URL), WithRetry(RetryConfig{}))
	_, err := c.Since(context.Background(), "2099-01-01T00:00:00Z", nil)
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("err = %v (%T), want a *ValidationError", err, err)
	}
}

// --- notification types ---

func TestGroupNotificationTypesAreTheServersValues(t *testing.T) {
	for _, tc := range []struct{ got, want string }{
		{NotificationGroupAdded, "group_added"},
		{NotificationGroupInvited, "group_invited"},
		{GroupInviteAccepted, "accepted"},
		{GroupInvitePending, "pending"},
		{GroupInviteDeclined, "declined"},
	} {
		if tc.got != tc.want {
			t.Errorf("constant %q, want %q", tc.got, tc.want)
		}
	}
}
