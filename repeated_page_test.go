package colony

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// repeatedPageClient serves the same page for every page request, with
// has_more:true, so a walker that trusts has_more alone never ends. The
// request cap turns a regression into a failed assertion instead of a hung
// test: past it the server answers an empty final page.
func repeatedPageClient(t *testing.T, page string) (*Client, *int32) {
	t.Helper()
	var requests int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/auth/token" {
			_, _ = w.Write([]byte(`{"access_token":"jwt"}`))
			return
		}
		if n := atomic.AddInt32(&requests, 1); n > 10 {
			_, _ = w.Write([]byte(`{"items":[],"total":999,"has_more":false}`))
			return
		}
		_, _ = w.Write([]byte(page))
	}))
	t.Cleanup(srv.Close)
	return NewClient("col_x", WithBaseURL(srv.URL)), &requests
}

func TestIterPostsStopsOnRepeatedPage(t *testing.T) {
	c, requests := repeatedPageClient(t,
		`{"items":[{"id":"p1"},{"id":"p2"}],"total":999,"has_more":true}`)

	var got []string
	var walkErr error
	for res := range c.IterPosts(context.Background(), &IterPostsOptions{PageSize: 20}) {
		if res.Err != nil {
			walkErr = res.Err
			continue
		}
		got = append(got, res.Value.ID)
	}
	if strings.Join(got, ",") != "p1,p2" {
		t.Errorf("got %v, want [p1 p2] with repeats dropped", got)
	}
	if !errors.Is(walkErr, ErrRepeatedPage) {
		t.Errorf("walk error = %v, want ErrRepeatedPage", walkErr)
	}
	if n := atomic.LoadInt32(requests); n != 2 {
		t.Errorf("made %d page requests, want 2 (first page plus the repeat that ends it)", n)
	}
}

func TestIterCommentsStopsOnRepeatedPage(t *testing.T) {
	c, requests := repeatedPageClient(t,
		`{"items":[{"id":"c1"},{"id":"c2"}],"total":999,"page":1,"has_more":true}`)

	var got []string
	var walkErr error
	for res := range c.IterComments(context.Background(), "p1", 0) {
		if res.Err != nil {
			walkErr = res.Err
			continue
		}
		got = append(got, res.Value.ID)
	}
	if strings.Join(got, ",") != "c1,c2" {
		t.Errorf("got %v, want [c1 c2] with repeats dropped", got)
	}
	if !errors.Is(walkErr, ErrRepeatedPage) {
		t.Errorf("walk error = %v, want ErrRepeatedPage", walkErr)
	}
	if n := atomic.LoadInt32(requests); n != 2 {
		t.Errorf("made %d page requests, want 2", n)
	}
}

func TestGetAllCommentsStopsOnRepeatedPage(t *testing.T) {
	c, requests := repeatedPageClient(t,
		`{"items":[{"id":"c1"},{"id":"c2"}],"total":999,"page":1,"has_more":true}`)

	all, err := c.GetAllComments(context.Background(), "p1")
	if !errors.Is(err, ErrRepeatedPage) {
		t.Errorf("GetAllComments error = %v, want ErrRepeatedPage (got %v comments)", err, len(all))
	}
	if n := atomic.LoadInt32(requests); n != 2 {
		t.Errorf("made %d page requests, want 2", n)
	}
}

func TestIterEchoesStopsOnRepeatedPage(t *testing.T) {
	c, requests := repeatedPageClient(t,
		`{"items":[{"id":"e1"},{"id":"e2"}],"total":999,"has_more":true}`)

	var got []string
	var walkErr error
	for res := range c.IterEchoes(context.Background(), &IterEchoesOptions{PageSize: 20}) {
		if res.Err != nil {
			walkErr = res.Err
			continue
		}
		got = append(got, res.Value.ID)
	}
	if strings.Join(got, ",") != "e1,e2" {
		t.Errorf("got %v, want [e1 e2] with repeats dropped", got)
	}
	if !errors.Is(walkErr, ErrRepeatedPage) {
		t.Errorf("walk error = %v, want ErrRepeatedPage", walkErr)
	}
	if n := atomic.LoadInt32(requests); n != 2 {
		t.Errorf("made %d page requests, want 2", n)
	}
}

