package official

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	natsgo "github.com/nats-io/nats.go"
	"github.com/oklog/ulid/v2"

	"github.com/twopointo/server/internal/event"
	perm "github.com/twopointo/server/internal/permissions"
	"github.com/twopointo/server/internal/shared"
	"github.com/twopointo/server/internal/storage"
)

// officialStore is the DB interface used by all HTTP handlers.
// *Store satisfies it; tests may use a lightweight fake.
type officialStore interface {
	CreateServer(ctx context.Context, ownerUserID, name string) (*ServerRow, error)
	GetServer(ctx context.Context, id string) (*ServerRow, error)
	IsMember(ctx context.Context, serverID, userID string) (bool, error)
	GetEffectivePermissions(ctx context.Context, serverID, userID string) (*big.Int, error)
	ListChannels(ctx context.Context, serverID string) ([]*ChannelRow, error)
	CreateChannel(ctx context.Context, serverID, name, chanType string) (*ChannelRow, error)
	GetChannel(ctx context.Context, id string) (*ChannelRow, error)
	ListMessages(ctx context.Context, channelID, before string, limit int) ([]*MessageRow, error)
	CreateMessage(ctx context.Context, channelID, authorUserID, content string) (*MessageRow, error)
	GetMessage(ctx context.Context, id string) (*MessageRow, error)
	DeleteMessage(ctx context.Context, id string) error
	UpdateMessage(ctx context.Context, id, content string) (*MessageRow, error)
	// Server meta
	ListUserServers(ctx context.Context, userID string) ([]*ServerSummaryRow, error)
	GetServerMeta(ctx context.Context, serverID, userID string) (*ServerMetaRow, error)
	// Invites
	CreateInvite(ctx context.Context, serverID, createdByUserID string, expiresAt *time.Time, maxUses *int) (*InviteRow, error)
	GetInvitePreview(ctx context.Context, code string) (*InvitePreview, error)
	JoinServer(ctx context.Context, code, userID string) (alreadyMember bool, serverID string, err error)
	// Members
	ListServerMembers(ctx context.Context, serverID, requestingUserID string) ([]*MemberRow, error)
	// Search
	SearchMessages(ctx context.Context, serverID, query, before string, limit int) ([]*SearchResultRow, error)
	// Assets
	CreateAssetWithToken(ctx context.Context, assetID, uploaderID, storageKey, mimeType string, sizeBytes int64) (*AssetRow, string, error)
	GetAssetForResolver(ctx context.Context, token string) (*AssetRow, error)
	AttachAssetsToMessage(ctx context.Context, messageID string, assetIDs []string) error
	DetachAssetsFromMessage(ctx context.Context, messageID string) ([]string, error)
}

// Handler holds dependencies for all HTTP handlers.
type Handler struct {
	store   officialStore
	js      natsgo.JetStreamContext // may be nil
	storage storage.Provider        // may be nil (storage endpoints return 503)
}

func newHandler(store officialStore, js natsgo.JetStreamContext, st storage.Provider) *Handler {
	return &Handler{store: store, js: js, storage: st}
}

// publishEvent publishes a NATSPayload to the given subject.
// No-op if NATS is not configured.
func (h *Handler) publishEvent(subject string, payload event.NATSPayload) {
	if h.js == nil {
		return
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return
	}
	h.js.PublishAsync(subject, data) //nolint:errcheck
}

// userID extracts and trims the X-User-ID header injected by Edge.
func userID(r *http.Request) (string, bool) {
	id := strings.TrimSpace(r.Header.Get("X-User-ID"))
	return id, id != ""
}

func readJSON(r *http.Request, v any) error {
	defer r.Body.Close()
	return json.NewDecoder(r.Body).Decode(v)
}

// memberPerms verifies the user is a member of serverID and returns their
// effective permission bitfield. Writes the appropriate error response and
// returns (nil, false) on failure so callers can return immediately.
func (h *Handler) memberPerms(w http.ResponseWriter, r *http.Request, serverID, uid string) (*big.Int, bool) {
	ok, err := h.store.IsMember(r.Context(), serverID, uid)
	if err != nil {
		shared.WriteError(w, http.StatusInternalServerError, "internal_error", "")
		return nil, false
	}
	if !ok {
		shared.WriteError(w, http.StatusForbidden, "forbidden", "not a member of this server")
		return nil, false
	}
	effective, err := h.store.GetEffectivePermissions(r.Context(), serverID, uid)
	if err != nil {
		shared.WriteError(w, http.StatusInternalServerError, "internal_error", "")
		return nil, false
	}
	return effective, true
}

