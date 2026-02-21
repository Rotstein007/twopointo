package official

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/oklog/ulid/v2"
)

// ErrNotFound is returned when a requested record does not exist.
var ErrNotFound = errors.New("not found")

// ErrAssetTooLarge is returned when the requested asset exceeds the size limit.
var ErrAssetTooLarge = errors.New("asset too large")

// ErrInviteExpired is returned when an invite code exists but cannot be used
// because it has passed its expires_at time or reached its max_uses limit.
var ErrInviteExpired = errors.New("invite expired or exhausted")

// Store wraps a pgx connection pool with official-API DB operations.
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
func (s *Store) Close() { s.db.Close() }

// ---- Row types ----

// AssetRow is a row from the assets table.
type AssetRow struct {
	ID         string
	UploaderID string
	StorageKey string // path in object storage
	MimeType   string
	SizeBytes  int64
	RefCount   int
	CreatedAt  time.Time
	DeletedAt  *time.Time
}

type ServerRow struct {
	ID          string
	Name        string
	OwnerUserID string
	CreatedAt   time.Time
}

type ChannelRow struct {
	ID        string
	ServerID  string
	Name      string
	Type      string
	Position  int
	CreatedAt time.Time
}

// ServerSummaryRow is used by ListUserServers (/me/servers).
type ServerSummaryRow struct {
	ID          string
	Name        string
	OwnerUserID string
	CreatedAt   time.Time
	MemberCount int
}

// ServerMetaRow is returned by GetServerMeta (/servers/{id}).
// member_count and channel_count are computed inline so no extra round-trips
// are needed.
type ServerMetaRow struct {
	ID           string
	Name         string
	OwnerUserID  string
	CreatedAt    time.Time
	MemberCount  int
	ChannelCount int
}

type InviteRow struct {
	Code            string
	ServerID        string
	CreatedByUserID string
	CreatedAt       time.Time
	ExpiresAt       *time.Time
	MaxUses         *int
	UsesCount       int
}

// InvitePreview is returned by GetInvitePreview for the resolve endpoint.
type InvitePreview struct {
	Code        string
	ServerID    string
	ServerName  string
	MemberCount int
	ExpiresAt   *time.Time
	MaxUses     *int
	UsesCount   int
}

type MessageRow struct {
	ID           string
	ChannelID    string
	AuthorUserID string
	Content      string
	CreatedAt    time.Time
	EditedAt     *time.Time // nil if never edited
}

// MemberRow is a row returned by ListServerMembers.
type MemberRow struct {
	UserID   string
	Username string
	JoinedAt time.Time
	Role     string // "owner" or "member"
}

// SearchResultRow is returned by SearchMessages.
type SearchResultRow struct {
	MessageID    string
	ChannelID    string
	AuthorUserID string
	Content      string
	// Snippet is a contextual excerpt with matched terms wrapped in **double asterisks**.
	// It is safe to display as plain text.
	Snippet   string
	CreatedAt time.Time
	EditedAt  *time.Time
}

// ---- Servers ----

