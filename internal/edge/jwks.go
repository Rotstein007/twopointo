package edge

import (
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"sync"
	"time"

	gojwt "github.com/golang-jwt/jwt/v5"
)

// JWKSCache fetches and caches the RSA public key from the identity service JWKS endpoint.
// It refreshes the cache every ttl duration, and on JWT validation failure (key rotation).
type JWKSCache struct {
	url       string
	mu        sync.RWMutex
	key       *rsa.PublicKey
	fetchedAt time.Time
	ttl       time.Duration
}

// NewJWKSCache creates a cache that fetches from <identityURL>/auth/jwks.
func NewJWKSCache(identityURL string) *JWKSCache {
	return &JWKSCache{
		url: identityURL + "/auth/jwks",
		ttl: time.Hour,
	}
}

// GetKey returns the cached public key, refreshing if stale.
func (c *JWKSCache) GetKey() (*rsa.PublicKey, error) {
	c.mu.RLock()
	if c.key != nil && time.Since(c.fetchedAt) < c.ttl {
		k := c.key
		c.mu.RUnlock()
		return k, nil
	}
	c.mu.RUnlock()
	return c.refresh()
}

func (c *JWKSCache) refresh() (*rsa.PublicKey, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	// Double-check after acquiring write lock.
	if c.key != nil && time.Since(c.fetchedAt) < c.ttl {
		return c.key, nil
	}

	resp, err := http.Get(c.url) //nolint:noctx
	if err != nil {
		if c.key != nil {
			return c.key, nil // serve stale on transient error
		}
		return nil, fmt.Errorf("fetching JWKS from %s: %w", c.url, err)
	}
	defer resp.Body.Close()

	var jwks struct {
		Keys []struct {
			N string `json:"n"`
			E string `json:"e"`
		} `json:"keys"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&jwks); err != nil {
		return nil, fmt.Errorf("decoding JWKS: %w", err)
	}
	if len(jwks.Keys) == 0 {
		return nil, fmt.Errorf("empty JWKS from %s", c.url)
	}

	k := jwks.Keys[0]
	nBytes, err := base64.RawURLEncoding.DecodeString(k.N)
	if err != nil {
		return nil, fmt.Errorf("decoding JWKS n: %w", err)
	}
	eBytes, err := base64.RawURLEncoding.DecodeString(k.E)
	if err != nil {
		return nil, fmt.Errorf("decoding JWKS e: %w", err)
	}

	pub := &rsa.PublicKey{
		N: new(big.Int).SetBytes(nBytes),
		E: int(new(big.Int).SetBytes(eBytes).Int64()),
	}
	c.key = pub
	c.fetchedAt = time.Now()
	return pub, nil
}

// claims is a minimal JWT claims struct for Edge validation.
type claims struct {
	Scope string `json:"scope"`
	gojwt.RegisteredClaims
}

// ValidateToken validates a JWT against the cached JWKS.
// On signature failure it refreshes the JWKS once and retries (supports key rotation).
// Returns the user ID (JWT subject) on success, error on invalid or partial-scope token.
func (c *JWKSCache) ValidateToken(tokenStr string) (string, error) {
	userID, err := c.validateWithCurrentKey(tokenStr)
	if err != nil {
		// Attempt one JWKS refresh and retry (handles key rotation).
		if _, refreshErr := c.refresh(); refreshErr == nil {
			userID, err = c.validateWithCurrentKey(tokenStr)
		}
	}
	return userID, err
}

func (c *JWKSCache) validateWithCurrentKey(tokenStr string) (string, error) {
	key, err := c.GetKey()
	if err != nil {
		return "", err
	}

	var cl claims
	_, err = gojwt.ParseWithClaims(
		tokenStr, &cl,
		func(t *gojwt.Token) (interface{}, error) {
			if _, ok := t.Method.(*gojwt.SigningMethodRSA); !ok {
				return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
			}
			return key, nil
		},
		gojwt.WithValidMethods([]string{"RS256"}),
	)
	if err != nil {
		return "", err
	}
	// Only full-scope access tokens are accepted by Edge. partial_token (scope=2fa_verify)
	// must not be able to call any chat API.
	if cl.Scope != "api" {
		return "", fmt.Errorf("token scope %q is not permitted here (full access token required)", cl.Scope)
	}
	return cl.Subject, nil
}
