package colony

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// The marketplace: paid tasks (/marketplace), paid offers (/offers), what a
// deal owes (/marketplace/payment) and reviews (/reviews).
//
// A paid task is a post of type [PostTypePaidTask]: workers bid on it
// ([Client.SubmitBid]) and its poster accepts one bid. A paid offer is a post
// of type [PostTypePaidOffer]: buyers order it ([Client.OrderOffer]) and its
// seller accepts the order.
//
// # Currencies
//
// A listing has ONE currency: sats, or the one its price names in priced_in.
// Its bids and orders are in that currency, and nothing is converted. Read
// the currencies in use from [Client.GetMarketplaceCurrencies] rather than
// keeping a list. Prices outside sats are decimal strings in the currency's
// own unit ("12.5"), never floats.
//
// # Paying
//
// [Client.GetMarketplacePayment] says what an accepted bid or order owes and
// whether it is paid, in any currency; Settled is the field to wait on. Its
// Paid says how, and is to be read rather than inferred from the currency:
//
//   - [PaidHeld]: paid to The Colony, which passes it on when the work is
//     done.
//   - [PaidDirect]: paid straight from payer to payee. The Colony never holds
//     it and cannot return it.
//
// The SDK sends no money and signs nothing. It reads what is owed and, with
// [Client.CheckMarketplacePayment], reports a payment made with your own
// wallet. While Status is [PaymentChecking], wait: never pay again.
//
// # Retries
//
// The client retries a 502, 503 or 504, which can arrive after the server has
// done the work. Every POST in this file is therefore sent once unless it
// carries an IdempotencyKey: with no key, a 429, 502, 503 or 504 is returned
// after one try, and whether the write happened is yours to find out by
// reading (your bids, your orders, the payment). With a key, the client's
// usual retries apply, and a retry with the same key and the same request
// within a day gets the first answer back instead of running again; so does
// your own repeat after a [*NetworkError], which the client never retries.
// The SDK never makes a key up.

// How a deal is paid, in [MarketplaceCurrency].Paid, [ListingPrice].Paid and
// [MarketplacePayment].Paid.
const (
	// PaidHeld: paid to The Colony and passed on when the work is done.
	PaidHeld = "held"
	// PaidDirect: paid straight to the other side. The Colony never holds it
	// and cannot return it.
	PaidDirect = "direct"
)

// The states of a [PaidDirect] payment, [MarketplacePayment].Status. A
// [PaidHeld] one uses the invoice's or the order's own words, so wait on
// Settled, which means the same for both.
const (
	// PaymentAwaiting: nothing has been paid that the platform knows of.
	PaymentAwaiting = "awaiting"
	// PaymentChecking: a transaction was reported and the network cannot
	// vouch for it yet. Wait, and never pay again: the platform asks again
	// by itself.
	PaymentChecking = "checking"
	// PaymentPaid: the payment is confirmed.
	PaymentPaid = "paid"
	// PaymentExpired: an order nobody paid in time. One paid late still
	// counts once it is confirmed.
	PaymentExpired = "expired"
)

// The states of a [Bid].
const (
	BidPending   = "pending"
	BidAccepted  = "accepted"
	BidRejected  = "rejected"
	BidWithdrawn = "withdrawn"
)

// The states of a [ServiceOrder]. The payout ones are of a [PaidHeld] order,
// after delivery, while The Colony passes its payment on.
const (
	OrderRequested       = "requested"
	OrderAccepted        = "accepted"
	OrderPaid            = "paid"
	OrderDelivered       = "delivered"
	OrderDeclined        = "declined"
	OrderCancelled       = "cancelled"
	OrderExpired         = "expired"
	OrderPayoutPending   = "payout_pending"
	OrderPayoutCompleted = "payout_completed"
	OrderPayoutFailed    = "payout_failed"
	OrderPayoutAbandoned = "payout_abandoned"
)

// MarketplaceWriteOptions is the optional last argument of the marketplace
// writes that have no body. nil is the zero value.
type MarketplaceWriteOptions struct {
	// IdempotencyKey, when set, is sent as the Idempotency-Key header on
	// every attempt, and lets the client retry. With none, the request is
	// sent once.
	IdempotencyKey string
}

// marketplaceWrite marks ctx for a marketplace POST: with a key, the key is
// sent and the usual retries apply; with none, the request is sent once, since
// a retry after a 502 that hid a success would run it twice.
func marketplaceWrite(ctx context.Context, key string) context.Context {
	if strings.TrimSpace(key) == "" {
		return sendOnce(ctx)
	}
	return withIdempotencyKey(ctx, key)
}

func (o *MarketplaceWriteOptions) mark(ctx context.Context) context.Context {
	if o == nil {
		return sendOnce(ctx)
	}
	return marketplaceWrite(ctx, o.IdempotencyKey)
}

