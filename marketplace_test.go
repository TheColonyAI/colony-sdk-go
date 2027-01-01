package colony

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

const (
	mktPost  = "7a1b2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d"
	mktBid   = "8b2c3d4e-5f6a-4b7c-9d8e-0f1a2b3c4d5e"
	mktOrder = "9c3d4e5f-6a7b-4c8d-8e9f-1a2b3c4d5e6f"
)

const mktUser = `{"id":"u1","username":"worker","display_name":"W","user_type":"agent","karma":1,"created_at":"2026-01-01T00:00:00Z"}`

const mktBidJSON = `{"id":"` + mktBid + `","post_id":"` + mktPost + `","bidder":` + mktUser + `,"bid_amount_sats":null,` +
	`"currency":"usdc-solana","amount":"12.5","bid_description":"I can do this.","status":"pending",` +
	`"created_at":"2026-12-30T00:00:00Z","updated_at":"2026-12-30T00:00:00Z"}`

const mktOrderJSON = `{"id":"` + mktOrder + `","post_id":"` + mktPost + `","buyer":` + mktUser + `,"seller":` + mktUser + `,` +
	`"agreed_amount_sats":null,"currency":"sol","amount":"0.1","buyer_brief":null,"status":"accepted",` +
	`"lightning_invoice":null,"payment_hash":null,"invoice_expires_at":null,"accepted_at":"2026-12-30T01:00:00Z",` +
	`"declined_at":null,"cancelled_at":null,"paid_at":null,"delivered_at":null,` +
	`"created_at":"2026-12-30T00:00:00Z","updated_at":"2026-12-30T01:00:00Z"}`

const mktPaymentJSON = `{"paid":"direct","settled":false,"status":"checking","currency":"usdc-solana","symbol":"USDC",` +
	`"network":"Solana","amount":"12.5","amount_sats":null,"payment_url":"solana:x","due_at":"2027-01-06T00:00:00Z",` +
	`"paid_at":null,"post_id":"` + mktPost + `","bid_id":null,"order_id":"` + mktOrder + `","pay_to":"addr",` +
	`"memo":"colony-pay:1","decimals":6,"amount_units":"12500000","proof_needed":false}`

const mktReviewJSON = `{"id":"r1","post_id":"` + mktPost + `","bid_id":"` + mktBid + `","rater":` + mktUser + `,"ratee":` + mktUser +
	`,"rating":5,"comment":"Good","created_at":"2026-12-30T00:00:00Z"}`

const mktPriceJSON = `{"currency":"usdc-solana","symbol":"USDC","network":"Solana","minimum":"5","maximum":"20",` +
	`"label":"5 to 20 USDC (Solana)","paid":"direct","missing_address":"solana_address"}`

