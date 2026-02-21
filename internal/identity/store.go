package identity

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/oklog/ulid/v2"
)

// ErrNotFound is returned when a requested record does not exist.
var ErrNotFound = errors.New("not found")

// ErrConflict is returned when a unique constraint is violated.
var ErrConflict = errors.New("conflict")

// Store wraps a pgx connection pool with identity-specific DB operations.
type Store struct {
	db *pgxpool.Pool
}

// NewStore opens and pings a pgx connection pool.
func NewStore(ctx context.Context, dsn string) (*Store, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("creating pgx pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("pinging database: %w", err)
	}
	return &Store{db: pool}, nil
}

// Close releases pool resources.
func (s *Store) Close() {
	s.db.Close()
}

// ---- Users ----

// UserRow is a row from the users table.
type UserRow struct {
	ID           string
	Email        string
	Username     string
	PasswordHash string
	CreatedAt    time.Time
}

// CreateUser inserts a new user and returns the created row.
func (s *Store) CreateUser(ctx context.Context, email, username, passwordHash string) (UserRow, error) {
	id := ulid.Make().String()
	_, err := s.db.Exec(ctx,
		`INSERT INTO users (id, email, username, password_hash) VALUES ($1, $2, $3, $4)`,
		id, email, username, passwordHash,
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return UserRow{}, fmt.Errorf("%w: email or username already in use", ErrConflict)
		}
		return UserRow{}, err
	}
	return UserRow{ID: id, Email: email, Username: username, PasswordHash: passwordHash, CreatedAt: time.Now()}, nil
}

// GetUserByEmail retrieves a user by email address.
func (s *Store) GetUserByEmail(ctx context.Context, email string) (UserRow, error) {
	var u UserRow
	err := s.db.QueryRow(ctx,
		`SELECT id, email, username, password_hash, created_at
		   FROM users WHERE email = $1 AND deleted_at IS NULL`,
		email,
	).Scan(&u.ID, &u.Email, &u.Username, &u.PasswordHash, &u.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return UserRow{}, ErrNotFound
	}
	return u, err
}

// GetUserByID retrieves a user by primary key.
func (s *Store) GetUserByID(ctx context.Context, id string) (UserRow, error) {
	var u UserRow
	err := s.db.QueryRow(ctx,
		`SELECT id, email, username, password_hash, created_at
		   FROM users WHERE id = $1 AND deleted_at IS NULL`,
		id,
	).Scan(&u.ID, &u.Email, &u.Username, &u.PasswordHash, &u.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return UserRow{}, ErrNotFound
	}
	return u, err
}

// ---- 2FA ----

// TwoFARow is a row from the two_fa table.
type TwoFARow struct {
	UserID                string
	TOTPSecret            string
	BackupCodesJSON       []byte
	RecoveryConfirmedAt   *time.Time // nil = not yet confirmed
}

// GetTwoFA returns the 2FA record for a user, or ErrNotFound.
func (s *Store) GetTwoFA(ctx context.Context, userID string) (TwoFARow, error) {
	var r TwoFARow
	err := s.db.QueryRow(ctx,
		`SELECT user_id, totp_secret, backup_codes_json, recovery_confirmed_at
		   FROM two_fa WHERE user_id = $1`,
		userID,
	).Scan(&r.UserID, &r.TOTPSecret, &r.BackupCodesJSON, &r.RecoveryConfirmedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return TwoFARow{}, ErrNotFound
	}
	return r, err
}

// ConfirmRecovery sets recovery_confirmed_at to now(), marking codes as acknowledged.
// After this, the setup screen and plaintext codes are never shown again.
func (s *Store) ConfirmRecovery(ctx context.Context, userID string) error {
	_, err := s.db.Exec(ctx,
		`UPDATE two_fa SET recovery_confirmed_at = now() WHERE user_id = $1`,
		userID,
	)
	return err
}

// UpsertTwoFA inserts or replaces the 2FA record for a user.
func (s *Store) UpsertTwoFA(ctx context.Context, userID, totpSecret string, codes []BackupCode) error {
	codesJSON, err := BackupCodesToJSON(codes)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(ctx,
		`INSERT INTO two_fa (user_id, totp_secret, backup_codes_json)
		 VALUES ($1, $2, $3)
		 ON CONFLICT (user_id) DO UPDATE
		   SET totp_secret        = EXCLUDED.totp_secret,
		       backup_codes_json  = EXCLUDED.backup_codes_json,
		       enabled_at         = now()`,
		userID, totpSecret, codesJSON,
	)
	return err
}

// UpdateBackupCodes persists modified backup codes (e.g., after one is used).
func (s *Store) UpdateBackupCodes(ctx context.Context, userID string, codes []BackupCode) error {
	codesJSON, err := BackupCodesToJSON(codes)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(ctx,
		`UPDATE two_fa SET backup_codes_json = $2 WHERE user_id = $1`,
		userID, codesJSON,
	)
	return err
}

// ---- Refresh Tokens ----

// RefreshTokenRow is a row from the refresh_tokens table.
type RefreshTokenRow struct {
	ID        string
	UserID    string
	TokenHash string
	ExpiresAt time.Time
}

// CreateRefreshToken inserts a new refresh token record.
func (s *Store) CreateRefreshToken(ctx context.Context, userID, tokenHash string, ttl time.Duration) error {
	_, err := s.db.Exec(ctx,
		`INSERT INTO refresh_tokens (id, user_id, token_hash, expires_at)
		 VALUES ($1, $2, $3, $4)`,
		ulid.Make().String(), userID, tokenHash, time.Now().Add(ttl),
	)
	return err
}

// GetRefreshToken looks up an active (non-revoked, non-expired) token by its hash.
func (s *Store) GetRefreshToken(ctx context.Context, tokenHash string) (RefreshTokenRow, error) {
	var r RefreshTokenRow
	err := s.db.QueryRow(ctx,
		`SELECT id, user_id, token_hash, expires_at
		   FROM refresh_tokens
		  WHERE token_hash = $1
		    AND revoked_at IS NULL
		    AND expires_at > now()`,
		tokenHash,
	).Scan(&r.ID, &r.UserID, &r.TokenHash, &r.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return RefreshTokenRow{}, ErrNotFound
	}
	return r, err
}

// RevokeRefreshToken marks a token as revoked.
func (s *Store) RevokeRefreshToken(ctx context.Context, tokenHash string) error {
	_, err := s.db.Exec(ctx,
		`UPDATE refresh_tokens SET revoked_at = now() WHERE token_hash = $1`,
		tokenHash,
	)
	return err
}
