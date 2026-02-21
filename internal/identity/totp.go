package identity

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
)

const (
	recoveryCodeCount  = 10 // D-03, Option A: 10 codes
	recoveryCodeLength = 8  // D-03, Option A: 8 chars each

	// Base32-safe charset: A-Z plus 2-7 (32 characters, as per RFC 4648).
	recoveryCharset = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"
)

// BackupCode is stored as JSON in two_fa.backup_codes_json.
type BackupCode struct {
	Hash string `json:"hash"` // SHA-256 hex of the raw 8-char code (uppercase, no dash)
	Used bool   `json:"used"`
}

// GenerateTOTPSecret creates a new TOTP key for the given account email.
func GenerateTOTPSecret(email string) (*otp.Key, error) {
	return totp.Generate(totp.GenerateOpts{
		Issuer:      "twopointo",
		AccountName: email,
	})
}

// ValidateTOTP checks a 6-digit TOTP code against the secret.
// Uses the default ±30 s clock drift tolerance.
func ValidateTOTP(code, secret string) bool {
	return totp.Validate(code, secret)
}

// GenerateRecoveryCodes produces 10 single-use recovery codes (D-03, Option A).
// Returns the plain codes to display to the user (format "XXXX-XXXX") and
// the hashed codes for DB storage.
func GenerateRecoveryCodes() (plain []string, codes []BackupCode, err error) {
	plain = make([]string, recoveryCodeCount)
	codes = make([]BackupCode, recoveryCodeCount)
	for i := range recoveryCodeCount {
		raw, genErr := generateRecoveryCode()
		if genErr != nil {
			return nil, nil, fmt.Errorf("generating recovery code %d: %w", i, genErr)
		}
		plain[i] = raw[:4] + "-" + raw[4:] // XXXX-XXXX display format
		codes[i] = BackupCode{Hash: hashRecoveryCode(raw), Used: false}
	}
	return plain, codes, nil
}

func generateRecoveryCode() (string, error) {
	b := make([]byte, recoveryCodeLength)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	out := make([]byte, recoveryCodeLength)
	for i, v := range b {
		out[i] = recoveryCharset[int(v)%len(recoveryCharset)]
	}
	return string(out), nil
}

// hashRecoveryCode returns the SHA-256 hex hash of an 8-char raw code.
// The code is normalised to uppercase before hashing.
func hashRecoveryCode(raw string) string {
	h := sha256.Sum256([]byte(strings.ToUpper(raw)))
	return hex.EncodeToString(h[:])
}

// NormalizeRecoveryCode strips dashes and uppercases a user-supplied code.
func NormalizeRecoveryCode(code string) string {
	return strings.ToUpper(strings.ReplaceAll(code, "-", ""))
}

// UseRecoveryCode checks whether the user-supplied input matches a stored code.
// Returns (found, alreadyUsed, updatedCodes).
// If found && !alreadyUsed, the caller must persist updatedCodes to mark it used.
func UseRecoveryCode(input string, codes []BackupCode) (found, alreadyUsed bool, updated []BackupCode) {
	norm := NormalizeRecoveryCode(input)
	inputHash := hashRecoveryCode(norm)

	updated = make([]BackupCode, len(codes))
	copy(updated, codes)

	for i, c := range updated {
		if c.Hash == inputHash {
			found = true
			alreadyUsed = c.Used
			if !c.Used {
				updated[i].Used = true
			}
			return
		}
	}
	return false, false, updated
}

// BackupCodesToJSON serialises codes for DB storage.
func BackupCodesToJSON(codes []BackupCode) ([]byte, error) {
	return json.Marshal(codes)
}

// BackupCodesFromJSON deserialises codes from DB storage.
func BackupCodesFromJSON(data []byte) ([]BackupCode, error) {
	var codes []BackupCode
	return codes, json.Unmarshal(data, &codes)
}
