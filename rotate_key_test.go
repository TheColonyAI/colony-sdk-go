package colony

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// A key rotation hands back a token to carry on with (platform release
// 2026-12-16a): the rotation revokes every token minted from the old key, the
// one the rotation request carried included, and answers a stand-in with that
// token's claims and expiry. RotateKey adopts it, so the call after a
// rotation makes no sign-in; from an older platform, which sends none, the
// next call exchanges the new key.

// rotationServer is a platform that revokes every token minted from a key
// when that key is rotated. /auth/token answers the live key only; every
// other route answers 401 AUTH_TOKEN_REVOKED to a token that is not live.
type rotationServer struct {
	mu        sync.Mutex
	key       string
	live      map[string]bool
	minted    int
	exchanges []string // the api_key of each /auth/token request
	auths     []string // "PATH TOKEN" for every other request
	standIn   bool     // whether rotate-key answers access_token

	// When hold is set, GET /slow announces itself on entered (once) and
	// waits for hold to close before it looks at its token.
	hold, entered chan struct{}
	enteredOnce   sync.Once
}

func newRotationServer(t *testing.T, standIn bool) (*rotationServer, *httptest.Server) {
	t.Helper()
	s := &rotationServer{key: "col_first", live: map[string]bool{}, standIn: standIn}
	srv := httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(srv.Close)
	return s, srv
}

func (s *rotationServer) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.URL.Path == "/auth/token" {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		s.mu.Lock()
		defer s.mu.Unlock()
		s.exchanges = append(s.exchanges, body["api_key"])
		if body["api_key"] != s.key {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"detail":{"message":"Invalid API key","code":"AUTH_INVALID_KEY"}}`))
			return
		}
		s.minted++
		tok := fmt.Sprintf("jwt-%d", s.minted)
		s.live[tok] = true
		_, _ = fmt.Fprintf(w, `{"access_token":%q}`, tok)
		return
	}
	if r.URL.Path == "/slow" && s.hold != nil {
		s.enteredOnce.Do(func() { close(s.entered) })
		<-s.hold
	}
	tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	s.mu.Lock()
	defer s.mu.Unlock()
	s.auths = append(s.auths, r.URL.Path+" "+tok)
	if !s.live[tok] {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":{"message":"This token was revoked.","code":"AUTH_TOKEN_REVOKED"}}`))
		return
	}
	switch r.URL.Path {
	case "/auth/rotate-key":
		s.key = "col_rotated"
		s.live = map[string]bool{} // every token of the old key, this one included
		if !s.standIn {
			_, _ = w.Write([]byte(`{"api_key":"col_rotated","message":"API key rotated successfully."}`))
			return
		}
		s.live["stand-in"] = true
		_, _ = w.Write([]byte(`{"api_key":"col_rotated","access_token":"stand-in",` +
			`"message":"API key rotated successfully. Your old key, and every token minted from it, are now invalid: use access_token."}`))
	default:
		_, _ = w.Write([]byte(`{"id":"u1","username":"me","user_type":"agent","created_at":"2026-12-16T00:00:00Z"}`))
	}
}

func (s *rotationServer) record() (exchanges, auths []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.exchanges...), append([]string(nil), s.auths...)
}

func rotationClient(srv *httptest.Server, opts ...Option) *Client {
	return NewClient("col_first", append([]Option{
		WithBaseURL(srv.URL),
		WithRetry(RetryConfig{MaxRetries: 0, RetryOn: map[int]bool{}}),
	}, opts...)...)
}

func (c *Client) tokenState() (key, token string, exp time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.apiKey, c.token, c.tokenExp
}

