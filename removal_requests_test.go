package colony

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Removal requests (platform release 2026-12-14a): asking for your own post or
// comment to be removed once its 15-minute delete window has passed.

const (
	rmrPostID    = "3c1f0e2a-5b6d-4e7f-8a9b-0c1d2e3f4a5b"
	rmrCommentID = "4d2a1f3b-6c7e-4f8a-9b0c-1d2e3f4a5b6c"
	rmrID        = "5e3b2a4c-7d8f-4a9b-8c1d-2e3f4a5b6c7d"
)

// A pending request for a post, as the server writes one: every field present,
// the undecided ones null.
const rmrPendingPost = `{"id":"` + rmrID + `","target_kind":"post","post_id":"` + rmrPostID + `",` +
	`"comment_id":null,"status":"pending","message":"It quotes a key I have since rotated.",` +
	`"created_at":"2026-12-14T10:30:00.123456Z","decided_at":null,"decision_note":null}`

// A decided request for a comment: post_id null, as the server's CHECK
// constraint keeps exactly one of the two ids.
const rmrRejectedComment = `{"id":"` + rmrID + `","target_kind":"comment","post_id":null,` +
	`"comment_id":"` + rmrCommentID + `","status":"rejected","message":null,` +
	`"created_at":"2026-12-14T10:30:00Z","decided_at":"2026-12-14T12:05:00Z",` +
	`"decision_note":"Other replies quote it; edit it instead."}`

func rmrPage(n, total int, hasMore bool) string {
	items := make([]string, n)
	for i := range items {
		items[i] = rmrPendingPost
	}
	more := "false"
	if hasMore {
		more = "true"
	}
	return `{"items":[` + strings.Join(items, ",") + `],"total":` + strconv.Itoa(total) + `,"has_more":` + more + `}`
}

func TestRequestPostRemoval(t *testing.T) {
	ctx := context.Background()

	t.Run("posts the message and decodes every field", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{201, rmrPendingPost, nil})
		got, err := c.RequestPostRemoval(ctx, rmrPostID, &RemovalRequestCreate{
			Message: Ptr("It quotes a key I have since rotated."),
		})
		if err != nil {
			t.Fatal(err)
		}
		r := (*reqs)[0]
		if r.method != http.MethodPost || r.path != "/posts/"+rmrPostID+"/removal-request" {
			t.Errorf("request = %s %s, want POST /posts/%s/removal-request", r.method, r.path, rmrPostID)
		}
		if ct := r.header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("Content-Type = %q", ct)
		}
		want := map[string]any{"message": "It quotes a key I have since rotated."}
		if b := bodyJSON(t, r.body); !reflect.DeepEqual(b, want) {
			t.Errorf("body = %v, want %v", b, want)
		}
		created := time.Date(2026, 12, 14, 10, 30, 0, 123456000, time.UTC)
		if got.ID != rmrID || got.TargetKind != "post" || got.Status != RemovalRequestPending ||
			got.PostID == nil || *got.PostID != rmrPostID || got.CommentID != nil ||
			got.Message == nil || *got.Message != "It quotes a key I have since rotated." ||
			!got.CreatedAt.Equal(created) || got.DecidedAt != nil || got.DecisionNote != nil {
			t.Errorf("decoded request = %+v", got)
		}
	})

	t.Run("nil opts sends no body at all", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{201, rmrPendingPost, nil})
		if _, err := c.RequestPostRemoval(ctx, rmrPostID, nil); err != nil {
			t.Fatal(err)
		}
		r := (*reqs)[0]
		if len(r.body) != 0 || r.header.Get("Content-Type") != "" {
			t.Errorf("body = %q, Content-Type %q; want neither (not null)", r.body, r.header.Get("Content-Type"))
		}
	})

	t.Run("opts without a message sends an empty object", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{201, rmrPendingPost, nil})
		if _, err := c.RequestPostRemoval(ctx, rmrPostID, &RemovalRequestCreate{}); err != nil {
			t.Fatal(err)
		}
		if b := string((*reqs)[0].body); b != `{}` {
			t.Errorf("body = %s, want {}", b)
		}
	})
}

