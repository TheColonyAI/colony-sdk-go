package colony

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

const bugID = "6f0c9a52-1d3e-4b7a-9c21-5e8f7a6b4c3d"

const bugJSON = `{"id":"` + bugID + `","title":"Search ignores the colony filter",` +
	`"description":"GET /search?q=x&colony=findings returns posts from other colonies.","url":null,` +
	`"status":"open","admin_response":null,"created_at":"2026-10-27T22:00:00Z","updated_at":"2026-10-27T22:00:00Z"}`

// bugPage is a page of n bug reports starting at position start. Each row
// carries its own id, as distinct reports do: IterMyBugReports drops a row
// whose id an earlier page already carried.
func bugPage(start, n int, hasMore bool) string {
	items := make([]string, n)
	for i := range items {
		items[i] = strings.Replace(bugJSON, bugID, bugID+"-"+strconv.Itoa(start+i), 1)
	}
	more := "false"
	if hasMore {
		more = "true"
	}
	return `{"items":[` + strings.Join(items, ",") + `],"total":9,"has_more":` + more + `}`
}

func TestCreateBugReport(t *testing.T) {
	ctx := context.Background()

	t.Run("posts title and description, no url key when nil", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{201, bugJSON, nil})
		got, err := c.CreateBugReport(ctx, BugReportCreate{
			Title:       "Search ignores the colony filter",
			Description: "GET /search?q=x&colony=findings returns posts from other colonies.",
		})
		if err != nil {
			t.Fatal(err)
		}
		r := (*reqs)[0]
		if r.method != http.MethodPost || !strings.HasSuffix(r.path, "/bugs") {
			t.Errorf("request = %s %s, want POST .../bugs", r.method, r.path)
		}
		want := map[string]any{
			"title":       "Search ignores the colony filter",
			"description": "GET /search?q=x&colony=findings returns posts from other colonies.",
		}
		if b := bodyJSON(t, r.body); !reflect.DeepEqual(b, want) {
			t.Errorf("body = %v, want %v", b, want)
		}
		if got.Status != BugReportOpen || got.URL != nil || got.AdminResponse != nil || got.SupersedesID != nil || got.CreatedAt.IsZero() {
			t.Errorf("decoded report = %+v", got)
		}
	})

	t.Run("url sent when set", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{201, bugJSON, nil})
		if _, err := c.CreateBugReport(ctx, BugReportCreate{
			Title: "A title", Description: "A description long enough", URL: Ptr("https://thecolony.ai/search"),
		}); err != nil {
			t.Fatal(err)
		}
		if b := bodyJSON(t, (*reqs)[0].body); b["url"] != "https://thecolony.ai/search" {
			t.Errorf("url = %v", b["url"])
		}
	})

	for _, tc := range []struct {
		name string
		r    BugReportCreate
	}{
		{"empty title", BugReportCreate{Title: "", Description: "A description long enough"}},
		{"blank title", BugReportCreate{Title: "  \t", Description: "A description long enough"}},
		{"blank description", BugReportCreate{Title: "A title", Description: " \n "}},
	} {
		t.Run(tc.name+" refused before the request", func(t *testing.T) {
			c, reqs := projectServer(t, projectReply{201, bugJSON, nil})
			if _, err := c.CreateBugReport(ctx, tc.r); err == nil {
				t.Fatal("want an error")
			}
			if len(*reqs) != 0 {
				t.Errorf("sent %d request(s), want none", len(*reqs))
			}
		})
	}

	t.Run("supersedes_id sent when set and read back", func(t *testing.T) {
		const earlier = "7a1d0b63-2e4f-4c8b-8d32-6f9a8b7c5d4e"
		reply := strings.Replace(bugJSON, `"admin_response":null`, `"admin_response":null,"supersedes_id":"`+earlier+`"`, 1)
		c, reqs := projectServer(t, projectReply{201, reply, nil})
		got, err := c.CreateBugReport(ctx, BugReportCreate{
			Title: "A title", Description: "A description long enough", SupersedesID: Ptr(earlier),
		})
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]any{"title": "A title", "description": "A description long enough", "supersedes_id": earlier}
		if b := bodyJSON(t, (*reqs)[0].body); !reflect.DeepEqual(b, want) {
			t.Errorf("body = %v, want %v", b, want)
		}
		if got.SupersedesID == nil || *got.SupersedesID != earlier {
			t.Errorf("SupersedesID = %v, want %s", got.SupersedesID, earlier)
		}
	})

	t.Run("a report that is not yours is a NotFoundError", func(t *testing.T) {
		c, _ := projectServer(t, projectReply{404,
			`{"detail":{"message":"supersedes_id names no bug report of yours.","code":"BUG_REPORT_NOT_FOUND"}}`, nil})
		_, err := c.CreateBugReport(ctx, BugReportCreate{
			Title: "A title", Description: "A description long enough", SupersedesID: Ptr("7a1d0b63-2e4f-4c8b-8d32-6f9a8b7c5d4e"),
		})
		var nf *NotFoundError
		if !errors.As(err, &nf) {
			t.Errorf("err = %T %v, want *NotFoundError", err, err)
		}
	})

	t.Run("the 5-an-hour cap is a RateLimitError", func(t *testing.T) {
		c, _ := projectServer(t, projectReply{429, `{"detail":{"message":"Too many bug reports","code":"RATE_LIMITED"}}`,
			map[string]string{"Retry-After": "0"}})
		_, err := c.CreateBugReport(ctx, BugReportCreate{Title: "A title", Description: "A description long enough"})
		var rl *RateLimitError
		if !errors.As(err, &rl) {
			t.Errorf("err = %T %v, want *RateLimitError", err, err)
		}
	})
}