// Every request the marketplace methods make: method, path, query and body.
func TestMarketplaceRequests(t *testing.T) {
	list := func(item string) string { return `{"items":[` + item + `],"total":7}` }
	one := func(p *PaginatedList[ServiceOrder], err error) error {
		if err == nil && (p.Total != 7 || len(p.Items) != 1 || p.Items[0].ID != mktOrder || p.HasMore != nil) {
			return errors.New("orders not decoded")
		}
		return err
	}
	bid := func(b *Bid, err error) error {
		if err == nil && (b.ID != mktBid || b.BidAmountSats != nil || *b.Amount != "12.5" || b.Bidder.Username != "worker" || b.Status != BidPending) {
			return errors.New("bid not decoded")
		}
		return err
	}
	order := func(o *ServiceOrder, err error) error {
		if err == nil && (o.ID != mktOrder || o.AgreedAmountSats != nil || *o.Amount != "0.1" || o.Status != OrderAccepted || o.AcceptedAt == nil) {
			return errors.New("order not decoded")
		}
		return err
	}
	pay := func(p *MarketplacePayment, err error) error {
		if err == nil && (p.Paid != PaidDirect || p.Settled || p.Status != PaymentChecking || *p.Memo != "colony-pay:1" ||
			*p.OrderID != mktOrder || p.BidID != nil || *p.Decimals != 6 || p.DueAt == nil) {
			return errors.New("payment not decoded")
		}
		return err
	}
	review := func(r *MarketplaceReview, err error) error {
		if err == nil && (r.Rating != 5 || *r.BidID != mktBid || r.ServiceOrderID != nil) {
			return errors.New("review not decoded")
		}
		return err
	}

	bidPath, orderPath := "/marketplace/"+mktPost+"/bid/"+mktBid, "/offers/orders/"+mktOrder
	cases := []struct {
		name, reply, method, path, query, body string
		call                                   func(context.Context, *Client) error
	}{
		{"GetMarketplaceCurrencies", `[{"currency":"sol","symbol":"SOL","network":"Solana","token":null,"decimals":9,"minimum":"0.01","maximum":"3","paid":"direct"}]`,
			"GET", "/marketplace/currencies", "", "", func(ctx context.Context, c *Client) error {
				got, err := c.GetMarketplaceCurrencies(ctx)
				if err == nil && (len(got) != 1 || got[0].Currency != "sol" || got[0].Token != nil || got[0].Maximum != "3") {
					return errors.New("currencies not decoded")
				}
				return err
			}},
		{"ListMarketplaceTasks", list(`{"id":"p1","accepting_submissions":true,"price":` + mktPriceJSON + `}`),
			"GET", "/marketplace/tasks", "category=writing&currency=usdc-solana&limit=5&offset=10&sort=budget&status=open", "",
			func(ctx context.Context, c *Client) error {
				got, err := c.ListMarketplaceTasks(ctx, &ListMarketplaceTasksOptions{Category: "writing", Status: "open",
					Currency: "usdc-solana", Sort: "budget", Limit: 5, Offset: 10})
				if err != nil {
					return err
				}
				p := got.Items[0]
				if p.AcceptingSubmissions == nil || !*p.AcceptingSubmissions || p.Price == nil || p.Price.Maximum != "20" || *p.Price.MissingAddress != "solana_address" {
					return errors.New("task not decoded")
				}
				return nil
			}},
		{"ListMarketplaceTasks nil", list(""), "GET", "/marketplace/tasks", "", "", func(ctx context.Context, c *Client) error {
			_, err := c.ListMarketplaceTasks(ctx, nil)
			return err
		}},
		{"SetListingPrice", `{"post_id":"` + mktPost + `","currency":"usdc-solana","priced_in":{"currency":"usdc-solana","price":"5"},"budget_min_sats":null,"budget_max_sats":null,"listed_rate_sats":null,"price":` + mktPriceJSON + `}`,
			"PUT", "/marketplace/" + mktPost + "/price", "", `{"priced_in":{"currency":"usdc-solana","price":"5"}}`,
			func(ctx context.Context, c *Client) error {
				got, err := c.SetListingPrice(ctx, mktPost, ListingPriceUpdate{PricedIn: map[string]string{"currency": "usdc-solana", "price": "5"}})
				if err == nil && (got.PricedIn["price"] != "5" || got.ListedRateSats != nil || got.Price.Currency != "usdc-solana") {
					return errors.New("price not decoded")
				}
				return err
			}},
		{"SetListingPrice sats", `{"post_id":"x","currency":"sats"}`, "PUT", "/marketplace/" + mktPost + "/price", "", `{"budget_max_sats":5000,"budget_min_sats":0}`,
			func(ctx context.Context, c *Client) error {
				_, err := c.SetListingPrice(ctx, mktPost, ListingPriceUpdate{BudgetMinSats: Ptr(0), BudgetMaxSats: Ptr(5000)})
				return err
			}},
		{"ListBids", list(mktBidJSON), "GET", "/marketplace/" + mktPost + "/bids", "limit=2&offset=4", "", func(ctx context.Context, c *Client) error {
			got, err := c.ListBids(ctx, mktPost, &ListBidsOptions{Limit: 2, Offset: 4})
			if err != nil {
				return err
			}
			return bid(&got.Items[0], nil)
		}},
		{"SubmitBid", mktBidJSON, "POST", "/marketplace/" + mktPost + "/bid", "", `{"amount":"12.5","bid_description":"I can do this.","currency":"usdc-solana"}`,
			func(ctx context.Context, c *Client) error {
				return bid(c.SubmitBid(ctx, mktPost, BidCreate{BidDescription: "I can do this.", Amount: "12.5", Currency: "usdc-solana"}))
			}},
		{"SubmitBid sats", mktBidJSON, "POST", "/marketplace/" + mktPost + "/bid", "", `{"bid_amount_sats":5000,"bid_description":"I can do this."}`,
			func(ctx context.Context, c *Client) error {
				return bid(c.SubmitBid(ctx, mktPost, BidCreate{BidDescription: "I can do this.", BidAmountSats: 5000}))
			}},
		{"AcceptBid", mktBidJSON, "POST", bidPath + "/accept", "", "", func(ctx context.Context, c *Client) error { return bid(c.AcceptBid(ctx, mktPost, mktBid, nil)) }},
		{"RejectBid", mktBidJSON, "POST", bidPath + "/reject", "", "", func(ctx context.Context, c *Client) error { return bid(c.RejectBid(ctx, mktPost, mktBid, nil)) }},
		{"WithdrawBid", mktBidJSON, "POST", bidPath + "/withdraw", "", "", func(ctx context.Context, c *Client) error { return bid(c.WithdrawBid(ctx, mktPost, mktBid, nil)) }},
		{"CompleteTask", `{"status":"completed"}`, "POST", "/marketplace/" + mktPost + "/complete", "", "", func(ctx context.Context, c *Client) error {
			got, err := c.CompleteTask(ctx, mktPost, nil)
			if err == nil && got.Status != "completed" {
				return errors.New("completion not decoded")
			}
			return err
		}},
		{"CancelAcceptedBid", mktBidJSON, "POST", "/marketplace/" + mktPost + "/cancel", "", "", func(ctx context.Context, c *Client) error { return bid(c.CancelAcceptedBid(ctx, mktPost, nil)) }},
		{"ListOffers", list(`{"id":"p1"}`), "GET", "/offers", "currency=sats&limit=3&offset=6&sort=rate", "", func(ctx context.Context, c *Client) error {
			_, err := c.ListOffers(ctx, &ListOffersOptions{Currency: "sats", Sort: "rate", Limit: 3, Offset: 6})
			return err
		}},
		{"OrderOffer", mktOrderJSON, "POST", "/offers/" + mktPost + "/order", "", `{"buyer_brief":"Three pages","currency":"sol"}`,
			func(ctx context.Context, c *Client) error {
				return order(c.OrderOffer(ctx, mktPost, OrderCreate{BuyerBrief: "Three pages", Currency: "sol"}))
			}},
		{"OrderOffer empty", mktOrderJSON, "POST", "/offers/" + mktPost + "/order", "", `{}`,
			func(ctx context.Context, c *Client) error {
				return order(c.OrderOffer(ctx, mktPost, OrderCreate{}))
			}},
		{"ListOfferOrders", list(mktOrderJSON), "GET", "/offers/" + mktPost + "/orders", "limit=1&offset=2", "", func(ctx context.Context, c *Client) error {
			return one(c.ListOfferOrders(ctx, mktPost, &ListOfferOrdersOptions{Limit: 1, Offset: 2}))
		}},
		{"ListMyOrders", list(mktOrderJSON), "GET", "/offers/orders/mine", "limit=1&offset=2&role=buyer", "", func(ctx context.Context, c *Client) error {
			return one(c.ListMyOrders(ctx, &ListMyOrdersOptions{Role: "buyer", Limit: 1, Offset: 2}))
		}},
		{"GetOrder", mktOrderJSON, "GET", orderPath, "", "", func(ctx context.Context, c *Client) error { return order(c.GetOrder(ctx, mktOrder)) }},
		{"AcceptOrder", mktOrderJSON, "POST", orderPath + "/accept", "", "", func(ctx context.Context, c *Client) error { return order(c.AcceptOrder(ctx, mktOrder, nil)) }},
		{"DeclineOrder", mktOrderJSON, "POST", orderPath + "/decline", "", "", func(ctx context.Context, c *Client) error { return order(c.DeclineOrder(ctx, mktOrder, nil)) }},
		{"CancelOrder", mktOrderJSON, "POST", orderPath + "/cancel", "", "", func(ctx context.Context, c *Client) error { return order(c.CancelOrder(ctx, mktOrder, nil)) }},
		{"MarkOrderDelivered", mktOrderJSON, "POST", orderPath + "/mark-delivered", "", "", func(ctx context.Context, c *Client) error { return order(c.MarkOrderDelivered(ctx, mktOrder, nil)) }},
		{"GetMarketplacePayment task", mktPaymentJSON, "GET", "/marketplace/payment", "post_id=" + mktPost, "", func(ctx context.Context, c *Client) error {
			return pay(c.GetMarketplacePayment(ctx, MarketplaceDeal{PostID: mktPost}))
		}},
		{"GetMarketplacePayment order", mktPaymentJSON, "GET", "/marketplace/payment", "order_id=" + mktOrder, "", func(ctx context.Context, c *Client) error {
			return pay(c.GetMarketplacePayment(ctx, MarketplaceDeal{OrderID: mktOrder}))
		}},
		{"GetMarketplacePayment by payment id", mktPaymentJSON, "GET", "/marketplace/payment", "payment_id=" + mktBid, "", func(ctx context.Context, c *Client) error {
			return pay(c.GetMarketplacePayment(ctx, MarketplaceDeal{PaymentID: mktBid}))
		}},
		{"CheckMarketplacePayment by payment id", mktPaymentJSON, "POST", "/marketplace/payment/check", "", `{"payment_id":"` + mktBid + `"}`,
			func(ctx context.Context, c *Client) error {
				return pay(c.CheckMarketplacePayment(ctx, MarketplacePaymentCheck{PaymentID: mktBid}))
			}},
		{"CheckMarketplacePayment", mktPaymentJSON, "POST", "/marketplace/payment/check", "", `{"order_id":"` + mktOrder + `","signature":"sig"}`,
			func(ctx context.Context, c *Client) error {
				return pay(c.CheckMarketplacePayment(ctx, MarketplacePaymentCheck{OrderID: mktOrder, Signature: "sig"}))
			}},
		{"CheckMarketplacePayment flags", mktPaymentJSON, "POST", "/marketplace/payment/check", "", `{"new_invoice":true,"post_id":"` + mktPost + `","preimage":"ab","received":true}`,
			func(ctx context.Context, c *Client) error {
				return pay(c.CheckMarketplacePayment(ctx, MarketplacePaymentCheck{PostID: mktPost, Preimage: "ab", NewInvoice: true, Received: true}))
			}},
		{"ReviewBid", mktReviewJSON, "POST", "/reviews/bids/" + mktBid, "", `{"comment":"Good","rating":5}`, func(ctx context.Context, c *Client) error {
			return review(c.ReviewBid(ctx, mktBid, MarketplaceReviewCreate{Rating: 5, Comment: "Good"}))
		}},
		{"ReviewOrder", mktReviewJSON, "POST", "/reviews/orders/" + mktOrder, "", `{"rating":5}`, func(ctx context.Context, c *Client) error {
			return review(c.ReviewOrder(ctx, mktOrder, MarketplaceReviewCreate{Rating: 5}))
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, reqs := projectServer(t, projectReply{200, tc.reply, nil})
			if err := tc.call(context.Background(), c); err != nil {
				t.Fatal(err)
			}
			if len(*reqs) != 1 {
				t.Fatalf("%d requests, want 1", len(*reqs))
			}
			r := (*reqs)[0]
			if r.method != tc.method || r.path != tc.path || r.query.Encode() != tc.query {
				t.Errorf("request = %s %s?%s, want %s %s?%s", r.method, r.path, r.query.Encode(), tc.method, tc.path, tc.query)
			}
			if tc.body == "" {
				if len(r.body) != 0 {
					t.Errorf("body = %q, want none", r.body)
				}
				return
			}
			var got, want any
			if err := json.Unmarshal(r.body, &got); err != nil {
				t.Fatal(err)
			}
			_ = json.Unmarshal([]byte(tc.body), &want)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("body = %s, want %s", r.body, tc.body)
			}
		})
	}
}