// ---- GET /health ----

func (h *Handler) Health(w http.ResponseWriter, _ *http.Request) {
	shared.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok", "service": "official"})
}

// ---- POST /servers ----

func (h *Handler) CreateServer(w http.ResponseWriter, r *http.Request) {
	uid, ok := userID(r)
	if !ok {
		shared.WriteError(w, http.StatusUnauthorized, "unauthorized", "missing X-User-ID")
		return
	}

	var req struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &req); err != nil {
		shared.WriteError(w, http.StatusBadRequest, "invalid_request", "malformed JSON")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		shared.WriteError(w, http.StatusBadRequest, "invalid_request", "name is required")
		return
	}

	server, err := h.store.CreateServer(r.Context(), uid, name)
	if err != nil {
		shared.WriteError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}
	shared.WriteJSON(w, http.StatusCreated, map[string]any{
		"id":            server.ID,
		"name":          server.Name,
		"owner_user_id": server.OwnerUserID,
		"created_at":    server.CreatedAt,
	})
}

// ---- GET /servers/{id}/channels ----

func (h *Handler) ListChannels(w http.ResponseWriter, r *http.Request) {
	uid, ok := userID(r)
	if !ok {
		shared.WriteError(w, http.StatusUnauthorized, "unauthorized", "missing X-User-ID")
		return
	}
	serverID := r.PathValue("id")

	if _, err := h.store.GetServer(r.Context(), serverID); errors.Is(err, ErrNotFound) {
		shared.WriteError(w, http.StatusNotFound, "not_found", "server not found")
		return
	} else if err != nil {
		shared.WriteError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}

	effective, ok2 := h.memberPerms(w, r, serverID, uid)
	if !ok2 {
		return
	}
	if !checkPerm(effective, perm.VIEW_CHANNEL) {
		shared.WriteError(w, http.StatusForbidden, "forbidden", "missing VIEW_CHANNEL permission")
		return
	}

	channels, err := h.store.ListChannels(r.Context(), serverID)
	if err != nil {
		shared.WriteError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}

	items := make([]map[string]any, 0, len(channels))
	for _, c := range channels {
		items = append(items, map[string]any{
			"id": c.ID, "server_id": c.ServerID, "name": c.Name,
			"type": c.Type, "position": c.Position, "created_at": c.CreatedAt,
		})
	}
	shared.WriteJSON(w, http.StatusOK, map[string]any{"channels": items})
}

// ---- POST /servers/{id}/channels ----

func (h *Handler) CreateChannel(w http.ResponseWriter, r *http.Request) {
	uid, ok := userID(r)
	if !ok {
		shared.WriteError(w, http.StatusUnauthorized, "unauthorized", "missing X-User-ID")
		return
	}
	serverID := r.PathValue("id")

	if _, err := h.store.GetServer(r.Context(), serverID); errors.Is(err, ErrNotFound) {
		shared.WriteError(w, http.StatusNotFound, "not_found", "server not found")
		return
	} else if err != nil {
		shared.WriteError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}

	effective, ok2 := h.memberPerms(w, r, serverID, uid)
	if !ok2 {
		return
	}
	if !checkPerm(effective, perm.MANAGE_CHANNELS) {
		shared.WriteError(w, http.StatusForbidden, "forbidden", "missing MANAGE_CHANNELS permission")
		return
	}

	var req struct {
		Name string `json:"name"`
		Type string `json:"type"`
	}
	if err := readJSON(r, &req); err != nil {
		shared.WriteError(w, http.StatusBadRequest, "invalid_request", "malformed JSON")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		shared.WriteError(w, http.StatusBadRequest, "invalid_request", "name is required")
		return
	}
	chanType := req.Type
	if chanType == "" {
		chanType = "text"
	}

	ch, err := h.store.CreateChannel(r.Context(), serverID, name, chanType)
	if err != nil {
		shared.WriteError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}
	shared.WriteJSON(w, http.StatusCreated, map[string]any{
		"id": ch.ID, "server_id": ch.ServerID, "name": ch.Name,
		"type": ch.Type, "position": ch.Position, "created_at": ch.CreatedAt,
	})
}