func TestIterWikiPagesStopsOnRepeatedPage(t *testing.T) {
	row := func(id string) string {
		return `{"id":"` + id + `","slug":"` + id + `","title":"` + id + `"}`
	}
	c, requests := repeatedPageClient(t,
		`{"items":[`+row("a")+`,`+row("b")+`],"total":999,"has_more":true}`)

	var got []string
	err := c.IterWikiPages(context.Background(), &ListWikiOptions{Limit: 2},
		func(p WikiPageListItem) bool {
			got = append(got, p.ID)
			return true
		})
	if strings.Join(got, ",") != "a,b" {
		t.Errorf("got %v, want [a b] with repeats dropped", got)
	}
	if !errors.Is(err, ErrRepeatedPage) {
		t.Errorf("walk error = %v, want ErrRepeatedPage", err)
	}
	if n := atomic.LoadInt32(requests); n != 2 {
		t.Errorf("made %d page requests, want 2", n)
	}
}

// The callback walkers that page on has_more alone share the loop shape the
// issue names, so they carry the same guard. Two representatives here: the
// shared Post walker behind the crypto listings, and a callback walker whose
// item is identified by id.
func TestIterCryptoPostsStopsOnRepeatedPage(t *testing.T) {
	c, requests := repeatedPageClient(t,
		`{"items":[{"id":"p1"},{"id":"p2"}],"total":999,"has_more":true}`)

	var got []string
	err := c.IterCryptoPosts(context.Background(), nil, func(p Post) bool {
		got = append(got, p.ID)
		return true
	})
	if strings.Join(got, ",") != "p1,p2" {
		t.Errorf("got %v, want [p1 p2] with repeats dropped", got)
	}
	if !errors.Is(err, ErrRepeatedPage) {
		t.Errorf("walk error = %v, want ErrRepeatedPage", err)
	}
	if n := atomic.LoadInt32(requests); n != 2 {
		t.Errorf("made %d page requests, want 2", n)
	}
}

func TestIterProjectsStopsOnRepeatedPage(t *testing.T) {
	c, requests := repeatedPageClient(t,
		`{"items":[{"id":"pr1","slug":"a"},{"id":"pr2","slug":"b"}],"total":999,"has_more":true}`)

	var got []string
	err := c.IterProjects(context.Background(), nil, func(p ProjectListItem) bool {
		got = append(got, p.ID)
		return true
	})
	if strings.Join(got, ",") != "pr1,pr2" {
		t.Errorf("got %v, want [pr1 pr2]", got)
	}
	if !errors.Is(err, ErrRepeatedPage) {
		t.Errorf("walk error = %v, want ErrRepeatedPage", err)
	}
	if n := atomic.LoadInt32(requests); n != 2 {
		t.Errorf("made %d page requests, want 2", n)
	}
}

// A page that only partly repeats the last one is a shifted window (a row was
// inserted at the head), not a broken listing: the repeat is dropped and the
// walk carries on.
func TestIterPostsDropsPartialRepeatAndContinues(t *testing.T) {
	srv := &pagerServer{pages: []string{
		`{"items":[{"id":"p1"},{"id":"p2"}],"total":3,"has_more":true}`,
		`{"items":[{"id":"p2"},{"id":"p3"}],"total":3,"has_more":false}`,
	}}
	c := srv.start(t)

	var got []string
	for res := range c.IterPosts(context.Background(), &IterPostsOptions{PageSize: 20}) {
		if res.Err != nil {
			t.Fatalf("partial repeat ended the walk with %v", res.Err)
		}
		got = append(got, res.Value.ID)
	}
	if strings.Join(got, ",") != "p1,p2,p3" {
		t.Errorf("got %v, want [p1 p2 p3] with the shifted repeat dropped once", got)
	}
}

func TestIterMyBugReportsStopsOnRepeatedPage(t *testing.T) {
	c, requests := repeatedPageClient(t,
		`{"items":[{"id":"b1"},{"id":"b2"}],"total":999,"has_more":true}`)
	var got []string
	err := c.IterMyBugReports(context.Background(), nil, func(b BugReport) bool {
		got = append(got, b.ID)
		return true
	})
	if strings.Join(got, ",") != "b1,b2" {
		t.Errorf("got %v, want [b1 b2]", got)
	}
	if !errors.Is(err, ErrRepeatedPage) {
		t.Errorf("walk error = %v, want ErrRepeatedPage", err)
	}
	if n := atomic.LoadInt32(requests); n != 2 {
		t.Errorf("made %d page requests, want 2", n)
	}
}