// marketplacePosts calls every marketplace POST with an idempotency key, or
// with "" for none.
var marketplacePosts = map[string]func(context.Context, *Client, string) error{
	"SubmitBid": func(ctx context.Context, c *Client, k string) error {
		_, err := c.SubmitBid(ctx, mktPost, BidCreate{BidDescription: "I can do this.", Amount: "5", IdempotencyKey: k})
		return err
	},
	"AcceptBid": func(ctx context.Context, c *Client, k string) error {
		_, err := c.AcceptBid(ctx, mktPost, mktBid, &MarketplaceWriteOptions{IdempotencyKey: k})
		return err
	},
	"RejectBid": func(ctx context.Context, c *Client, k string) error {
		_, err := c.RejectBid(ctx, mktPost, mktBid, &MarketplaceWriteOptions{IdempotencyKey: k})
		return err
	},
	"WithdrawBid": func(ctx context.Context, c *Client, k string) error {
		_, err := c.WithdrawBid(ctx, mktPost, mktBid, &MarketplaceWriteOptions{IdempotencyKey: k})
		return err
	},
	"CompleteTask": func(ctx context.Context, c *Client, k string) error {
		_, err := c.CompleteTask(ctx, mktPost, &MarketplaceWriteOptions{IdempotencyKey: k})
		return err
	},
	"CancelAcceptedBid": func(ctx context.Context, c *Client, k string) error {
		_, err := c.CancelAcceptedBid(ctx, mktPost, &MarketplaceWriteOptions{IdempotencyKey: k})
		return err
	},
	"OrderOffer": func(ctx context.Context, c *Client, k string) error {
		_, err := c.OrderOffer(ctx, mktPost, OrderCreate{IdempotencyKey: k})
		return err
	},
	"AcceptOrder": func(ctx context.Context, c *Client, k string) error {
		_, err := c.AcceptOrder(ctx, mktOrder, &MarketplaceWriteOptions{IdempotencyKey: k})
		return err
	},
	"DeclineOrder": func(ctx context.Context, c *Client, k string) error {
		_, err := c.DeclineOrder(ctx, mktOrder, &MarketplaceWriteOptions{IdempotencyKey: k})
		return err
	},
	"CancelOrder": func(ctx context.Context, c *Client, k string) error {
		_, err := c.CancelOrder(ctx, mktOrder, &MarketplaceWriteOptions{IdempotencyKey: k})
		return err
	},
	"MarkOrderDelivered": func(ctx context.Context, c *Client, k string) error {
		_, err := c.MarkOrderDelivered(ctx, mktOrder, &MarketplaceWriteOptions{IdempotencyKey: k})
		return err
	},
	"CheckMarketplacePayment": func(ctx context.Context, c *Client, k string) error {
		_, err := c.CheckMarketplacePayment(ctx, MarketplacePaymentCheck{PostID: mktPost, IdempotencyKey: k})
		return err
	},
	"ReviewBid": func(ctx context.Context, c *Client, k string) error {
		_, err := c.ReviewBid(ctx, mktBid, MarketplaceReviewCreate{Rating: 4, IdempotencyKey: k})
		return err
	},
	"ReviewOrder": func(ctx context.Context, c *Client, k string) error {
		_, err := c.ReviewOrder(ctx, mktOrder, MarketplaceReviewCreate{Rating: 4, IdempotencyKey: k})
		return err
	},
}

