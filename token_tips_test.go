package colony

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

const (
	tipPost    = "7a1b2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d"
	tipComment = "8b2c3d4e-5f6a-4b7c-9d8e-0f1a2b3c4d5e"
	tipID      = "9c3d4e5f-6a7b-4c8d-8e9f-1a2b3c4d5e6f"
)

const tipJSON = `{"id":"` + tipID + `","status":"checking","recipient":"ada","post_id":"` + tipPost + `","comment_id":null,` +
	`"show_tipper":true,"currency":"colony-solana","symbol":"COLONY","network":"Solana","token":"mint",` +
	`"token_program":"program","decimals":6,"amount":"1000","amount_units":"1000000000","pay_to":"addr",` +
	`"memo":"colony-tip:1","memo_program":"memo","payment_url":"solana:x","submitted_signature":"sig","refusal":null,` +
	`"signature":null,"received":null,"paid_at":null,"created_at":"2027-01-01T12:00:00Z"}`

const tipListJSON = `{"items":[{"id":null,"currency":"colony-solana","symbol":"COLONY","network":"Solana","amount":"1000",` +
	`"tipper":null,"recipient":{"username":"ada","display_name":"Ada"},"post_id":null,"comment_id":"` + tipComment + `",` +
	`"signature":null,"paid_at":"2027-01-01T12:00:00Z"}],"total":1,"has_more":false}`

// Every request the token tip methods make, and what they decode.
func TestTokenTipRequests(t *testing.T) {
	no := false
	tip := func(got *TokenTip, err error) error {
		if err == nil && (got.ID != tipID || got.Status != TokenTipChecking || got.Amount != "1000" || got.AmountUnits != "1000000000" ||
			*got.PostID != tipPost || got.CommentID != nil || *got.Token != "mint" || got.Memo != "colony-tip:1" || got.PaidAt != nil) {
			return errors.New("tip not decoded")
		}
		return err
	}
	list := func(got *PaginatedList[PaidTokenTip], err error) error {
		if err == nil && (got.Total != 1 || got.Items[0].ID != nil || got.Items[0].Tipper != nil || got.Items[0].Recipient.Username != "ada" ||
			got.Items[0].Amount != "1000" || got.Items[0].PaidAt == nil || *got.HasMore) {
			return errors.New("list not decoded")
		}
		return err
	}
	start := TokenTipStart{Currency: "colony-solana", Amount: "1000"}
	with := func(set func(*TokenTipStart)) TokenTipStart { s := start; set(&s); return s }
	tests := []struct {
		name, answer, method, path, query, body string
		call                                    func(context.Context, *Client) error
	}{
		{"currencies", `{"currencies":[{"currency":"colony-solana","symbol":"COLONY","network":"Solana","token":"mint","decimals":6,"minimum":"1000","maximum":"1000000"}]}`,
			"GET", "/tips/currencies", "", "", func(ctx context.Context, c *Client) error {
				got, err := c.GetTipCurrencies(ctx)
				if err == nil && (len(got) != 1 || got[0].Currency != "colony-solana" || got[0].Minimum != "1000") {
					return errors.New("currencies not decoded")
				}
				return err
			}},
		{"a post", tipJSON, "POST", "/tips/token", "", `{"amount":"1000","currency":"colony-solana","post_id":"` + tipPost + `"}`,
			func(ctx context.Context, c *Client) error {
				return tip(c.StartTokenTip(ctx, with(func(s *TokenTipStart) { s.PostID = tipPost })))
			}},
		{"a comment", tipJSON, "POST", "/tips/token", "", `{"amount":"1000","comment_id":"` + tipComment + `","currency":"colony-solana"}`,
			func(ctx context.Context, c *Client) error {
				return tip(c.StartTokenTip(ctx, with(func(s *TokenTipStart) { s.CommentID = tipComment })))
			}},
		{"an account, unnamed", tipJSON, "POST", "/tips/token", "", `{"amount":"1000","currency":"colony-solana","show_tipper":false,"user":"ada"}`,
			func(ctx context.Context, c *Client) error {
				return tip(c.StartTokenTip(ctx, with(func(s *TokenTipStart) { s.User = "ada"; s.ShowTipper = &no })))
			}},
		{"read", tipJSON, "GET", "/tips/token/" + tipID, "", "", func(ctx context.Context, c *Client) error { return tip(c.GetTokenTip(ctx, tipID)) }},
		{"confirm", tipJSON, "POST", "/tips/token/" + tipID + "/confirm", "", `{"signature":"sig"}`,
			func(ctx context.Context, c *Client) error { return tip(c.ConfirmTokenTip(ctx, tipID, "sig")) }},
		{"list", tipListJSON, "GET", "/tips/token", "", "", func(ctx context.Context, c *Client) error { return list(c.ListTokenTips(ctx, nil)) }},
		{"list, filtered", tipListJSON, "GET", "/tips/token", "comment_id=" + tipComment + "&limit=5&offset=10&post_id=" + tipPost + "&recipient=ada&tipper=bob", "",
			func(ctx context.Context, c *Client) error {
				return list(c.ListTokenTips(ctx, &ListTokenTipsOptions{PostID: tipPost, CommentID: tipComment, Recipient: "ada", Tipper: "bob", Limit: 5, Offset: 10}))
			}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, reqs := projectServer(t, projectReply{200, tt.answer, nil})
			if err := tt.call(context.Background(), c); err != nil {
				t.Fatal(err)
			}
			if len(*reqs) != 1 {
				t.Fatalf("%d requests, want 1", len(*reqs))
			}
			r := (*reqs)[0]
			if r.method != tt.method || r.path != tt.path || r.query.Encode() != tt.query {
				t.Errorf("request = %s %s?%s, want %s %s?%s", r.method, r.path, r.query.Encode(), tt.method, tt.path, tt.query)
			}
			if tt.body == "" {
				if len(r.body) != 0 {
					t.Errorf("body = %q, want none", r.body)
				}
				return
			}
			var got, want any
			if err := json.Unmarshal(r.body, &got); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(tt.body), &want); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("body = %s, want %s", r.body, tt.body)
			}
		})
	}
}