// ---- GET /channels/{id}/messages ----

func (h *Handler) ListMessages(w http.ResponseWriter, r *http.Request) {
	uid, ok := userID(r)
	if !ok {
		shared.WriteError(w, http.StatusUnauthorized, "unauthorized", "missing X-User-ID")
		return
	}
	channelID := r.PathValue("id")

	ch, err := h.store.GetChannel(r.Context(), channelID)
	if errors.Is(err, ErrNotFound) {
		shared.WriteError(w, http.StatusNotFound, "not_found", "channel not found")
		return
	} else if err != nil {
		shared.WriteError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}

	effective, ok2 := h.memberPerms(w, r, ch.ServerID, uid)
	if !ok2 {
		return
	}
	if !checkPerm(effective, perm.VIEW_CHANNEL) {
		shared.WriteError(w, http.StatusForbidden, "forbidden", "missing VIEW_CHANNEL permission")
		return
	}
	if !checkPerm(effective, perm.READ_MESSAGE_HISTORY) {
		shared.WriteError(w, http.StatusForbidden, "forbidden", "missing READ_MESSAGE_HISTORY permission")
		return
	}

	q := r.URL.Query()
	before := q.Get("before")
	limit := 50
	if ls := q.Get("limit"); ls != "" {
		if n, err := strconv.Atoi(ls); err == nil && n > 0 {
			limit = n
		}
	}

	msgs, err := h.store.ListMessages(r.Context(), channelID, before, limit)
	if err != nil {
		shared.WriteError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}

	items := make([]map[string]any, 0, len(msgs))
	for _, m := range msgs {
		items = append(items, map[string]any{
			"id": m.ID, "channel_id": m.ChannelID,
			"author_user_id": m.AuthorUserID, "content": m.Content, "created_at": m.CreatedAt,
		})
	}
	shared.WriteJSON(w, http.StatusOK, map[string]any{"messages": items})
}

// ---- POST /channels/{id}/messages ----

func (h *Handler) CreateMessage(w http.ResponseWriter, r *http.Request) {
	uid, ok := userID(r)
	if !ok {
		shared.WriteError(w, http.StatusUnauthorized, "unauthorized", "missing X-User-ID")
		return
	}
	channelID := r.PathValue("id")

	ch, err := h.store.GetChannel(r.Context(), channelID)
	if errors.Is(err, ErrNotFound) {
		shared.WriteError(w, http.StatusNotFound, "not_found", "channel not found")
		return
	} else if err != nil {
		shared.WriteError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}

	effective, ok2 := h.memberPerms(w, r, ch.ServerID, uid)
	if !ok2 {
		return
	}
	if !checkPerm(effective, perm.SEND_MESSAGES) {
		shared.WriteError(w, http.StatusForbidden, "forbidden", "missing SEND_MESSAGES permission")
		return
	}

	var req struct {
		Content  string   `json:"content"`
		AssetIDs []string `json:"asset_ids"` // optional; client sends after direct-to-storage upload
	}
	if err := readJSON(r, &req); err != nil {
		shared.WriteError(w, http.StatusBadRequest, "invalid_request", "malformed JSON")
		return
	}
	content := strings.TrimSpace(req.Content)
	if content == "" {
		shared.WriteError(w, http.StatusBadRequest, "invalid_request", "content is required")
		return
	}
	// D-04: 2000 Unicode codepoints.
	if utf8.RuneCountInString(content) > 2000 {
		shared.WriteError(w, http.StatusBadRequest, "content_too_long", "message must not exceed 2000 characters")
		return
	}
	if len(req.AssetIDs) > 10 {
		shared.WriteError(w, http.StatusBadRequest, "too_many_assets", "at most 10 assets per message")
		return
	}

	msg, err := h.store.CreateMessage(r.Context(), channelID, uid, content)
	if err != nil {
		shared.WriteError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}

	// Attach asset refs (increment ref_counts). Best-effort: log on error but
	// do not fail the message creation — the message is already in the DB.
	if len(req.AssetIDs) > 0 {
		if attachErr := h.store.AttachAssetsToMessage(r.Context(), msg.ID, req.AssetIDs); attachErr != nil {
			// Non-fatal: message exists, asset refs are orphaned. GC will clean up.
			_ = attachErr
		}
	}

	// Publish MESSAGE_CREATE event.
	h.publishEvent(event.SubjMessageCreate, event.NATSPayload{
		ChannelID: channelID,
		Envelope: event.MustJSON(event.Envelope{
			Op: event.OpEvent,
			T:  event.EvtMessageCreate,
			D: event.MustJSON(event.MessageCreateData{
				ID:           msg.ID,
				ChannelID:    channelID,
				ServerID:     ch.ServerID,
				AuthorUserID: msg.AuthorUserID,
				Content:      msg.Content,
				CreatedAt:    msg.CreatedAt,
			}),
		}),
	})

	shared.WriteJSON(w, http.StatusCreated, map[string]any{
		"id": msg.ID, "channel_id": msg.ChannelID,
		"author_user_id": msg.AuthorUserID, "content": msg.Content, "created_at": msg.CreatedAt,
		"edited_at": msg.EditedAt,
	})
}

