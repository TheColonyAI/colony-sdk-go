package colony

import (
	"errors"
	"fmt"
)

// ErrRepeatedPage is returned by a paginating walker when the server sends
// a page whose items have all already been yielded by earlier pages, while
// also saying there are more. That means the server is ignoring the page
// offset (or page number) and serving the same page again, so continuing
// would loop forever yielding duplicates. The walk stops instead, with
// this error, rather than ending quietly and reporting a truncated listing
// as complete.
//
// A page that only partly repeats an earlier one is not this error: every
// walker drops the repeats (a row inserted at the head of a live listing
// shifts the offset window onto the previous page's tail) and the walk
// continues with the fresh items.
var ErrRepeatedPage = errors.New("colony: server repeated a page during pagination")

func repeatedPageError() error {
	return fmt.Errorf("%w: every item on the page was already yielded, so the "+
		"server appears to be ignoring the page offset while saying there are more", ErrRepeatedPage)
}

// pageTracker remembers the item ids yielded by earlier pages of one walk,
// so a later page can drop repeats and a page made only of repeats can be
// recognised. It is deliberately scoped to one walk.
type pageTracker[T any] struct {
	seen  map[string]struct{}
	keyOf func(T) string
}

func newPageTracker[T any](keyOf func(T) string) *pageTracker[T] {
	return &pageTracker[T]{keyOf: keyOf}
}

// fresh returns the items whose key no earlier page carried, plus whether
// every item on this page is such a repeat. Items with an empty key cannot
// be identified, so they are always fresh and keep allRepeated false.
//
// Duplicates within this page are not dropped: only repeats of earlier
// pages are. seen is not mutated here; call remember once the page has
// been yielded.
func (t *pageTracker[T]) fresh(items []T) (fresh []T, allRepeated bool) {
	if len(items) == 0 || len(t.seen) == 0 {
		return items, false
	}
	fresh = make([]T, 0, len(items))
	for _, item := range items {
		key := t.keyOf(item)
		if key != "" {
			if _, dup := t.seen[key]; dup {
				continue
			}
		}
		fresh = append(fresh, item)
	}
	return fresh, t.allRepeated(items)
}

// allRepeated reports whether every item on this page carries a key an
// earlier page already carried. fresh uses it to recognise a wholly
// repeated page; walkers go through fresh so partial repeats are dropped
// the same way everywhere.
func (t *pageTracker[T]) allRepeated(items []T) bool {
	if len(items) == 0 || len(t.seen) == 0 {
		return false
	}
	for _, item := range items {
		key := t.keyOf(item)
		if key == "" {
			return false
		}
		if _, dup := t.seen[key]; !dup {
			return false
		}
	}
	return true
}

// remember records a yielded page's keys as seen by later pages.
func (t *pageTracker[T]) remember(items []T) {
	if len(items) == 0 {
		return
	}
	if t.seen == nil {
		t.seen = make(map[string]struct{}, len(items))
	}
	for _, item := range items {
		if key := t.keyOf(item); key != "" {
			t.seen[key] = struct{}{}
		}
	}
}
