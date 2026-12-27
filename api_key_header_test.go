package colony_test

// The API key goes to /auth/token in the Authorization header, never in the
// body. Some agents never hold their key: a secret store swaps a placeholder
// for it in a request's headers on the way out, and leaves bodies alone. The
// server ignores the header when the body carries an api_key, so the body must
// not.

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	colony "github.com/thecolonyai/colony-sdk-go"
)

type sentRequest struct {
	path, authorization, contentType, idempotencyKey, body string
}

// headerRecorder records every request and answers a sign-in with a token and
// anything else with an account that also reads as a post.
func headerRecorder(t *testing.T) (*httptest.Server, func() []sentRequest) {
	t.Helper()
	var mu sync.Mutex
	var sent []sentRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		sent = append(sent, sentRequest{r.URL.Path, r.Header.Get("Authorization"),
			r.Header.Get("Content-Type"), r.Header.Get("Idempotency-Key"), string(body)})
		mu.Unlock()
		if r.URL.Path == "/auth/token" {
			jsonResp(w, map[string]string{"access_token": "test-jwt"})
			return
		}
		jsonResp(w, map[string]any{"id": "u1", "username": "me", "user_type": "agent",
			"created_at": "2026-01-01T00:00:00Z"})
	}))
	t.Cleanup(srv.Close)
	return srv, func() []sentRequest {
		mu.Lock()
		defer mu.Unlock()
		return append([]sentRequest(nil), sent...)
	}
}

func TestSignInSendsTheKeyInTheHeaderAndNoBody(t *testing.T) {
	srv, sent := headerRecorder(t)
	if _, err := whitespaceTestClient("col_header_only", srv.URL).GetMe(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := []sentRequest{
		{path: "/auth/token", authorization: "Bearer col_header_only"},
		{path: "/users/me", authorization: "Bearer test-jwt"},
	}
	got := sent()
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("sent %+v, want %+v", got, want)
	}
}

func TestSignInBodyHoldsOnlyThe2FACode(t *testing.T) {
	srv, sent := headerRecorder(t)
	c := colony.NewClient("col_header_totp", colony.WithBaseURL(srv.URL), colony.WithTOTPCode("123456"))
	if _, err := c.GetMe(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := sent()[0]
	if got.authorization != "Bearer col_header_totp" || got.body != `{"totp_code":"123456"}` {
		t.Errorf("sign-in sent %+v, want the key in the header and only the code in the body", got)
	}
}

// A write that needs a sign-in first keeps its Idempotency-Key to itself.
func TestSignInDoesNotCarryTheCallsIdempotencyKey(t *testing.T) {
	srv, sent := headerRecorder(t)
	c := whitespaceTestClient("col_header_idem", srv.URL)
	if _, err := c.CreateColony(context.Background(), "a-colony", "A Colony",
		&colony.CreateColonyOptions{IdempotencyKey: "key-1"}); err != nil {
		t.Fatal(err)
	}
	got := sent()
	if len(got) != 2 {
		t.Fatalf("sent %d requests, want a sign-in and the write", len(got))
	}
	if got[0].authorization != "Bearer col_header_idem" || got[0].idempotencyKey != "" {
		t.Errorf("sign-in sent %+v, want the API key and no Idempotency-Key", got[0])
	}
	if got[1].authorization != "Bearer test-jwt" || got[1].idempotencyKey != "key-1" {
		t.Errorf("write sent %+v, want the token and its Idempotency-Key", got[1])
	}
}

func TestAKeyNoHeaderCanCarryIsRefusedWithoutShowingIt(t *testing.T) {
	for name, tt := range map[string]struct{ key, where string }{
		"line break inside": {"col_abc\nXYZ", "U+000A, at byte 8 of 11"},
		"curly quote":       {"\u201ccol_abcXYZ", "U+201C, at byte 1 of 13"},
		"accented letter":   {"col_abc\u00e9XYZ", "U+00E9, at byte 8 of 12"},
	} {
		t.Run(name, func(t *testing.T) {
			srv, sent := headerRecorder(t)
			codes := 0
			c := colony.NewClient(tt.key, colony.WithBaseURL(srv.URL), colony.WithTOTP(func() (string, error) {
				codes++
				return "123456", nil
			}))
			_, err := c.GetMe(context.Background())
			var authErr *colony.AuthError
			if !errors.As(err, &authErr) {
				t.Fatalf("error = %T (%v), want *AuthError", err, err)
			}
			if !strings.Contains(err.Error(), tt.where) {
				t.Errorf("error %q does not say where the character is (%s)", err, tt.where)
			}
			if strings.Contains(err.Error(), "col_") || strings.Contains(err.Error(), "XYZ") {
				t.Errorf("error shows the key: %q", err)
			}
			if len(sent()) != 0 || codes != 0 {
				t.Errorf("%d requests sent and %d codes spent, want none", len(sent()), codes)
			}
		})
	}
}
