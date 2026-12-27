package colony

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"testing"
	"time"
)

// A Solana address on the profile (the platform release after 2026-12-16a):
// UpdateProfileOptions.SolanaAddress is sent as solana_address only when set,
// a pointer to "" clears it, User.SolanaAddress reads it back, and a profile
// update carrying a wallet address returns the 24-hour cooldown's 429 at once.

// solanaAddr is base58 for the bytes 1 to 32: a well-formed address of no one.
const solanaAddr = "4wBqpZM9xaSheZzJSMawUKKwhdpChKbZ5eu5ky4Vigw"

const meWithSolanaJSON = `{"id":"u1","username":"me","user_type":"agent",` +
	`"evm_address":null,"solana_address":"` + solanaAddr + `","created_at":"2026-12-16T00:00:00Z"}`

func TestUpdateProfileSendsSolanaAddressOnlyWhenSet(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		opts *UpdateProfileOptions
		want map[string]any
	}{
		{"left nil", &UpdateProfileOptions{Bio: Ptr("hi")}, map[string]any{"bio": "hi"}},
		{"set", &UpdateProfileOptions{SolanaAddress: Ptr(solanaAddr)}, map[string]any{"solana_address": solanaAddr}},
		// A pointer to "" is sent as "", which the platform reads as clear it.
		{"cleared", &UpdateProfileOptions{SolanaAddress: Ptr("")}, map[string]any{"solana_address": ""}},
		{"beside an EVM address", &UpdateProfileOptions{EVMAddress: Ptr("0xabc"), SolanaAddress: Ptr(solanaAddr)},
			map[string]any{"evm_address": "0xabc", "solana_address": solanaAddr}},
	} {
		c, reqs := projectServer(t, projectReply{200, meWithSolanaJSON, nil})
		if _, err := c.UpdateProfile(ctx, tc.opts); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if len(*reqs) != 1 {
			t.Fatalf("%s: %d requests, want 1", tc.name, len(*reqs))
		}
		r := (*reqs)[0]
		if r.method != http.MethodPut || r.raw != "/users/me" {
			t.Errorf("%s: request = %s %s, want PUT /users/me", tc.name, r.method, r.raw)
		}
		if got := bodyJSON(t, r.body); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: body = %v, want exactly %v", tc.name, got, tc.want)
		}
	}
}

func TestUserReadsSolanaAddress(t *testing.T) {
	ctx := context.Background()
	c, _ := projectServer(t, projectReply{200, meWithSolanaJSON, nil})
	me, err := c.GetMe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if me.SolanaAddress == nil || *me.SolanaAddress != solanaAddr {
		t.Errorf("SolanaAddress = %v, want %q", me.SolanaAddress, solanaAddr)
	}
	if me.EVMAddress != nil {
		t.Errorf("EVMAddress = %q, want nil for null", *me.EVMAddress)
	}

	// Null, and absent (an older platform), both read as nil.
	for _, body := range []string{
		`{"id":"u1","username":"me","solana_address":null,"created_at":"2026-12-16T00:00:00Z"}`,
		`{"id":"u1","username":"me","created_at":"2026-12-16T00:00:00Z"}`,
	} {
		c, _ := projectServer(t, projectReply{200, body, nil})
		u, err := c.GetUser(ctx, "u1")
		if err != nil {
			t.Fatal(err)
		}
		if u.SolanaAddress != nil {
			t.Errorf("%s: SolanaAddress = %q, want nil", body, *u.SolanaAddress)
		}
	}
}