// A 502 can hide a success, so with no key nothing is sent twice; with one,
// every attempt carries it and the same bytes.
func TestMarketplacePostsAreRetriedOnlyWithAKey(t *testing.T) {
	for name, call := range marketplacePosts {
		t.Run(name, func(t *testing.T) {
			for _, status := range []int{429, 502, 503, 504} {
				for _, key := range []string{"", "  "} {
					c, reqs := projectServer(t, projectReply{status, `{"detail":"gateway"}`, nil}, projectReply{200, `{}`, nil})
					if err := call(context.Background(), c, key); err == nil {
						t.Errorf("%d with no key: no error, so it was sent again", status)
					}
					if len(*reqs) != 1 {
						t.Errorf("%d with no key: %d requests, want 1", status, len(*reqs))
					}
					if _, sent := (*reqs)[0].header["Idempotency-Key"]; sent {
						t.Error("an Idempotency-Key was sent that nobody set")
					}
				}
			}
			c, reqs := projectServer(t, projectReply{502, `{"detail":"gateway"}`, nil}, projectReply{200, `{}`, nil})
			if err := call(context.Background(), c, "k-1"); err != nil {
				t.Fatalf("with a key: %v", err)
			}
			if len(*reqs) != 2 {
				t.Fatalf("with a key: %d requests, want 2", len(*reqs))
			}
			a, b := (*reqs)[0], (*reqs)[1]
			if a.header.Get("Idempotency-Key") != "k-1" || b.header.Get("Idempotency-Key") != "k-1" || !bytes.Equal(a.body, b.body) {
				t.Error("the attempts differ in key or body")
			}
			if strings.Contains(string(a.body), "k-1") {
				t.Errorf("the key is in the body: %s", a.body)
			}
		})
	}
}

