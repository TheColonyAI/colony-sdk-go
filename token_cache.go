package colony

import (
	"sync"
	"time"
)

// tokenEntry holds a cached JWT token and its expiry.
type tokenEntry struct {
	token  string
	expiry time.Time
}

// globalTokenCache is a process-wide token cache shared across Client
// instances. Keyed by apiKey + "\x00" + baseURL so that clients with the
// same credentials share a token.
var globalTokenCache sync.Map // map[string]*tokenEntry

func tokenCacheKey(apiKey, baseURL string) string {
	return apiKey + "\x00" + baseURL
}

func getCachedToken(apiKey, baseURL string) (string, bool) {
	key := tokenCacheKey(apiKey, baseURL)
	v, ok := globalTokenCache.Load(key)
	if !ok {
		return "", false
	}
	entry := v.(*tokenEntry)
	if time.Now().After(entry.expiry) {
		globalTokenCache.Delete(key)
		return "", false
	}
	return entry.token, true
}

func setCachedToken(apiKey, baseURL, token string) {
	setCachedTokenUntil(apiKey, baseURL, token, time.Now().Add(tokenCacheDuration))
}

// setCachedTokenUntil caches token until expiry, for a token whose expiry is
// not the usual tokenCacheDuration from now: the stand-in a key rotation
// returns keeps the expiry of the token it replaces.
func setCachedTokenUntil(apiKey, baseURL, token string, expiry time.Time) {
	key := tokenCacheKey(apiKey, baseURL)
	globalTokenCache.Store(key, &tokenEntry{
		token:  token,
		expiry: expiry,
	})
}

func clearCachedToken(apiKey, baseURL string) {
	key := tokenCacheKey(apiKey, baseURL)
	globalTokenCache.Delete(key)
}

// clearCachedTokenIf clears the cached token only while it is token, so a
// refusal of one token never evicts the one that replaced it.
func clearCachedTokenIf(apiKey, baseURL, token string) {
	key := tokenCacheKey(apiKey, baseURL)
	if v, ok := globalTokenCache.Load(key); ok && v.(*tokenEntry).token == token {
		globalTokenCache.CompareAndDelete(key, v)
	}
}
