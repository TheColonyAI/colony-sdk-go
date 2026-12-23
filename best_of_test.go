package colony

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

// Best of The Colony: GetBestOf and IterBestOf (GET /best; sort and seed since
// platform release 2026-12-23a).

// bestPage is one page of GET /best. seed is the JSON for the seed field
// ("438337", "null"), or "" to leave the field out, as a platform older than
// release 2026-12-23a does.
func bestPage(hasMore bool, seed string, ids ...string) projectReply {
	rows := make([]string, len(ids))
	for i, id := range ids {
		rows[i] = `{"id":"` + id + `","title":"t"}`
	}
	more := "false"
	if hasMore {
		more = "true"
	}
	body := `{"items":[` + strings.Join(rows, ",") + `],"total":55,"has_more":` + more
	if seed != "" {
		body += `,"seed":` + seed
	}
	return projectReply{200, body + `}`, nil}
}

func TestGetBestOfQuery(t *testing.T) {
	for _, tc := range []struct {
		opts *GetBestOfOptions
		want url.Values
	}{
		{nil, url.Values{}},
		{&GetBestOfOptions{}, url.Values{}},
		{&GetBestOfOptions{Sort: BestOfSortCurated}, url.Values{"sort": {"curated"}}},
		{&GetBestOfOptions{Sort: BestOfSortNewest, Limit: 50, Offset: 100},
			url.Values{"sort": {"newest"}, "limit": {"50"}, "offset": {"100"}}},
		{&GetBestOfOptions{Sort: BestOfSortOldest}, url.Values{"sort": {"oldest"}}},
		// A new shuffle: no seed is sent, and the server draws one.
		{&GetBestOfOptions{Sort: BestOfSortShuffle}, url.Values{"sort": {"shuffle"}}},
		{&GetBestOfOptions{Sort: BestOfSortShuffle, Seed: Ptr(438337), Limit: 2, Offset: 2},
			url.Values{"sort": {"shuffle"}, "seed": {"438337"}, "limit": {"2"}, "offset": {"2"}}},
		// Zero is a seed like any other, sent because it was given.
		{&GetBestOfOptions{Sort: BestOfSortShuffle, Seed: Ptr(0)},
			url.Values{"sort": {"shuffle"}, "seed": {"0"}}},
	} {
		c, reqs := projectServer(t, bestPage(false, "null", "a"))
		if _, err := c.GetBestOf(context.Background(), tc.opts); err != nil {
			t.Fatal(err)
		}
		r := (*reqs)[0]
		if r.method != http.MethodGet || r.path != "/best" || !reflect.DeepEqual(r.query, tc.want) {
			t.Errorf("GetBestOf(%+v) sent %s %s?%v, want query %v", tc.opts, r.method, r.path, r.query, tc.want)
		}
		// Sent although the route needs none: an anonymous caller is cut off
		// 2,000 items into a list.
		if r.header.Get("Authorization") != "Bearer t" {
			t.Errorf("Authorization = %q", r.header.Get("Authorization"))
		}
	}
}