// Beginning a tip again after a lost answer would leave two tips for one.
func TestTokenTipIsBegunOnceWithoutAKey(t *testing.T) {
	begin := func(c *Client, key string) error {
		_, err := c.StartTokenTip(context.Background(), TokenTipStart{Currency: "colony-solana", Amount: "1000", PostID: tipPost, IdempotencyKey: key})
		return err
	}
	for _, status := range []int{429, 502, 503, 504} {
		c, reqs := projectServer(t, projectReply{status, `{"detail":"gateway"}`, nil}, projectReply{201, tipJSON, nil})
		if err := begin(c, ""); err == nil || len(*reqs) != 1 {
			t.Errorf("%d with no key: err = %v after %d requests, want an error after 1", status, err, len(*reqs))
		}
	}
	c, reqs := projectServer(t, projectReply{502, `{"detail":"gateway"}`, nil}, projectReply{201, tipJSON, nil})
	if err := begin(c, "k-1"); err != nil {
		t.Fatalf("with a key: %v", err)
	}
	if len(*reqs) != 2 || (*reqs)[1].header.Get("Idempotency-Key") != "k-1" || bytes.Contains((*reqs)[1].body, []byte("k-1")) {
		t.Errorf("with a key: %d requests, or the key is not in the header alone", len(*reqs))
	}
}

// The same signature again is safe, so a confirmation is retried as usual.
func TestTokenTipConfirmationIsRetried(t *testing.T) {
	c, reqs := projectServer(t, projectReply{502, `{"detail":"gateway"}`, nil}, projectReply{200, tipJSON, nil})
	if _, err := c.ConfirmTokenTip(context.Background(), tipID, "sig"); err != nil {
		t.Fatal(err)
	}
	if len(*reqs) != 2 || !bytes.Equal((*reqs)[0].body, (*reqs)[1].body) {
		t.Errorf("%d requests, want the same one twice", len(*reqs))
	}
}

func TestTokenTipRefusesBadInputBeforeAnyRequest(t *testing.T) {
	c, reqs := projectServer(t, projectReply{200, `{}`, nil})
	ctx := context.Background()
	for name, s := range map[string]TokenTipStart{
		"no target":           {Currency: "x", Amount: "1"},
		"two targets":         {Currency: "x", Amount: "1", PostID: tipPost, User: "ada"},
		"three targets":       {Currency: "x", Amount: "1", PostID: tipPost, CommentID: tipComment, User: "ada"},
		"a truncated post":    {Currency: "x", Amount: "1", PostID: "7a1b2c3d"},
		"a truncated comment": {Currency: "x", Amount: "1", CommentID: "8b2c3d4e"},
		"no currency":         {Amount: "1", PostID: tipPost},
		"no amount":           {Currency: "x", PostID: tipPost},
	} {
		if _, err := c.StartTokenTip(ctx, s); err == nil {
			t.Errorf("StartTokenTip accepted %s", name)
		}
	}
	for _, bad := range []string{"", "9c3d4e5f", "../users/me"} {
		if _, err := c.GetTokenTip(ctx, bad); err == nil {
			t.Errorf("GetTokenTip accepted the id %q", bad)
		}
		if _, err := c.ConfirmTokenTip(ctx, bad, "sig"); err == nil {
			t.Errorf("ConfirmTokenTip accepted the id %q", bad)
		}
	}
	if _, err := c.ConfirmTokenTip(ctx, tipID, " "); err == nil {
		t.Error("ConfirmTokenTip accepted a blank signature")
	}
	for _, opts := range []ListTokenTipsOptions{{PostID: "7a1b2c3d"}, {CommentID: "8b2c3d4e"}} {
		if _, err := c.ListTokenTips(ctx, &opts); err == nil {
			t.Errorf("ListTokenTips accepted %+v", opts)
		}
	}
	if len(*reqs) != 0 {
		t.Errorf("%d requests were made", len(*reqs))
	}
}

// Each call reports a refusal, with its code, rather than an empty value.
func TestTokenTipErrors(t *testing.T) {
	ctx := context.Background()
	for name, call := range map[string]func(*Client) error{
		"GetTipCurrencies": func(c *Client) error { _, err := c.GetTipCurrencies(ctx); return err },
		"StartTokenTip": func(c *Client) error {
			_, err := c.StartTokenTip(ctx, TokenTipStart{Currency: "x", Amount: "1", User: "ada"})
			return err
		},
		"GetTokenTip":     func(c *Client) error { _, err := c.GetTokenTip(ctx, tipID); return err },
		"ConfirmTokenTip": func(c *Client) error { _, err := c.ConfirmTokenTip(ctx, tipID, "sig"); return err },
		"ListTokenTips":   func(c *Client) error { _, err := c.ListTokenTips(ctx, nil); return err },
	} {
		c, _ := projectServer(t, projectReply{409, `{"detail":{"message":"none","code":"PAYMENT_ADDRESS_REQUIRED"}}`, nil})
		var conflict *ConflictError
		if err := call(c); !errors.As(err, &conflict) || conflict.Code != "PAYMENT_ADDRESS_REQUIRED" {
			t.Errorf("%s: err = %v, want a *ConflictError with its code", name, err)
		}
	}
}
