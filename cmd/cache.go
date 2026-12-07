package cmd

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/trodemaster/apple-mail-cli/internal/cache"
)

const (
	accountsCacheTTL = 24 * time.Hour
	messagesCacheTTL = 5 * time.Minute
)

var (
	noCacheFlag      bool
	forceRefreshFlag bool
)

// cachedFetch returns cached data under key when fresh (and caching is on),
// otherwise calls fetch and stores the result. cachedAt is zero for fresh data.
func cachedFetch[T any](key string, ttl time.Duration, fetch func() (T, error)) (T, time.Time, error) {
	var zero T
	c, err := cache.New()
	if err != nil || noCacheFlag {
		v, err := fetch()
		return v, time.Time{}, err
	}
	c.SetTTL(ttl)
	if !forceRefreshFlag {
		var v T
		if at, ok, _ := c.GetAt(key, &v); ok {
			return v, at, nil
		}
	}
	v, err := fetch()
	if err != nil {
		return zero, time.Time{}, err
	}
	_ = c.Set(key, v)
	return v, time.Time{}, nil
}

// cacheKey builds a filename-safe key from a prefix and parameters.
func cacheKey(prefix string, params any) string {
	b, _ := json.Marshal(params)
	sum := sha256.Sum256(b)
	return prefix + hex.EncodeToString(sum[:8])
}

// invalidateMessageCaches drops cached message lists after any change amail
// makes to messages, so the next list reflects it.
func invalidateMessageCaches() {
	if c, err := cache.New(); err == nil {
		_ = c.DeletePrefix("msgs-")
	}
}