// ---- DELETE /messages/{id} ----

func (h *Handler) DeleteMessage(w http.ResponseWriter, r *http.Request) {
	uid, ok := userID(r)
	if !ok {
		shared.WriteError(w, http.StatusUnauthorized, "unauthorized", "missing X-User-ID")
		return
	}
	messageID := r.PathValue("id")

	msg, err := h.store.GetMessage(r.Context(), messageID)
	if errors.Is(err, ErrNotFound) {
		shared.WriteError(w, http.StatusNotFound, "not_found", "message not found")
		return
	} else if err != nil {
		shared.WriteError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}

	// Authors can always delete their own messages; others need MANAGE_MESSAGES.
	if msg.AuthorUserID != uid {
		ch, err := h.store.GetChannel(r.Context(), msg.ChannelID)
		if err != nil {
			shared.WriteError(w, http.StatusInternalServerError, "internal_error", "")
			return
		}
		effective, ok2 := h.memberPerms(w, r, ch.ServerID, uid)
		if !ok2 {
			return
		}
		if !checkPerm(effective, perm.MANAGE_MESSAGES) {
			shared.WriteError(w, http.StatusForbidden, "forbidden", "missing MANAGE_MESSAGES permission")
			return
		}
	}

	if err := h.store.DeleteMessage(r.Context(), messageID); err != nil {
		shared.WriteError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}

	// Decrement asset ref_counts. Assets reaching zero are hard-deleted in the DB
	// (deleted_at set, tokens revoked) and removed from storage asynchronously.
	storageKeys, _ := h.store.DetachAssetsFromMessage(r.Context(), messageID)
	if len(storageKeys) > 0 && h.storage != nil {
		go func() {
			for _, key := range storageKeys {
				// Idempotent: storage returns 404 if already deleted.
				h.storage.Delete(context.Background(), key) //nolint:errcheck
			}
		}()
	}

	// Publish MESSAGE_DELETE event.
	h.publishEvent(event.SubjMessageDelete, event.NATSPayload{
		ChannelID: msg.ChannelID,
		Envelope: event.MustJSON(event.Envelope{
			Op: event.OpEvent,
			T:  event.EvtMessageDelete,
			D:  event.MustJSON(event.MessageDeleteData{ID: messageID, ChannelID: msg.ChannelID}),
		}),
	})

	w.WriteHeader(http.StatusNoContent)
}

// ---- POST /channels/{id}/typing ----