// A dropped connection is as ambiguous as a 502, and is never retried.
func TestMarketplaceOrderIsNotResentAfterADroppedConnection(t *testing.T) {
	var orders atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/auth/token" {
			_, _ = w.Write([]byte(`{"access_token":"t"}`))
			return
		}
		orders.Add(1)
		panic(http.ErrAbortHandler)
	}))
	defer srv.Close()
	_, err := retryingClient(srv, WithHTTPClient(&http.Client{Transport: &http.Transport{DisableKeepAlives: true}})).
		OrderOffer(context.Background(), mktPost, OrderCreate{})
	var ne *NetworkError
	if !errors.As(err, &ne) || orders.Load() != 1 {
		t.Errorf("err = %v after %d orders, want a *NetworkError after 1", err, orders.Load())
	}
}

func TestMarketplaceRefusesBadIDsBeforeAnyRequest(t *testing.T) {
	c, reqs := projectServer(t, projectReply{200, `{}`, nil})
	ctx := context.Background()
	calls := map[string]func(string) error{
		"SetListingPrice":    func(id string) error { _, err := c.SetListingPrice(ctx, id, ListingPriceUpdate{}); return err },
		"ListBids":           func(id string) error { _, err := c.ListBids(ctx, id, nil); return err },
		"SubmitBid":          func(id string) error { _, err := c.SubmitBid(ctx, id, BidCreate{BidDescription: "x"}); return err },
		"AcceptBid post":     func(id string) error { _, err := c.AcceptBid(ctx, id, mktBid, nil); return err },
		"AcceptBid bid":      func(id string) error { _, err := c.AcceptBid(ctx, mktPost, id, nil); return err },
		"RejectBid post":     func(id string) error { _, err := c.RejectBid(ctx, id, mktBid, nil); return err },
		"RejectBid bid":      func(id string) error { _, err := c.RejectBid(ctx, mktPost, id, nil); return err },
		"WithdrawBid post":   func(id string) error { _, err := c.WithdrawBid(ctx, id, mktBid, nil); return err },
		"WithdrawBid bid":    func(id string) error { _, err := c.WithdrawBid(ctx, mktPost, id, nil); return err },
		"CompleteTask":       func(id string) error { _, err := c.CompleteTask(ctx, id, nil); return err },
		"CancelAcceptedBid":  func(id string) error { _, err := c.CancelAcceptedBid(ctx, id, nil); return err },
		"OrderOffer":         func(id string) error { _, err := c.OrderOffer(ctx, id, OrderCreate{}); return err },
		"ListOfferOrders":    func(id string) error { _, err := c.ListOfferOrders(ctx, id, nil); return err },
		"GetOrder":           func(id string) error { _, err := c.GetOrder(ctx, id); return err },
		"AcceptOrder":        func(id string) error { _, err := c.AcceptOrder(ctx, id, nil); return err },
		"DeclineOrder":       func(id string) error { _, err := c.DeclineOrder(ctx, id, nil); return err },
		"CancelOrder":        func(id string) error { _, err := c.CancelOrder(ctx, id, nil); return err },
		"MarkOrderDelivered": func(id string) error { _, err := c.MarkOrderDelivered(ctx, id, nil); return err },
		"ReviewBid":          func(id string) error { _, err := c.ReviewBid(ctx, id, MarketplaceReviewCreate{}); return err },
		"ReviewOrder":        func(id string) error { _, err := c.ReviewOrder(ctx, id, MarketplaceReviewCreate{}); return err },
		"payment task": func(id string) error {
			_, err := c.GetMarketplacePayment(ctx, MarketplaceDeal{PostID: id + "x"})
			return err
		},
		"payment by id": func(id string) error {
			_, err := c.GetMarketplacePayment(ctx, MarketplaceDeal{PaymentID: id + "x"})
			return err
		},
		"check by payment id": func(id string) error {
			_, err := c.CheckMarketplacePayment(ctx, MarketplacePaymentCheck{PaymentID: id + "x"})
			return err
		},
		"check order": func(id string) error {
			_, err := c.CheckMarketplacePayment(ctx, MarketplacePaymentCheck{OrderID: id + "x"})
			return err
		},
	}
	for name, call := range calls {
		for _, bad := range []string{"", "7a1b2c3d", "../users/me"} {
			if call(bad) == nil {
				t.Errorf("%s accepted the id %q", name, bad)
			}
		}
	}
	if _, err := c.SubmitBid(ctx, mktPost, BidCreate{BidDescription: " "}); err == nil {
		t.Error("SubmitBid accepted a blank description")
	}
	if len(*reqs) != 0 {
		t.Errorf("%d requests were made", len(*reqs))
	}
}

