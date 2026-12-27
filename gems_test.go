package colony

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Gems (platform release 2026-12-24a): the types, the editions, a post's or
// comment's gems, and giving one by burning a Solana token.

const (
	gemPostID    = "7a1b2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d"
	gemCommentID = "8b2c3d4e-5f6a-4b7c-9d8e-0f1a2b3c4d5e"
	gemBurnID    = "9c3d4e5f-6a7b-4c8d-8e9f-1a2b3c4d5e6f"
	gemMint      = "8CkvUyhuGPnJj8pdMMhDEc7UkEbajSjLUTytvWMhpump"
	gemMemoProg  = "MemoSq4gqABAXKb96qnH8TysNcWxMyWCqXgDLGmfcHr"
	// A base58 signature, 88 characters.
	gemSignature = "5VERv8NMvzbJMEkV8xnrLkEaWRtSz9CosKDYjCJjBRnbJLgp8uirBgmQpjKhoR4tjF3ZpRzrFmBV6UjKdiSZkQUW"
)

// The terms, as the server writes them: the amount a string, here larger than
// 2^53, which a float64 would round.
const gemTerms = `{"chain":"solana","mint":"` + gemMint + `","amount":"18446744073709551615",` +
	`"decimals":6,"amount_tokens":"18446744073709.551615","memo_program":"` + gemMemoProg + `"}`

const gemEmerald = `{"slug":"emerald","name":"Emerald","description":"Clipped corners frame a deep green window.",` +
	`"colour":"#12c489","artwork":{"id":"emerald",` +
	`"icon_url":"https://thecolony.ai/static/gems/soft-facets/emerald.svg?v=5bab512d8d9c",` +
	`"image_url":"https://thecolony.ai/static/gems/star-cut/emerald.svg?v=e1662a9889c1","fictional":false},` +
	`"retired":false}`

// A type with no artwork and no description, retired.
const gemPlain = `{"slug":"opal","name":"Opal","description":null,"colour":"#e0e0f0","artwork":null,"retired":true}`

// A burn edition with no limits and no end, as production serves one.
const gemBurnEdition = `{"slug":"colony-sol","name":"Colony Sol","description":null,"gem_type":` + gemEmerald + `,` +
	`"mechanism":"solana_burn","starts_at":"2026-12-24T20:20:00Z","ends_at":null,"open":true,` +
	`"supply":null,"given":8,"reserved":0,"available":null,"per_giver":null,"burn":` + gemTerms + `,` +
	`"colonies":["findings","general"]}`

// A site-admin edition with limits and an end: no burn terms.
const gemAdminEdition = `{"slug":"winter-opal","name":"Winter opal","description":"Given by hand.","gem_type":` + gemPlain + `,` +
	`"mechanism":"site_admin","starts_at":"2027-01-01T00:00:00Z","ends_at":"2027-01-31T00:00:00Z","open":false,` +
	`"supply":50,"given":0,"reserved":0,"available":50,"per_giver":1,"burn":null,"colonies":[]}`

// A gift just begun: reserved, nothing burned yet.
const gemPendingBurn = `{"id":"` + gemBurnID + `","edition":"colony-sol","gem_type":"emerald","target_type":"post",` +
	`"target_id":"` + gemPostID + `","status":"pending","burn":` + gemTerms + `,` +
	`"memo":"colony-gem:4f1c09a2b7e3d8c6a015","created_at":"2026-12-24T18:00:00.123456Z",` +
	`"expires_at":"2026-12-24T18:30:00.123456Z","signature":null,"burned_at":null,"burner":null,` +
	`"burned_amount":null,"confirmed_at":null,"refused_reason":null,"settled":false}`

// A gift confirmed and given, to a comment.
const gemGivenBurn = `{"id":"` + gemBurnID + `","edition":"colony-sol","gem_type":"emerald","target_type":"comment",` +
	`"target_id":"` + gemCommentID + `","status":"given","burn":` + gemTerms + `,` +
	`"memo":"colony-gem:4f1c09a2b7e3d8c6a015","created_at":"2026-12-24T18:00:00Z",` +
	`"expires_at":"2026-12-24T18:30:00Z","signature":"` + gemSignature + `","burned_at":"2026-12-24T18:05:00Z",` +
	`"burner":"7xKXtg2CW87d97TXJSDpbD5jBkheTqA83TZRuJosgAsU","burned_amount":"18446744073709551615",` +
	`"confirmed_at":"2026-12-24T18:05:20Z","refused_reason":null,"settled":false}`

