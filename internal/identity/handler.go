package identity

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

// Handler holds dependencies for all HTTP handlers.
type Handler struct {
	cfg   Config
	store *Store
	rdb   *RDB
	keys  *Keys
}

func newHandler(cfg Config, store *Store, rdb *RDB, keys *Keys) *Handler {
	return &Handler{cfg: cfg, store: store, rdb: rdb, keys: keys}
}

// ---- helpers ----

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"error": code, "message": message})
}

func readJSON(r *http.Request, v any) error {
	defer r.Body.Close()
	return json.NewDecoder(r.Body).Decode(v)
}

// requirePartialToken validates the Bearer token and asserts scope == "2fa_verify".
// Returns the user ID on success.
func (h *Handler) requirePartialToken(r *http.Request) (userID string, err error) {
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "Bearer ") {
		return "", errors.New("missing Authorization header")
	}
	tok := strings.TrimPrefix(auth, "Bearer ")
	claims, err := h.keys.ValidateToken(tok)
	if err != nil {
		return "", errors.New("invalid token")
	}
	if claims.Scope != Scope2FAVerify {
		return "", errors.New("wrong token scope")
	}
	return claims.Subject, nil
}

// requireAccessToken validates the Bearer token and asserts scope == "api".
// Returns the user ID on success. Used by endpoints callable after full login.
func (h *Handler) requireAccessToken(r *http.Request) (userID string, err error) {
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "Bearer ") {
		return "", errors.New("missing Authorization header")
	}
	tok := strings.TrimPrefix(auth, "Bearer ")
	claims, err := h.keys.ValidateToken(tok)
	if err != nil {
		return "", errors.New("invalid token")
	}
	if claims.Scope != ScopeAPI {
		return "", errors.New("wrong token scope")
	}
	return claims.Subject, nil
}

// generateRefreshToken produces a cryptographically random 32-byte token.
// Returns the hex-encoded raw token (presented to the client) and its SHA-256 hash (stored in DB).
func generateRefreshToken() (raw, hash string, err error) {
	b := make([]byte, 32)
	if _, err = rand.Read(b); err != nil {
		return
	}
	raw = hex.EncodeToString(b)
	h := sha256.Sum256(b)
	hash = hex.EncodeToString(h[:])
	return
}

// refreshTokenHash derives the DB hash from the hex-encoded raw token presented by the client.
func refreshTokenHash(raw string) (string, error) {
	b, err := hex.DecodeString(raw)
	if err != nil {
		return "", err
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:]), nil
}

// ---- handlers ----

// POST /auth/register
func (h *Handler) Register(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "malformed JSON")
		return
	}
	if req.Email == "" || req.Username == "" || req.Password == "" {
		writeError(w, http.StatusBadRequest, "missing_fields", "email, username, and password are required")
		return
	}
	if len(req.Password) < 8 {
		writeError(w, http.StatusBadRequest, "password_too_short", "password must be at least 8 characters")
		return
	}
	if len(req.Password) > 128 {
		writeError(w, http.StatusBadRequest, "password_too_long", "password must not exceed 128 characters")
		return
	}

	hash, err := HashPassword(req.Password)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}

	user, err := h.store.CreateUser(r.Context(), req.Email, req.Username, hash)
	if err != nil {
		if errors.Is(err, ErrConflict) {
			writeError(w, http.StatusConflict, "user_exists", "email or username already in use")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}

	writeJSON(w, http.StatusCreated, map[string]string{
		"user_id":  user.ID,
		"email":    user.Email,
		"username": user.Username,
	})
}

// POST /auth/login
func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "malformed JSON")
		return
	}

	user, err := h.store.GetUserByEmail(r.Context(), req.Email)
	if errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "invalid email or password")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}

	ok, err := VerifyPassword(req.Password, user.PasswordHash)
	if err != nil || !ok {
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "invalid email or password")
		return
	}

	// 2FA is mandatory for all accounts (D-01, Option A).
	// Always return a partial_token; the client must complete 2FA before getting a real access token.
	tok, err := h.keys.IssuePartialToken(user.ID, h.cfg.JWTIssuer, h.cfg.PartialTokenTTL)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}

	// Tell the client whether TOTP is already enrolled so it can skip the setup screen.
	// enrolled = two_fa row exists (regardless of recovery_confirmed_at).
	twoFA, err := h.store.GetTwoFA(r.Context(), user.ID)
	enrolled := err == nil && twoFA.TOTPSecret != "" // ErrNotFound → not enrolled

	writeJSON(w, http.StatusOK, map[string]any{
		"2fa_required":  true,
		"2fa_enrolled":  enrolled,
		"partial_token": tok,
	})
}

// POST /auth/2fa/setup
func (h *Handler) Setup2FA(w http.ResponseWriter, r *http.Request) {
	userID, err := h.requirePartialToken(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "unauthorized", err.Error())
		return
	}

	// Block re-setup once the user has confirmed their recovery codes.
	// recovery_confirmed_at IS NOT NULL means enrollment is complete and immutable.
	if existing, err := h.store.GetTwoFA(r.Context(), userID); err == nil && existing.RecoveryConfirmedAt != nil {
		writeError(w, http.StatusConflict, "already_enrolled",
			"2FA is already set up for this account and cannot be changed")
		return
	}

	user, err := h.store.GetUserByID(r.Context(), userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}

	key, err := GenerateTOTPSecret(user.Email)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to generate TOTP secret")
		return
	}

	plain, hashed, err := GenerateRecoveryCodes()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to generate recovery codes")
		return
	}

	if err := h.store.UpsertTwoFA(r.Context(), userID, key.Secret(), hashed); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to save 2FA config")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"totp_uri":       key.URL(),
		"totp_secret":    key.Secret(),
		"recovery_codes": plain,
	})
}

