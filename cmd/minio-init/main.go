// cmd/minio-init bootstraps a MinIO (or any S3-compatible) instance for local
// development: it creates the bucket if absent and sets a browser-friendly CORS
// policy. It is idempotent — safe to run multiple times.
//
// Environment variables (all optional with defaults):
//
//	MINIO_ENDPOINT         MinIO URL reachable from this machine (default: http://localhost:9000)
//	MINIO_ACCESS_KEY       access key; falls back to MINIO_ROOT_USER, then STORAGE_ACCESS_KEY
//	MINIO_SECRET_KEY       secret key; falls back to MINIO_ROOT_PASSWORD, then STORAGE_SECRET_KEY
//	STORAGE_BUCKET         bucket to create (default: twopointo)
//	MINIO_REGION           AWS region string (default: us-east-1)
//	CORS_ALLOWED_ORIGINS   comma-separated list (default: http://localhost:5173)
//
// Usage:
//
//	go run ./cmd/minio-init
//	make minio-init
package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"
)

// ─── XML structs for the S3 CORS API ─────────────────────────────────────────

type corsConfiguration struct {
	XMLName  xml.Name   `xml:"CORSConfiguration"`
	CORSRule []corsRule `xml:"CORSRule"`
}

type corsRule struct {
	AllowedOrigins []string `xml:"AllowedOrigin"`
	AllowedMethods []string `xml:"AllowedMethod"`
	AllowedHeaders []string `xml:"AllowedHeader"`
	ExposeHeaders  []string `xml:"ExposeHeader"`
	MaxAgeSeconds  int      `xml:"MaxAgeSeconds"`
}

// ─── main ─────────────────────────────────────────────────────────────────────

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	endpoint := firstEnv("MINIO_ENDPOINT", "STORAGE_ENDPOINT", "http://localhost:9000")
	accessKey := firstEnv("MINIO_ACCESS_KEY", "MINIO_ROOT_USER", "STORAGE_ACCESS_KEY")
	secretKey := firstEnv("MINIO_SECRET_KEY", "MINIO_ROOT_PASSWORD", "STORAGE_SECRET_KEY")
	bucket := firstEnv("STORAGE_BUCKET", "twopointo")
	region := firstEnv("MINIO_REGION", "us-east-1")
	originsRaw := firstEnv("CORS_ALLOWED_ORIGINS", "http://localhost:5173")
	origins := splitTrim(originsRaw, ",")

	if accessKey == "" || secretKey == "" {
		log.Error("missing credentials",
			"hint", "set MINIO_ACCESS_KEY (or MINIO_ROOT_USER) and MINIO_SECRET_KEY (or MINIO_ROOT_PASSWORD)")
		os.Exit(1)
	}

	endpoint = strings.TrimRight(endpoint, "/")

	log.Info("minio-init starting",
		"endpoint", endpoint,
		"bucket", bucket,
		"origins", origins,
	)

	c := &s3client{
		endpoint:  endpoint,
		accessKey: accessKey,
		secretKey: secretKey,
		bucket:    bucket,
		region:    region,
		http:      &http.Client{Timeout: 15 * time.Second},
		log:       log,
	}

	if err := c.createBucket(); err != nil {
		log.Error("bucket setup failed", "error", err)
		os.Exit(1)
	}

	if err := c.setCORS(origins); err != nil {
		if err == errCORSNotImplemented {
			log.Warn("per-bucket CORS API not available (501) — using global MINIO_API_CORS_ALLOW_ORIGIN instead; skipping CORS setup")
		} else {
			log.Error("cors setup failed", "error", err)
			os.Exit(1)
		}
	}

	log.Info("minio-init complete", "bucket", bucket)
}

// ─── s3client ─────────────────────────────────────────────────────────────────

type s3client struct {
	endpoint  string
	accessKey string
	secretKey string
	bucket    string
	region    string
	http      *http.Client
	log       *slog.Logger
}

// createBucket issues PUT /<bucket>. 200 = created, 409 = already exists (both OK).
func (c *s3client) createBucket() error {
	rawURL := c.endpoint + "/" + c.bucket
	req, err := http.NewRequest(http.MethodPut, rawURL, http.NoBody)
	if err != nil {
		return err
	}
	c.sign(req, nil)

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("cannot reach MinIO at %s: %w", c.endpoint, err)
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body) //nolint:errcheck

	switch resp.StatusCode {
	case http.StatusOK:
		c.log.Info("bucket created", "bucket", c.bucket)
	case http.StatusConflict: // 409 BucketAlreadyOwnedByYou
		c.log.Info("bucket already exists", "bucket", c.bucket)
	default:
		return fmt.Errorf("unexpected status %d from PUT /%s", resp.StatusCode, c.bucket)
	}
	return nil
}

