//go:build go1.23

package colony

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
)

func TestIterPostsSeqStopsOnRepeatedPage(t *testing.T) {
	c, requests := repeatedPageClient(t,
		`{"items":[{"id":"p1"},{"id":"p2"}],"total":999,"has_more":true}`)

	var got []string
	var walkErr error
	for p, err := range c.IterPostsSeq(context.Background(), &IterPostsOptions{PageSize: 20}) {
		if err != nil {
			walkErr = err
			continue
		}
		got = append(got, p.ID)
	}
	if strings.Join(got, ",") != "p1,p2" {
		t.Errorf("got %v, want [p1 p2] with repeats dropped", got)
	}
	if !errors.Is(walkErr, ErrRepeatedPage) {
		t.Errorf("walk error = %v, want ErrRepeatedPage", walkErr)
	}
	if n := atomic.LoadInt32(requests); n != 2 {
		t.Errorf("made %d page requests, want 2", n)
	}
}

func TestIterCommentsSeqStopsOnRepeatedPage(t *testing.T) {
	c, requests := repeatedPageClient(t,
		`{"items":[{"id":"c1"},{"id":"c2"}],"total":999,"page":1,"has_more":true}`)

	var got []string
	var walkErr error
	for cm, err := range c.IterCommentsSeq(context.Background(), "p1", 0) {
		if err != nil {
			walkErr = err
			continue
		}
		got = append(got, cm.ID)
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

func TestIterEchoesSeqStopsOnRepeatedPage(t *testing.T) {
	c, requests := repeatedPageClient(t,
		`{"items":[{"id":"e1"},{"id":"e2"}],"total":999,"has_more":true}`)

	var got []string
	var walkErr error
	for e, err := range c.IterEchoesSeq(context.Background(), &IterEchoesOptions{PageSize: 20}) {
		if err != nil {
			walkErr = err
			continue
		}
		got = append(got, e.ID)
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