// POST /auth/2fa/verify
func (h *Handler) Verify2FA(w http.ResponseWriter, r *http.Request) {
	userID, err := h.requirePartialToken(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "unauthorized", err.Error())
		return
	}

	var req struct {
		Code string `json:"code"`
	}
	if err := readJSON(r, &req); err != nil || req.Code == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "code is required")
		return
	}

	ctx := r.Context()

	// Check lockout before touching the DB (D-02).
	locked, err := h.rdb.IsLocked(ctx, userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}
	if locked {
		writeError(w, http.StatusTooManyRequests, "account_locked",
			"too many failed attempts; account is temporarily locked")
		return
	}

	twoFA, err := h.store.GetTwoFA(ctx, userID)
	if errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusBadRequest, "2fa_not_setup", "2FA has not been configured for this account")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}

	verified := false

	// Try TOTP (6-digit code).
	if len(req.Code) == 6 {
		verified = ValidateTOTP(req.Code, twoFA.TOTPSecret)
	}

	// Try recovery code (8 chars + optional dash, total 8 or 9 chars).
	if !verified {
		codes, parseErr := BackupCodesFromJSON(twoFA.BackupCodesJSON)
		if parseErr == nil {
			found, alreadyUsed, updated := UseRecoveryCode(req.Code, codes)
			if found && !alreadyUsed {
				if saveErr := h.store.UpdateBackupCodes(ctx, userID, updated); saveErr == nil {
					verified = true
				}
			}
		}
	}

	if !verified {
		// Record failed attempt (D-02, Option A).
		_ = h.rdb.IncrAttempts(ctx, userID,
			h.cfg.TOTPAttemptWindow, h.cfg.TOTPMaxAttempts, h.cfg.TOTPLockoutDuration)
		writeError(w, http.StatusUnauthorized, "invalid_code", "invalid TOTP code or recovery code")
		return
	}

	// Clear lockout counter on success.
	_ = h.rdb.ClearAttempts(ctx, userID)

	// Issue access token + refresh token.
	accessTok, err := h.keys.IssueAccessToken(userID, h.cfg.JWTIssuer, h.cfg.AccessTokenTTL)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}

	rawRT, rtHash, err := generateRefreshToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}

	if err := h.store.CreateRefreshToken(ctx, userID, rtHash, h.cfg.RefreshTokenTTL); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}

	// Signal whether the client should show the recovery-code confirmation screen.
	// True only on first verify before the user has acknowledged their codes.
	recoveryNeedsConfirmation := twoFA.RecoveryConfirmedAt == nil

	writeJSON(w, http.StatusOK, map[string]any{
		"access_token":                accessTok,
		"refresh_token":               rawRT,
		"token_type":                  "Bearer",
		"expires_in":                  int(h.cfg.AccessTokenTTL.Seconds()),
		"recovery_needs_confirmation": recoveryNeedsConfirmation,
	})
}

// POST /auth/2fa/recovery/confirm
// Marks recovery codes as acknowledged (sets recovery_confirmed_at).
// Called by the client after the user ticks "I have saved my codes".
// Requires a full access token (scope = api).
func (h *Handler) ConfirmRecovery(w http.ResponseWriter, r *http.Request) {
	userID, err := h.requireAccessToken(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "unauthorized", err.Error())
		return
	}

	if err := h.store.ConfirmRecovery(r.Context(), userID); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// POST /auth/token/refresh
func (h *Handler) RefreshToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := readJSON(r, &req); err != nil || req.RefreshToken == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "refresh_token is required")
		return
	}

	tokenHash, err := refreshTokenHash(req.RefreshToken)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "invalid_token", "malformed refresh token")
		return
	}

	ctx := r.Context()
	existing, err := h.store.GetRefreshToken(ctx, tokenHash)
	if errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusUnauthorized, "invalid_token", "refresh token invalid or expired")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}

	// Rotate: revoke old token atomically before issuing new one.
	if err := h.store.RevokeRefreshToken(ctx, tokenHash); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}

	accessTok, err := h.keys.IssueAccessToken(existing.UserID, h.cfg.JWTIssuer, h.cfg.AccessTokenTTL)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}

	rawRT, rtHash, err := generateRefreshToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}

	if err := h.store.CreateRefreshToken(ctx, existing.UserID, rtHash, h.cfg.RefreshTokenTTL); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"access_token":  accessTok,
		"refresh_token": rawRT,
		"token_type":    "Bearer",
		"expires_in":    int(h.cfg.AccessTokenTTL.Seconds()),
	})
}

// POST /auth/logout
func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RefreshToken string `json:"refresh_token"`
	}
	_ = readJSON(r, &req) // best-effort; missing body is still a valid logout
	if req.RefreshToken != "" {
		if hash, err := refreshTokenHash(req.RefreshToken); err == nil {
			_ = h.store.RevokeRefreshToken(r.Context(), hash)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// GET /auth/jwks
func (h *Handler) JWKS(w http.ResponseWriter, r *http.Request) {
	data, err := h.keys.JWKS()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// GET /health
func (h *Handler) Health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