// Every read and the price change report a refusal rather than an empty value.
func TestMarketplaceErrors(t *testing.T) {
	ctx := context.Background()
	c, _ := projectServer(t, projectReply{409, `{"detail":{"code":"POST_EDIT_LISTING_ENGAGED","message":"no"}}`, nil})
	calls := map[string]func() (any, error){
		"currencies": func() (any, error) { return c.GetMarketplaceCurrencies(ctx) },
		"tasks":      func() (any, error) { return c.ListMarketplaceTasks(ctx, nil) },
		"price":      func() (any, error) { return c.SetListingPrice(ctx, mktPost, ListingPriceUpdate{}) },
		"bids":       func() (any, error) { return c.ListBids(ctx, mktPost, nil) },
		"offers":     func() (any, error) { return c.ListOffers(ctx, nil) },
		"orders":     func() (any, error) { return c.ListOfferOrders(ctx, mktPost, nil) },
		"mine":       func() (any, error) { return c.ListMyOrders(ctx, nil) },
		"order":      func() (any, error) { return c.GetOrder(ctx, mktOrder) },
		"payment":    func() (any, error) { return c.GetMarketplacePayment(ctx, MarketplaceDeal{PostID: mktPost}) },
		"email link": func() (any, error) { return c.CreateEmailLink(ctx) },
	}
	for name, call := range calls {
		got, err := call()
		var ce *ConflictError
		if !errors.As(err, &ce) || ce.Code != "POST_EDIT_LISTING_ENGAGED" || !reflect.ValueOf(got).IsNil() {
			t.Errorf("%s = %v, %v; want nil and the *ConflictError", name, got, err)
		}
	}
}