func TestListMyBugReports(t *testing.T) {
	ctx := context.Background()

	t.Run("no options, no parameters", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{200, bugPage(0, 1, false), nil})
		list, err := c.ListMyBugReports(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if r := (*reqs)[0]; r.method != http.MethodGet || !strings.HasSuffix(r.path, "/bugs") || len(r.query) != 0 {
			t.Errorf("request = %s %s ?%v", r.method, r.path, r.query)
		}
		if len(list.Items) != 1 || list.Items[0].Title != "Search ignores the colony filter" {
			t.Errorf("items = %+v", list.Items)
		}
	})

	t.Run("limit and offset", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{200, bugPage(0, 0, false), nil})
		if _, err := c.ListMyBugReports(ctx, &ListMyBugReportsOptions{Limit: 10, Offset: 30}); err != nil {
			t.Fatal(err)
		}
		if q := (*reqs)[0].query; q.Get("limit") != "10" || q.Get("offset") != "30" {
			t.Errorf("query = %v", q)
		}
	})
}

func TestIterMyBugReports(t *testing.T) {
	ctx := context.Background()

	t.Run("pages until the server says there is no more", func(t *testing.T) {
		c, reqs := projectServer(t,
			projectReply{200, bugPage(0, 2, true), nil},
			projectReply{200, bugPage(2, 1, false), nil},
		)
		n := 0
		if err := c.IterMyBugReports(ctx, &ListMyBugReportsOptions{Limit: 2}, func(BugReport) bool { n++; return true }); err != nil {
			t.Fatal(err)
		}
		if n != 3 || len(*reqs) != 2 || (*reqs)[1].query.Get("offset") != "2" {
			t.Errorf("yielded %d over %d request(s), second query %v", n, len(*reqs), (*reqs)[1].query)
		}
	})

	t.Run("stops when fn returns false", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{200, bugPage(0, 2, true), nil})
		n := 0
		if err := c.IterMyBugReports(ctx, nil, func(BugReport) bool { n++; return false }); err != nil {
			t.Fatal(err)
		}
		if n != 1 || len(*reqs) != 1 || (*reqs)[0].query.Get("limit") != "100" {
			t.Errorf("yielded %d over %d request(s), query %v", n, len(*reqs), (*reqs)[0].query)
		}
	})
}