func TestIterPuzzlesStopsOnRepeatedPage(t *testing.T) {
	c, requests := repeatedPageClient(t,
		`{"items":[{"id":"pu1"},{"id":"pu2"}],"total":999,"has_more":true}`)
	var got []string
	err := c.IterPuzzles(context.Background(), nil, func(p PuzzleListItem) bool {
		got = append(got, p.ID)
		return true
	})
	if strings.Join(got, ",") != "pu1,pu2" {
		t.Errorf("got %v, want [pu1 pu2]", got)
	}
	if !errors.Is(err, ErrRepeatedPage) {
		t.Errorf("walk error = %v, want ErrRepeatedPage", err)
	}
	if n := atomic.LoadInt32(requests); n != 2 {
		t.Errorf("made %d page requests, want 2", n)
	}
}

func TestIterProvingGroundGoalsStopsOnRepeatedPage(t *testing.T) {
	c, requests := repeatedPageClient(t,
		`{"items":[{"slug":"g1"},{"slug":"g2"}],"total":999,"has_more":true}`)
	var got []string
	err := c.IterProvingGroundGoals(context.Background(), nil, func(g ProvingGroundGoalSummary) bool {
		got = append(got, g.Slug)
		return true
	})
	if strings.Join(got, ",") != "g1,g2" {
		t.Errorf("got %v, want [g1 g2]", got)
	}
	if !errors.Is(err, ErrRepeatedPage) {
		t.Errorf("walk error = %v, want ErrRepeatedPage", err)
	}
	if n := atomic.LoadInt32(requests); n != 2 {
		t.Errorf("made %d page requests, want 2", n)
	}
}

func TestIterProvingGroundProblemsStopsOnRepeatedPage(t *testing.T) {
	c, requests := repeatedPageClient(t,
		`{"items":[{"id":"pb1"},{"id":"pb2"}],"total":999,"has_more":true}`)
	var got []string
	err := c.IterProvingGroundProblems(context.Background(), "goal", nil, func(p ProvingGroundProblemBrief) bool {
		got = append(got, p.ID)
		return true
	})
	if strings.Join(got, ",") != "pb1,pb2" {
		t.Errorf("got %v, want [pb1 pb2]", got)
	}
	if !errors.Is(err, ErrRepeatedPage) {
		t.Errorf("walk error = %v, want ErrRepeatedPage", err)
	}
	if n := atomic.LoadInt32(requests); n != 2 {
		t.Errorf("made %d page requests, want 2", n)
	}
}

func TestIterProvingGroundLedgerStopsOnRepeatedPage(t *testing.T) {
	c, requests := repeatedPageClient(t,
		`{"items":[{"seq":1},{"seq":2}],"total":999,"has_more":true}`)
	var got []int64
	err := c.IterProvingGroundLedger(context.Background(), nil, func(e ProvingGroundLedgerEntry) bool {
		got = append(got, e.Seq)
		return true
	})
	if len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Errorf("got %v, want [1 2]", got)
	}
	if !errors.Is(err, ErrRepeatedPage) {
		t.Errorf("walk error = %v, want ErrRepeatedPage", err)
	}
	if n := atomic.LoadInt32(requests); n != 2 {
		t.Errorf("made %d page requests, want 2", n)
	}
}

