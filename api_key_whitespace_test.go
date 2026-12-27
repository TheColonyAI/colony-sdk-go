package colony_test

// The client ignores spaces and line breaks around an API key.
//
// A key read from a file or pasted from a page often ends in a newline, and
// until platform release 2026-12-17a the server refused every such key at
// /auth/token. The server now trims it; the client does too, where the key
// comes in, so a padded key works against any server and the key the client
// holds, sends and caches its token under is the clean one. A Colony API key
// never contains whitespace.

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	colony "github.com/thecolonyai/colony-sdk-go"
)

const whitespaceTestKey = "col_abc123-XYZ_789"

var paddedKeys = []struct {
	name string
	key  string
}{
	{"trailing newline", whitespaceTestKey + "\n"},
	{"trailing CRLF", whitespaceTestKey + "\r\n"},
	{"surrounding spaces", "  " + whitespaceTestKey + "  "},
	{"surrounding tabs", "\t" + whitespaceTestKey + "\t"},
	{"mixed", " \n\t" + whitespaceTestKey + " \t\n"},
}

// keyRecorder serves /auth/token, /users/me and /auth/rotate-key, and records
// the API key each token exchange carries in its Authorization header.
type keyRecorder struct {
	mu       sync.Mutex
	sent     []any
	bearers  []string
	rotateTo string
	// standIn, when set, is the access_token the rotation answers with
	// beside the new key (platform release 2026-12-16a).
	standIn string
}

func (k *keyRecorder) handler(t *testing.T) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "POST /auth/token":
			if body, _ := io.ReadAll(r.Body); len(body) != 0 {
				t.Errorf("/auth/token body = %q, want none", body)
			}
			k.mu.Lock()
			k.sent = append(k.sent, strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer")))
			k.mu.Unlock()
			jsonResp(w, map[string]string{"access_token": "test-jwt"})
		case "GET /users/me":
			k.mu.Lock()
			k.bearers = append(k.bearers, r.Header.Get("Authorization"))
			k.mu.Unlock()
			jsonResp(w, map[string]any{
				"id": "me", "username": "me", "user_type": "agent",
				"created_at": "2026-01-01T00:00:00Z",
			})
		case "POST /auth/rotate-key":
			body := map[string]any{"api_key": k.rotateTo}
			if k.standIn != "" {
				body["access_token"] = k.standIn
			}
			jsonResp(w, body)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}
}

func (k *keyRecorder) keys() []any {
	k.mu.Lock()
	defer k.mu.Unlock()
	return append([]any(nil), k.sent...)
}

func (k *keyRecorder) authorizations() []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return append([]string(nil), k.bearers...)
}

func whitespaceTestClient(apiKey, baseURL string) *colony.Client {
	return colony.NewClient(apiKey,
		colony.WithBaseURL(baseURL),
		colony.WithTimeout(5*time.Second),
		colony.WithRetry(colony.RetryConfig{MaxRetries: 0, RetryOn: map[int]bool{}}),
	)
}

func TestAPIKeyWhitespaceIsNotSentToTheTokenExchange(t *testing.T) {
	for _, tt := range paddedKeys {
		t.Run(tt.name, func(t *testing.T) {
			rec := &keyRecorder{}
			srv := httptest.NewServer(rec.handler(t))
			t.Cleanup(srv.Close)

			if _, err := whitespaceTestClient(tt.key, srv.URL).GetMe(context.Background()); err != nil {
				t.Fatal(err)
			}
			if got := rec.keys(); len(got) != 1 || got[0] != whitespaceTestKey {
				t.Errorf("/auth/token key = %q, want [%q]", got, whitespaceTestKey)
			}
		})
	}
}

// The token cache is keyed by the key, so a padded key and the clean one share
// one entry instead of signing in once each.
func TestAPIKeyWhitespaceSharesTheCleanKeysCachedToken(t *testing.T) {
	rec := &keyRecorder{}
	srv := httptest.NewServer(rec.handler(t))
	t.Cleanup(srv.Close)

	if _, err := whitespaceTestClient(whitespaceTestKey, srv.URL).GetMe(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := whitespaceTestClient(whitespaceTestKey+"\n", srv.URL).GetMe(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := rec.keys(); len(got) != 1 {
		t.Errorf("token exchanges = %q, want one: the padded key should use the cached token", got)
	}
}

func TestAPIKeyOfOnlyWhitespaceIsSentAsAnEmptyKey(t *testing.T) {
	for _, key := range []string{" \n\t", ""} {
		rec := &keyRecorder{}
		srv := httptest.NewServer(rec.handler(t))
		if _, err := whitespaceTestClient(key, srv.URL).GetMe(context.Background()); err != nil {
			t.Fatal(err)
		}
		srv.Close()
		if got := rec.keys(); len(got) != 1 || got[0] != "" {
			t.Errorf("key %q: /auth/token key = %q, want [\"\"]", key, got)
		}
	}
}

func TestRotateKeyHoldsTheNewKeyWithoutWhitespace(t *testing.T) {
	rec := &keyRecorder{rotateTo: " col_new\n"}
	srv := httptest.NewServer(rec.handler(t))
	t.Cleanup(srv.Close)

	client := whitespaceTestClient(whitespaceTestKey, srv.URL)
	if _, err := client.RotateKey(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := client.GetMe(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := rec.keys()
	if len(got) != 2 || got[0] != whitespaceTestKey || got[1] != "col_new" {
		t.Errorf("/auth/token keys = %q, want [%q \"col_new\"]", got, whitespaceTestKey)
	}
}

// The rotation's stand-in token is adopted under the clean key: the client
// carries on with it, and it is cached under the key without its whitespace,
// so a client made later with the clean key finds it and signs in no more.
func TestRotateKeyAdoptsTheStandInUnderTheCleanKey(t *testing.T) {
	rec := &keyRecorder{rotateTo: " col_new_standin\n", standIn: "stand-in-jwt"}
	srv := httptest.NewServer(rec.handler(t))
	t.Cleanup(srv.Close)

	client := whitespaceTestClient(whitespaceTestKey, srv.URL)
	if _, err := client.GetMe(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := client.RotateKey(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := client.GetMe(context.Background()); err != nil {
		t.Fatal(err)
	}
	later := whitespaceTestClient("col_new_standin", srv.URL)
	if _, err := later.GetMe(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := rec.keys(); len(got) != 1 || got[0] != whitespaceTestKey {
		t.Errorf("/auth/token keys = %q, want only the first sign-in, [%q]", got, whitespaceTestKey)
	}
	want := []string{"Bearer test-jwt", "Bearer stand-in-jwt", "Bearer stand-in-jwt"}
	got := rec.authorizations()
	if len(got) != len(want) {
		t.Fatalf("/users/me Authorization = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("/users/me Authorization = %q, want %q", got, want)
			break
		}
	}
}