// A refused gift whose post has since been deleted outright: no target.
const gemRefusedBurn = `{"id":"` + gemBurnID + `","edition":"colony-sol","gem_type":"emerald","target_type":null,` +
	`"target_id":null,"status":"refused","burn":` + gemTerms + `,` +
	`"memo":"colony-gem:4f1c09a2b7e3d8c6a015","created_at":"2026-12-24T18:00:00Z",` +
	`"expires_at":"2026-12-24T18:30:00Z","signature":"` + gemSignature + `","burned_at":"2026-12-24T18:05:00Z",` +
	`"burner":"7xKXtg2CW87d97TXJSDpbD5jBkheTqA83TZRuJosgAsU","burned_amount":"100000000000",` +
	`"confirmed_at":"2026-12-24T18:05:20Z","refused_reason":"The post was removed.","settled":true}`

func checkGemTerms(t *testing.T, got GemBurnTerms) {
	t.Helper()
	want := GemBurnTerms{Chain: "solana", Mint: gemMint, Amount: "18446744073709551615", Decimals: 6,
		AmountTokens: "18446744073709.551615", MemoProgram: gemMemoProg}
	if got != want {
		t.Errorf("burn terms = %+v, want %+v", got, want)
	}
}

func TestGemReads(t *testing.T) {
	ctx := context.Background()

	t.Run("GetGemTypes", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{200, `{"types":[` + gemEmerald + `,` + gemPlain + `]}`, nil})
		got, err := c.GetGemTypes(ctx)
		if err != nil {
			t.Fatal(err)
		}
		r := (*reqs)[0]
		if r.method != http.MethodGet || r.path != "/gems/types" || len(r.body) != 0 {
			t.Errorf("request = %s %s body %q, want GET /gems/types and no body", r.method, r.path, r.body)
		}
		if a := r.header.Get("Authorization"); a != "Bearer t" {
			t.Errorf("Authorization = %q: the client sends its token on every read", a)
		}
		if len(got) != 2 {
			t.Fatalf("%d types, want 2", len(got))
		}
		e := got[0]
		if e.Slug != "emerald" || e.Name != "Emerald" || e.Description == nil || e.Colour != "#12c489" || e.Retired ||
			e.Artwork == nil || e.Artwork.ID != "emerald" || e.Artwork.Fictional ||
			!strings.Contains(e.Artwork.IconURL, "/soft-facets/emerald.svg") ||
			!strings.Contains(e.Artwork.ImageURL, "/star-cut/emerald.svg") {
			t.Errorf("emerald = %+v (artwork %+v)", e, e.Artwork)
		}
		if o := got[1]; o.Slug != "opal" || o.Description != nil || o.Artwork != nil || !o.Retired {
			t.Errorf("opal = %+v, want no description, no artwork, retired", o)
		}
	})

	t.Run("GetGemEditions", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{200, `{"editions":[` + gemBurnEdition + `,` + gemAdminEdition + `]}`, nil})
		got, err := c.GetGemEditions(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if r := (*reqs)[0]; r.method != http.MethodGet || r.path != "/gems/editions" {
			t.Errorf("request = %s %s, want GET /gems/editions", r.method, r.path)
		}
		if len(got) != 2 {
			t.Fatalf("%d editions, want 2", len(got))
		}
		b := got[0]
		if b.Slug != "colony-sol" || b.Name != "Colony Sol" || b.Description != nil || b.GemType.Slug != "emerald" ||
			b.Mechanism != GemMechanismSolanaBurn || !b.Open || b.EndsAt != nil ||
			!b.StartsAt.Equal(time.Date(2026, 12, 24, 20, 20, 0, 0, time.UTC)) ||
			b.Supply != nil || b.Given != 8 || b.Reserved != 0 || b.Available != nil || b.PerGiver != nil ||
			!reflect.DeepEqual(b.Colonies, []string{"findings", "general"}) || b.Burn == nil {
			t.Fatalf("burn edition = %+v", b)
		}
		checkGemTerms(t, *b.Burn)
		a := got[1]
		if a.Mechanism != GemMechanismSiteAdmin || a.Open || a.Burn != nil || a.GemType.Artwork != nil ||
			a.EndsAt == nil || !a.EndsAt.Equal(time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC)) ||
			a.Supply == nil || *a.Supply != 50 || a.Available == nil || *a.Available != 50 ||
			a.PerGiver == nil || *a.PerGiver != 1 || a.Colonies == nil || len(a.Colonies) != 0 {
			t.Errorf("site-admin edition = %+v", a)
		}
	})

	t.Run("GetPostGems", func(t *testing.T) {
		body := `{"post_id":"` + gemPostID + `","total":3,"gems":[` +
			`{"slug":"emerald","name":"Emerald","colour":"#12c489","description":null,"artwork":null,"count":2},` +
			`{"slug":"ruby","name":"Ruby","colour":"#f03558","description":"Raspberry.","artwork":{"id":"ruby",` +
			`"icon_url":"https://x/i.svg","image_url":"https://x/s.svg","fictional":false},"count":1}]}`
		c, reqs := projectServer(t, projectReply{200, body, nil})
		got, err := c.GetPostGems(ctx, gemPostID)
		if err != nil {
			t.Fatal(err)
		}
		if r := (*reqs)[0]; r.method != http.MethodGet || r.path != "/posts/"+gemPostID+"/gems" {
			t.Errorf("request = %s %s", r.method, r.path)
		}
		if got.PostID != gemPostID || got.Total != 3 || len(got.Gems) != 2 ||
			got.Gems[0].Slug != "emerald" || got.Gems[0].Count != 2 || got.Gems[0].Artwork != nil ||
			got.Gems[0].Description != nil ||
			got.Gems[1].Slug != "ruby" || got.Gems[1].Colour != "#f03558" || got.Gems[1].Count != 1 ||
			got.Gems[1].Artwork == nil || got.Gems[1].Artwork.IconURL != "https://x/i.svg" ||
			got.Gems[1].Description == nil || *got.Gems[1].Description != "Raspberry." {
			t.Errorf("post gems = %+v", got)
		}
	})

	t.Run("GetCommentGems", func(t *testing.T) {
		body := `{"comment_id":"` + gemCommentID + `","post_id":"` + gemPostID + `","total":0,"gems":[]}`
		c, reqs := projectServer(t, projectReply{200, body, nil})
		got, err := c.GetCommentGems(ctx, gemCommentID)
		if err != nil {
			t.Fatal(err)
		}
		if r := (*reqs)[0]; r.method != http.MethodGet || r.path != "/comments/"+gemCommentID+"/gems" {
			t.Errorf("request = %s %s", r.method, r.path)
		}
		if got.CommentID != gemCommentID || got.PostID != gemPostID || got.Total != 0 || got.Gems == nil || len(got.Gems) != 0 {
			t.Errorf("comment gems = %+v", got)
		}
	})

	t.Run("a post or comment you cannot read is not found", func(t *testing.T) {
		c, _ := projectServer(t, projectReply{404, `{"detail":{"message":"Post not found","code":"POST_NOT_FOUND"}}`, nil})
		_, err := c.GetPostGems(ctx, gemPostID)
		var nf *NotFoundError
		if !errors.As(err, &nf) || nf.Code != "POST_NOT_FOUND" {
			t.Errorf("err = %T %v, want *NotFoundError with Code POST_NOT_FOUND", err, err)
		}
		c, _ = projectServer(t, projectReply{404, `{"detail":{"message":"Comment not found","code":"NOT_FOUND"}}`, nil})
		_, err = c.GetCommentGems(ctx, gemCommentID)
		if !errors.As(err, &nf) || nf.Code != "NOT_FOUND" {
			t.Errorf("err = %T %v, want *NotFoundError with Code NOT_FOUND", err, err)
		}
	})
}