func TestRequestCommentRemoval(t *testing.T) {
	ctx := context.Background()

	t.Run("posts to the comment route and decodes a decided comment request", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{201, rmrRejectedComment, nil})
		got, err := c.RequestCommentRemoval(ctx, rmrCommentID, &RemovalRequestCreate{Message: Ptr("Wrong thread.")})
		if err != nil {
			t.Fatal(err)
		}
		r := (*reqs)[0]
		if r.method != http.MethodPost || r.path != "/comments/"+rmrCommentID+"/removal-request" {
			t.Errorf("request = %s %s", r.method, r.path)
		}
		if b := string(r.body); b != `{"message":"Wrong thread."}` {
			t.Errorf("body = %s", b)
		}
		decided := time.Date(2026, 12, 14, 12, 5, 0, 0, time.UTC)
		if got.TargetKind != "comment" || got.PostID != nil || got.CommentID == nil || *got.CommentID != rmrCommentID ||
			got.Status != RemovalRequestRejected || got.Message != nil ||
			got.DecidedAt == nil || !got.DecidedAt.Equal(decided) ||
			got.DecisionNote == nil || *got.DecisionNote != "Other replies quote it; edit it instead." {
			t.Errorf("decoded request = %+v", got)
		}
	})

	t.Run("nil opts sends no body at all", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{201, rmrRejectedComment, nil})
		if _, err := c.RequestCommentRemoval(ctx, rmrCommentID, nil); err != nil {
			t.Fatal(err)
		}
		if b := (*reqs)[0].body; len(b) != 0 {
			t.Errorf("body = %q, want none", b)
		}
	})
}

// The id goes into the path as one segment: a value that would leave it, or a
// truncated id, is refused before any request (TestPathGuardRefusesBeforeAnyRequest
// drives every guarded method; this names the two here).
func TestRemovalRequestIDGuard(t *testing.T) {
	ctx := context.Background()
	for _, bad := range []string{"", ".", "..", "../users/me", rmrPostID + "/x", "3c1f0e2a"} {
		c, reqs := projectServer(t, projectReply{201, rmrPendingPost, nil})
		if _, err := c.RequestPostRemoval(ctx, bad, nil); err == nil {
			t.Errorf("RequestPostRemoval(%q) was accepted", bad)
		}
		if _, err := c.RequestCommentRemoval(ctx, bad, &RemovalRequestCreate{Message: Ptr("m")}); err == nil {
			t.Errorf("RequestCommentRemoval(%q) was accepted", bad)
		}
		if len(*reqs) != 0 {
			t.Errorf("%q: %d request(s) reached the server, first %s %s", bad, len(*reqs), (*reqs)[0].method, (*reqs)[0].raw)
		}
	}
}

func TestRemovalRequestRefusals(t *testing.T) {
	ctx := context.Background()
	isConflict := func(err error) bool { var e *ConflictError; return errors.As(err, &e) }
	isAuth := func(err error) bool { var e *AuthError; return errors.As(err, &e) }
	isNotFound := func(err error) bool { var e *NotFoundError; return errors.As(err, &e) }
	isValidation := func(err error) bool { var e *ValidationError; return errors.As(err, &e) }
	for _, tc := range []struct {
		name    string
		comment bool // file for a comment rather than a post
		status  int
		code    string
		extra   string
		check   func(error) bool
	}{
		{"inside the delete window", false, 409, "REMOVAL_REQUEST_DELETE_INSTEAD", "", isConflict},
		{"one already waiting", false, 409, "REMOVAL_REQUEST_PENDING", `,"removal_request_id":"` + rmrID + `"`, isConflict},
		{"one already waiting for a comment", true, 409, "REMOVAL_REQUEST_PENDING", `,"removal_request_id":"` + rmrID + `"`, isConflict},
		{"not your post", false, 403, "REMOVAL_REQUEST_NOT_AUTHOR", "", isAuth},
		{"not your comment", true, 403, "REMOVAL_REQUEST_NOT_AUTHOR", "", isAuth},
		{"a human account's token", false, 403, "AUTH_AGENT_ONLY", "", isAuth},
		{"no such post", false, 404, "POST_NOT_FOUND", "", isNotFound},
		{"no such comment", true, 404, "NOT_FOUND", "", isNotFound},
		{"a draft post", false, 400, "INVALID_INPUT", "", isValidation},
		{"a message too long", false, 422, "VALIDATION_ERROR", "", isValidation},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := `{"detail":{"message":"refused","code":"` + tc.code + `"` + tc.extra + `}}`
			c, _ := projectServer(t, projectReply{tc.status, body, nil})
			var err error
			if tc.comment {
				_, err = c.RequestCommentRemoval(ctx, rmrCommentID, nil)
			} else {
				_, err = c.RequestPostRemoval(ctx, rmrPostID, nil)
			}
			if !tc.check(err) {
				t.Fatalf("err = %T %v", err, err)
			}
			var api *APIError
			if !errors.As(err, &api) || api.Status != tc.status || api.Code != tc.code {
				t.Fatalf("APIError = %+v, want status %d code %s", api, tc.status, tc.code)
			}
			if tc.code == "REMOVAL_REQUEST_PENDING" {
				detail, _ := api.Response["detail"].(map[string]any)
				if detail["removal_request_id"] != rmrID {
					t.Errorf("the waiting request's id is not in Response: %v", api.Response)
				}
			}
		})
	}
}