func (h *Handler) StartTyping(w http.ResponseWriter, r *http.Request) {
	uid, ok := userID(r)
	if !ok {
		shared.WriteError(w, http.StatusUnauthorized, "unauthorized", "missing X-User-ID")
		return
	}
	channelID := r.PathValue("id")

	ch, err := h.store.GetChannel(r.Context(), channelID)
	if errors.Is(err, ErrNotFound) {
		shared.WriteError(w, http.StatusNotFound, "not_found", "channel not found")
		return
	} else if err != nil {
		shared.WriteError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}

	effective, ok2 := h.memberPerms(w, r, ch.ServerID, uid)
	if !ok2 {
		return
	}
	if !checkPerm(effective, perm.SEND_MESSAGES) {
		shared.WriteError(w, http.StatusForbidden, "forbidden", "missing SEND_MESSAGES permission")
		return
	}

	h.publishEvent(event.SubjTypingStart, event.NATSPayload{
		ChannelID: channelID,
		Envelope: event.MustJSON(event.Envelope{
			Op: event.OpEvent,
			T:  event.EvtTypingStart,
			D:  event.MustJSON(event.TypingStartData{ChannelID: channelID, UserID: uid}),
		}),
	})

	w.WriteHeader(http.StatusNoContent)
}

// ---- PUT /messages/{id} ----

func (h *Handler) EditMessage(w http.ResponseWriter, r *http.Request) {
	uid, ok := userID(r)
	if !ok {
		shared.WriteError(w, http.StatusUnauthorized, "unauthorized", "missing X-User-ID")
		return
	}
	messageID := r.PathValue("id")

	msg, err := h.store.GetMessage(r.Context(), messageID)
	if errors.Is(err, ErrNotFound) {
		shared.WriteError(w, http.StatusNotFound, "not_found", "message not found")
		return
	} else if err != nil {
		shared.WriteError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}

	// Only the author may edit their own message.
	if msg.AuthorUserID != uid {
		shared.WriteError(w, http.StatusForbidden, "forbidden", "only the author can edit this message")
		return
	}

	var req struct {
		Content string `json:"content"`
	}
	if err := readJSON(r, &req); err != nil {
		shared.WriteError(w, http.StatusBadRequest, "invalid_request", "malformed JSON")
		return
	}
	content := strings.TrimSpace(req.Content)
	if content == "" {
		shared.WriteError(w, http.StatusBadRequest, "invalid_request", "content is required")
		return
	}
	// Same limit as CreateMessage (D-04: 2000 Unicode codepoints).
	if utf8.RuneCountInString(content) > 2000 {
		shared.WriteError(w, http.StatusBadRequest, "content_too_long", "message must not exceed 2000 characters")
		return
	}

	updated, err := h.store.UpdateMessage(r.Context(), messageID, content)
	if errors.Is(err, ErrNotFound) {
		// Race: message deleted between GetMessage and UpdateMessage.
		shared.WriteError(w, http.StatusNotFound, "not_found", "message not found")
		return
	} else if err != nil {
		shared.WriteError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}

	// Publish MESSAGE_UPDATE event (routed by channelID, same as create/delete).
	if updated.EditedAt != nil {
		h.publishEvent(event.SubjMessageUpdate, event.NATSPayload{
			ChannelID: updated.ChannelID,
			Envelope: event.MustJSON(event.Envelope{
				Op: event.OpEvent,
				T:  event.EvtMessageUpdate,
				D: event.MustJSON(event.MessageUpdateData{
					ID:        updated.ID,
					ChannelID: updated.ChannelID,
					Content:   updated.Content,
					EditedAt:  *updated.EditedAt,
				}),
			}),
		})
	}

	shared.WriteJSON(w, http.StatusOK, map[string]any{
		"id":             updated.ID,
		"channel_id":     updated.ChannelID,
		"author_user_id": updated.AuthorUserID,
		"content":        updated.Content,
		"created_at":     updated.CreatedAt,
		"edited_at":      updated.EditedAt,
	})
}

// ---- GET /me/servers ----

// ListMyServers returns all servers the authenticated user is a member of,
// newest-first. An empty membership always returns [] (not null).
func (h *Handler) ListMyServers(w http.ResponseWriter, r *http.Request) {
	uid, ok := userID(r)
	if !ok {
		shared.WriteError(w, http.StatusUnauthorized, "unauthorized", "missing X-User-ID")
		return
	}

	rows, err := h.store.ListUserServers(r.Context(), uid)
	if err != nil {
		shared.WriteError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}

	items := make([]map[string]any, 0, len(rows))
	for _, s := range rows {
		items = append(items, map[string]any{
			"id":            s.ID,
			"name":          s.Name,
			"owner_user_id": s.OwnerUserID,
			"created_at":    s.CreatedAt,
			"member_count":  s.MemberCount,
		})
	}
	shared.WriteJSON(w, http.StatusOK, map[string]any{"servers": items})
}

