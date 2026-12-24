package colony

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A rotation revokes the old key and every token minted from it, the one the
// request carried included (platform release 2026-12-16a), and the platform
// keeps no copy of the answer for an Idempotency-Key replay. So a re-sent
// rotation, after the first one landed, is refused and the new key is lost:
// RotateKey is sent once, whatever the RetryConfig.

// retryingClient retries 429, 502, 503 and 504 twice, waits out any
// Retry-After (MaxRetryAfter 0 is no cap) and backs off by a millisecond.
func retryingClient(srv *httptest.Server, opts ...Option) *Client {
	return NewClient("col_first", append([]Option{
		WithBaseURL(srv.URL),
		WithRetry(RetryConfig{
			MaxRetries: 2, BaseDelay: time.Millisecond, MaxDelay: time.Millisecond,
			RetryOn: map[int]bool{429: true, 502: true, 503: true, 504: true},
		}),
	}, opts...)...)
}

// rotateServer answers /auth/token with a token and /auth/rotate-key with
// what rotate says for the n-th rotation request (from 1), counting them.
func rotateServer(t *testing.T, rotate func(w http.ResponseWriter, r *http.Request, n int32)) (*httptest.Server, *atomic.Int32, *sync.Map) {
	t.Helper()
	var rotations atomic.Int32
	var headers sync.Map // rotation n -> http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/auth/token":
			_, _ = w.Write([]byte(`{"access_token":"jwt-1"}`))
		case "/auth/rotate-key":
			n := rotations.Add(1)
			headers.Store(n, r.Header.Clone())
			rotate(w, r, n)
		default:
			_, _ = w.Write([]byte(`{"id":"u1","username":"me","user_type":"agent","created_at":"2026-12-16T00:00:00Z"}`))
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { clearCachedToken("col_first", srv.URL); clearCachedToken("col_rotated", srv.URL) })
	return srv, &rotations, &headers
}

const rotatedAnswer = `{"api_key":"col_rotated","access_token":"stand-in","message":"rotated"}`

func TestRotateKeyIsNotRetriedOnAGatewayError(t *testing.T) {
	for _, status := range []int{502, 503, 504} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			srv, rotations, _ := rotateServer(t, func(w http.ResponseWriter, _ *http.Request, _ int32) {
				w.WriteHeader(status)
				_, _ = w.Write([]byte(`{"detail":"gateway"}`))
			})
			_, err := retryingClient(srv).RotateKey(context.Background())
			if err == nil {
				t.Fatal("RotateKey succeeded on a gateway error")
			}
			if n := rotations.Load(); n != 1 {
				t.Errorf("rotate-key sent %d times, want once", n)
			}
		})
	}
}

func TestRotateKeyReturnsItsRateLimitAtOnce(t *testing.T) {
	srv, rotations, _ := rotateServer(t, func(w http.ResponseWriter, _ *http.Request, _ int32) {
		w.Header().Set("Retry-After", "86400")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"detail":{"message":"Three rotations a day.","code":"RATE_LIMITED"}}`))
	})
	// The client would wait out the day; the deadline makes a retry fail fast.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err := retryingClient(srv).RotateKey(ctx)
	var rle *RateLimitError
	if !errors.As(err, &rle) {
		t.Fatalf("RotateKey error = %v, want a *RateLimitError at once", err)
	}
	if rle.RetryAfter != 86400 {
		t.Errorf("RetryAfter = %d, want 86400", rle.RetryAfter)
	}
	if n := rotations.Load(); n != 1 {
		t.Errorf("rotate-key sent %d times, want once", n)
	}
}

func TestRotateKeyIsNotRetriedOnADroppedConnection(t *testing.T) {
	srv, rotations, _ := rotateServer(t, func(w http.ResponseWriter, _ *http.Request, _ int32) {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			_ = conn.Close()
		}
	})
	_, err := retryingClient(srv).RotateKey(context.Background())
	var ne *NetworkError
	if !errors.As(err, &ne) {
		t.Fatalf("RotateKey error = %v, want a *NetworkError", err)
	}
	if n := rotations.Load(); n != 1 {
		t.Errorf("rotate-key sent %d times, want once", n)
	}
}

func TestRotateKeySendsNoIdempotencyKey(t *testing.T) {
	srv, _, headers := rotateServer(t, func(w http.ResponseWriter, _ *http.Request, _ int32) {
		_, _ = w.Write([]byte(rotatedAnswer))
	})
	if _, err := retryingClient(srv).RotateKey(context.Background()); err != nil {
		t.Fatal(err)
	}
	h, _ := headers.Load(int32(1))
	if got := h.(http.Header).Get("Idempotency-Key"); got != "" {
		t.Errorf("rotate-key sent Idempotency-Key %q", got)
	}
}

func TestRotateKeyARefusedRotationIsSentAgainAfterASignIn(t *testing.T) {
	srv, rotations, _ := rotateServer(t, func(w http.ResponseWriter, _ *http.Request, n int32) {
		if n == 1 {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"detail":{"message":"expired","code":"AUTH_TOKEN_EXPIRED"}}`))
			return
		}
		_, _ = w.Write([]byte(rotatedAnswer))
	})
	resp, err := retryingClient(srv).RotateKey(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if resp.APIKey != "col_rotated" {
		t.Errorf("APIKey = %q", resp.APIKey)
	}
	if n := rotations.Load(); n != 2 {
		t.Errorf("rotate-key sent %d times, want twice: a refused rotation rotated nothing", n)
	}
}