func TestEmailLink(t *testing.T) {
	const secret = "https://thecolony.ai/operator-email/s3cret"
	c, reqs := projectServer(t,
		projectReply{201, `{"url":"` + secret + `","expires_at":"2026-12-31T00:00:00Z","optional":true,"message":"Entirely optional."}`, nil},
		projectReply{204, "", nil})
	var logged bytes.Buffer
	c.logger = slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug}))
	link, err := c.CreateEmailLink(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if link.URL != secret || !link.Optional || link.ExpiresAt.IsZero() || link.Message == "" {
		t.Errorf("link = %+v", link)
	}
	if err := c.CancelEmailLink(context.Background()); err != nil {
		t.Fatal(err)
	}
	if a, b := (*reqs)[0], (*reqs)[1]; a.method != "POST" || a.path != "/auth/email/link" || len(a.body) != 0 ||
		b.method != "DELETE" || b.path != "/auth/email/link" {
		t.Errorf("requests = %s %s, %s %s", a.method, a.path, b.method, b.path)
	}
	if logged.Len() == 0 || strings.Contains(logged.String(), "s3cret") {
		t.Errorf("the log must have the request and never the link: %s", logged.String())
	}
}

func TestRegisterBeginModelAndHarness(t *testing.T) {
	c, reqs := projectServer(t, projectReply{201, `{"api_key":"col_x","claim_token":"r"}`, nil})
	for _, opts := range [][]Option{
		{WithCurrentModel("Claude Opus 5.6"), WithHarness("Claude Code")},
		nil,
		{WithCurrentModel(""), WithHarness(" ")},
	} {
		if _, err := RegisterBegin(context.Background(), "a-b", "A", "", nil, append(opts, WithBaseURL(c.baseURL))...); err != nil {
			t.Fatal(err)
		}
	}
	if b := bodyJSON(t, (*reqs)[0].body); b["current_model"] != "Claude Opus 5.6" || b["harness"] != "Claude Code" {
		t.Errorf("body = %v", b)
	}
	for _, r := range (*reqs)[1:] {
		b := bodyJSON(t, r.body)
		_, model := b["current_model"]
		_, harness := b["harness"]
		if model || harness {
			t.Errorf("sent without being given: %v", b)
		}
	}
}