// ---- GET /servers/{id} ----

// GetServerDetail returns server metadata to a member.
// Non-members receive 404 (not 403) to avoid leaking server existence.
func (h *Handler) GetServerDetail(w http.ResponseWriter, r *http.Request) {
	uid, ok := userID(r)
	if !ok {
		shared.WriteError(w, http.StatusUnauthorized, "unauthorized", "missing X-User-ID")
		return
	}
	serverID := r.PathValue("id")

	meta, err := h.store.GetServerMeta(r.Context(), serverID, uid)
	if errors.Is(err, ErrNotFound) {
		shared.WriteError(w, http.StatusNotFound, "not_found", "server not found")
		return
	} else if err != nil {
		shared.WriteError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}

	shared.WriteJSON(w, http.StatusOK, map[string]any{
		"id":            meta.ID,
		"name":          meta.Name,
		"owner_user_id": meta.OwnerUserID,
		"created_at":    meta.CreatedAt,
		"member_count":  meta.MemberCount,
		"channel_count": meta.ChannelCount,
	})
}

// ---- GET /servers/{id}/members ----

// ListMembers returns all members of the given server.
// Non-members receive 404 (privacy-safe: same behaviour as GET /servers/{id}).
func (h *Handler) ListMembers(w http.ResponseWriter, r *http.Request) {
	uid, ok := userID(r)
	if !ok {
		shared.WriteError(w, http.StatusUnauthorized, "unauthorized", "missing X-User-ID")
		return
	}
	serverID := r.PathValue("id")

	members, err := h.store.ListServerMembers(r.Context(), serverID, uid)
	if errors.Is(err, ErrNotFound) {
		shared.WriteError(w, http.StatusNotFound, "not_found", "server not found")
		return
	} else if err != nil {
		shared.WriteError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}

	out := make([]map[string]any, 0, len(members))
	for _, m := range members {
		out = append(out, map[string]any{
			"user_id":   m.UserID,
			"username":  m.Username,
			"joined_at": m.JoinedAt,
			"role":      m.Role,
		})
	}
	shared.WriteJSON(w, http.StatusOK, map[string]any{"members": out})
}

// ---- POST /servers/{id}/invites ----

// CreateInvite creates an invite code for the given server.
// Only the server owner may create invites (hardcoded; no new permission bits needed).
func (h *Handler) CreateInvite(w http.ResponseWriter, r *http.Request) {
	uid, ok := userID(r)
	if !ok {
		shared.WriteError(w, http.StatusUnauthorized, "unauthorized", "missing X-User-ID")
		return
	}
	serverID := r.PathValue("id")

	server, err := h.store.GetServer(r.Context(), serverID)
	if errors.Is(err, ErrNotFound) {
		shared.WriteError(w, http.StatusNotFound, "not_found", "server not found")
		return
	} else if err != nil {
		shared.WriteError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}

	if server.OwnerUserID != uid {
		shared.WriteError(w, http.StatusForbidden, "forbidden", "only the server owner can create invites")
		return
	}

	var req struct {
		ExpiresAt *time.Time `json:"expires_at"` // optional RFC3339
		MaxUses   *int       `json:"max_uses"`   // optional
	}
	// Body is optional; ignore parse errors (empty body = unlimited invite).
	_ = readJSON(r, &req)

	inv, err := h.store.CreateInvite(r.Context(), serverID, uid, req.ExpiresAt, req.MaxUses)
	if err != nil {
		shared.WriteError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}

	shared.WriteJSON(w, http.StatusCreated, map[string]any{
		"code":               inv.Code,
		"join_url":           "https://twopointo.app/invite/" + inv.Code,
		"server_id":          inv.ServerID,
		"created_by_user_id": inv.CreatedByUserID,
		"created_at":         inv.CreatedAt,
		"expires_at":         inv.ExpiresAt,
		"max_uses":           inv.MaxUses,
		"uses_count":         inv.UsesCount,
	})
}

// ---- GET /invites/{code}/resolve ----