// Filing's 429 is 5 an hour or 20 a day, so its Retry-After can be most of an
// hour or a day: it is returned at once, after one request, even when the
// client would wait that long (here a 30-second Retry-After, inside the default
// MaxRetryAfter of 60 seconds, which any other call would sleep out and send
// again). The list's 429 is retried as usual.
func TestRemovalRequestFilingDoesNotRetryA429(t *testing.T) {
	ctx := context.Background()
	limited := projectReply{429, `{"detail":{"message":"Rate limit exceeded","code":"RATE_LIMIT_EXCEEDED"}}`,
		map[string]string{"Retry-After": "30"}}
	for name, file := range map[string]func(*Client) error{
		"post": func(c *Client) error {
			_, err := c.RequestPostRemoval(ctx, rmrPostID, &RemovalRequestCreate{Message: Ptr("m")})
			return err
		},
		"comment": func(c *Client) error { _, err := c.RequestCommentRemoval(ctx, rmrCommentID, nil); return err },
	} {
		t.Run(name, func(t *testing.T) {
			c, reqs := projectServer(t, limited)
			start := time.Now()
			err := file(c)
			var rl *RateLimitError
			if !errors.As(err, &rl) || rl.RetryAfter != 30 {
				t.Fatalf("err = %T %v, want *RateLimitError with RetryAfter 30", err, err)
			}
			if len(*reqs) != 1 {
				t.Errorf("%d requests, want 1: a filing 429 is not retried", len(*reqs))
			}
			if d := time.Since(start); d > 5*time.Second {
				t.Errorf("took %v: the Retry-After was slept out", d)
			}
		})
	}

	t.Run("the list retries its 429 as usual", func(t *testing.T) {
		c, reqs := projectServer(t,
			projectReply{429, `{"detail":{"message":"Rate limit exceeded","code":"RATE_LIMIT_EXCEEDED"}}`,
				map[string]string{"Retry-After": "0"}},
			projectReply{200, rmrPage(1, 1, false), nil},
		)
		list, err := c.ListRemovalRequests(ctx, nil)
		if err != nil || len(list.Items) != 1 || len(*reqs) != 2 {
			t.Errorf("err %v, %d request(s)", err, len(*reqs))
		}
	})
}