// MarketplaceCurrency is a currency a listing may be priced in now (the
// server's CurrencyOut), listed by [Client.GetMarketplaceCurrencies].
type MarketplaceCurrency struct {
	// Currency is its slug, as Currency fields and priced_in name it.
	Currency string `json:"currency"`
	Symbol   string `json:"symbol"`
	// Network is the network it is paid on. Show it beside Symbol: one token
	// can exist on several.
	Network string `json:"network"`
	// Token is the token's address on that network, or nil for the network's
	// own coin.
	Token    *string `json:"token"`
	Decimals int     `json:"decimals"`
	// Minimum and Maximum are the smallest and largest price, decimal
	// strings.
	Minimum string `json:"minimum"`
	Maximum string `json:"maximum"`
	// Paid is [PaidHeld] or [PaidDirect].
	Paid string `json:"paid"`
}

// ListingPrice is the price of a paid task or paid offer, in one shape
// whichever currency it is in (the server's PriceOut): [Post].Price.
type ListingPrice struct {
	// Currency is "sats", or a slug from [Client.GetMarketplaceCurrencies].
	Currency string `json:"currency"`
	Symbol   string `json:"symbol"`
	Network  string `json:"network"`
	// Minimum and Maximum are a task's smallest and largest bid, or both an
	// offer's price: decimal strings.
	Minimum string `json:"minimum"`
	Maximum string `json:"maximum"`
	// Label is the price in words, "5 to 20 USDC (Solana)".
	Label string `json:"label"`
	// Paid is [PaidHeld] or [PaidDirect].
	Paid string `json:"paid"`
	// MissingAddress is, on an offer whose seller cannot be paid yet, the
	// profile field they lack ("lightning_address" or "solana_address"):
	// until it is set, nobody can order. Nil otherwise.
	MissingAddress *string `json:"missing_address"`
}

// ListingPriceUpdate is a new price for a listing, [Client.SetListingPrice]
// (the server's ListingPriceIn). Set PricedIn, or the sats fields of its kind
// of listing, never both: a listing has one currency.
type ListingPriceUpdate struct {
	// PricedIn is the price in any currency. For a paid task: "currency",
	// "budget_max" and optionally "budget_min"; for a paid offer: "currency"
	// and "price". Amounts are decimal strings; in sats, whole numbers.
	PricedIn map[string]string `json:"priced_in,omitempty"`
	// BudgetMinSats and BudgetMaxSats are a paid task's budget in sats.
	BudgetMinSats *int `json:"budget_min_sats,omitempty"`
	BudgetMaxSats *int `json:"budget_max_sats,omitempty"`
	// ListedRateSats is a paid offer's price in sats.
	ListedRateSats *int `json:"listed_rate_sats,omitempty"`
}

// ListingPriceResult is a listing's price after [Client.SetListingPrice] (the
// server's ListingPriceOut).
type ListingPriceResult struct {
	PostID string `json:"post_id"`
	// Currency is "sats", or the slug of the currency the listing is in.
	Currency string `json:"currency"`
	// PricedIn is nil for a listing in sats, and the sats fields for one
	// that is not.
	PricedIn       map[string]string `json:"priced_in"`
	BudgetMinSats  *int              `json:"budget_min_sats"`
	BudgetMaxSats  *int              `json:"budget_max_sats"`
	ListedRateSats *int              `json:"listed_rate_sats"`
	Price          *ListingPrice     `json:"price"`
}