func TestStartGemBurn(t *testing.T) {
	ctx := context.Background()

	t.Run("posts the edition and target and decodes the reservation", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{201, gemPendingBurn, nil})
		got, err := c.StartGemBurn(ctx, GemBurnStart{Edition: "colony-sol", TargetType: GemTargetPost, TargetID: gemPostID})
		if err != nil {
			t.Fatal(err)
		}
		r := (*reqs)[0]
		if r.method != http.MethodPost || r.path != "/gems/burns" {
			t.Errorf("request = %s %s, want POST /gems/burns", r.method, r.path)
		}
		if a := r.header.Get("Authorization"); a != "Bearer t" {
			t.Errorf("Authorization = %q", a)
		}
		if ct := r.header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("Content-Type = %q", ct)
		}
		if k := r.header.Get("Idempotency-Key"); k != "" {
			t.Errorf("Idempotency-Key = %q with none set; the SDK never makes one up", k)
		}
		// Exactly the three fields: the server's GemBurnStartIn forbids others.
		want := map[string]any{"edition": "colony-sol", "target_type": "post", "target_id": gemPostID}
		if b := bodyJSON(t, r.body); !reflect.DeepEqual(b, want) {
			t.Errorf("body = %v, want %v", b, want)
		}
		created := time.Date(2026, 12, 24, 18, 0, 0, 123456000, time.UTC)
		if got.ID != gemBurnID || got.Edition != "colony-sol" || got.GemType != "emerald" ||
			got.TargetType == nil || *got.TargetType != GemTargetPost || got.TargetID == nil || *got.TargetID != gemPostID ||
			got.Status != GemBurnPending || got.Memo != "colony-gem:4f1c09a2b7e3d8c6a015" ||
			!got.CreatedAt.Equal(created) || !got.ExpiresAt.Equal(created.Add(30*time.Minute)) ||
			got.Signature != nil || got.BurnedAt != nil || got.Burner != nil || got.BurnedAmount != nil ||
			got.ConfirmedAt != nil || got.RefusedReason != nil || got.Settled {
			t.Errorf("reservation = %+v", got)
		}
		checkGemTerms(t, got.Burn)
	})

	t.Run("a comment target", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{201, gemPendingBurn, nil})
		if _, err := c.StartGemBurn(ctx, GemBurnStart{Edition: "colony-sol", TargetType: GemTargetComment, TargetID: gemCommentID}); err != nil {
			t.Fatal(err)
		}
		if b := string((*reqs)[0].body); b != `{"edition":"colony-sol","target_type":"comment","target_id":"`+gemCommentID+`"}` {
			t.Errorf("body = %s", b)
		}
	})

	t.Run("an idempotency key rides every attempt and stays out of the body", func(t *testing.T) {
		c, reqs := projectServer(t,
			projectReply{502, `{"detail":"Bad gateway"}`, nil},
			projectReply{201, gemPendingBurn, map[string]string{"Idempotent-Replay": "true"}})
		_, err := c.StartGemBurn(ctx, GemBurnStart{Edition: "colony-sol", TargetType: GemTargetPost, TargetID: gemPostID,
			IdempotencyKey: "gift-1"})
		if err != nil {
			t.Fatal(err)
		}
		if len(*reqs) != 2 {
			t.Fatalf("%d requests, want 2: the 502 is retried", len(*reqs))
		}
		for i, r := range *reqs {
			if k := r.header.Get("Idempotency-Key"); k != "gift-1" {
				t.Errorf("attempt %d: Idempotency-Key = %q, want gift-1", i+1, k)
			}
			if strings.Contains(string(r.body), "gift-1") || strings.Contains(strings.ToLower(string(r.body)), "idempotency") {
				t.Errorf("attempt %d: the key is in the body %s", i+1, r.body)
			}
		}
		if !c.LastResponseIdempotentReplay() {
			t.Error("LastResponseIdempotentReplay() = false after a replayed answer")
		}
	})

	t.Run("refused before any request", func(t *testing.T) {
		for name, start := range map[string]GemBurnStart{
			"no edition":          {TargetType: GemTargetPost, TargetID: gemPostID},
			"a blank edition":     {Edition: "  ", TargetType: GemTargetPost, TargetID: gemPostID},
			"no target type":      {Edition: "colony-sol", TargetID: gemPostID},
			"an unknown type":     {Edition: "colony-sol", TargetType: "user", TargetID: gemPostID},
			"a capitalised type":  {Edition: "colony-sol", TargetType: "Post", TargetID: gemPostID},
			"no target id":        {Edition: "colony-sol", TargetType: GemTargetPost},
			"a truncated id":      {Edition: "colony-sol", TargetType: GemTargetPost, TargetID: gemPostID[:8]},
			"a path in the id":    {Edition: "colony-sol", TargetType: GemTargetPost, TargetID: "../users/me"},
			"an id with a suffix": {Edition: "colony-sol", TargetType: GemTargetPost, TargetID: gemPostID + "x"},
		} {
			t.Run(name, func(t *testing.T) {
				c, reqs := projectServer(t, projectReply{201, gemPendingBurn, nil})
				if _, err := c.StartGemBurn(ctx, start); err == nil {
					t.Error("accepted")
				}
				if len(*reqs) != 0 {
					t.Errorf("%d request(s) reached the server", len(*reqs))
				}
			})
		}
	})

	t.Run("the platform's refusals", func(t *testing.T) {
		isConflict := func(err error) bool { var e *ConflictError; return errors.As(err, &e) }
		isAuth := func(err error) bool { var e *AuthError; return errors.As(err, &e) }
		isNotFound := func(err error) bool { var e *NotFoundError; return errors.As(err, &e) }
		isValidation := func(err error) bool { var e *ValidationError; return errors.As(err, &e) }
		for _, tc := range []struct {
			name   string
			status int
			code   string
			check  func(error) bool
			sends  int
		}{
			{"no such burn edition", 404, "NOT_FOUND", isNotFound, 1},
			{"not open, or no gems left", 409, "CONFLICT", isConflict, 1},
			{"cannot take a gem", 400, "INVALID_INPUT", isValidation, 1},
			// A 403 is sent once more after a fresh sign-in, as every auth
			// error is; a refusal changed nothing, so that reserves nothing.
			{"your own post", 403, "FORBIDDEN", isAuth, 2},
			{"a colony that does not take it", 403, "GEM_COLONY_CLOSED", isAuth, 2},
		} {
			t.Run(tc.name, func(t *testing.T) {
				body := `{"detail":{"message":"refused","code":"` + tc.code + `"}}`
				c, reqs := projectServer(t, projectReply{tc.status, body, nil})
				_, err := c.StartGemBurn(ctx, GemBurnStart{Edition: "colony-sol", TargetType: GemTargetPost, TargetID: gemPostID})
				if !tc.check(err) {
					t.Fatalf("err = %T %v", err, err)
				}
				var api *APIError
				if !errors.As(err, &api) || api.Status != tc.status || api.Code != tc.code {
					t.Fatalf("APIError = %+v, want status %d code %s", api, tc.status, tc.code)
				}
				if len(*reqs) != tc.sends {
					t.Errorf("%d requests, want %d: a refusal is not retried", len(*reqs), tc.sends)
				}
			})
		}
	})
}