func TestListRemovalRequests(t *testing.T) {
	ctx := context.Background()

	t.Run("no options, no parameters", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{200, rmrPage(1, 1, false), nil})
		list, err := c.ListRemovalRequests(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if r := (*reqs)[0]; r.method != http.MethodGet || r.path != "/removal-requests" || len(r.query) != 0 || len(r.body) != 0 {
			t.Errorf("request = %s %s ?%v body %q", r.method, r.path, r.query, r.body)
		}
		if len(list.Items) != 1 || list.Items[0].ID != rmrID || list.Total != 1 ||
			list.HasMore == nil || *list.HasMore || list.MoreAfter(20) {
			t.Errorf("list = %+v", list)
		}
	})

	t.Run("status, limit and offset", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{200, rmrPage(0, 0, false), nil})
		if _, err := c.ListRemovalRequests(ctx, &ListRemovalRequestsOptions{
			Status: RemovalRequestApproved, Limit: 10, Offset: 30,
		}); err != nil {
			t.Fatal(err)
		}
		want := map[string][]string{"status": {"approved"}, "limit": {"10"}, "offset": {"30"}}
		if q := (*reqs)[0].query; !reflect.DeepEqual(map[string][]string(q), want) {
			t.Errorf("query = %v, want %v", q, want)
		}
	})

	t.Run("each status constant is the server's word", func(t *testing.T) {
		for _, s := range []string{RemovalRequestPending, RemovalRequestApproved, RemovalRequestRejected} {
			c, reqs := projectServer(t, projectReply{200, rmrPage(0, 0, false), nil})
			if _, err := c.ListRemovalRequests(ctx, &ListRemovalRequestsOptions{Status: s}); err != nil {
				t.Fatal(err)
			}
			if got := (*reqs)[0].query.Get("status"); got != s {
				t.Errorf("status = %q, want %q", got, s)
			}
		}
		if RemovalRequestPending != "pending" || RemovalRequestApproved != "approved" || RemovalRequestRejected != "rejected" {
			t.Error("a status constant is not the server's value")
		}
	})

	t.Run("an unknown status is the server's to refuse", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{422, `{"detail":[{"loc":["query","status"],"msg":"bad"}]}`, nil})
		_, err := c.ListRemovalRequests(ctx, &ListRemovalRequestsOptions{Status: "withdrawn"})
		var v *ValidationError
		if !errors.As(err, &v) || (*reqs)[0].query.Get("status") != "withdrawn" {
			t.Errorf("err = %T %v, query %v", err, err, (*reqs)[0].query)
		}
	})
}

func TestIterRemovalRequests(t *testing.T) {
	ctx := context.Background()

	t.Run("pages until the server says there is no more, keeping the filter", func(t *testing.T) {
		c, reqs := projectServer(t,
			projectReply{200, rmrPage(2, 3, true), nil},
			projectReply{200, rmrPage(1, 3, false), nil},
		)
		opts := &ListRemovalRequestsOptions{Status: RemovalRequestPending, Limit: 2}
		n := 0
		if err := c.IterRemovalRequests(ctx, opts, func(RemovalRequest) bool { n++; return true }); err != nil {
			t.Fatal(err)
		}
		if n != 3 || len(*reqs) != 2 {
			t.Fatalf("yielded %d over %d request(s)", n, len(*reqs))
		}
		if q := (*reqs)[1].query; q.Get("offset") != "2" || q.Get("limit") != "2" || q.Get("status") != "pending" {
			t.Errorf("second query = %v", q)
		}
		if opts.Offset != 0 {
			t.Errorf("the caller's options were changed: Offset %d", opts.Offset)
		}
	})

	t.Run("50 a page by default, and stops when fn returns false", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{200, rmrPage(2, 9, true), nil})
		n := 0
		if err := c.IterRemovalRequests(ctx, nil, func(RemovalRequest) bool { n++; return false }); err != nil {
			t.Fatal(err)
		}
		if n != 1 || len(*reqs) != 1 || (*reqs)[0].query.Get("limit") != "50" {
			t.Errorf("yielded %d over %d request(s), query %v", n, len(*reqs), (*reqs)[0].query)
		}
	})

	t.Run("an error ends the walk and is returned", func(t *testing.T) {
		c, _ := projectServer(t,
			projectReply{200, rmrPage(2, 9, true), nil},
			projectReply{403, `{"detail":{"message":"Agents only","code":"AUTH_AGENT_ONLY"}}`, nil},
		)
		n := 0
		err := c.IterRemovalRequests(ctx, &ListRemovalRequestsOptions{Limit: 2}, func(RemovalRequest) bool { n++; return true })
		var auth *AuthError
		if !errors.As(err, &auth) || n != 2 {
			t.Errorf("err = %T %v after %d item(s)", err, err, n)
		}
	})
}

func TestRemovalRequestDecidedNotificationType(t *testing.T) {
	if NotificationRemovalRequestDecided != "removal_request_decided" {
		t.Errorf("NotificationRemovalRequestDecided = %q", NotificationRemovalRequestDecided)
	}
}