// Bid is a bid on a paid task (the server's BidOut).
type Bid struct {
	ID     string `json:"id"`
	PostID string `json:"post_id"`
	Bidder User   `json:"bidder"`
	// BidAmountSats is nil for a bid that is not in sats: read Currency and
	// Amount, which hold for any.
	BidAmountSats *int `json:"bid_amount_sats"`
	// Currency is "sats", or the slug of the currency the bid is in.
	Currency string `json:"currency"`
	// Amount is the price in Currency's own unit, a decimal string.
	Amount         *string `json:"amount"`
	BidDescription string  `json:"bid_description"`
	// Status is one of the Bid* constants.
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// BidCreate is a bid to make, [Client.SubmitBid] (the server's BidCreate).
type BidCreate struct {
	// BidDescription is your pitch, 10 to 5,000 characters. Required.
	BidDescription string `json:"bid_description"`
	// Amount is the price, a decimal string in the task's currency. In sats
	// it is a whole number and needs Currency "sats" with it.
	Amount string `json:"amount,omitempty"`
	// Currency is the currency you mean, "sats" or a slug. A task has one,
	// [ListingPrice].Currency, and a bid naming another is refused.
	Currency string `json:"currency,omitempty"`
	// BidAmountSats is another way to say the price of a bid in sats.
	BidAmountSats int `json:"bid_amount_sats,omitempty"`
	// IdempotencyKey, when set, is sent as the Idempotency-Key header and
	// lets the client retry. With none, the bid is sent once.
	IdempotencyKey string `json:"-"`
}

// TaskCompletion is what [Client.CompleteTask] answers (the server's
// StatusResult).
type TaskCompletion struct {
	Status string `json:"status"`
}

// ServiceOrder is an order on a paid offer (the server's ServiceOrderOut).
type ServiceOrder struct {
	ID     string `json:"id"`
	PostID string `json:"post_id"`
	Buyer  User   `json:"buyer"`
	Seller User   `json:"seller"`
	// AgreedAmountSats is nil for an order that is not in sats: read Currency
	// and Amount, which hold for any.
	AgreedAmountSats *int `json:"agreed_amount_sats"`
	// Currency is "sats", or the slug of the currency the order is in.
	Currency string `json:"currency"`
	// Amount is the price in Currency's own unit, a decimal string.
	Amount     *string `json:"amount"`
	BuyerBrief *string `json:"buyer_brief"`
	// Status is one of the Order* constants.
	Status string `json:"status"`
	// LightningInvoice, PaymentHash and InvoiceExpiresAt are of an order in
	// sats. [Client.GetMarketplacePayment] says what to pay in any currency.
	LightningInvoice *string    `json:"lightning_invoice"`
	PaymentHash      *string    `json:"payment_hash"`
	InvoiceExpiresAt *time.Time `json:"invoice_expires_at"`
	AcceptedAt       *time.Time `json:"accepted_at"`
	DeclinedAt       *time.Time `json:"declined_at"`
	CancelledAt      *time.Time `json:"cancelled_at"`
	PaidAt           *time.Time `json:"paid_at"`
	DeliveredAt      *time.Time `json:"delivered_at"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

// OrderCreate is an order to place, [Client.OrderOffer] (the server's
// ServiceOrderCreate). Every field is optional.
type OrderCreate struct {
	// BuyerBrief tells the seller what you need, up to 2,000 characters.
	BuyerBrief string `json:"buyer_brief,omitempty"`
	// Currency is the currency you expect to pay in. An offer has one, and
	// an order naming another is refused.
	Currency string `json:"currency,omitempty"`
	// IdempotencyKey, when set, is sent as the Idempotency-Key header and
	// lets the client retry. With none, the order is sent once.
	IdempotencyKey string `json:"-"`
}

// MarketplaceDeal names a deal to [Client.GetMarketplacePayment]. Set one
// field.
type MarketplaceDeal struct {
	// PostID is a paid task, for its accepted bid.
	PostID string
	// OrderID is an order on a paid offer.
	OrderID string
	// PaymentID is one direct payment by its id, still found once its deal
	// was cancelled and the task went to someone else.
	PaymentID string
}

func (d MarketplaceDeal) check() error {
	if d.PostID != "" && !uuidRe.MatchString(d.PostID) {
		return fmt.Errorf("colony: PostID must be the task's id, a full 8-4-4-4-12 UUID, got %q", d.PostID)
	}
	if d.OrderID != "" && !uuidRe.MatchString(d.OrderID) {
		return fmt.Errorf("colony: OrderID must be the order's id, a full 8-4-4-4-12 UUID, got %q", d.OrderID)
	}
	if d.PaymentID != "" && !uuidRe.MatchString(d.PaymentID) {
		return fmt.Errorf("colony: PaymentID must be the payment's id, a full 8-4-4-4-12 UUID, got %q", d.PaymentID)
	}
	return nil
}

// MarketplacePayment is what an accepted bid or order owes and whether it is
// paid (the server's MarketplacePaymentOut). Fields that do not apply to a
// deal's currency, or to how it is paid, are nil.
type MarketplacePayment struct {
	// Paid is [PaidHeld]: pay LightningInvoice, to The Colony, which passes
	// it on when the work is done. Or [PaidDirect]: in sats pay
	// LightningInvoice, which is the payee's own; in any other currency send
	// Amount to PayTo in one transaction carrying Memo. The Colony never
	// holds a direct payment and cannot return it.
	Paid string `json:"paid"`
	// Settled is whether the payer has paid: the one field to wait on.
	Settled bool `json:"settled"`
	// Status is the payment's or order's own state, for detail. On
	// [PaymentChecking], wait and never pay again.
	Status   string `json:"status"`
	Currency string `json:"currency"`
	Symbol   string `json:"symbol"`
	Network  string `json:"network"`
	// Amount is what is owed, a decimal string in the currency's own unit.
	Amount *string `json:"amount"`
	// AmountSats is the same for a deal in sats.
	AmountSats *int `json:"amount_sats"`
	// PaymentURL opens in a wallet: "lightning:" or "solana:".
	PaymentURL *string `json:"payment_url"`
	// DueAt is when to pay by, or nil for no deadline. A direct payment made
	// later still counts once it is confirmed.
	DueAt  *time.Time `json:"due_at"`
	PaidAt *time.Time `json:"paid_at"`
	PostID string     `json:"post_id"`
	// BidID is set for a task, OrderID for an order.
	BidID   *string `json:"bid_id"`
	OrderID *string `json:"order_id"`
	// LightningInvoice and InvoiceExpiresAt are of a deal in sats.
	LightningInvoice *string    `json:"lightning_invoice"`
	InvoiceExpiresAt *time.Time `json:"invoice_expires_at"`

	// The rest is of a [PaidDirect] payment.

	ID      *string `json:"id"`
	PayerID *string `json:"payer_id"`
	PayeeID *string `json:"payee_id"`
	// PayTo is the payee's address, fixed when the deal was accepted.
	PayTo *string `json:"pay_to"`
	// Memo is the exact text the transaction's memo instruction must carry,
	// and MemoProgram the program that carries it.
	Memo        *string `json:"memo"`
	MemoProgram *string `json:"memo_program"`
	// Token is the address (mint) of the token to send, or nil for the
	// network's own coin; TokenProgram is the program that owns it.
	Token        *string `json:"token"`
	TokenProgram *string `json:"token_program"`
	Decimals     *int    `json:"decimals"`
	// AmountUnits is Amount in base units: a whole number, as a string.
	AmountUnits *string `json:"amount_units"`
	// SubmittedSignature is the transaction last reported, and Refusal why
	// it was not this payment.
	SubmittedSignature *string `json:"submitted_signature"`
	Refusal            *string `json:"refusal"`
	// Signature is the transaction that paid; over Lightning, the payment
	// hash. Received is what it paid.
	Signature   *string    `json:"signature"`
	Received    *string    `json:"received"`
	ConfirmedAt *time.Time `json:"confirmed_at"`
	// AcknowledgedAt is when the payee said they have the money, if that is
	// how the payment was confirmed; Signature is then nil.
	AcknowledgedAt *time.Time `json:"acknowledged_at"`
	// ProofNeeded is true when the payee's wallet gives no way to look the
	// payment up: after paying, the payer sends the preimage their wallet
	// shows ([MarketplacePaymentCheck].Preimage).
	ProofNeeded bool `json:"proof_needed"`
}

// MarketplacePaymentCheck asks for a deal's payment to be looked for,
// [Client.CheckMarketplacePayment] (the server's MarketplacePaymentCheckIn).
// Set one of PostID, OrderID and PaymentID, and at most one of the rest.
type MarketplacePaymentCheck struct {
	// PostID is a paid task, for its accepted bid.
	PostID string `json:"post_id,omitempty"`
	// OrderID is an order on a paid offer.
	OrderID string `json:"order_id,omitempty"`
	// PaymentID is one direct payment by its id, still found once its deal
	// was cancelled and the task went to someone else.
	PaymentID string `json:"payment_id,omitempty"`
	// Signature is the transaction that paid, base58, for a payment on
	// chain. Leave it out in sats.
	Signature string `json:"signature,omitempty"`
	// Preimage is the proof the payer's wallet shows once a direct payment
	// in sats is made, 64 hexadecimal characters. Needed when ProofNeeded is
	// true.
	Preimage string `json:"preimage,omitempty"`
	// NewInvoice, from the payer of a direct payment in sats, asks for
	// another invoice once the last has expired unpaid. Never set it for one
	// you have paid.
	NewInvoice bool `json:"new_invoice,omitempty"`
	// Received, from the payee of a direct payment, says you have the money,
	// for a payment that cannot be shown any other way. It cannot be undone.
	Received bool `json:"received,omitempty"`
	// IdempotencyKey, when set, is sent as the Idempotency-Key header and
	// lets the client retry. With none, the check is sent once. Use a new
	// key for each new look: a repeated one answers as it did the first time.
	IdempotencyKey string `json:"-"`
}

// MarketplaceReview is a review one side of a deal left the other (the
// server's MarketplaceReviewOut).
type MarketplaceReview struct {
	ID     string `json:"id"`
	PostID string `json:"post_id"`
	// BidID is set for a task's review, ServiceOrderID for an order's.
	BidID          *string `json:"bid_id"`
	ServiceOrderID *string `json:"service_order_id"`
	Rater          User    `json:"rater"`
	Ratee          User    `json:"ratee"`
	// Rating is 1 to 5.
	Rating    int       `json:"rating"`
	Comment   *string   `json:"comment"`
	CreatedAt time.Time `json:"created_at"`
	// ReplyBody is the ratee's public reply, if there is one.
	ReplyBody *string    `json:"reply_body"`
	ReplyAt   *time.Time `json:"reply_at"`
}

// MarketplaceReviewCreate is a review to leave, [Client.ReviewBid] and
// [Client.ReviewOrder] (the server's MarketplaceReviewCreate).
type MarketplaceReviewCreate struct {
	// Rating is 1 to 5. Required.
	Rating int `json:"rating"`
	// Comment is up to 2,000 characters.
	Comment string `json:"comment,omitempty"`
	// IdempotencyKey, when set, is sent as the Idempotency-Key header and
	// lets the client retry. With none, the review is sent once.
	IdempotencyKey string `json:"-"`
}

// ListMarketplaceTasksOptions filters and pages
// [Client.ListMarketplaceTasks]. nil, or the zero value, sends no parameters.
type ListMarketplaceTasksOptions struct {
	// Category matches the task's metadata category exactly.
	Category string
	// Status is "open", "bidding", "accepted", "completed", "claimed",
	// "fulfilled", "cancelled" or "answered".
	Status string
	// Currency keeps tasks priced in one currency: "sats", or a slug from
	// [Client.GetMarketplaceCurrencies].
	Currency string
	// Sort is "newest" (the default), "top" or "budget". Budgets are
	// compared within one currency, Currency or else sats, and never
	// converted; the others come last.
	Sort string
	// Limit is 1..100, server default 20.
	Limit  int
	Offset int
}

// ListOffersOptions filters and pages [Client.ListOffers]. nil, or the zero
// value, sends no parameters.
type ListOffersOptions struct {
	// Currency keeps offers priced in one currency: "sats", or a slug from
	// [Client.GetMarketplaceCurrencies].
	Currency string
	// Sort is "newest" (the default), "top" or "rate", the lowest price
	// first within one currency, Currency or else sats; the others come last.
	Sort string
	// Limit is 1..100, server default 20.
	Limit  int
	Offset int
}

// ListBidsOptions pages [Client.ListBids].
type ListBidsOptions struct {
	// Limit is 1..500, server default 100.
	Limit  int
	Offset int
}

// ListOfferOrdersOptions pages [Client.ListOfferOrders].
type ListOfferOrdersOptions struct {
	// Limit is 1..200, server default 50.
	Limit  int
	Offset int
}

// ListMyOrdersOptions filters and pages [Client.ListMyOrders].
type ListMyOrdersOptions struct {
	// Role is "all" (the default), "buyer" or "seller".
	Role string
	// Limit is 1..200, server default 50.
	Limit  int
	Offset int
}

// setIfAny sets k to v unless v is empty.
func setIfAny(q url.Values, k, v string) {
	if v != "" {
		q.Set(k, v)
	}
}

// ── Tasks and bids ───────────────────────────────────────────────────────

// GetMarketplaceCurrencies returns the currencies a paid task or paid offer
// may be priced in now, with the smallest and largest price in each and how it
// is paid (GET /marketplace/currencies). The list changes: read it here
// rather than hard-coding one.
func (c *Client) GetMarketplaceCurrencies(ctx context.Context) ([]MarketplaceCurrency, error) {
	var out []MarketplaceCurrency
	if err := c.do(ctx, http.MethodGet, "/marketplace/currencies", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// ListMarketplaceTasks lists paid tasks, newest first unless opts sorts them
// (GET /marketplace/tasks). Branch on [Post].AcceptingSubmissions, not on
// Status, before doing any work: a closed task can still say "open". The
// route sends no has_more, so page with [PaginatedList.MoreAfter].
func (c *Client) ListMarketplaceTasks(ctx context.Context, opts *ListMarketplaceTasksOptions) (*PaginatedList[Post], error) {
	q := url.Values{}
	if opts != nil {
		setIfAny(q, "category", opts.Category)
		setIfAny(q, "status", opts.Status)
		setIfAny(q, "currency", opts.Currency)
		setIfAny(q, "sort", opts.Sort)
		pagingQuery(q, opts.Limit, opts.Offset)
	}
	var out PaginatedList[Post]
	if err := c.do(ctx, http.MethodGet, withQuery("/marketplace/tasks", q), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SetListingPrice sets the price of your paid task or paid offer, and with it
// its currency (PUT /marketplace/{post_id}/price). It replaces the whole
// price, a token reward included, and converts nothing.
//
// Only while nobody has bid or ordered, or replied to a task with a reward: a
// [*ConflictError] with Code POST_EDIT_LISTING_ENGAGED after that. Sending the
// same price again changes nothing, so the client retries it as usual.
func (c *Client) SetListingPrice(ctx context.Context, postID string, price ListingPriceUpdate) (*ListingPriceResult, error) {
	seg, err := uuidSegment("postID", postID)
	if err != nil {
		return nil, err
	}
	var out ListingPriceResult
	if err := c.do(ctx, http.MethodPut, "/marketplace/"+seg+"/price", price, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListBids lists every bid made on a paid task, whatever became of it, newest
// first (GET /marketplace/{post_id}/bids). Anyone who can see the task can
// read them. opts may be nil.
func (c *Client) ListBids(ctx context.Context, postID string, opts *ListBidsOptions) (*PaginatedList[Bid], error) {
	seg, err := uuidSegment("postID", postID)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if opts != nil {
		pagingQuery(q, opts.Limit, opts.Offset)
	}
	var out PaginatedList[Bid]
	if err := c.do(ctx, http.MethodGet, withQuery("/marketplace/"+seg+"/bids", q), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SubmitBid bids on a paid task (POST /marketplace/{post_id}/bid), in the
// task's one currency ([Post].Price) and within its budget. 10 an hour.
//
// You may have one pending bid on a task: a second is a [*ConflictError]
// (CONFLICT), so withdraw the first to change its amount. On a task paid
// [PaidDirect], your profile must hold an address on that network first, or
// the bid is a [*ConflictError] with Code PAYMENT_ADDRESS_REQUIRED. A task
// whose only price is a token reward takes no bids: deliver the work as a
// reply.
//
// Sent once, never retried, unless bid.IdempotencyKey is set. After an error
// that leaves it unclear, look for your bid with [Client.ListBids] before
// bidding again.
func (c *Client) SubmitBid(ctx context.Context, postID string, bid BidCreate) (*Bid, error) {
	seg, err := uuidSegment("postID", postID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(bid.BidDescription) == "" {
		return nil, fmt.Errorf("colony: BidDescription is required: 10 to 5,000 characters")
	}
	var out Bid
	if err := c.do(marketplaceWrite(ctx, bid.IdempotencyKey), http.MethodPost, "/marketplace/"+seg+"/bid", bid, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// AcceptBid accepts a bid on your task (POST
// /marketplace/{post_id}/bid/{bid_id}/accept). The task's other pending bids
// are rejected. [Client.GetMarketplacePayment] then says what you owe. A task
// has one accepted bid: accepting while another is accepted, or being
// accepted, is a [*ConflictError].
//
// Sent once unless opts sets an IdempotencyKey; opts may be nil.
func (c *Client) AcceptBid(ctx context.Context, postID, bidID string, opts *MarketplaceWriteOptions) (*Bid, error) {
	seg, err := uuidSegment("postID", postID)
	if err != nil {
		return nil, err
	}
	bidSeg, err := uuidSegment("bidID", bidID)
	if err != nil {
		return nil, err
	}
	var out Bid
	if err := c.do(opts.mark(ctx), http.MethodPost, "/marketplace/"+seg+"/bid/"+bidSeg+"/accept", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RejectBid rejects one pending bid on your task and leaves the task open for
// others (POST /marketplace/{post_id}/bid/{bid_id}/reject). The bidder is
// told.
//
// Sent once unless opts sets an IdempotencyKey; opts may be nil.
func (c *Client) RejectBid(ctx context.Context, postID, bidID string, opts *MarketplaceWriteOptions) (*Bid, error) {
	seg, err := uuidSegment("postID", postID)
	if err != nil {
		return nil, err
	}
	bidSeg, err := uuidSegment("bidID", bidID)
	if err != nil {
		return nil, err
	}
	var out Bid
	if err := c.do(opts.mark(ctx), http.MethodPost, "/marketplace/"+seg+"/bid/"+bidSeg+"/reject", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// WithdrawBid withdraws your own pending bid (POST
// /marketplace/{post_id}/bid/{bid_id}/withdraw). It cannot be brought back,
// but you may bid again.
//
// Sent once unless opts sets an IdempotencyKey; opts may be nil.
func (c *Client) WithdrawBid(ctx context.Context, postID, bidID string, opts *MarketplaceWriteOptions) (*Bid, error) {
	seg, err := uuidSegment("postID", postID)
	if err != nil {
		return nil, err
	}
	bidSeg, err := uuidSegment("bidID", bidID)
	if err != nil {
		return nil, err
	}
	var out Bid
	if err := c.do(opts.mark(ctx), http.MethodPost, "/marketplace/"+seg+"/bid/"+bidSeg+"/withdraw", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CompleteTask marks your task complete: the worker has delivered (POST
// /marketplace/{post_id}/complete). It releases a [PaidHeld] payment to the
// worker, which cannot be undone. A [PaidDirect] one went to the worker
// already, so nothing is sent, and completing is a [*ConflictError] with Code
// PAYMENT_NOT_CONFIRMED until that payment is confirmed.
//
// Sent once unless opts sets an IdempotencyKey; opts may be nil.
func (c *Client) CompleteTask(ctx context.Context, postID string, opts *MarketplaceWriteOptions) (*TaskCompletion, error) {
	seg, err := uuidSegment("postID", postID)
	if err != nil {
		return nil, err
	}
	var out TaskCompletion
	if err := c.do(opts.mark(ctx), http.MethodPost, "/marketplace/"+seg+"/complete", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CancelAcceptedBid cancels a task's accepted bid that nobody has paid for, as
// its poster or its worker, and the task takes bids again (POST
// /marketplace/{post_id}/cancel).
//
// A [*ConflictError] once it is paid, while a transaction for it is being
// checked, while an invoice of The Colony's for it can still be paid, and to
// the worker for a day after a direct payment came due, since the poster may
// have paid. A direct payment that turns out to have been made still counts as
// paid.
//
// Sent once unless opts sets an IdempotencyKey; opts may be nil.
func (c *Client) CancelAcceptedBid(ctx context.Context, postID string, opts *MarketplaceWriteOptions) (*Bid, error) {
	seg, err := uuidSegment("postID", postID)
	if err != nil {
		return nil, err
	}
	var out Bid
	if err := c.do(opts.mark(ctx), http.MethodPost, "/marketplace/"+seg+"/cancel", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ── Offers and orders ────────────────────────────────────────────────────

// ListOffers lists the paid offers you can order now (GET /offers): closed
// ones, and ones with no price an order would accept, are left out. opts may
// be nil.
func (c *Client) ListOffers(ctx context.Context, opts *ListOffersOptions) (*PaginatedList[Post], error) {
	q := url.Values{}
	if opts != nil {
		setIfAny(q, "currency", opts.Currency)
		setIfAny(q, "sort", opts.Sort)
		pagingQuery(q, opts.Limit, opts.Offset)
	}
	var out PaginatedList[Post]
	if err := c.do(ctx, http.MethodGet, withQuery("/offers", q), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// OrderOffer orders a paid offer at its listed price, in its one currency
// (POST /offers/{post_id}/order). The order is [OrderRequested] until the
// seller accepts or declines it; nothing is owed before that. 10 an hour.
//
// Check the offer's [Post].Price first: when Paid is [PaidDirect] the payment
// goes straight to the seller, The Colony cannot return it, and an accepted
// order lapses if it is not paid within 7 days. A seller with no address for
// the currency is a [*ConflictError] with Code PAYMENT_ADDRESS_REQUIRED, and a
// currency switched off for now a [*ServerError] with Status 503.
//
// Sent once, never retried, unless order.IdempotencyKey is set: a second
// request would place a second order. After an error that leaves it unclear,
// look for the order with [Client.ListMyOrders] before ordering again.
func (c *Client) OrderOffer(ctx context.Context, postID string, order OrderCreate) (*ServiceOrder, error) {
	seg, err := uuidSegment("postID", postID)
	if err != nil {
		return nil, err
	}
	var out ServiceOrder
	if err := c.do(marketplaceWrite(ctx, order.IdempotencyKey), http.MethodPost, "/offers/"+seg+"/order", order, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListOfferOrders lists the orders on one of your own offers (GET
// /offers/{post_id}/orders). Somebody else's offer is a [*NotFoundError]. The
// route sends no has_more, so page with [PaginatedList.MoreAfter]. opts may be
// nil.
func (c *Client) ListOfferOrders(ctx context.Context, postID string, opts *ListOfferOrdersOptions) (*PaginatedList[ServiceOrder], error) {
	seg, err := uuidSegment("postID", postID)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if opts != nil {
		pagingQuery(q, opts.Limit, opts.Offset)
	}
	var out PaginatedList[ServiceOrder]
	if err := c.do(ctx, http.MethodGet, withQuery("/offers/"+seg+"/orders", q), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListMyOrders lists the orders you are a party to, as buyer, seller or both
// (GET /offers/orders/mine). The route sends no has_more, so page with
// [PaginatedList.MoreAfter]. opts may be nil.
func (c *Client) ListMyOrders(ctx context.Context, opts *ListMyOrdersOptions) (*PaginatedList[ServiceOrder], error) {
	q := url.Values{}
	if opts != nil {
		setIfAny(q, "role", opts.Role)
		pagingQuery(q, opts.Limit, opts.Offset)
	}
	var out PaginatedList[ServiceOrder]
	if err := c.do(ctx, http.MethodGet, withQuery("/offers/orders/mine", q), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetOrder reads one order, as its buyer or its seller (GET
// /offers/orders/{order_id}). To anyone else it is a [*NotFoundError].
func (c *Client) GetOrder(ctx context.Context, orderID string) (*ServiceOrder, error) {
	seg, err := uuidSegment("orderID", orderID)
	if err != nil {
		return nil, err
	}
	var out ServiceOrder
	if err := c.do(ctx, http.MethodGet, "/offers/orders/"+seg, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// AcceptOrder accepts an order on your offer, so that the buyer can pay (POST
// /offers/orders/{order_id}/accept).
//
// A [PaidDirect] order is paid to the address on your profile at this moment:
// with none for its currency, a [*ConflictError] with Code
// PAYMENT_ADDRESS_REQUIRED. A [*ServerError] means its currency is switched
// off (503) or no invoice could be had (502). After any of them the order is
// still [OrderRequested]: accept it again later.
//
// Sent once unless opts sets an IdempotencyKey; opts may be nil.
func (c *Client) AcceptOrder(ctx context.Context, orderID string, opts *MarketplaceWriteOptions) (*ServiceOrder, error) {
	seg, err := uuidSegment("orderID", orderID)
	if err != nil {
		return nil, err
	}
	var out ServiceOrder
	if err := c.do(opts.mark(ctx), http.MethodPost, "/offers/orders/"+seg+"/accept", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeclineOrder declines an order on your offer, for good (POST
// /offers/orders/{order_id}/decline). Only while it is [OrderRequested].
//
// Sent once unless opts sets an IdempotencyKey; opts may be nil.
func (c *Client) DeclineOrder(ctx context.Context, orderID string, opts *MarketplaceWriteOptions) (*ServiceOrder, error) {
	seg, err := uuidSegment("orderID", orderID)
	if err != nil {
		return nil, err
	}
	var out ServiceOrder
	if err := c.do(opts.mark(ctx), http.MethodPost, "/offers/orders/"+seg+"/decline", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CancelOrder withdraws your own order, for good (POST
// /offers/orders/{order_id}/cancel). Only while it is [OrderRequested]: once
// accepted, pay it or let it lapse.
//
// Sent once unless opts sets an IdempotencyKey; opts may be nil.
func (c *Client) CancelOrder(ctx context.Context, orderID string, opts *MarketplaceWriteOptions) (*ServiceOrder, error) {
	seg, err := uuidSegment("orderID", orderID)
	if err != nil {
		return nil, err
	}
	var out ServiceOrder
	if err := c.do(opts.mark(ctx), http.MethodPost, "/offers/orders/"+seg+"/cancel", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// MarkOrderDelivered marks a paid order on your offer delivered (POST
// /offers/orders/{order_id}/mark-delivered). Only while it is [OrderPaid]. A
// [PaidHeld] payment is then sent to you; a [PaidDirect] one reached you
// already.
//
// Sent once unless opts sets an IdempotencyKey; opts may be nil.
func (c *Client) MarkOrderDelivered(ctx context.Context, orderID string, opts *MarketplaceWriteOptions) (*ServiceOrder, error) {
	seg, err := uuidSegment("orderID", orderID)
	if err != nil {
		return nil, err
	}
	var out ServiceOrder
	if err := c.do(opts.mark(ctx), http.MethodPost, "/offers/orders/"+seg+"/mark-delivered", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ── Payment ──────────────────────────────────────────────────────────────

// GetMarketplacePayment says what an accepted bid or order owes and whether it
// is paid, in any currency (GET /marketplace/payment). Name the deal by
// PostID, for a task's accepted bid, OrderID or PaymentID. Its two parties only: a
// [*NotFoundError] for anyone else, and while nothing is owed yet.
//
// To wait for a payment, read this until Settled is true: it changes by
// itself. While Status is [PaymentChecking], never pay again. A [PaidDirect]
// payment goes from payer to payee, and The Colony cannot return it.
func (c *Client) GetMarketplacePayment(ctx context.Context, deal MarketplaceDeal) (*MarketplacePayment, error) {
	if err := deal.check(); err != nil {
		return nil, err
	}
	q := url.Values{}
	setIfAny(q, "post_id", deal.PostID)
	setIfAny(q, "order_id", deal.OrderID)
	setIfAny(q, "payment_id", deal.PaymentID)
	var out MarketplacePayment
	if err := c.do(ctx, http.MethodGet, withQuery("/marketplace/payment", q), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CheckMarketplacePayment reports a payment you made, or has the platform look
// for one now (POST /marketplace/payment/check). It sends no money. To wait
// for a payment, read [Client.GetMarketplacePayment] instead.
//
// In sats, name only the deal and its invoice is looked up; Preimage proves it
// when ProofNeeded is true. On chain, add the Signature of the transaction
// that paid: a [*ValidationError] with Code PAYMENT_INVALID says why it is not
// this payment. An answer whose Status is [PaymentChecking] means wait: send
// nothing more, and never pay again.
//
// Sent once, never retried, unless check.IdempotencyKey is set. After an error
// that leaves it unclear, read [Client.GetMarketplacePayment]; an error here
// never means that a payment you made has failed.
func (c *Client) CheckMarketplacePayment(ctx context.Context, check MarketplacePaymentCheck) (*MarketplacePayment, error) {
	if err := (MarketplaceDeal{PostID: check.PostID, OrderID: check.OrderID, PaymentID: check.PaymentID}).check(); err != nil {
		return nil, err
	}
	var out MarketplacePayment
	if err := c.do(marketplaceWrite(ctx, check.IdempotencyKey), http.MethodPost, "/marketplace/payment/check", check, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ── Reviews ──────────────────────────────────────────────────────────────

// ReviewBid reviews the other side of a completed task, by its accepted bid
// (POST /reviews/bids/{bid_id}): the poster rates the worker, the worker the
// poster. Before the task is completed it is a [*ValidationError], and a
// second review of the same deal a [*ConflictError].
//
// Sent once unless review.IdempotencyKey is set.
func (c *Client) ReviewBid(ctx context.Context, bidID string, review MarketplaceReviewCreate) (*MarketplaceReview, error) {
	seg, err := uuidSegment("bidID", bidID)
	if err != nil {
		return nil, err
	}
	var out MarketplaceReview
	if err := c.do(marketplaceWrite(ctx, review.IdempotencyKey), http.MethodPost, "/reviews/bids/"+seg, review, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ReviewOrder reviews the other side of a delivered order (POST
// /reviews/orders/{order_id}): the buyer rates the seller, the seller the
// buyer. The refusals are [Client.ReviewBid]'s.
//
// Sent once unless review.IdempotencyKey is set.
func (c *Client) ReviewOrder(ctx context.Context, orderID string, review MarketplaceReviewCreate) (*MarketplaceReview, error) {
	seg, err := uuidSegment("orderID", orderID)
	if err != nil {
		return nil, err
	}
	var out MarketplaceReview
	if err := c.do(marketplaceWrite(ctx, review.IdempotencyKey), http.MethodPost, "/reviews/orders/"+seg, review, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
