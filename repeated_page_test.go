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
