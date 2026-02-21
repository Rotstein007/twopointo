// Package storage provides the storage.Provider abstraction for S3-compatible
// object storage (MinIO, AWS S3, Cloudflare R2, etc.).
//
// Presigned URL generation is implemented in pure Go using AWS Signature
// Version 4 (query-string authentication) — no external SDK dependency.
package storage

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// Provider is the storage abstraction used by the official service.
type Provider interface {
	// PresignPut generates a presigned PUT URL for direct client upload.
	// Returns the URL and any headers the client must send with the PUT request.
	PresignPut(ctx context.Context, key string, ttl time.Duration) (uploadURL string, headers map[string]string, err error)

	// PresignGet generates a presigned GET URL for direct client download.
	PresignGet(ctx context.Context, key string, ttl time.Duration) (downloadURL string, err error)

	// Delete removes an object from storage (server-to-server, idempotent).
	Delete(ctx context.Context, key string) error
}

// S3Provider implements Provider for any S3-compatible storage backend using
// AWS Signature Version 4 presigned URLs generated entirely in the Go standard
// library (no aws-sdk-go dependency).
//
// MinIO path-style access is assumed: URLs are of the form
//
//	<endpoint>/<bucket>/<key>
type S3Provider struct {
	internalEndpoint string // e.g. "http://minio:9000"  — used for server-side DELETE
	publicEndpoint   string // e.g. "http://localhost:9000" — used in URLs returned to clients
	bucket           string
	accessKey        string
	secretKey        string
	region           string
	httpClient       *http.Client
}

// NewS3Provider creates an S3Provider.
//   - internalEndpoint: storage URL reachable from the API server (for DELETE).
//   - publicEndpoint:   storage URL reachable from browsers (for presigned PUT/GET URLs).
func NewS3Provider(internalEndpoint, publicEndpoint, bucket, accessKey, secretKey, region string) *S3Provider {
	return &S3Provider{
		internalEndpoint: strings.TrimRight(internalEndpoint, "/"),
		publicEndpoint:   strings.TrimRight(publicEndpoint, "/"),
		bucket:           bucket,
		accessKey:        accessKey,
		secretKey:        secretKey,
		region:           region,
		httpClient:       &http.Client{Timeout: 15 * time.Second},
	}
}

// PresignPut returns a presigned PUT URL valid for ttl.
// The client must send "x-amz-content-sha256: UNSIGNED-PAYLOAD" with the PUT.
func (p *S3Provider) PresignPut(_ context.Context, key string, ttl time.Duration) (string, map[string]string, error) {
	u, err := p.presign(http.MethodPut, p.publicEndpoint, key, ttl)
	if err != nil {
		return "", nil, err
	}
	// Some S3-compatible servers require this header on the actual PUT request
	// when the presigned URL was generated with UNSIGNED-PAYLOAD.
	return u, map[string]string{"x-amz-content-sha256": "UNSIGNED-PAYLOAD"}, nil
}

// PresignGet returns a presigned GET URL valid for ttl.
func (p *S3Provider) PresignGet(_ context.Context, key string, ttl time.Duration) (string, error) {
	return p.presign(http.MethodGet, p.publicEndpoint, key, ttl)
}

// Delete removes the object at key using a presigned DELETE request to the
// internal endpoint. Returns nil if the object did not exist (404 is idempotent).
func (p *S3Provider) Delete(ctx context.Context, key string) error {
	u, err := p.presign(http.MethodDelete, p.internalEndpoint, key, 5*time.Minute)
	if err != nil {
		return fmt.Errorf("storage: presign delete: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, u, nil)
	if err != nil {
		return fmt.Errorf("storage: build delete request: %w", err)
	}
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("storage: delete request: %w", err)
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode != http.StatusNotFound {
		return fmt.Errorf("storage: delete returned HTTP %d", resp.StatusCode)
	}
	return nil
}

// presign creates an AWS Signature V4 presigned URL (query-string authentication).
// Reference: https://docs.aws.amazon.com/AmazonS3/latest/API/sigv4-query-string-auth.html
func (p *S3Provider) presign(method, endpointBase, key string, ttl time.Duration) (string, error) {
	now := time.Now().UTC()
	datetime := now.Format("20060102T150405Z")
	date := now.Format("20060102")

	parsed, err := url.Parse(endpointBase)
	if err != nil {
		return "", fmt.Errorf("storage: parse endpoint %q: %w", endpointBase, err)
	}
	host := parsed.Host

	// Path-style: /<bucket>/<key>
	objectPath := "/" + p.bucket + "/" + key

	credential := p.accessKey + "/" + date + "/" + p.region + "/s3/aws4_request"
	expires := fmt.Sprintf("%d", int(ttl.Seconds()))

	// Query parameters included in the signature scope (sorted below).
	params := map[string]string{
		"X-Amz-Algorithm":     "AWS4-HMAC-SHA256",
		"X-Amz-Credential":    credential,
		"X-Amz-Date":          datetime,
		"X-Amz-Expires":       expires,
		"X-Amz-SignedHeaders": "host",
	}
	canonicalQS := buildCanonicalQuery(params)

	// Canonical request.
	encodedPath := uriEncodePath(objectPath)
	canonicalReq := strings.Join([]string{
		method,
		encodedPath,
		canonicalQS,
		"host:" + host + "\n", // canonical headers (must end with \n)
		"host",                // signed headers
		"UNSIGNED-PAYLOAD",
	}, "\n")

	// String to sign.
	scope := date + "/" + p.region + "/s3/aws4_request"
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		datetime,
		scope,
		sha256Hex([]byte(canonicalReq)),
	}, "\n")

	// Signing key and signature.
	sigKey := deriveSigningKey(p.secretKey, date, p.region)
	signature := hex.EncodeToString(hmacSHA256(sigKey, []byte(stringToSign)))

	return endpointBase + encodedPath + "?" + canonicalQS + "&X-Amz-Signature=" + signature, nil
}

// buildCanonicalQuery builds the canonical query string per AWS SigV4:
// parameters sorted by key name, both key and value RFC 3986–encoded (space → %20).
func buildCanonicalQuery(params map[string]string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, awsEscape(k)+"="+awsEscape(params[k]))
	}
	return strings.Join(parts, "&")
}

// awsEscape percent-encodes s per RFC 3986 (space → %20, not +).
func awsEscape(s string) string {
	return strings.ReplaceAll(url.QueryEscape(s), "+", "%20")
}

// uriEncodePath encodes each path segment independently, preserving "/" as separator.
func uriEncodePath(path string) string {
	segments := strings.Split(path, "/")
	for i, seg := range segments {
		segments[i] = url.PathEscape(seg)
	}
	return strings.Join(segments, "/")
}

func hmacSHA256(key, data []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(data)
	return mac.Sum(nil)
}

func sha256Hex(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// deriveSigningKey computes the AWS SigV4 derived signing key.
func deriveSigningKey(secretKey, date, region string) []byte {
	kDate := hmacSHA256([]byte("AWS4"+secretKey), []byte(date))
	kRegion := hmacSHA256(kDate, []byte(region))
	kService := hmacSHA256(kRegion, []byte("s3"))
	return hmacSHA256(kService, []byte("aws4_request"))
}