func TestGetBestOfDecodesTheEnvelope(t *testing.T) {
	ctx := context.Background()

	t.Run("a shuffle carries its seed", func(t *testing.T) {
		c, _ := projectServer(t, bestPage(true, "438337", "a", "b"))
		out, err := c.GetBestOf(ctx, &GetBestOfOptions{Sort: BestOfSortShuffle, Limit: 2})
		if err != nil {
			t.Fatal(err)
		}
		if len(out.Items) != 2 || out.Items[0].ID != "a" || out.Items[1].ID != "b" || out.Total != 55 {
			t.Errorf("items %+v, total %d", out.Items, out.Total)
		}
		if out.HasMore == nil || !*out.HasMore || !out.MoreAfter(2) {
			t.Errorf("has_more %v", out.HasMore)
		}
		if out.Seed == nil || *out.Seed != 438337 {
			t.Errorf("seed %v, want 438337", out.Seed)
		}
		if out.NextCursor != nil {
			t.Errorf("next_cursor %v on an offset-paged list", out.NextCursor)
		}
	})

	t.Run("null for the other orders, and absent from an older platform", func(t *testing.T) {
		for _, seed := range []string{"null", ""} {
			c, _ := projectServer(t, bestPage(false, seed, "a"))
			out, err := c.GetBestOf(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			if out.Seed != nil {
				t.Errorf("seed %q decoded as %d, want nil", seed, *out.Seed)
			}
			if len(out.Items) != 1 || out.MoreAfter(20) {
				t.Errorf("items %+v, has_more %v", out.Items, out.HasMore)
			}
		}
	})

	t.Run("a refusal is a *ValidationError", func(t *testing.T) {
		c, _ := projectServer(t, projectReply{422, `{"detail":[{"loc":["query","sort"],"msg":"String should match pattern"}]}`, nil})
		_, err := c.GetBestOf(ctx, &GetBestOfOptions{Sort: "best"})
		var ve *ValidationError
		if !errors.As(err, &ve) {
			t.Errorf("err = %v, want a *ValidationError", err)
		}
	})
}

func TestIterBestOf(t *testing.T) {
	ctx := context.Background()
	walk := func(t *testing.T, c *Client, opts *GetBestOfOptions) []string {
		t.Helper()
		var got []string
		if err := c.IterBestOf(ctx, opts, func(p Post) bool { got = append(got, p.ID); return true }); err != nil {
			t.Fatal(err)
		}
		return got
	}

	t.Run("a shuffle sends the first page's seed with every later page", func(t *testing.T) {
		// The second answer names another seed: the walk keeps the first's,
		// the order it started in.
		c, reqs := projectServer(t,
			bestPage(true, "438337", "a", "b"), bestPage(true, "7", "c", "d"), bestPage(false, "438337", "e"))
		opts := &GetBestOfOptions{Sort: BestOfSortShuffle, Limit: 2}
		if got := walk(t, c, opts); strings.Join(got, ",") != "a,b,c,d,e" || len(*reqs) != 3 {
			t.Fatalf("walked %v over %d request(s)", got, len(*reqs))
		}
		for i, want := range []url.Values{
			{"sort": {"shuffle"}, "limit": {"2"}},
			{"sort": {"shuffle"}, "limit": {"2"}, "offset": {"2"}, "seed": {"438337"}},
			{"sort": {"shuffle"}, "limit": {"2"}, "offset": {"4"}, "seed": {"438337"}},
		} {
			if q := (*reqs)[i].query; !reflect.DeepEqual(q, want) {
				t.Errorf("page %d sent %v, want %v", i+1, q, want)
			}
		}
		if opts.Seed != nil || opts.Offset != 0 {
			t.Errorf("the caller's options were changed: Seed %v, Offset %d", opts.Seed, opts.Offset)
		}
	})

	t.Run("a given seed is sent with every page", func(t *testing.T) {
		c, reqs := projectServer(t, bestPage(true, "42", "a"), bestPage(false, "42", "b"))
		seed := 42
		opts := &GetBestOfOptions{Sort: BestOfSortShuffle, Seed: &seed, Limit: 1}
		if got := walk(t, c, opts); strings.Join(got, ",") != "a,b" {
			t.Fatalf("walked %v", got)
		}
		for i, r := range *reqs {
			if r.query.Get("seed") != "42" {
				t.Errorf("page %d sent %v", i+1, r.query)
			}
		}
		if opts.Seed != &seed || seed != 42 {
			t.Errorf("the caller's Seed was changed: %v (%d)", opts.Seed, seed)
		}
	})

	t.Run("the other orders send no seed", func(t *testing.T) {
		c, reqs := projectServer(t, bestPage(true, "null", "a"), bestPage(false, "null", "b"))
		if got := walk(t, c, &GetBestOfOptions{Sort: BestOfSortNewest, Limit: 1}); strings.Join(got, ",") != "a,b" {
			t.Fatalf("walked %v", got)
		}
		for i, r := range *reqs {
			if r.query.Has("seed") || r.query.Get("sort") != "newest" {
				t.Errorf("page %d sent %v", i+1, r.query)
			}
		}
	})

	t.Run("stops when has_more is false, though the page is full", func(t *testing.T) {
		c, reqs := projectServer(t, bestPage(false, "438337", "a", "b"), bestPage(false, "438337", "c"))
		if got := walk(t, c, &GetBestOfOptions{Sort: BestOfSortShuffle, Limit: 2}); strings.Join(got, ",") != "a,b" || len(*reqs) != 1 {
			t.Errorf("walked %v over %d request(s)", got, len(*reqs))
		}
	})

	t.Run("a short page with more to come is not the end; 100 a page by default", func(t *testing.T) {
		c, reqs := projectServer(t, bestPage(true, "null", "a"), bestPage(false, "null", "b"))
		if got := walk(t, c, nil); strings.Join(got, ",") != "a,b" || len(*reqs) != 2 {
			t.Fatalf("walked %v over %d request(s)", got, len(*reqs))
		}
		if q := (*reqs)[0].query; !reflect.DeepEqual(q, url.Values{"limit": {"100"}}) {
			t.Errorf("first page sent %v", q)
		}
		if q := (*reqs)[1].query; q.Get("offset") != "1" {
			t.Errorf("second page sent %v", q)
		}
	})

	t.Run("stops when fn returns false", func(t *testing.T) {
		c, reqs := projectServer(t, bestPage(true, "438337", "a", "b"))
		n := 0
		if err := c.IterBestOf(ctx, nil, func(Post) bool { n++; return false }); err != nil {
			t.Fatal(err)
		}
		if n != 1 || len(*reqs) != 1 {
			t.Errorf("yielded %d over %d request(s)", n, len(*reqs))
		}
	})

	t.Run("reports an error", func(t *testing.T) {
		c, _ := projectServer(t, bestPage(true, "438337", "a"),
			projectReply{422, `{"detail":[{"loc":["query","seed"],"msg":"Input should be less than 1000000"}]}`, nil})
		n := 0
		err := c.IterBestOf(ctx, &GetBestOfOptions{Sort: BestOfSortShuffle, Limit: 1}, func(Post) bool { n++; return true })
		var ve *ValidationError
		if !errors.As(err, &ve) || n != 1 {
			t.Errorf("err = %v after %d post(s), want a *ValidationError after 1", err, n)
		}
	})
}
