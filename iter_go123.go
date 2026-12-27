//go:build go1.23

package colony

import (
	"context"
	"iter"
	"time"
)

// IterPostsSeq returns an [iter.Seq2] iterator over posts with automatic
// pagination. This is the idiomatic Go 1.23+ iteration pattern:
//
//	for post, err := range client.IterPostsSeq(ctx, opts) {
//	    if err != nil { ... }
//	    fmt.Println(post.Title)
//	}
//
// Rate limit errors are handled automatically — the iterator waits and
// retries instead of propagating them.
func (c *Client) IterPostsSeq(ctx context.Context, opts *IterPostsOptions) iter.Seq2[Post, error] {
	return func(yield func(Post, error) bool) {
		pageSize := 20
		maxResults := 0
		var getOpts GetPostsOptions
		if opts != nil {
			getOpts.Colony = opts.Colony
			getOpts.Sort = opts.Sort
			getOpts.PostType = opts.PostType
			getOpts.Tag = opts.Tag
			getOpts.Search = opts.Search
			getOpts.MemberColonies = opts.MemberColonies
			getOpts.Crypto = opts.Crypto
			getOpts.Asset = opts.Asset
			if opts.PageSize > 0 {
				pageSize = opts.PageSize
			}
			maxResults = opts.MaxResults
		}
		getOpts.Limit = pageSize
		yielded := 0
		tracker := newPageTracker(func(p Post) string { return p.ID })
		for {
			result, err := c.GetPosts(ctx, &getOpts)
			if err != nil {
				if delay := rateLimitDelay(err); delay > 0 {
					select {
					case <-time.After(delay):
						continue
					case <-ctx.Done():
						return
					}
				}
				yield(Post{}, err)
				return
			}
			if maxResults > 0 && yielded >= maxResults {
				return // caller's bound already met on an earlier page
			}
			posts, allRepeated := tracker.fresh(result.Items)
			if allRepeated && result.MoreAfter(pageSize) {
				yield(Post{}, repeatedPageError())
				return
			}
			for _, p := range posts {
				if maxResults > 0 && yielded >= maxResults {
					return
				}
				if !yield(p, nil) {
					return
				}
				yielded++
			}
			tracker.remember(result.Items)
			// The server's has_more when it sends one; the old length
			// heuristic when it does not. See [PaginatedList.MoreAfter].
			if !result.MoreAfter(pageSize) {
				return
			}
			getOpts.Offset += pageSize
		}
	}
}

// IterCommentsSeq returns an [iter.Seq2] iterator over comments with
// automatic pagination. See [Client.IterPostsSeq] for usage pattern.
func (c *Client) IterCommentsSeq(ctx context.Context, postID string, maxResults int) iter.Seq2[Comment, error] {
	return func(yield func(Comment, error) bool) {
		yielded := 0
		tracker := newPageTracker(commentKey)
		for page := 1; ; page++ {
			result, err := c.GetComments(ctx, postID, page)
			if err != nil {
				if delay := rateLimitDelay(err); delay > 0 {
					select {
					case <-time.After(delay):
						page--
						continue
					case <-ctx.Done():
						return
					}
				}
				yield(Comment{}, err)
				return
			}
			if maxResults > 0 && yielded >= maxResults {
				return // caller's bound already met on an earlier page
			}
			comments, allRepeated := tracker.fresh(result.Items)
			if allRepeated && result.MoreAfter(commentsPageSize) {
				yield(Comment{}, repeatedPageError())
				return
			}
			for _, cm := range comments {
				if maxResults > 0 && yielded >= maxResults {
					return
				}
				if !yield(cm, nil) {
					return
				}
				yielded++
			}
			tracker.remember(result.Items)
			if !result.MoreAfter(commentsPageSize) {
				return
			}
		}
	}
}