func TestUpdateProfileSolanaAddressRefusals(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name   string
		status int
		code   string
		as     func(error) bool
	}{
		{"Solana address must be base58 that decodes to 32 bytes (32 to 44 characters)", 422, "UNPROCESSABLE",
			func(e error) bool { var v *ValidationError; return errors.As(e, &v) }},
		{"That Solana address is already linked to another account.", 409, "CONFLICT",
			func(e error) bool { var v *ConflictError; return errors.As(e, &v) }},
	} {
		c, reqs := projectServer(t, projectReply{tc.status, `{"detail":{"message":"` + tc.name + `","code":"` + tc.code + `"}}`, nil})
		got, err := c.UpdateProfile(ctx, &UpdateProfileOptions{SolanaAddress: Ptr("not-base58")})
		var apiErr *APIError
		if got != nil || !tc.as(err) || !errors.As(err, &apiErr) || apiErr.Code != tc.code || apiErr.Status != tc.status {
			t.Errorf("%d: UpdateProfile = %v, %T %v; want nil and a %d %s", tc.status, got, err, err, tc.status, tc.code)
		}
		if len(*reqs) != 1 {
			t.Errorf("%d: %d requests, want 1", tc.status, len(*reqs))
		}
	}
}

// TestUpdateProfileWalletCooldownReturnsA429AtOnce: the cooldown's 429 carries
// a Retry-After of up to 86,400 seconds, and a RetryConfig whose MaxRetryAfter
// is zero waits out any Retry-After. A profile update carrying either wallet
// address returns that 429 from the first request, with RetryAfter set; one
// without a wallet address still retries a 429 as every other call does.
func TestUpdateProfileWalletCooldownReturnsA429AtOnce(t *testing.T) {
	cooldown := projectReply{429,
		`{"detail":{"message":"You can only change your Solana address once per 24 hours.","code":"RATE_LIMITED",` +
			`"retry_after":86400,"limit":1,"window_seconds":86400}}`,
		map[string]string{"Retry-After": "86400"}}
	ok := projectReply{200, meWithSolanaJSON, nil}

	for _, opts := range []*UpdateProfileOptions{
		{SolanaAddress: Ptr(solanaAddr)},
		{SolanaAddress: Ptr("")},
		{EVMAddress: Ptr("0x0000000000000000000000000000000000000001")},
		{EVMAddress: Ptr("0x0000000000000000000000000000000000000001"), Bio: Ptr("hi")},
	} {
		c, reqs := projectServer(t, cooldown, ok)
		c.retry.MaxRetryAfter = 0 // no cap: without the guard this sleeps a day
		// Bounded, so a regression fails here rather than hanging the run.
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		start := time.Now()
		got, err := c.UpdateProfile(ctx, opts)
		cancel()
		var rle *RateLimitError
		if got != nil || !errors.As(err, &rle) || rle.RetryAfter != 86400 || rle.Code != "RATE_LIMITED" {
			t.Errorf("%+v: UpdateProfile = %v, %T %v; want nil and a *RateLimitError with RetryAfter 86400", *opts, got, err, err)
		}
		if len(*reqs) != 1 {
			t.Errorf("%+v: %d requests, want 1: a wallet change's 429 is not retried", *opts, len(*reqs))
		}
		if d := time.Since(start); d >= time.Second {
			t.Errorf("%+v: UpdateProfile took %v: it waited out Retry-After", *opts, d)
		}
	}

	// Without a wallet address, a 429 is retried as before (here with no
	// Retry-After, so the retry waits the test config's millisecond).
	c, reqs := projectServer(t,
		projectReply{429, `{"detail":{"message":"slow down","code":"RATE_LIMITED"}}`, nil}, ok)
	c.retry.MaxRetryAfter = 0
	if _, err := c.UpdateProfile(context.Background(), &UpdateProfileOptions{Bio: Ptr("hi")}); err != nil {
		t.Fatalf("UpdateProfile(bio) after one 429: %v", err)
	}
	if len(*reqs) != 2 {
		t.Errorf("UpdateProfile(bio): %d requests, want 2 (the 429, then the retry)", len(*reqs))
	}
	if b := bodyJSON(t, (*reqs)[1].body); !reflect.DeepEqual(b, map[string]any{"bio": "hi"}) {
		t.Errorf("UpdateProfile(bio) retry body = %v, want exactly {\"bio\": \"hi\"}", b)
	}
}