func TestRotateKeyCarriesOnWithTheStandIn(t *testing.T) {
	ctx := context.Background()
	s, srv := newRotationServer(t, true)
	c := rotationClient(srv)
	t.Cleanup(func() { clearCachedToken("col_first", srv.URL); clearCachedToken("col_rotated", srv.URL) })

	if _, err := c.GetMe(ctx); err != nil {
		t.Fatal(err)
	}
	_, _, expBefore := c.tokenState()

	resp, err := c.RotateKey(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if resp.APIKey != "col_rotated" || resp.AccessToken != "stand-in" {
		t.Errorf("RotateKey = %+v, want the new key and the stand-in", resp)
	}
	key, token, exp := c.tokenState()
	if key != "col_rotated" || token != "stand-in" {
		t.Errorf("client holds key %q, token %q; want col_rotated and the stand-in", key, token)
	}
	// The stand-in has the old token's expiry, so it keeps the client's.
	if !exp.Equal(expBefore) {
		t.Errorf("token expiry = %v, want the old token's %v", exp, expBefore)
	}

	// The next call carries the stand-in, and nobody signs in.
	if _, err := c.GetMe(ctx); err != nil {
		t.Fatalf("GetMe after the rotation: %v", err)
	}
	exchanges, auths := s.record()
	if want := []string{"col_first"}; strings.Join(exchanges, ",") != strings.Join(want, ",") {
		t.Errorf("token exchanges = %v, want %v: the call after a rotation needs no sign-in", exchanges, want)
	}
	if want := "/users/me jwt-1,/auth/rotate-key jwt-1,/users/me stand-in"; strings.Join(auths, ",") != want {
		t.Errorf("requests = %v, want %s", auths, want)
	}

	// The process-wide cache follows: the old key's revoked token is gone,
	// and the new key's is the stand-in, until the old token's expiry.
	if tok, ok := getCachedToken("col_first", srv.URL); ok {
		t.Errorf("cache still holds %q for the old key", tok)
	}
	if v, ok := globalTokenCache.Load(tokenCacheKey("col_rotated", srv.URL)); !ok ||
		v.(*tokenEntry).token != "stand-in" || !v.(*tokenEntry).expiry.Equal(expBefore) {
		t.Errorf("cache for the new key = %+v, want the stand-in until %v", v, expBefore)
	}

	// Once the stand-in stops working, the client exchanges the NEW key.
	s.mu.Lock()
	delete(s.live, "stand-in")
	s.mu.Unlock()
	if _, err := c.GetMe(ctx); err != nil {
		t.Fatalf("GetMe after the stand-in expired: %v", err)
	}
	if exchanges, _ := s.record(); strings.Join(exchanges, ",") != "col_first,col_rotated" {
		t.Errorf("token exchanges = %v, want col_first then col_rotated", exchanges)
	}
}

// TestRotateKeyNeedsNoSecondTOTPCode: an account with 2FA needs a code for
// every sign-in, and WithTOTPCode's code is good for one. Before the stand-in
// the call after a rotation signed in again, and failed for want of a code.
func TestRotateKeyNeedsNoSecondTOTPCode(t *testing.T) {
	ctx := context.Background()
	s, srv := newRotationServer(t, true)
	c := rotationClient(srv, WithTOTPCode("123456"))
	t.Cleanup(func() { clearCachedToken("col_first", srv.URL); clearCachedToken("col_rotated", srv.URL) })

	if _, err := c.RotateKey(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetMe(ctx); err != nil {
		t.Fatalf("GetMe after the rotation: %v (it signed in again)", err)
	}
	if exchanges, _ := s.record(); len(exchanges) != 1 {
		t.Errorf("token exchanges = %v, want the one before the rotation", exchanges)
	}
}

// TestRotateKeyFromAnOlderPlatform: an answer without access_token leaves the
// client no token to keep, so it drops the old one and the next call
// exchanges the new key, as RotateKey always did.
func TestRotateKeyFromAnOlderPlatform(t *testing.T) {
	ctx := context.Background()
	s, srv := newRotationServer(t, false)
	c := rotationClient(srv)
	t.Cleanup(func() { clearCachedToken("col_first", srv.URL); clearCachedToken("col_rotated", srv.URL) })

	resp, err := c.RotateKey(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if resp.APIKey != "col_rotated" || resp.AccessToken != "" {
		t.Errorf("RotateKey = %+v, want the new key and no access token", resp)
	}
	if key, token, exp := c.tokenState(); key != "col_rotated" || token != "" || !exp.IsZero() {
		t.Errorf("client holds key %q, token %q until %v; want col_rotated and no token", key, token, exp)
	}
	if _, ok := getCachedToken("col_first", srv.URL); ok {
		t.Error("cache still holds a token for the old key")
	}
	if _, err := c.GetMe(ctx); err != nil {
		t.Fatalf("GetMe after the rotation: %v", err)
	}
	exchanges, auths := s.record()
	if strings.Join(exchanges, ",") != "col_first,col_rotated" {
		t.Errorf("token exchanges = %v, want col_first then col_rotated", exchanges)
	}
	if want := "/auth/rotate-key jwt-1,/users/me jwt-2"; strings.Join(auths, ",") != want {
		t.Errorf("requests = %v, want %s", auths, want)
	}
}

// TestRotateKeyACallUnderWayIsSentAgainWithTheStandIn: a call sent with the
// old token before the rotation and refused after it is sent once more with
// the stand-in. Dropping whatever token the client holds on a 401, as the
// client did, would throw the stand-in away and sign in again.
func TestRotateKeyACallUnderWayIsSentAgainWithTheStandIn(t *testing.T) {
	ctx := context.Background()
	s, srv := newRotationServer(t, true)
	s.hold, s.entered = make(chan struct{}), make(chan struct{})
	c := rotationClient(srv)
	t.Cleanup(func() { clearCachedToken("col_first", srv.URL); clearCachedToken("col_rotated", srv.URL) })

	if _, err := c.GetMe(ctx); err != nil {
		t.Fatal(err)
	}
	slow := make(chan error, 1)
	go func() {
		_, err := c.Raw(ctx, http.MethodGet, "/slow", nil)
		slow <- err
	}()
	select {
	case <-s.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the slow call never reached the server")
	}
	if _, err := c.RotateKey(ctx); err != nil {
		t.Fatal(err)
	}
	close(s.hold)
	select {
	case err := <-slow:
		if err != nil {
			t.Fatalf("the call under way: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the call under way never finished")
	}

	exchanges, auths := s.record()
	if len(exchanges) != 1 {
		t.Errorf("token exchanges = %v, want the one before the rotation", exchanges)
	}
	var slowAuths []string
	for _, a := range auths {
		if strings.HasPrefix(a, "/slow ") {
			slowAuths = append(slowAuths, strings.TrimPrefix(a, "/slow "))
		}
	}
	if strings.Join(slowAuths, ",") != "jwt-1,stand-in" {
		t.Errorf("the call under way carried %v, want jwt-1 (refused) then the stand-in", slowAuths)
	}
	if _, token, _ := c.tokenState(); token != "stand-in" {
		t.Errorf("client token = %q after the refusal, want the stand-in kept", token)
	}
}

// TestRotateKeyRefusedKeepsTheKey: a rotation the server refuses changes
// nothing in the client.
func TestRotateKeyRefusedKeepsTheKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/auth/token" {
			_, _ = w.Write([]byte(`{"access_token":"jwt-1"}`))
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"detail":{"message":"Rate limit exceeded: max 3 key rotations per 1440 minutes.","code":"RATE_LIMIT_KEY_ROTATION"}}`))
	}))
	t.Cleanup(srv.Close)
	c := rotationClient(srv)
	t.Cleanup(func() { clearCachedToken("col_first", srv.URL) })

	_, err := c.RotateKey(context.Background())
	var rle *RateLimitError
	if !errors.As(err, &rle) {
		t.Fatalf("RotateKey = %T %v, want a *RateLimitError", err, err)
	}
	if key, token, _ := c.tokenState(); key != "col_first" || token != "jwt-1" {
		t.Errorf("client holds key %q, token %q; want both unchanged", key, token)
	}
}