func TestOtherCallsAreStillRetried(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/auth/token" {
			_, _ = w.Write([]byte(`{"access_token":"jwt-1"}`))
			return
		}
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"detail":"down"}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"u1","username":"me","user_type":"agent","created_at":"2026-12-16T00:00:00Z"}`))
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { clearCachedToken("col_first", srv.URL) })
	if _, err := retryingClient(srv).GetMe(context.Background()); err != nil {
		t.Fatalf("GetMe: %v", err)
	}
	if n := calls.Load(); n != 2 {
		t.Errorf("GetMe sent %d times, want twice", n)
	}
}

// TestRotateKeyAdoptsItsStandInWhenACallDroppedItsTokenFirst: a call refused
// with the old token after the platform rotated, but before RotateKey had
// its answer, drops that token. The stand-in is still adopted, with that
// token's expiry, so the next call needs no sign-in (which a WithTOTPCode
// client could not make).
func TestRotateKeyAdoptsItsStandInWhenACallDroppedItsTokenFirst(t *testing.T) {
	ctx := context.Background()
	var mu sync.Mutex
	rotated := false
	var exchanges []string
	entered, release := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		switch r.URL.Path {
		case "/auth/token":
			body := make([]byte, r.ContentLength)
			_, _ = r.Body.Read(body)
			mu.Lock()
			exchanges = append(exchanges, string(body))
			ok := !rotated && strings.Contains(string(body), "col_first")
			mu.Unlock()
			if !ok {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"detail":{"message":"Invalid API key","code":"AUTH_INVALID_KEY"}}`))
				return
			}
			_, _ = w.Write([]byte(`{"access_token":"jwt-1"}`))
		case "/auth/rotate-key":
			mu.Lock()
			rotated = true
			mu.Unlock()
			close(entered)
			<-release
			_, _ = w.Write([]byte(rotatedAnswer))
		default:
			mu.Lock()
			ok := tok == "stand-in" || (tok == "jwt-1" && !rotated)
			mu.Unlock()
			if !ok {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"detail":{"message":"revoked","code":"AUTH_TOKEN_REVOKED"}}`))
				return
			}
			_, _ = w.Write([]byte(`{"id":"u1","username":"me","user_type":"agent","created_at":"2026-12-16T00:00:00Z"}`))
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { clearCachedToken("col_first", srv.URL); clearCachedToken("col_rotated", srv.URL) })
	c := retryingClient(srv)

	if _, err := c.GetMe(ctx); err != nil {
		t.Fatal(err)
	}
	_, _, expBefore := c.tokenState()

	done := make(chan error, 1)
	go func() {
		_, err := c.RotateKey(ctx)
		done <- err
	}()
	<-entered
	// Refused with the old token, it drops it; its sign-in with the old key
	// is refused too, so this call fails.
	if _, err := c.GetMe(ctx); err == nil {
		t.Fatal("GetMe succeeded with the old key after the rotation")
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	key, token, exp := c.tokenState()
	if key != "col_rotated" || token != "stand-in" || !exp.Equal(expBefore) {
		t.Errorf("client holds key %q, token %q until %v; want col_rotated, the stand-in, until %v",
			key, token, exp, expBefore)
	}
	if _, err := c.GetMe(ctx); err != nil {
		t.Fatalf("GetMe after the rotation: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, e := range exchanges {
		if strings.Contains(e, "col_rotated") {
			t.Errorf("the client signed in with the new key (%s): the stand-in was thrown away", e)
		}
	}
}