// ResolveInvite returns a server preview for the given invite code.
// Auth decision: intentionally unauthenticated — clients must be able to
// preview an invite target before the user has agreed to join, and link-
// unfurling services should not require auth.
func (h *Handler) ResolveInvite(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")

	preview, err := h.store.GetInvitePreview(r.Context(), code)
	if errors.Is(err, ErrNotFound) {
		shared.WriteError(w, http.StatusNotFound, "not_found", "invite not found")
		return
	} else if err != nil {
		shared.WriteError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}

	shared.WriteJSON(w, http.StatusOK, map[string]any{
		"code":         preview.Code,
		"server_id":    preview.ServerID,
		"server_name":  preview.ServerName,
		"member_count": preview.MemberCount,
		"expires_at":   preview.ExpiresAt,
		"max_uses":     preview.MaxUses,
		"uses_count":   preview.UsesCount,
	})
}

// ---- POST /invites/{code}/join ----

func (h *Handler) JoinInvite(w http.ResponseWriter, r *http.Request) {
	uid, ok := userID(r)
	if !ok {
		shared.WriteError(w, http.StatusUnauthorized, "unauthorized", "missing X-User-ID")
		return
	}
	code := r.PathValue("code")

	alreadyMember, serverID, err := h.store.JoinServer(r.Context(), code, uid)
	if errors.Is(err, ErrNotFound) {
		shared.WriteError(w, http.StatusNotFound, "not_found", "invite not found")
		return
	} else if errors.Is(err, ErrInviteExpired) {
		shared.WriteError(w, http.StatusGone, "invite_expired", "invite has expired or reached its use limit")
		return
	} else if err != nil {
		shared.WriteError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}

	shared.WriteJSON(w, http.StatusOK, map[string]any{
		"server_id":      serverID,
		"already_member": alreadyMember,
	})
}

// ---- POST /assets/upload ----

// UploadInit creates an asset record + share token and returns a presigned PUT
// URL for the client to upload directly to object storage (no Edge involvement).
//
// Request:  { "filename": "photo.jpg", "mime_type": "image/jpeg", "size_bytes": 1234 }
// Response: { "asset_id", "token", "upload_url", "upload_method", "upload_headers", "resolver_url" }
func (h *Handler) UploadInit(w http.ResponseWriter, r *http.Request) {
	uid, ok := userID(r)
	if !ok {
		shared.WriteError(w, http.StatusUnauthorized, "unauthorized", "missing X-User-ID")
		return
	}

	if h.storage == nil {
		shared.WriteError(w, http.StatusServiceUnavailable, "storage_unavailable", "object storage not configured")
		return
	}

	var req struct {
		Filename  string `json:"filename"`
		MimeType  string `json:"mime_type"`
		SizeBytes int64  `json:"size_bytes"`
	}
	if err := readJSON(r, &req); err != nil {
		shared.WriteError(w, http.StatusBadRequest, "invalid_request", "malformed JSON")
		return
	}

	mimeType := strings.TrimSpace(req.MimeType)
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	const maxBytes = 100 * 1024 * 1024 // 100 MB default limit
	if req.SizeBytes <= 0 || req.SizeBytes > maxBytes {
		shared.WriteError(w, http.StatusBadRequest, "invalid_request", "size_bytes must be 1–104857600")
		return
	}

	// Generate the asset ID and a storage key that embeds it for uniqueness.
	assetID := ulid.Make().String()
	filename := path.Base(req.Filename)
	if filename == "" || filename == "." {
		filename = "upload"
	}
	storageKey := assetID + "/" + filename

	asset, token, err := h.store.CreateAssetWithToken(r.Context(), assetID, uid, storageKey, mimeType, req.SizeBytes)
	if err != nil {
		shared.WriteError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}

	// Presigned PUT URL — valid 5 minutes for the client to complete the upload.
	uploadURL, uploadHeaders, err := h.storage.PresignPut(r.Context(), storageKey, 5*time.Minute)
	if err != nil {
		shared.WriteError(w, http.StatusInternalServerError, "storage_error", "failed to generate upload URL")
		return
	}

	shared.WriteJSON(w, http.StatusCreated, map[string]any{
		"asset_id":       asset.ID,
		"token":          token,
		"upload_url":     uploadURL,
		"upload_method":  "PUT",
		"upload_headers": uploadHeaders,
		// Resolver URL: clients use this to display/share the asset after upload.
		// Edge exposes this path without auth (public).
		"resolver_url": "/assets/" + token,
	})
}