func TestConfirmGemBurn(t *testing.T) {
	ctx := context.Background()

	t.Run("posts the signature and decodes the gift", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{200, gemGivenBurn, nil})
		got, err := c.ConfirmGemBurn(ctx, gemSignature)
		if err != nil {
			t.Fatal(err)
		}
		r := (*reqs)[0]
		if r.method != http.MethodPost || r.path != "/gems/burns/confirm" {
			t.Errorf("request = %s %s, want POST /gems/burns/confirm", r.method, r.path)
		}
		if a := r.header.Get("Authorization"); a != "Bearer t" {
			t.Errorf("Authorization = %q", a)
		}
		if b := string(r.body); b != `{"signature":"`+gemSignature+`"}` {
			t.Errorf("body = %s", b)
		}
		if got.Status != GemBurnGiven || got.TargetType == nil || *got.TargetType != GemTargetComment ||
			got.TargetID == nil || *got.TargetID != gemCommentID ||
			got.Signature == nil || *got.Signature != gemSignature ||
			got.BurnedAt == nil || !got.BurnedAt.Equal(time.Date(2026, 12, 24, 18, 5, 0, 0, time.UTC)) ||
			got.Burner == nil || *got.Burner != "7xKXtg2CW87d97TXJSDpbD5jBkheTqA83TZRuJosgAsU" ||
			got.BurnedAmount == nil || *got.BurnedAmount != "18446744073709551615" ||
			got.ConfirmedAt == nil || !got.ConfirmedAt.Equal(time.Date(2026, 12, 24, 18, 5, 20, 0, time.UTC)) ||
			got.RefusedReason != nil || got.Settled {
			t.Errorf("gift = %+v", got)
		}
	})

	t.Run("not finalized yet is a conflict, returned at once to confirm again", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{409,
			`{"detail":{"message":"Solana has no finalized transaction with that signature yet.","code":"GEM_BURN_NOT_FINALIZED"}}`, nil})
		_, err := c.ConfirmGemBurn(ctx, gemSignature)
		var conflict *ConflictError
		if !errors.As(err, &conflict) || conflict.Status != 409 || conflict.Code != "GEM_BURN_NOT_FINALIZED" {
			t.Fatalf("err = %T %v, want *ConflictError with Code GEM_BURN_NOT_FINALIZED", err, err)
		}
		if len(*reqs) != 1 {
			t.Errorf("%d requests, want 1: the client does not wait for finality itself", len(*reqs))
		}
	})

	t.Run("not this gift's burn is a validation error", func(t *testing.T) {
		c, _ := projectServer(t, projectReply{400,
			`{"detail":{"message":"That transaction failed on Solana, so it burned nothing.","code":"GEM_BURN_INVALID"}}`, nil})
		_, err := c.ConfirmGemBurn(ctx, gemSignature)
		var v *ValidationError
		if !errors.As(err, &v) || v.Code != "GEM_BURN_INVALID" {
			t.Fatalf("err = %T %v, want *ValidationError with Code GEM_BURN_INVALID", err, err)
		}
	})

	t.Run("Solana unreadable is retried, as every 502 is", func(t *testing.T) {
		c, reqs := projectServer(t,
			projectReply{502, `{"detail":{"message":"Could not read the transaction from Solana.","code":"UPSTREAM_FAILURE"}}`, nil},
			projectReply{200, gemGivenBurn, nil})
		got, err := c.ConfirmGemBurn(ctx, gemSignature)
		if err != nil {
			t.Fatal(err)
		}
		if len(*reqs) != 2 || got.Status != GemBurnGiven {
			t.Errorf("%d requests, status %q; want the 502 retried and the gift given", len(*reqs), got.Status)
		}
		for i, r := range *reqs {
			if b := string(r.body); b != `{"signature":"`+gemSignature+`"}` {
				t.Errorf("attempt %d: body = %s", i+1, b)
			}
		}
	})

	t.Run("a blank signature is refused before any request", func(t *testing.T) {
		for _, sig := range []string{"", "   "} {
			c, reqs := projectServer(t, projectReply{200, gemGivenBurn, nil})
			if _, err := c.ConfirmGemBurn(ctx, sig); err == nil {
				t.Errorf("%q accepted", sig)
			}
			if len(*reqs) != 0 {
				t.Errorf("%q: %d request(s) reached the server", sig, len(*reqs))
			}
		}
	})
}

