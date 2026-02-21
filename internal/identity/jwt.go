package identity

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"os"
	"time"

	gojwt "github.com/golang-jwt/jwt/v5"
	"github.com/oklog/ulid/v2"
)

const (
	// ScopeAPI is the scope for a full-access JWT.
	ScopeAPI = "api"
	// Scope2FAVerify is the scope for a partial JWT that only permits 2FA operations.
	Scope2FAVerify = "2fa_verify"
)

// Keys holds the RSA keypair used for JWT signing and verification.
type Keys struct {
	Private *rsa.PrivateKey
	// KID is the key identifier embedded in JWT headers and JWKS.
	KID string
}

// LoadOrGenerateKeys loads the RSA key from a PEM file (if path non-empty),
// or generates a 2048-bit ephemeral key.
// Ephemeral keys are suitable for development only — restart invalidates all tokens.
func LoadOrGenerateKeys(path string) (*Keys, error) {
	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("reading RSA key file %q: %w", path, err)
		}
		block, _ := pem.Decode(data)
		if block == nil {
			return nil, fmt.Errorf("no PEM block in %q", path)
		}
		key, err := x509.ParsePKCS1PrivateKey(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("parsing RSA PKCS1 key: %w", err)
		}
		return &Keys{Private: key, KID: ulid.Make().String()}, nil
	}

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, fmt.Errorf("generating RSA key: %w", err)
	}
	return &Keys{Private: key, KID: ulid.Make().String()}, nil
}

// Claims is the custom JWT claims payload.
type Claims struct {
	Scope string `json:"scope"`
	gojwt.RegisteredClaims
}

// IssueAccessToken issues a full-scope JWT for the given user.
func (k *Keys) IssueAccessToken(userID, issuer string, ttl time.Duration) (string, error) {
	return k.issue(userID, issuer, ScopeAPI, ttl)
}

// IssuePartialToken issues a 2fa_verify-scoped JWT (used before 2FA is completed).
func (k *Keys) IssuePartialToken(userID, issuer string, ttl time.Duration) (string, error) {
	return k.issue(userID, issuer, Scope2FAVerify, ttl)
}

func (k *Keys) issue(userID, issuer, scope string, ttl time.Duration) (string, error) {
	now := time.Now()
	claims := Claims{
		Scope: scope,
		RegisteredClaims: gojwt.RegisteredClaims{
			Subject:   userID,
			Issuer:    issuer,
			IssuedAt:  gojwt.NewNumericDate(now),
			ExpiresAt: gojwt.NewNumericDate(now.Add(ttl)),
			ID:        ulid.Make().String(),
		},
	}
	t := gojwt.NewWithClaims(gojwt.SigningMethodRS256, claims)
	t.Header["kid"] = k.KID
	return t.SignedString(k.Private)
}

// ValidateToken parses and validates a JWT, returning its claims.
func (k *Keys) ValidateToken(tokenStr string) (*Claims, error) {
	var claims Claims
	_, err := gojwt.ParseWithClaims(
		tokenStr, &claims,
		func(t *gojwt.Token) (interface{}, error) {
			if _, ok := t.Method.(*gojwt.SigningMethodRSA); !ok {
				return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
			}
			return &k.Private.PublicKey, nil
		},
		gojwt.WithValidMethods([]string{"RS256"}),
	)
	if err != nil {
		return nil, err
	}
	return &claims, nil
}

// JWKS returns the JSON Web Key Set for the public key (RFC 7517).
func (k *Keys) JWKS() ([]byte, error) {
	pub := &k.Private.PublicKey
	n := base64.RawURLEncoding.EncodeToString(pub.N.Bytes())
	// Encode exponent as big-endian bytes; for e=65537 this is [1,0,1] → "AQAB"
	e := base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pub.E)).Bytes())
	return json.Marshal(map[string]any{
		"keys": []map[string]any{
			{
				"kty": "RSA",
				"use": "sig",
				"alg": "RS256",
				"kid": k.KID,
				"n":   n,
				"e":   e,
			},
		},
	})
}