// setCORS issues PUT /<bucket>?cors with the S3 CORS XML.
func (c *s3client) setCORS(origins []string) error {
	cfg := corsConfiguration{
		CORSRule: []corsRule{{
			AllowedOrigins: origins,
			AllowedMethods: []string{"GET", "PUT", "POST", "DELETE", "HEAD"},
			AllowedHeaders: []string{"*"},
			ExposeHeaders:  []string{"ETag", "x-amz-request-id", "x-amz-id-2"},
			MaxAgeSeconds:  3000,
		}},
	}

	xmlBody, err := xml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("marshal CORS xml: %w", err)
	}
	// S3 CORS XML must start with the XML declaration.
	body := append([]byte(`<?xml version="1.0" encoding="UTF-8"?>`+"\n"), xmlBody...)

	// Content-MD5 is required by the S3 CORS PUT API.
	sum := md5.Sum(body)
	contentMD5 := base64.StdEncoding.EncodeToString(sum[:])

	rawURL := c.endpoint + "/" + c.bucket + "?cors"
	req, err := http.NewRequest(http.MethodPut, rawURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/xml")
	req.Header.Set("Content-MD5", contentMD5)
	c.sign(req, body)

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("cors PUT failed: %w", err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)

	switch resp.StatusCode {
	case http.StatusOK:
		c.log.Info("cors set", "bucket", c.bucket, "origins", origins)
	case http.StatusNotImplemented: // 501 — MinIO configured with MINIO_API_CORS_ALLOW_ORIGIN
		return errCORSNotImplemented
	default:
		return fmt.Errorf("unexpected status %d: %s", resp.StatusCode, string(respBody))
	}
	return nil
}

// errCORSNotImplemented is returned by setCORS when the server responds 501.
// This happens when MinIO is started with MINIO_API_CORS_ALLOW_ORIGIN set,
// which disables the per-bucket CORS API in favour of global CORS config.
var errCORSNotImplemented = fmt.Errorf("501 Not Implemented")

// ─── AWS Signature Version 4 (header-based) ──────────────────────────────────

// sign adds the Authorization header (AWS SigV4) to req.
// body should contain the full request body; pass nil or empty for no-body requests.
func (c *s3client) sign(req *http.Request, body []byte) {
	now := time.Now().UTC()
	date := now.Format("20060102")
	datetime := now.Format("20060102T150405Z")

	// SHA-256 of the request body ("UNSIGNED-PAYLOAD" could be used for presigned
	// URLs, but for authenticated requests we use the real hash).
	bodyHash := sha256hex(body)

	req.Header.Set("x-amz-date", datetime)
	req.Header.Set("x-amz-content-sha256", bodyHash)

	// Determine which headers to sign (sorted alphabetically).
	toSign := []string{"host", "x-amz-content-sha256", "x-amz-date"}
	if req.Header.Get("Content-MD5") != "" {
		toSign = append(toSign, "content-md5")
	}
	if req.Header.Get("Content-Type") != "" {
		toSign = append(toSign, "content-type")
	}
	sort.Strings(toSign)

	// Canonical headers: lowercased name + colon + trimmed value + newline.
	var canonHeaders strings.Builder
	for _, h := range toSign {
		var val string
		if h == "host" {
			val = req.URL.Host
		} else {
			val = strings.TrimSpace(req.Header.Get(h))
		}
		canonHeaders.WriteString(h + ":" + val + "\n")
	}
	signedHeaders := strings.Join(toSign, ";")

	// Canonical query string: sort params, AWS-escape key=value, join with &.
	params := req.URL.Query()
	pkeys := make([]string, 0, len(params))
	for k := range params {
		pkeys = append(pkeys, k)
	}
	sort.Strings(pkeys)
	var canonQS strings.Builder
	for i, k := range pkeys {
		if i > 0 {
			canonQS.WriteByte('&')
		}
		canonQS.WriteString(awsEscape(k) + "=" + awsEscape(params.Get(k)))
	}

	// Canonical URI (path component, already percent-encoded by net/url).
	canonURI := req.URL.EscapedPath()
	if canonURI == "" {
		canonURI = "/"
	}

	canonReq := strings.Join([]string{
		req.Method,
		canonURI,
		canonQS.String(),
		canonHeaders.String(),
		signedHeaders,
		bodyHash,
	}, "\n")

	scope := date + "/" + c.region + "/s3/aws4_request"
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		datetime,
		scope,
		sha256hex([]byte(canonReq)),
	}, "\n")

	sigKey := deriveSigningKey(c.secretKey, date, c.region)
	signature := hex.EncodeToString(hmacSHA256(sigKey, []byte(stringToSign)))

	req.Header.Set("Authorization", fmt.Sprintf(
		"AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		c.accessKey, scope, signedHeaders, signature,
	))
}

// ─── crypto helpers ───────────────────────────────────────────────────────────

func hmacSHA256(key, data []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(data)
	return mac.Sum(nil)
}

func sha256hex(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func deriveSigningKey(secret, date, region string) []byte {
	kDate := hmacSHA256([]byte("AWS4"+secret), []byte(date))
	kRegion := hmacSHA256(kDate, []byte(region))
	kService := hmacSHA256(kRegion, []byte("s3"))
	return hmacSHA256(kService, []byte("aws4_request"))
}

// awsEscape percent-encodes s per RFC 3986 (space → %20, not +).
func awsEscape(s string) string {
	return strings.ReplaceAll(url.QueryEscape(s), "+", "%20")
}

// ─── env helpers ──────────────────────────────────────────────────────────────

// firstEnv returns the value of the first env var in keys that is non-empty.
// If all vars are empty, the last key is treated as a literal default value
// when it contains no uppercase letters (i.e. it's not a variable name).
func firstEnv(keys ...string) string {
	for i, k := range keys {
		v := os.Getenv(k)
		if v != "" {
			return v
		}
		// If this is the last element and it looks like a default value
		// (contains lowercase or digits, not a typical env var name), return it.
		if i == len(keys)-1 && !isEnvVarName(k) {
			return k
		}
	}
	return ""
}

// isEnvVarName reports whether s looks like an environment variable name
// (uppercase letters, digits, underscores only).
func isEnvVarName(s string) bool {
	for _, r := range s {
		if !((r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_') {
			return false
		}
	}
	return true
}

func splitTrim(s, sep string) []string {
	parts := strings.Split(s, sep)
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}