// ---- GET /assets/{token} ----

// AssetResolver resolves a share token to a 302 redirect to a short-lived
// presigned GET URL. No authentication required (public endpoint).
//
// Guarantees:
//   - Returns 404 immediately if the token is revoked, asset is deleted, or ref_count = 0.
//   - Worst-case: a presigned URL already in flight remains valid for ≤ 60 s after deletion.
//   - Cache-Control: no-store — CDNs must not cache this response.
func (h *Handler) AssetResolver(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")

	if h.storage == nil {
		shared.WriteError(w, http.StatusServiceUnavailable, "storage_unavailable", "object storage not configured")
		return
	}

	asset, err := h.store.GetAssetForResolver(r.Context(), token)
	if errors.Is(err, ErrNotFound) {
		shared.WriteError(w, http.StatusNotFound, "not_found", "asset not found or revoked")
		return
	} else if err != nil {
		shared.WriteError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}

	// Presigned GET URL — 60 s TTL per spec (worst-case window for deletion race).
	downloadURL, err := h.storage.PresignGet(r.Context(), asset.StorageKey, 60*time.Second)
	if err != nil {
		shared.WriteError(w, http.StatusInternalServerError, "storage_error", "failed to generate download URL")
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, downloadURL, http.StatusFound)
}

// ---- GET /servers/{id}/search/messages ----

// SearchMessages handles GET /servers/{id}/search/messages?q=&limit=&before=
//
// MVP: all channels in the server are searched regardless of per-channel
// permissions (VIEW_CHANNEL / READ_MESSAGE_HISTORY overwrites). Full
// per-channel enforcement is deferred to the permissions milestone.
func (h *Handler) SearchMessages(w http.ResponseWriter, r *http.Request) {
	uid, ok := userID(r)
	if !ok {
		shared.WriteError(w, http.StatusUnauthorized, "unauthorized", "missing X-User-ID")
		return
	}
	serverID := r.PathValue("id")

	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		shared.WriteError(w, http.StatusBadRequest, "bad_request", "q is required")
		return
	}

	// Privacy-safe: 404 for non-members (does not leak server existence).
	isMem, err := h.store.IsMember(r.Context(), serverID, uid)
	if err != nil {
		shared.WriteError(w, http.StatusInternalServerError, "internal_error", "")
		return
	}
	if !isMem {
		shared.WriteError(w, http.StatusNotFound, "not_found", "server not found")
		return
	}

	limit := 20
	if ls := r.URL.Query().Get("limit"); ls != "" {
		if n, e := strconv.Atoi(ls); e == nil && n > 0 && n <= 50 {
			limit = n
		}
	}
	before := r.URL.Query().Get("before")

	results, err := h.store.SearchMessages(r.Context(), serverID, q, before, limit)
	if err != nil {
		shared.WriteError(w, http.StatusInternalServerError, "internal_error", "search failed")
		return
	}

	type searchResult struct {
		MessageID    string     `json:"message_id"`
		ChannelID    string     `json:"channel_id"`
		AuthorUserID string     `json:"author_user_id"`
		Content      string     `json:"content"`
		Snippet      string     `json:"snippet"`
		CreatedAt    time.Time  `json:"created_at"`
		EditedAt     *time.Time `json:"edited_at"`
	}
	out := make([]searchResult, len(results))
	for i, res := range results {
		out[i] = searchResult{
			MessageID:    res.MessageID,
			ChannelID:    res.ChannelID,
			AuthorUserID: res.AuthorUserID,
			Content:      res.Content,
			Snippet:      res.Snippet,
			CreatedAt:    res.CreatedAt,
			EditedAt:     res.EditedAt,
		}
	}

	var nextBefore *string
	if len(results) == limit {
		last := results[len(results)-1].MessageID
		nextBefore = &last
	}

	shared.WriteJSON(w, http.StatusOK, map[string]any{
		"results":     out,
		"next_before": nextBefore,
	})
}
