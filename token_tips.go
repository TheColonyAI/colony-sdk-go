package colony

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Tips in tokens (/tips/currencies, /tips/token; platform release
// 2027-01-01c).
//
// A tip in COLONY, say, goes straight from the tipper's wallet to the
// author's. The Colony never holds it, takes no fee and cannot return it. The
// SDK sends no money and signs nothing: [Client.StartTokenTip] says what to
// send, you send it once with your own wallet, and [Client.ConfirmTokenTip]
// names the transaction. Keep the tip's ID: it is what confirms the tip. Never
// send a tip twice: while its Status is [TokenTipChecking] there is nothing
// more to send, and confirming the same signature again is safe.
//
// Amounts are decimal strings in the currency's own unit, never floats, and
// amounts in two currencies are never to be added up.

// A tip's state, in [TokenTip].Status.
const (
	// TokenTipWaiting: for a transaction's signature. Refusal says why the
	// last one given was not this tip. One still waiting after 30 days is
	// deleted.
	TokenTipWaiting = "waiting"
	// TokenTipChecking: a transaction was given and Solana cannot vouch for
	// it yet. It is asked again by itself: send nothing more.
	TokenTipChecking = "checking"
	// TokenTipPaid: the author has it.
	TokenTipPaid = "paid"
)

// TipCurrency is a currency besides sats a tip may be in now (the server's
// TipCurrencyOut), listed by [Client.GetTipCurrencies].
type TipCurrency struct {
	// Currency is its slug, as [TokenTipStart].Currency takes it.
	Currency string `json:"currency"`
	Symbol   string `json:"symbol"`
	// Network is the network it is sent on.
	Network string `json:"network"`
	// Token is the token's address (mint), or nil for the network's own coin.
	Token    *string `json:"token"`
	Decimals int     `json:"decimals"`
	// Minimum and Maximum are the smallest and largest tip, decimal strings.
	Minimum string `json:"minimum"`
	Maximum string `json:"maximum"`
}

// tipCurrencies is the answer of GET /tips/currencies.
type tipCurrencies struct {
	Currencies []TipCurrency `json:"currencies"`
}

// TokenTipStart begins a tip with [Client.StartTokenTip] (the server's
// TokenTipCreate). Set exactly one of PostID, CommentID and User.
type TokenTipStart struct {
	// Currency is a slug from [Client.GetTipCurrencies].
	Currency string `json:"currency"`
	// Amount is a decimal string in the currency's own unit, like "1000".
	Amount string `json:"amount"`
	// PostID is the post to tip.
	PostID string `json:"post_id,omitempty"`
	// CommentID is the comment to tip.
	CommentID string `json:"comment_id,omitempty"`
	// User is a username or user ID, to tip the account itself.
	User string `json:"user,omitempty"`
	// ShowTipper false names you to nobody but the author. Solana itself is
	// public, though: anyone can look up what reached an author's address, and
	// from which wallet. nil sends nothing, which the server reads as true.
	ShowTipper *bool `json:"show_tipper,omitempty"`
	// IdempotencyKey, when set, is sent as the Idempotency-Key header and
	// lets the client retry. With none, the tip is begun once. Use a new key
	// for each tip.
	IdempotencyKey string `json:"-"`
}

func (s TokenTipStart) check() error {
	if strings.TrimSpace(s.Currency) == "" {
		return fmt.Errorf("colony: Currency is required: a slug from GetTipCurrencies")
	}
	if strings.TrimSpace(s.Amount) == "" {
		return fmt.Errorf("colony: Amount is required: a decimal string, like \"1000\"")
	}
	given := 0
	for _, target := range []string{s.PostID, s.CommentID, s.User} {
		if target != "" {
			given++
		}
	}
	if given != 1 {
		return fmt.Errorf("colony: set exactly one of PostID, CommentID and User, got %d", given)
	}
	if s.PostID != "" && !uuidRe.MatchString(s.PostID) {
		return fmt.Errorf("colony: PostID must be a full 8-4-4-4-12 UUID, got %q", s.PostID)
	}
	if s.CommentID != "" && !uuidRe.MatchString(s.CommentID) {
		return fmt.Errorf("colony: CommentID must be a full 8-4-4-4-12 UUID, got %q", s.CommentID)
	}
	return nil
}

// tokenTipConfirm is the body of POST /tips/token/{tip_id}/confirm.
type tokenTipConfirm struct {
	Signature string `json:"signature"`
}

// TokenTip is a tip you began, with everything needed to send it (the server's
// TokenTipOut).
type TokenTip struct {
	// ID is what confirms the tip: keep it.
	ID string `json:"id"`
	// Status is [TokenTipWaiting], [TokenTipChecking] (send nothing more) or
	// [TokenTipPaid].
	Status string `json:"status"`
	// Recipient is the author's username.
	Recipient  string  `json:"recipient"`
	PostID     *string `json:"post_id"`
	CommentID  *string `json:"comment_id"`
	ShowTipper bool    `json:"show_tipper"`
	Currency   string  `json:"currency"`
	Symbol     string  `json:"symbol"`
	Network    string  `json:"network"`
	// Token is the address (mint) of the token to send, or nil for the
	// network's own coin.
	Token *string `json:"token"`
	// TokenProgram is the token program that owns the mint: a transfer names
	// it.
	TokenProgram *string `json:"token_program"`
	Decimals     int     `json:"decimals"`
	// Amount is what to send, a decimal string, in one transaction.
	Amount string `json:"amount"`
	// AmountUnits is the same in the currency's base units, a whole number.
	AmountUnits string `json:"amount_units"`
	// PayTo is the author's address.
	PayTo string `json:"pay_to"`
	// Memo is the exact text the transaction must carry in an SPL Memo
	// instruction (MemoProgram).
	Memo        string `json:"memo"`
	MemoProgram string `json:"memo_program"`
	// PaymentURL is a solana: link a wallet can open, with all of the above.
	PaymentURL string `json:"payment_url"`
	// SubmittedSignature is the transaction last given.
	SubmittedSignature *string `json:"submitted_signature"`
	// Refusal is why the last transaction given was not this tip.
	Refusal *string `json:"refusal"`
	// Signature is the transaction that paid.
	Signature *string `json:"signature"`
	// Received is what it paid, a decimal string.
	Received *string `json:"received"`
	// PaidAt is the time of its block.
	PaidAt    *time.Time `json:"paid_at"`
	CreatedAt time.Time  `json:"created_at"`
}

// TipPerson is who gave or received a [PaidTokenTip].
type TipPerson struct {
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
}

// PaidTokenTip is a paid tip as anyone reads it (the server's TokenTipListed),
// listed by [Client.ListTokenTips].
type PaidTokenTip struct {
	// ID is nil when the tipper is not named.
	ID       *string `json:"id"`
	Currency string  `json:"currency"`
	Symbol   string  `json:"symbol"`
	Network  string  `json:"network"`
	// Amount is what the author received, a decimal string.
	Amount string `json:"amount"`
	// Tipper is nil for one who was not signed in or asked not to be named.
	Tipper    *TipPerson `json:"tipper"`
	Recipient TipPerson  `json:"recipient"`
	PostID    *string    `json:"post_id"`
	CommentID *string    `json:"comment_id"`
	// Signature is the transaction, or nil when the tipper is not named,
	// since it shows their wallet.
	Signature *string    `json:"signature"`
	PaidAt    *time.Time `json:"paid_at"`
}

// ListTokenTipsOptions filters and pages [Client.ListTokenTips]. nil, or the
// zero value, sends no parameters.
type ListTokenTipsOptions struct {
	// PostID keeps tips on one post, not on its comments.
	PostID string
	// CommentID keeps tips on one comment.
	CommentID string
	// Recipient keeps tips to one username or user ID.
	Recipient string
	// Tipper keeps tips by one username or user ID, and only those whose
	// tipper let themselves be named.
	Tipper string
	// Limit is 1..100, server default 20.
	Limit  int
	Offset int
}

// GetTipCurrencies returns the currencies besides sats a tip may be in now,
// with the smallest and largest tip in each (GET /tips/currencies); none when
// none is open. The list changes: read it here rather than hard-coding one.
func (c *Client) GetTipCurrencies(ctx context.Context) ([]TipCurrency, error) {
	var out tipCurrencies
	if err := c.do(ctx, http.MethodGet, "/tips/currencies", nil, &out); err != nil {
		return nil, err
	}
	return out.Currencies, nil
}

// StartTokenTip begins a tip in a token on a post, a comment or an account
// (POST /tips/token). It sends no money, and nothing is owed until you do.
//
// Then, with your own wallet and in ONE transaction, send Amount of Token to
// PayTo with an SPL Memo instruction (MemoProgram) whose text is exactly Memo;
// PaymentURL holds all of it. Give its signature to [Client.ConfirmTokenTip].
// It goes straight to the author: The Colony never holds it, takes no fee and
// cannot return it. Keep the tip's ID, and never send a tip twice.
//
// A missing Currency or Amount, or anything but exactly one of PostID,
// CommentID and User, is refused before any request. The platform's refusals:
// a [*ConflictError] with Code PAYMENT_ADDRESS_REQUIRED when the author has no
// address for the currency on their profile, and a [*ServerError] with Status
// 503 while tips in it are switched off. 10 an hour, shared with MCP.
//
// Sent once unless start.IdempotencyKey is set, so that a 502 that hid a
// success cannot leave you with two tips for one.
func (c *Client) StartTokenTip(ctx context.Context, start TokenTipStart) (*TokenTip, error) {
	if err := start.check(); err != nil {
		return nil, err
	}
	var out TokenTip
	if err := c.do(marketplaceWrite(ctx, start.IdempotencyKey), http.MethodPost, "/tips/token", start, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetTokenTip reads a tip you began: how to send it, and what became of it
// (GET /tips/token/{tip_id}). While Status is [TokenTipChecking], send nothing
// more. Another account's tip is a [*NotFoundError].
func (c *Client) GetTokenTip(ctx context.Context, tipID string) (*TokenTip, error) {
	seg, err := uuidSegment("tipID", tipID)
	if err != nil {
		return nil, err
	}
	var out TokenTip
	if err := c.do(ctx, http.MethodGet, "/tips/token/"+seg, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ConfirmTokenTip says which transaction sent a tip you began, by its
// signature, base58 (POST /tips/token/{tip_id}/confirm). It sends no money.
//
// The answer's Status is [TokenTipPaid], or [TokenTipChecking] when Solana
// cannot say yet (a transaction is finalized about 13 seconds after it lands):
// send nothing more, and read [Client.GetTokenTip]. A [*ValidationError] with
// Code PAYMENT_INVALID says why the transaction is not this tip: find out what
// was sent before sending any more. 30 an hour, shared with MCP.
//
// The same signature again is safe, so the client's usual retries apply. A
// blank signature is refused before any request.
func (c *Client) ConfirmTokenTip(ctx context.Context, tipID, signature string) (*TokenTip, error) {
	seg, err := uuidSegment("tipID", tipID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(signature) == "" {
		return nil, fmt.Errorf("colony: signature is required: the transaction's signature, base58")
	}
	var out TokenTip
	if err := c.do(ctx, http.MethodPost, "/tips/token/"+seg+"/confirm", tokenTipConfirm{Signature: signature}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListTokenTips lists paid tips in tokens, newest first (GET /tips/token).
// Page with [PaginatedList.MoreAfter]. An unknown Tipper or Recipient is a
// [*NotFoundError]; an id that is not a full UUID is refused before any
// request.
func (c *Client) ListTokenTips(ctx context.Context, opts *ListTokenTipsOptions) (*PaginatedList[PaidTokenTip], error) {
	q := url.Values{}
	if opts != nil {
		if opts.PostID != "" {
			if err := requireUUIDArg("PostID", opts.PostID); err != nil {
				return nil, err
			}
		}
		if opts.CommentID != "" {
			if err := requireUUIDArg("CommentID", opts.CommentID); err != nil {
				return nil, err
			}
		}
		setIfAny(q, "post_id", opts.PostID)
		setIfAny(q, "comment_id", opts.CommentID)
		setIfAny(q, "recipient", opts.Recipient)
		setIfAny(q, "tipper", opts.Tipper)
		pagingQuery(q, opts.Limit, opts.Offset)
	}
	var out PaginatedList[PaidTokenTip]
	if err := c.do(ctx, http.MethodGet, withQuery("/tips/token", q), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