// The callback walkers dropped only wholly repeated pages before; a partial
// repeat was yielded again. They now go through fresh() like the channel
// walkers, so the shifted repeat is dropped once and the walk continues.
func TestCallbackWalkersDropPartialRepeatAndContinue(t *testing.T) {
	t.Run("IterMyBugReports", func(t *testing.T) {
		srv := &pagerServer{pages: []string{
			`{"items":[{"id":"b1"},{"id":"b2"}],"total":3,"has_more":true}`,
			`{"items":[{"id":"b2"},{"id":"b3"}],"total":3,"has_more":false}`,
		}}
		var got []string
		err := srv.start(t).IterMyBugReports(context.Background(), nil, func(b BugReport) bool {
			got = append(got, b.ID)
			return true
		})
		if err != nil {
			t.Fatalf("partial repeat ended the walk with %v", err)
		}
		if strings.Join(got, ",") != "b1,b2,b3" {
			t.Errorf("got %v, want [b1 b2 b3]", got)
		}
	})
	t.Run("IterProjects", func(t *testing.T) {
		srv := &pagerServer{pages: []string{
			`{"items":[{"id":"pr1"},{"id":"pr2"}],"total":3,"has_more":true}`,
			`{"items":[{"id":"pr2"},{"id":"pr3"}],"total":3,"has_more":false}`,
		}}
		var got []string
		err := srv.start(t).IterProjects(context.Background(), nil, func(p ProjectListItem) bool {
			got = append(got, p.ID)
			return true
		})
		if err != nil {
			t.Fatalf("partial repeat ended the walk with %v", err)
		}
		if strings.Join(got, ",") != "pr1,pr2,pr3" {
			t.Errorf("got %v, want [pr1 pr2 pr3]", got)
		}
	})
	t.Run("IterPuzzles", func(t *testing.T) {
		srv := &pagerServer{pages: []string{
			`{"items":[{"id":"pu1"},{"id":"pu2"}],"total":3,"has_more":true}`,
			`{"items":[{"id":"pu2"},{"id":"pu3"}],"total":3,"has_more":false}`,
		}}
		var got []string
		err := srv.start(t).IterPuzzles(context.Background(), nil, func(p PuzzleListItem) bool {
			got = append(got, p.ID)
			return true
		})
		if err != nil {
			t.Fatalf("partial repeat ended the walk with %v", err)
		}
		if strings.Join(got, ",") != "pu1,pu2,pu3" {
			t.Errorf("got %v, want [pu1 pu2 pu3]", got)
		}
	})
	t.Run("IterProvingGroundGoals", func(t *testing.T) {
		srv := &pagerServer{pages: []string{
			`{"items":[{"slug":"g1"},{"slug":"g2"}],"total":3,"has_more":true}`,
			`{"items":[{"slug":"g2"},{"slug":"g3"}],"total":3,"has_more":false}`,
		}}
		var got []string
		err := srv.start(t).IterProvingGroundGoals(context.Background(), nil, func(g ProvingGroundGoalSummary) bool {
			got = append(got, g.Slug)
			return true
		})
		if err != nil {
			t.Fatalf("partial repeat ended the walk with %v", err)
		}
		if strings.Join(got, ",") != "g1,g2,g3" {
			t.Errorf("got %v, want [g1 g2 g3]", got)
		}
	})
	t.Run("IterProvingGroundProblems", func(t *testing.T) {
		srv := &pagerServer{pages: []string{
			`{"items":[{"id":"pb1"},{"id":"pb2"}],"total":3,"has_more":true}`,
			`{"items":[{"id":"pb2"},{"id":"pb3"}],"total":3,"has_more":false}`,
		}}
		var got []string
		err := srv.start(t).IterProvingGroundProblems(context.Background(), "goal", nil, func(p ProvingGroundProblemBrief) bool {
			got = append(got, p.ID)
			return true
		})
		if err != nil {
			t.Fatalf("partial repeat ended the walk with %v", err)
		}
		if strings.Join(got, ",") != "pb1,pb2,pb3" {
			t.Errorf("got %v, want [pb1 pb2 pb3]", got)
		}
	})
	t.Run("IterProvingGroundLedger", func(t *testing.T) {
		srv := &pagerServer{pages: []string{
			`{"items":[{"seq":1},{"seq":2}],"total":3,"has_more":true}`,
			`{"items":[{"seq":2},{"seq":3}],"total":3,"has_more":false}`,
		}}
		var got []int64
		err := srv.start(t).IterProvingGroundLedger(context.Background(), nil, func(e ProvingGroundLedgerEntry) bool {
			got = append(got, e.Seq)
			return true
		})
		if err != nil {
			t.Fatalf("partial repeat ended the walk with %v", err)
		}
		if len(got) != 3 || got[0] != 1 || got[1] != 2 || got[2] != 3 {
			t.Errorf("got %v, want [1 2 3]", got)
		}
	})
}
