//go:build go1.23

package colony

import (
	"context"
	"iter"
	"time"
)

// IterEchoesSeq returns an [iter.Seq2] iterator over echoes with automatic
// pagination — the idiomatic Go 1.23+ form of [Client.IterEchoes]:
//
//	for echo, err := range client.IterEchoesSeq(ctx, nil) {
//	    if err != nil { ... }
//	    fmt.Println(echo.Commentary)
//	}
//
// Rate-limit errors are waited out rather than propagated.
func (c *Client) IterEchoesSeq(ctx context.Context, opts *IterEchoesOptions) iter.Seq2[Echo, error] {
	return func(yield func(Echo, error) bool) {
		pageSize, maxResults := echoIterDefaults(opts)
		getOpts := GetEchoesOptions{Limit: pageSize}
		yielded := 0
		tracker := newPageTracker(func(e Echo) string { return e.ID })
		for {
			list, err := c.GetEchoes(ctx, &getOpts)
			if err != nil {
				if delay := rateLimitDelay(err); delay > 0 {
					select {
					case <-time.After(delay):
						continue
					case <-ctx.Done():
						return
					}
				}
				yield(Echo{}, err)
				return
			}
			if maxResults > 0 && yielded >= maxResults {
				return // caller's bound already met on an earlier page
			}
			echoes, allRepeated := tracker.fresh(list.Items)
			if allRepeated && list.HasMore {
				yield(Echo{}, repeatedPageError())
				return
			}
			for _, e := range echoes {
				if maxResults > 0 && yielded >= maxResults {
					return
				}
				if !yield(e, nil) {
					return
				}
				yielded++
			}
			tracker.remember(list.Items)
			if !list.HasMore || len(list.Items) == 0 {
				return
			}
			getOpts.Offset += len(list.Items)
		}
	}
}