// CreateServer creates a server, inserts the owner as a member, creates three
// default roles (Owner/Admin/Member), and assigns the Owner role to the creator —
// all inside a single transaction.
func (s *Store) CreateServer(ctx context.Context, ownerUserID, name string) (*ServerRow, error) {
	serverID := ulid.Make().String()

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	if _, err = tx.Exec(ctx,
		`INSERT INTO servers (id, name, owner_user_id) VALUES ($1, $2, $3)`,
		serverID, name, ownerUserID,
	); err != nil {
		return nil, err
	}

	if _, err = tx.Exec(ctx,
		`INSERT INTO server_members (server_id, user_id) VALUES ($1, $2)`,
		serverID, ownerUserID,
	); err != nil {
		return nil, err
	}

	// Create default roles; capture the Owner role ID to assign it.
	type roleSpec struct {
		name  string
		pos   int
		perms string
	}
	specs := []roleSpec{
		{"Owner", 100, defaultOwnerPerms},
		{"Admin", 50, defaultAdminPerms},
		{"Member", 0, defaultMemberPerms},
	}
	var ownerRoleID string
	for _, rs := range specs {
		rid := ulid.Make().String()
		if rs.name == "Owner" {
			ownerRoleID = rid
		}
		if _, err = tx.Exec(ctx,
			`INSERT INTO roles (id, server_id, name, position, permissions_bitfield)
			 VALUES ($1, $2, $3, $4, $5)`,
			rid, serverID, rs.name, rs.pos, rs.perms,
		); err != nil {
			return nil, err
		}
	}

	if _, err = tx.Exec(ctx,
		`INSERT INTO member_roles (server_id, user_id, role_id) VALUES ($1, $2, $3)`,
		serverID, ownerUserID, ownerRoleID,
	); err != nil {
		return nil, err
	}

	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}

	return &ServerRow{
		ID:          serverID,
		Name:        name,
		OwnerUserID: ownerUserID,
		CreatedAt:   time.Now(),
	}, nil
}