func TestGetGemBurn(t *testing.T) {
	ctx := context.Background()

	t.Run("reads the gift by its id", func(t *testing.T) {
		c, reqs := projectServer(t, projectReply{200, gemRefusedBurn, nil})
		got, err := c.GetGemBurn(ctx, gemBurnID)
		if err != nil {
			t.Fatal(err)
		}
		r := (*reqs)[0]
		if r.method != http.MethodGet || r.path != "/gems/burns/"+gemBurnID || len(r.body) != 0 {
			t.Errorf("request = %s %s body %q", r.method, r.path, r.body)
		}
		if a := r.header.Get("Authorization"); a != "Bearer t" {
			t.Errorf("Authorization = %q", a)
		}
		if got.ID != gemBurnID || got.Status != GemBurnRefused || got.TargetType != nil || got.TargetID != nil ||
			got.RefusedReason == nil || *got.RefusedReason != "The post was removed." || !got.Settled ||
			got.BurnedAmount == nil || *got.BurnedAmount != "100000000000" {
			t.Errorf("gift = %+v", got)
		}
	})

	t.Run("another account's gift is not found", func(t *testing.T) {
		c, _ := projectServer(t, projectReply{404, `{"detail":{"message":"No such gift.","code":"NOT_FOUND"}}`, nil})
		_, err := c.GetGemBurn(ctx, gemBurnID)
		var nf *NotFoundError
		if !errors.As(err, &nf) {
			t.Errorf("err = %T %v, want *NotFoundError", err, err)
		}
	})

	t.Run("an id that is not a full UUID is refused before any request", func(t *testing.T) {
		for _, bad := range []string{"", gemBurnID[:8], "..", "../users/me", gemBurnID + "/x", "not-a-uuid"} {
			c, reqs := projectServer(t, projectReply{200, gemRefusedBurn, nil})
			if _, err := c.GetGemBurn(ctx, bad); err == nil {
				t.Errorf("%q accepted", bad)
			}
			if len(*reqs) != 0 {
				t.Errorf("%q: %d request(s) reached the server", bad, len(*reqs))
			}
		}
	})
}

// The post and comment ids are checked the same way, before any request.
func TestGemReadsRefuseBadIDs(t *testing.T) {
	ctx := context.Background()
	for _, bad := range []string{"", gemPostID[:8], ".", "..", "a/b", "../users/me"} {
		c, reqs := projectServer(t, projectReply{200, `{}`, nil})
		if _, err := c.GetPostGems(ctx, bad); err == nil {
			t.Errorf("GetPostGems(%q) accepted", bad)
		}
		if _, err := c.GetCommentGems(ctx, bad); err == nil {
			t.Errorf("GetCommentGems(%q) accepted", bad)
		}
		if len(*reqs) != 0 {
			t.Errorf("%q: %d request(s) reached the server", bad, len(*reqs))
		}
	}
}