// GetServer retrieves a server by ID.
func (s *Store) GetServer(ctx context.Context, id string) (*ServerRow, error) {
	var r ServerRow
	err := s.db.QueryRow(ctx,
		`SELECT id, name, owner_user_id, created_at FROM servers WHERE id = $1`,
		id,
	).Scan(&r.ID, &r.Name, &r.OwnerUserID, &r.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &r, err
}

// ---- Membership & permissions ----

// ListServerMembers returns all members of a server, capped at 200 rows.
// Returns ErrNotFound if the server does not exist, or if requestingUserID is not a member
// (privacy-safe: non-members cannot enumerate membership).
func (s *Store) ListServerMembers(ctx context.Context, serverID, requestingUserID string) ([]*MemberRow, error) {
	rows, err := s.db.Query(ctx, `
		SELECT sm.user_id,
		       u.username,
		       sm.joined_at,
		       CASE WHEN sm.user_id = sv.owner_user_id THEN 'owner' ELSE 'member' END AS role
		  FROM server_members sm
		  JOIN users   u  ON u.id  = sm.user_id
		  JOIN servers sv ON sv.id = sm.server_id
		 WHERE sm.server_id = $1
		 ORDER BY sm.joined_at ASC
		 LIMIT 200
	`, serverID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var members []*MemberRow
	requesterFound := false
	for rows.Next() {
		m := &MemberRow{}
		if err := rows.Scan(&m.UserID, &m.Username, &m.JoinedAt, &m.Role); err != nil {
			return nil, err
		}
		if m.UserID == requestingUserID {
			requesterFound = true
		}
		members = append(members, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// No rows → server doesn't exist (or has no members).
	if len(members) == 0 {
		return nil, ErrNotFound
	}
	// Privacy-safe: requester must be a member to see the list.
	if !requesterFound {
		return nil, ErrNotFound
	}
	return members, nil
}

// IsMember returns true if the user belongs to the server.
func (s *Store) IsMember(ctx context.Context, serverID, userID string) (bool, error) {
	var dummy int
	err := s.db.QueryRow(ctx,
		`SELECT 1 FROM server_members WHERE server_id = $1 AND user_id = $2`,
		serverID, userID,
	).Scan(&dummy)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// GetEffectivePermissions ORs all role permission bitfields for the user in the server.
// Returns a zero big.Int when the user has no roles.
func (s *Store) GetEffectivePermissions(ctx context.Context, serverID, userID string) (*big.Int, error) {
	rows, err := s.db.Query(ctx, `
		SELECT r.permissions_bitfield
		  FROM member_roles mr
		  JOIN roles r ON r.id = mr.role_id
		 WHERE mr.server_id = $1 AND mr.user_id = $2
	`, serverID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	effective := new(big.Int)
	for rows.Next() {
		var bf string
		if err := rows.Scan(&bf); err != nil {
			return nil, err
		}
		effective.Or(effective, parsePermBitfield(bf))
	}
	return effective, rows.Err()
}

// ---- Channels ----

// ListChannels returns all channels for a server ordered by position.
func (s *Store) ListChannels(ctx context.Context, serverID string) ([]*ChannelRow, error) {
	rows, err := s.db.Query(ctx,
		`SELECT id, server_id, name, type, position, created_at
		   FROM channels WHERE server_id = $1 ORDER BY position`,
		serverID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []*ChannelRow
	for rows.Next() {
		var r ChannelRow
		if err := rows.Scan(&r.ID, &r.ServerID, &r.Name, &r.Type, &r.Position, &r.CreatedAt); err != nil {
			return nil, err
		}
		result = append(result, &r)
	}
	return result, rows.Err()
}

// CreateChannel inserts a new text channel at the next available position.
func (s *Store) CreateChannel(ctx context.Context, serverID, name, chanType string) (*ChannelRow, error) {
	var pos int
	_ = s.db.QueryRow(ctx,
		`SELECT COALESCE(MAX(position)+1, 0) FROM channels WHERE server_id = $1`,
		serverID,
	).Scan(&pos)

	id := ulid.Make().String()
	_, err := s.db.Exec(ctx,
		`INSERT INTO channels (id, server_id, name, type, position) VALUES ($1, $2, $3, $4, $5)`,
		id, serverID, name, chanType, pos,
	)
	if err != nil {
		return nil, err
	}
	return &ChannelRow{
		ID: id, ServerID: serverID, Name: name,
		Type: chanType, Position: pos, CreatedAt: time.Now(),
	}, nil
}

// GetChannel retrieves a channel by ID.
func (s *Store) GetChannel(ctx context.Context, id string) (*ChannelRow, error) {
	var r ChannelRow
	err := s.db.QueryRow(ctx,
		`SELECT id, server_id, name, type, position, created_at FROM channels WHERE id = $1`,
		id,
	).Scan(&r.ID, &r.ServerID, &r.Name, &r.Type, &r.Position, &r.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &r, err
}

// ---- Messages ----

// ListMessages returns up to limit non-deleted messages for the channel,
// ordered newest-first (id DESC).
// If before is non-empty, only messages with id < before are returned (cursor paging).
func (s *Store) ListMessages(ctx context.Context, channelID, before string, limit int) ([]*MessageRow, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var (
		rows pgx.Rows
		err  error
	)
	if before == "" {
		rows, err = s.db.Query(ctx, `
			SELECT id, channel_id, author_user_id, content, created_at
			  FROM messages
			 WHERE channel_id = $1 AND deleted_at IS NULL
			 ORDER BY id DESC
			 LIMIT $2
		`, channelID, limit)
	} else {
		rows, err = s.db.Query(ctx, `
			SELECT id, channel_id, author_user_id, content, created_at
			  FROM messages
			 WHERE channel_id = $1 AND deleted_at IS NULL AND id < $2
			 ORDER BY id DESC
			 LIMIT $3
		`, channelID, before, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []*MessageRow
	for rows.Next() {
		var r MessageRow
		if err := rows.Scan(&r.ID, &r.ChannelID, &r.AuthorUserID, &r.Content, &r.CreatedAt); err != nil {
			return nil, err
		}
		result = append(result, &r)
	}
	return result, rows.Err()
}

// CreateMessage inserts a new message.
func (s *Store) CreateMessage(ctx context.Context, channelID, authorUserID, content string) (*MessageRow, error) {
	id := ulid.Make().String()
	_, err := s.db.Exec(ctx,
		`INSERT INTO messages (id, channel_id, author_user_id, content) VALUES ($1, $2, $3, $4)`,
		id, channelID, authorUserID, content,
	)
	if err != nil {
		return nil, err
	}
	return &MessageRow{
		ID: id, ChannelID: channelID,
		AuthorUserID: authorUserID, Content: content, CreatedAt: time.Now(),
	}, nil
}

// GetMessage retrieves a non-deleted message by ID.
func (s *Store) GetMessage(ctx context.Context, id string) (*MessageRow, error) {
	var r MessageRow
	err := s.db.QueryRow(ctx,
		`SELECT id, channel_id, author_user_id, content, created_at, edited_at
		   FROM messages WHERE id = $1 AND deleted_at IS NULL`,
		id,
	).Scan(&r.ID, &r.ChannelID, &r.AuthorUserID, &r.Content, &r.CreatedAt, &r.EditedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &r, err
}

// UpdateMessage sets new content and edited_at = now() for a non-deleted message.
// Returns the updated row including the new edited_at timestamp.
func (s *Store) UpdateMessage(ctx context.Context, id, content string) (*MessageRow, error) {
	var r MessageRow
	err := s.db.QueryRow(ctx, `
		UPDATE messages
		   SET content = $1, edited_at = now()
		 WHERE id = $2 AND deleted_at IS NULL
		 RETURNING id, channel_id, author_user_id, content, created_at, edited_at
	`, content, id).Scan(&r.ID, &r.ChannelID, &r.AuthorUserID, &r.Content, &r.CreatedAt, &r.EditedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &r, err
}

// DeleteMessage soft-deletes a message by setting deleted_at.
func (s *Store) DeleteMessage(ctx context.Context, id string) error {
	tag, err := s.db.Exec(ctx,
		`UPDATE messages SET deleted_at = now() WHERE id = $1 AND deleted_at IS NULL`,
		id,
	)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ---- Server meta ----

// ListUserServers returns all servers the user is a member of, ordered
// newest-first (server.created_at DESC).
func (s *Store) ListUserServers(ctx context.Context, userID string) ([]*ServerSummaryRow, error) {
	rows, err := s.db.Query(ctx, `
		SELECT s.id, s.name, s.owner_user_id, s.created_at,
		       (SELECT COUNT(*) FROM server_members sm2 WHERE sm2.server_id = s.id)
		  FROM servers s
		  JOIN server_members sm ON sm.server_id = s.id
		 WHERE sm.user_id = $1
		 ORDER BY s.created_at DESC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []*ServerSummaryRow
	for rows.Next() {
		var r ServerSummaryRow
		if err := rows.Scan(&r.ID, &r.Name, &r.OwnerUserID, &r.CreatedAt, &r.MemberCount); err != nil {
			return nil, err
		}
		result = append(result, &r)
	}
	return result, rows.Err()
}

// GetServerMeta returns server detail including member_count and channel_count.
// The JOIN on server_members ensures that ErrNotFound is returned both when the
// server does not exist and when the requesting user is not a member —
// intentionally privacy-safe (no server-existence leakage to outsiders).
func (s *Store) GetServerMeta(ctx context.Context, serverID, userID string) (*ServerMetaRow, error) {
	var r ServerMetaRow
	err := s.db.QueryRow(ctx, `
		SELECT s.id, s.name, s.owner_user_id, s.created_at,
		       (SELECT COUNT(*) FROM server_members sm2 WHERE sm2.server_id = s.id),
		       (SELECT COUNT(*) FROM channels c WHERE c.server_id = s.id)
		  FROM servers s
		  JOIN server_members sm ON sm.server_id = s.id AND sm.user_id = $2
		 WHERE s.id = $1
	`, serverID, userID).Scan(
		&r.ID, &r.Name, &r.OwnerUserID, &r.CreatedAt,
		&r.MemberCount, &r.ChannelCount,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &r, err
}

// ---- Invites ----

// generateInviteCode returns an 8-character URL-safe random string (48 bits of entropy).
func generateInviteCode() (string, error) {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// CreateInvite inserts a new invite for serverID.
func (s *Store) CreateInvite(ctx context.Context, serverID, createdByUserID string, expiresAt *time.Time, maxUses *int) (*InviteRow, error) {
	code, err := generateInviteCode()
	if err != nil {
		return nil, err
	}
	_, err = s.db.Exec(ctx,
		`INSERT INTO invites (code, server_id, created_by_user_id, expires_at, max_uses)
		 VALUES ($1, $2, $3, $4, $5)`,
		code, serverID, createdByUserID, expiresAt, maxUses,
	)
	if err != nil {
		return nil, err
	}
	return &InviteRow{
		Code:            code,
		ServerID:        serverID,
		CreatedByUserID: createdByUserID,
		CreatedAt:       time.Now(),
		ExpiresAt:       expiresAt,
		MaxUses:         maxUses,
		UsesCount:       0,
	}, nil
}

// GetInvitePreview returns invite metadata joined with server name and member count.
// Used by the public resolve endpoint.
func (s *Store) GetInvitePreview(ctx context.Context, code string) (*InvitePreview, error) {
	var p InvitePreview
	err := s.db.QueryRow(ctx, `
		SELECT i.code, i.server_id, s.name,
		       (SELECT COUNT(*) FROM server_members sm WHERE sm.server_id = i.server_id),
		       i.expires_at, i.max_uses, i.uses_count
		  FROM invites i
		  JOIN servers s ON s.id = i.server_id
		 WHERE i.code = $1
	`, code).Scan(
		&p.Code, &p.ServerID, &p.ServerName,
		&p.MemberCount,
		&p.ExpiresAt, &p.MaxUses, &p.UsesCount,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &p, err
}

// JoinServer validates the invite and adds userID as a server member inside a
// single transaction. Uses SELECT FOR UPDATE on the invite row to prevent
// races on uses_count. Returns alreadyMember=true when the user was already a
// member (idempotent). Returns ErrNotFound for an unknown code and
// ErrInviteExpired if the code has expired or exhausted its uses.
func (s *Store) JoinServer(ctx context.Context, code, userID string) (alreadyMember bool, serverID string, err error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return false, "", err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	var inv InviteRow
	err = tx.QueryRow(ctx,
		`SELECT code, server_id, expires_at, max_uses, uses_count
		   FROM invites WHERE code = $1 FOR UPDATE`,
		code,
	).Scan(&inv.Code, &inv.ServerID, &inv.ExpiresAt, &inv.MaxUses, &inv.UsesCount)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, "", ErrNotFound
	}
	if err != nil {
		return false, "", err
	}

	if inv.ExpiresAt != nil && time.Now().After(*inv.ExpiresAt) {
		return false, "", ErrInviteExpired
	}
	if inv.MaxUses != nil && inv.UsesCount >= *inv.MaxUses {
		return false, "", ErrInviteExpired
	}

	tag, err := tx.Exec(ctx,
		`INSERT INTO server_members (server_id, user_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
		inv.ServerID, userID,
	)
	if err != nil {
		return false, "", err
	}
	newlyJoined := tag.RowsAffected() > 0

	if newlyJoined {
		// Assign the default Member role (best-effort; server may have no such role).
		var memberRoleID string
		_ = tx.QueryRow(ctx,
			`SELECT id FROM roles WHERE server_id = $1 AND name = 'Member' LIMIT 1`,
			inv.ServerID,
		).Scan(&memberRoleID)
		if memberRoleID != "" {
			_, _ = tx.Exec(ctx,
				`INSERT INTO member_roles (server_id, user_id, role_id) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`,
				inv.ServerID, userID, memberRoleID,
			)
		}

		if _, err = tx.Exec(ctx,
			`UPDATE invites SET uses_count = uses_count + 1 WHERE code = $1`,
			code,
		); err != nil {
			return false, "", err
		}
	}

	if err = tx.Commit(ctx); err != nil {
		return false, "", err
	}
	return !newlyJoined, inv.ServerID, nil
}

// ---- Assets ----

// generateShareToken returns a 128-bit cryptographically random token encoded
// as 22-char base64url. Used as the public asset resolver token.
func generateShareToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// CreateAssetWithToken inserts an asset record and its initial share token in
// a single transaction. The caller supplies the assetID (a ULID) and storageKey
// so they can be derived together before the DB write.
func (s *Store) CreateAssetWithToken(
	ctx context.Context,
	assetID, uploaderID, storageKey, mimeType string,
	sizeBytes int64,
) (*AssetRow, string, error) {
	token, err := generateShareToken()
	if err != nil {
		return nil, "", err
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, "", err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	var r AssetRow
	if err = tx.QueryRow(ctx, `
		INSERT INTO assets (id, uploader_id, storage_key, mime_type, size_bytes)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, uploader_id, storage_key, mime_type, size_bytes, ref_count, created_at, deleted_at
	`, assetID, uploaderID, storageKey, mimeType, sizeBytes,
	).Scan(&r.ID, &r.UploaderID, &r.StorageKey, &r.MimeType, &r.SizeBytes,
		&r.RefCount, &r.CreatedAt, &r.DeletedAt); err != nil {
		return nil, "", err
	}

	if _, err = tx.Exec(ctx,
		`INSERT INTO asset_share_tokens (token, asset_id) VALUES ($1, $2)`,
		token, assetID,
	); err != nil {
		return nil, "", err
	}

	if err = tx.Commit(ctx); err != nil {
		return nil, "", err
	}
	return &r, token, nil
}

// GetAssetForResolver resolves a share token to its asset.
// Returns ErrNotFound if the token is unknown, revoked, the asset is marked
// deleted, or the asset's ref_count is zero (no live references).
func (s *Store) GetAssetForResolver(ctx context.Context, token string) (*AssetRow, error) {
	var r AssetRow
	err := s.db.QueryRow(ctx, `
		SELECT a.id, a.uploader_id, a.storage_key, a.mime_type,
		       a.size_bytes, a.ref_count, a.created_at, a.deleted_at
		  FROM asset_share_tokens ast
		  JOIN assets a ON a.id = ast.asset_id
		 WHERE ast.token     = $1
		   AND ast.revoked_at IS NULL
		   AND a.deleted_at  IS NULL
		   AND a.ref_count   >  0
	`, token).Scan(
		&r.ID, &r.UploaderID, &r.StorageKey, &r.MimeType,
		&r.SizeBytes, &r.RefCount, &r.CreatedAt, &r.DeletedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &r, err
}

// AttachAssetsToMessage creates message_asset_refs and increments ref_count
// for each supplied asset ID in a single transaction.
// Unknown or already-deleted assets are silently skipped (client may send stale IDs).
func (s *Store) AttachAssetsToMessage(ctx context.Context, messageID string, assetIDs []string) error {
	if len(assetIDs) == 0 {
		return nil
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	for _, aid := range assetIDs {
		if _, err = tx.Exec(ctx,
			`INSERT INTO message_asset_refs (message_id, asset_id)
			 VALUES ($1, $2) ON CONFLICT DO NOTHING`,
			messageID, aid,
		); err != nil {
			return err
		}
		// Only increment for live assets (no-op if asset was already deleted).
		if _, err = tx.Exec(ctx,
			`UPDATE assets SET ref_count = ref_count + 1
			 WHERE id = $1 AND deleted_at IS NULL`,
			aid,
		); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// ---- Search ----

// SearchMessages performs a full-text search over all non-deleted messages in
// the given server, returning up to limit results ranked by relevance then
// recency.
//
// MVP note: channel-level permission filtering is NOT enforced — all channels
// in the server are searched for any member. Full per-channel permission
// enforcement (VIEW_CHANNEL / READ_MESSAGE_HISTORY overrides) is deferred to
// the permissions milestone.
//
// Pagination: before is the message ID of the last result on the previous page
// (exclusive, keyed on m.id). This gives an approximate next-page guarantee;
// rank ordering is not preserved across page boundaries.
func (s *Store) SearchMessages(ctx context.Context, serverID, query, before string, limit int) ([]*SearchResultRow, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	// Build the tsquery once in a CTE so it is referenced consistently
	// in WHERE, ORDER BY, and ts_headline without repeating the expression.
	const base = `
		WITH q AS (SELECT websearch_to_tsquery('english', $2) AS tsq)
		SELECT m.id, m.channel_id, m.author_user_id, m.content,
		       ts_headline('english', m.content, q.tsq,
		           'StartSel=**, StopSel=**, MaxWords=30, MinWords=10, MaxFragments=1') AS snippet,
		       m.created_at, m.edited_at
		  FROM messages m
		  JOIN channels ch ON ch.id = m.channel_id
		  CROSS JOIN q
		 WHERE ch.server_id = $1
		   AND m.deleted_at IS NULL
		   AND m.content_fts @@ q.tsq`
	const order = ` ORDER BY ts_rank(m.content_fts, q.tsq) DESC, m.created_at DESC, m.id DESC LIMIT $3`

	var (
		rows pgx.Rows
		err  error
	)
	if before == "" {
		rows, err = s.db.Query(ctx, base+order, serverID, query, limit)
	} else {
		rows, err = s.db.Query(ctx, base+` AND m.id < $4`+order, serverID, query, limit, before)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []*SearchResultRow
	for rows.Next() {
		var r SearchResultRow
		if err := rows.Scan(
			&r.MessageID, &r.ChannelID, &r.AuthorUserID, &r.Content,
			&r.Snippet, &r.CreatedAt, &r.EditedAt,
		); err != nil {
			return nil, err
		}
		result = append(result, &r)
	}
	return result, rows.Err()
}

// DetachAssetsFromMessage removes all message_asset_refs for a message and
// decrements each asset's ref_count. Assets whose ref_count reaches zero are
// atomically marked deleted (deleted_at = now()) and their tokens revoked.
// Returns the storage_key of every asset that needs to be deleted from storage.
//
// This method is safe to call even if the message had no asset refs.
func (s *Store) DetachAssetsFromMessage(ctx context.Context, messageID string) ([]string, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	// Find all asset IDs referenced by this message.
	rows, err := tx.Query(ctx,
		`SELECT asset_id FROM message_asset_refs WHERE message_id = $1`,
		messageID,
	)
	if err != nil {
		return nil, err
	}
	var assetIDs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		assetIDs = append(assetIDs, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if len(assetIDs) == 0 {
		tx.Rollback(ctx) //nolint:errcheck
		return nil, nil
	}

	// Remove all refs for this message.
	if _, err = tx.Exec(ctx,
		`DELETE FROM message_asset_refs WHERE message_id = $1`,
		messageID,
	); err != nil {
		return nil, err
	}

	// Decrement ref_count for each asset; hard-delete those that reach zero.
	var storageKeys []string
	for _, aid := range assetIDs {
		var storageKey string
		var refCount int
		err = tx.QueryRow(ctx, `
			UPDATE assets
			   SET ref_count = ref_count - 1
			 WHERE id = $1 AND deleted_at IS NULL
			 RETURNING storage_key, ref_count
		`, aid).Scan(&storageKey, &refCount)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				continue // asset already hard-deleted; nothing to do
			}
			return nil, err
		}

		if refCount == 0 {
			// Hard-delete: mark asset and revoke all its tokens atomically.
			if _, err = tx.Exec(ctx,
				`UPDATE assets SET deleted_at = now() WHERE id = $1`,
				aid,
			); err != nil {
				return nil, err
			}
			if _, err = tx.Exec(ctx,
				`UPDATE asset_share_tokens SET revoked_at = now()
				 WHERE asset_id = $1 AND revoked_at IS NULL`,
				aid,
			); err != nil {
				return nil, err
			}
			storageKeys = append(storageKeys, storageKey)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return storageKeys, nil
}
