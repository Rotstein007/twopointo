package official

import (
	"context"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"
)

// fakeStore is a minimal in-memory implementation of officialStore for tests.
type fakeStore struct {
	messages    map[string]*MessageRow
	servers     map[string]*ServerRow
	invites     map[string]*InviteRow
	members     map[string]map[string]struct{} // serverID → set of userIDs
	users       map[string]string              // userID → username
	assets      map[string]*AssetRow           // assetID → AssetRow
	assetTokens map[string]string              // token → assetID
	msgRefs     map[string][]string            // messageID → []assetID
	channels    map[string]*ChannelRow         // channelID → ChannelRow (for search)
	// memberOverride, if set, is checked by IsMember before the default (always-true) fallback.
	// Key format: "serverID:userID" → bool.
	memberOverride map[string]bool
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		messages:    make(map[string]*MessageRow),
		servers:     make(map[string]*ServerRow),
		invites:     make(map[string]*InviteRow),
		members:     make(map[string]map[string]struct{}),
		users:       make(map[string]string),
		assets:      make(map[string]*AssetRow),
		assetTokens: make(map[string]string),
		msgRefs:     make(map[string][]string),
		channels:    make(map[string]*ChannelRow),
	}
}

func (f *fakeStore) addMessage(m *MessageRow)    { f.messages[m.ID] = m }
func (f *fakeStore) addServer(s *ServerRow)      { f.servers[s.ID] = s }
func (f *fakeStore) addInvite(inv *InviteRow)    { f.invites[inv.Code] = inv }
func (f *fakeStore) addUser(id, username string) { f.users[id] = username }
func (f *fakeStore) addChannel(ch *ChannelRow)   { f.channels[ch.ID] = ch }

func (f *fakeStore) addAsset(a *AssetRow, token string) {
	f.assets[a.ID] = a
	f.assetTokens[token] = a.ID
}

func (f *fakeStore) addMsgRef(messageID, assetID string) {
	f.msgRefs[messageID] = append(f.msgRefs[messageID], assetID)
}

// Unimplemented stubs – only relevant methods are exercised by each test suite.

func (f *fakeStore) CreateServer(_ context.Context, _, _ string) (*ServerRow, error) {
	return nil, nil
}
func (f *fakeStore) GetServer(_ context.Context, id string) (*ServerRow, error) {
	s, ok := f.servers[id]
	if !ok {
		return nil, ErrNotFound
	}
	return s, nil
}
func (f *fakeStore) IsMember(_ context.Context, serverID, userID string) (bool, error) {
	if f.memberOverride != nil {
		if v, ok := f.memberOverride[serverID+":"+userID]; ok {
			return v, nil
		}
	}
	return true, nil
}
func (f *fakeStore) GetEffectivePermissions(_ context.Context, _, _ string) (*big.Int, error) {
	return new(big.Int), nil
}
func (f *fakeStore) ListChannels(_ context.Context, _ string) ([]*ChannelRow, error) {
	return nil, nil
}
func (f *fakeStore) CreateChannel(_ context.Context, _, _, _ string) (*ChannelRow, error) {
	return nil, nil
}
func (f *fakeStore) GetChannel(_ context.Context, _ string) (*ChannelRow, error) { return nil, nil }
func (f *fakeStore) ListMessages(_ context.Context, _, _ string, _ int) ([]*MessageRow, error) {
	return nil, nil
}
func (f *fakeStore) CreateMessage(_ context.Context, _, _, _ string) (*MessageRow, error) {
	return nil, nil
}

func (f *fakeStore) GetMessage(_ context.Context, id string) (*MessageRow, error) {
	m, ok := f.messages[id]
	if !ok {
		return nil, ErrNotFound
	}
	return m, nil
}

func (f *fakeStore) DeleteMessage(_ context.Context, id string) error {
	if _, ok := f.messages[id]; !ok {
		return ErrNotFound
	}
	delete(f.messages, id)
	return nil
}

func (f *fakeStore) UpdateMessage(_ context.Context, id, content string) (*MessageRow, error) {
	m, ok := f.messages[id]
	if !ok {
		return nil, ErrNotFound
	}
	m.Content = content
	now := time.Now()
	m.EditedAt = &now
	return m, nil
}

func (f *fakeStore) CreateInvite(_ context.Context, serverID, createdByUserID string, expiresAt *time.Time, maxUses *int) (*InviteRow, error) {
	inv := &InviteRow{
		Code:            "testcode1",
		ServerID:        serverID,
		CreatedByUserID: createdByUserID,
		CreatedAt:       time.Now(),
		ExpiresAt:       expiresAt,
		MaxUses:         maxUses,
		UsesCount:       0,
	}
	f.invites[inv.Code] = inv
	return inv, nil
}

func (f *fakeStore) GetInvitePreview(_ context.Context, code string) (*InvitePreview, error) {
	inv, ok := f.invites[code]
	if !ok {
		return nil, ErrNotFound
	}
	srv := f.servers[inv.ServerID]
	name := ""
	if srv != nil {
		name = srv.Name
	}
	count := 0
	if m, ok := f.members[inv.ServerID]; ok {
		count = len(m)
	}
	return &InvitePreview{
		Code:        inv.Code,
		ServerID:    inv.ServerID,
		ServerName:  name,
		MemberCount: count,
		ExpiresAt:   inv.ExpiresAt,
		MaxUses:     inv.MaxUses,
		UsesCount:   inv.UsesCount,
	}, nil
}

func (f *fakeStore) ListUserServers(_ context.Context, userID string) ([]*ServerSummaryRow, error) {
	var result []*ServerSummaryRow
	for sid, members := range f.members {
		if _, ok := members[userID]; !ok {
			continue
		}
		srv, ok := f.servers[sid]
		if !ok {
			continue
		}
		result = append(result, &ServerSummaryRow{
			ID:          srv.ID,
			Name:        srv.Name,
			OwnerUserID: srv.OwnerUserID,
			CreatedAt:   srv.CreatedAt,
			MemberCount: len(members),
		})
	}
	return result, nil
}

func (f *fakeStore) GetServerMeta(_ context.Context, serverID, userID string) (*ServerMetaRow, error) {
	srv, ok := f.servers[serverID]
	if !ok {
		return nil, ErrNotFound
	}
	members, hasMember := f.members[serverID]
	if !hasMember {
		return nil, ErrNotFound
	}
	if _, isMember := members[userID]; !isMember {
		return nil, ErrNotFound
	}
	return &ServerMetaRow{
		ID:          srv.ID,
		Name:        srv.Name,
		OwnerUserID: srv.OwnerUserID,
		CreatedAt:   srv.CreatedAt,
		MemberCount: len(members),
		// ChannelCount left at 0 in fakeStore (no channel tracking needed for tests)
	}, nil
}

func (f *fakeStore) JoinServer(_ context.Context, code, userID string) (alreadyMember bool, serverID string, err error) {
	inv, ok := f.invites[code]
	if !ok {
		return false, "", ErrNotFound
	}
	if inv.ExpiresAt != nil && time.Now().After(*inv.ExpiresAt) {
		return false, "", ErrInviteExpired
	}
	if inv.MaxUses != nil && inv.UsesCount >= *inv.MaxUses {
		return false, "", ErrInviteExpired
	}
	if _, ok := f.members[inv.ServerID]; !ok {
		f.members[inv.ServerID] = make(map[string]struct{})
	}
	_, already := f.members[inv.ServerID][userID]
	if !already {
		f.members[inv.ServerID][userID] = struct{}{}
		inv.UsesCount++
	}
	return already, inv.ServerID, nil
}

// Asset store methods.

func (f *fakeStore) CreateAssetWithToken(_ context.Context, assetID, uploaderID, storageKey, mimeType string, sizeBytes int64) (*AssetRow, string, error) {
	token := "tok_" + assetID
	row := &AssetRow{
		ID: assetID, UploaderID: uploaderID, StorageKey: storageKey,
		MimeType: mimeType, SizeBytes: sizeBytes, RefCount: 0, CreatedAt: time.Now(),
	}
	f.assets[assetID] = row
	f.assetTokens[token] = assetID
	return row, token, nil
}

func (f *fakeStore) GetAssetForResolver(_ context.Context, token string) (*AssetRow, error) {
	assetID, ok := f.assetTokens[token]
	if !ok {
		return nil, ErrNotFound
	}
	row, ok := f.assets[assetID]
	if !ok || row.DeletedAt != nil || row.RefCount <= 0 {
		return nil, ErrNotFound
	}
	return row, nil
}

func (f *fakeStore) AttachAssetsToMessage(_ context.Context, messageID string, assetIDs []string) error {
	f.msgRefs[messageID] = append(f.msgRefs[messageID], assetIDs...)
	for _, aid := range assetIDs {
		if a, ok := f.assets[aid]; ok {
			a.RefCount++
		}
	}
	return nil
}

func (f *fakeStore) DetachAssetsFromMessage(_ context.Context, messageID string) ([]string, error) {
	refs, ok := f.msgRefs[messageID]
	if !ok {
		return nil, nil
	}
	delete(f.msgRefs, messageID)
	var storageKeys []string
	for _, aid := range refs {
		a, ok := f.assets[aid]
		if !ok {
			continue
		}
		a.RefCount--
		if a.RefCount == 0 {
			now := time.Now()
			a.DeletedAt = &now
			storageKeys = append(storageKeys, a.StorageKey)
		}
	}
	return storageKeys, nil
}

func (f *fakeStore) ListServerMembers(_ context.Context, serverID, requestingUserID string) ([]*MemberRow, error) {
	srv, ok := f.servers[serverID]
	if !ok {
		return nil, ErrNotFound
	}
	mset, ok := f.members[serverID]
	if !ok {
		return nil, ErrNotFound
	}
	if _, isMember := mset[requestingUserID]; !isMember {
		return nil, ErrNotFound
	}
	var out []*MemberRow
	for uid := range mset {
		role := "member"
		if uid == srv.OwnerUserID {
			role = "owner"
		}
		username := f.users[uid]
		if username == "" {
			username = uid
		}
		out = append(out, &MemberRow{UserID: uid, Username: username, JoinedAt: time.Now(), Role: role})
	}
	return out, nil
}

// SearchMessages performs a case-insensitive substring match over messages in
// channels that belong to serverID.  Sorted by CreatedAt DESC; supports the
// before (exclusive) and limit parameters.
func (f *fakeStore) SearchMessages(_ context.Context, serverID, query, before string, limit int) ([]*SearchResultRow, error) {
	if limit <= 0 {
		limit = 20
	}
	lq := strings.ToLower(query)
	var results []*SearchResultRow
	for _, m := range f.messages {
		ch, ok := f.channels[m.ChannelID]
		if !ok || ch.ServerID != serverID {
			continue
		}
		if !strings.Contains(strings.ToLower(m.Content), lq) {
			continue
		}
		if before != "" && m.ID >= before {
			continue
		}
		snippet := m.Content
		if len(snippet) > 200 {
			snippet = snippet[:200]
		}
		results = append(results, &SearchResultRow{
			MessageID:    m.ID,
			ChannelID:    m.ChannelID,
			AuthorUserID: m.AuthorUserID,
			Content:      m.Content,
			Snippet:      snippet,
			CreatedAt:    m.CreatedAt,
			EditedAt:     m.EditedAt,
		})
	}
	sort.Slice(results, func(i, j int) bool {
		return results[i].CreatedAt.After(results[j].CreatedAt)
	})
	if len(results) > limit {
		results = results[:limit]
	}
	return results, nil
}

// fakeStorage implements storage.Provider for tests.
type fakeStorage struct {
	putURL      string
	getURL      string
	deletedKeys []string
	errPut      error
	errGet      error
	errDelete   error
}

func (fs *fakeStorage) PresignPut(_ context.Context, _ string, _ time.Duration) (string, map[string]string, error) {
	return fs.putURL, nil, fs.errPut
}
func (fs *fakeStorage) PresignGet(_ context.Context, _ string, _ time.Duration) (string, error) {
	return fs.getURL, fs.errGet
}
func (fs *fakeStorage) Delete(_ context.Context, key string) error {
	fs.deletedKeys = append(fs.deletedKeys, key)
	return fs.errDelete
}

// ---- helpers ----

func newTestHandler(fs *fakeStore) *Handler {
	return newHandler(fs, nil, nil) // js=nil, storage=nil
}

func newTestHandlerWithStorage(fs *fakeStore, st *fakeStorage) *Handler {
	return newHandler(fs, nil, st)
}

func editReq(t *testing.T, msgID, userID, content string) *http.Request {
	t.Helper()
	body := `{"content":"` + content + `"}`
	r := httptest.NewRequest(http.MethodPut, "/messages/"+msgID, strings.NewReader(body))
	r.SetPathValue("id", msgID)
	if userID != "" {
		r.Header.Set("X-User-ID", userID)
	}
	return r
}

// ---- tests ----

func TestEditMessage_AuthorOK(t *testing.T) {
	fs := newFakeStore()
	fs.addMessage(&MessageRow{
		ID:           "msg1",
		ChannelID:    "chan1",
		AuthorUserID: "user1",
		Content:      "original",
		CreatedAt:    time.Now(),
	})

	h := newTestHandler(fs)
	w := httptest.NewRecorder()
	h.EditMessage(w, editReq(t, "msg1", "user1", "updated content"))

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp["content"] != "updated content" {
		t.Errorf("expected content 'updated content', got %q", resp["content"])
	}
	if resp["edited_at"] == nil {
		t.Error("expected edited_at to be set")
	}
}

func TestEditMessage_NonAuthorForbidden(t *testing.T) {
	fs := newFakeStore()
	fs.addMessage(&MessageRow{
		ID:           "msg2",
		ChannelID:    "chan1",
		AuthorUserID: "user1",
		Content:      "original",
		CreatedAt:    time.Now(),
	})

	h := newTestHandler(fs)
	w := httptest.NewRecorder()
	h.EditMessage(w, editReq(t, "msg2", "user2", "hacked"))

	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", w.Code)
	}
}

func TestEditMessage_EmptyContent(t *testing.T) {
	fs := newFakeStore()
	fs.addMessage(&MessageRow{
		ID:           "msg3",
		ChannelID:    "chan1",
		AuthorUserID: "user1",
		Content:      "original",
		CreatedAt:    time.Now(),
	})

	h := newTestHandler(fs)
	w := httptest.NewRecorder()
	h.EditMessage(w, editReq(t, "msg3", "user1", ""))

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestEditMessage_TooLong(t *testing.T) {
	fs := newFakeStore()
	fs.addMessage(&MessageRow{
		ID:           "msg4",
		ChannelID:    "chan1",
		AuthorUserID: "user1",
		Content:      "original",
		CreatedAt:    time.Now(),
	})

	h := newTestHandler(fs)
	w := httptest.NewRecorder()
	h.EditMessage(w, editReq(t, "msg4", "user1", strings.Repeat("a", 2001)))

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestEditMessage_NotFound(t *testing.T) {
	fs := newFakeStore()

	h := newTestHandler(fs)
	w := httptest.NewRecorder()
	h.EditMessage(w, editReq(t, "nonexistent", "user1", "hello"))

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", w.Code)
	}
}

// ---- Invite tests ----

func inviteReq(t *testing.T, method, path, code, userID, body string) *http.Request {
	t.Helper()
	var b *strings.Reader
	if body != "" {
		b = strings.NewReader(body)
	} else {
		b = strings.NewReader("{}")
	}
	r := httptest.NewRequest(method, path, b)
	if code != "" {
		r.SetPathValue("code", code)
	}
	if userID != "" {
		r.Header.Set("X-User-ID", userID)
	}
	return r
}

func TestCreateInvite_OwnerOK(t *testing.T) {
	fs := newFakeStore()
	fs.addServer(&ServerRow{ID: "srv1", Name: "Test Server", OwnerUserID: "owner1"})

	h := newTestHandler(fs)
	r := httptest.NewRequest(http.MethodPost, "/servers/srv1/invites", strings.NewReader("{}"))
	r.SetPathValue("id", "srv1")
	r.Header.Set("X-User-ID", "owner1")

	w := httptest.NewRecorder()
	h.CreateInvite(w, r)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp["code"] == nil || resp["code"] == "" {
		t.Error("expected invite code in response")
	}
	if resp["join_url"] == nil {
		t.Error("expected join_url in response")
	}
}

func TestCreateInvite_NonOwnerForbidden(t *testing.T) {
	fs := newFakeStore()
	fs.addServer(&ServerRow{ID: "srv1", Name: "Test Server", OwnerUserID: "owner1"})

	h := newTestHandler(fs)
	r := httptest.NewRequest(http.MethodPost, "/servers/srv1/invites", strings.NewReader("{}"))
	r.SetPathValue("id", "srv1")
	r.Header.Set("X-User-ID", "notowner")

	w := httptest.NewRecorder()
	h.CreateInvite(w, r)

	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", w.Code)
	}
}

func TestResolveInvite_OK(t *testing.T) {
	fs := newFakeStore()
	fs.addServer(&ServerRow{ID: "srv1", Name: "Test Server", OwnerUserID: "owner1"})
	fs.addInvite(&InviteRow{Code: "abc12345", ServerID: "srv1", CreatedByUserID: "owner1", CreatedAt: time.Now()})

	h := newTestHandler(fs)
	r := inviteReq(t, http.MethodGet, "/invites/abc12345/resolve", "abc12345", "", "")

	w := httptest.NewRecorder()
	h.ResolveInvite(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp["server_name"] != "Test Server" {
		t.Errorf("expected server_name 'Test Server', got %v", resp["server_name"])
	}
}

func TestJoinInvite_OK(t *testing.T) {
	fs := newFakeStore()
	fs.addServer(&ServerRow{ID: "srv1", Name: "Test Server", OwnerUserID: "owner1"})
	fs.addInvite(&InviteRow{Code: "abc12345", ServerID: "srv1", CreatedByUserID: "owner1", CreatedAt: time.Now()})

	h := newTestHandler(fs)
	r := inviteReq(t, http.MethodPost, "/invites/abc12345/join", "abc12345", "user2", "")

	w := httptest.NewRecorder()
	h.JoinInvite(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp["already_member"] != false {
		t.Errorf("expected already_member=false, got %v", resp["already_member"])
	}
	if resp["server_id"] != "srv1" {
		t.Errorf("expected server_id 'srv1', got %v", resp["server_id"])
	}
}

func TestJoinInvite_Idempotent(t *testing.T) {
	fs := newFakeStore()
	fs.addServer(&ServerRow{ID: "srv1", Name: "Test Server", OwnerUserID: "owner1"})
	fs.addInvite(&InviteRow{Code: "abc12345", ServerID: "srv1", CreatedByUserID: "owner1", CreatedAt: time.Now()})

	h := newTestHandler(fs)
	makeReq := func() *http.Request {
		return inviteReq(t, http.MethodPost, "/invites/abc12345/join", "abc12345", "user2", "")
	}

	// First join.
	w1 := httptest.NewRecorder()
	h.JoinInvite(w1, makeReq())
	if w1.Code != http.StatusOK {
		t.Fatalf("first join: expected 200, got %d", w1.Code)
	}

	// Second join (idempotent).
	w2 := httptest.NewRecorder()
	h.JoinInvite(w2, makeReq())
	if w2.Code != http.StatusOK {
		t.Fatalf("second join: expected 200, got %d", w2.Code)
	}
	var resp map[string]any
	if err := json.Unmarshal(w2.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp["already_member"] != true {
		t.Errorf("expected already_member=true on second join, got %v", resp["already_member"])
	}
}

func TestJoinInvite_InvalidCode(t *testing.T) {
	fs := newFakeStore()

	h := newTestHandler(fs)
	r := inviteReq(t, http.MethodPost, "/invites/bogus/join", "bogus", "user1", "")

	w := httptest.NewRecorder()
	h.JoinInvite(w, r)

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", w.Code)
	}
}

func TestJoinInvite_Expired(t *testing.T) {
	fs := newFakeStore()
	fs.addServer(&ServerRow{ID: "srv1", Name: "Test Server", OwnerUserID: "owner1"})
	past := time.Now().Add(-time.Hour)
	fs.addInvite(&InviteRow{Code: "expired1", ServerID: "srv1", CreatedByUserID: "owner1", CreatedAt: time.Now(), ExpiresAt: &past})

	h := newTestHandler(fs)
	r := inviteReq(t, http.MethodPost, "/invites/expired1/join", "expired1", "user1", "")

	w := httptest.NewRecorder()
	h.JoinInvite(w, r)

	if w.Code != http.StatusGone {
		t.Fatalf("expected 410 Gone, got %d: %s", w.Code, w.Body.String())
	}
}

func TestJoinInvite_MaxUsesExhausted(t *testing.T) {
	fs := newFakeStore()
	fs.addServer(&ServerRow{ID: "srv1", Name: "Test Server", OwnerUserID: "owner1"})
	maxUses := 1
	fs.addInvite(&InviteRow{Code: "limited1", ServerID: "srv1", CreatedByUserID: "owner1", CreatedAt: time.Now(), MaxUses: &maxUses, UsesCount: 1})

	h := newTestHandler(fs)
	r := inviteReq(t, http.MethodPost, "/invites/limited1/join", "limited1", "user99", "")

	w := httptest.NewRecorder()
	h.JoinInvite(w, r)

	if w.Code != http.StatusGone {
		t.Fatalf("expected 410 Gone, got %d: %s", w.Code, w.Body.String())
	}
}

// ---- /me/servers and /servers/{id} tests ----

// addMember is a test helper to record a user membership directly in fakeStore.
func (f *fakeStore) addMember(serverID, userID string) {
	if _, ok := f.members[serverID]; !ok {
		f.members[serverID] = make(map[string]struct{})
	}
	f.members[serverID][userID] = struct{}{}
}

func meServersReq(t *testing.T, userID string) *http.Request {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, "/me/servers", nil)
	if userID != "" {
		r.Header.Set("X-User-ID", userID)
	}
	return r
}

func serverDetailReq(t *testing.T, serverID, userID string) *http.Request {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, "/servers/"+serverID, nil)
	r.SetPathValue("id", serverID)
	if userID != "" {
		r.Header.Set("X-User-ID", userID)
	}
	return r
}

func TestListMyServers_Empty(t *testing.T) {
	fs := newFakeStore()

	h := newTestHandler(fs)
	w := httptest.NewRecorder()
	h.ListMyServers(w, meServersReq(t, "user1"))

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	servers, ok := resp["servers"].([]any)
	if !ok {
		t.Fatalf("expected servers array, got %T", resp["servers"])
	}
	if len(servers) != 0 {
		t.Errorf("expected 0 servers, got %d", len(servers))
	}
}

func TestListMyServers_HasServers(t *testing.T) {
	fs := newFakeStore()
	fs.addServer(&ServerRow{ID: "srv1", Name: "Alpha", OwnerUserID: "user1", CreatedAt: time.Now()})
	fs.addServer(&ServerRow{ID: "srv2", Name: "Beta", OwnerUserID: "user1", CreatedAt: time.Now()})
	fs.addMember("srv1", "user1")
	fs.addMember("srv2", "user1")
	fs.addMember("srv2", "user2") // srv2 has 2 members

	h := newTestHandler(fs)
	w := httptest.NewRecorder()
	h.ListMyServers(w, meServersReq(t, "user1"))

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	servers, ok := resp["servers"].([]any)
	if !ok {
		t.Fatalf("expected servers array, got %T", resp["servers"])
	}
	if len(servers) != 2 {
		t.Errorf("expected 2 servers, got %d", len(servers))
	}
	// Verify expected fields are present in each entry.
	for _, item := range servers {
		m, ok := item.(map[string]any)
		if !ok {
			t.Fatal("server entry is not an object")
		}
		for _, field := range []string{"id", "name", "owner_user_id", "created_at", "member_count"} {
			if m[field] == nil {
				t.Errorf("missing field %q in server summary", field)
			}
		}
	}
}

func TestListMyServers_Unauthorized(t *testing.T) {
	fs := newFakeStore()

	h := newTestHandler(fs)
	w := httptest.NewRecorder()
	h.ListMyServers(w, meServersReq(t, "")) // no X-User-ID

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", w.Code)
	}
}

func TestGetServerDetail_MemberOK(t *testing.T) {
	fs := newFakeStore()
	fs.addServer(&ServerRow{ID: "srv1", Name: "My Server", OwnerUserID: "owner1", CreatedAt: time.Now()})
	fs.addMember("srv1", "owner1")

	h := newTestHandler(fs)
	w := httptest.NewRecorder()
	h.GetServerDetail(w, serverDetailReq(t, "srv1", "owner1"))

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp["name"] != "My Server" {
		t.Errorf("expected name 'My Server', got %v", resp["name"])
	}
	if resp["member_count"] == nil {
		t.Error("expected member_count in response")
	}
	if resp["channel_count"] == nil {
		t.Error("expected channel_count in response")
	}
}

func TestGetServerDetail_NonMember404(t *testing.T) {
	fs := newFakeStore()
	fs.addServer(&ServerRow{ID: "srv1", Name: "Private Server", OwnerUserID: "owner1", CreatedAt: time.Now()})
	fs.addMember("srv1", "owner1")

	h := newTestHandler(fs)
	w := httptest.NewRecorder()
	h.GetServerDetail(w, serverDetailReq(t, "srv1", "outsider"))

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", w.Code)
	}
}

func TestGetServerDetail_UnknownServer(t *testing.T) {
	fs := newFakeStore()

	h := newTestHandler(fs)
	w := httptest.NewRecorder()
	h.GetServerDetail(w, serverDetailReq(t, "doesnotexist", "user1"))

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", w.Code)
	}
}

func TestGetServerDetail_Unauthorized(t *testing.T) {
	fs := newFakeStore()

	h := newTestHandler(fs)
	w := httptest.NewRecorder()
	h.GetServerDetail(w, serverDetailReq(t, "srv1", "")) // no X-User-ID

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", w.Code)
	}
}

// ---- /servers/{id}/members tests ----

func membersReq(t *testing.T, serverID, userID string) *http.Request {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, "/servers/"+serverID+"/members", nil)
	r.SetPathValue("id", serverID)
	if userID != "" {
		r.Header.Set("X-User-ID", userID)
	}
	return r
}

func TestListMembers_MemberOK(t *testing.T) {
	fs := newFakeStore()
	fs.addServer(&ServerRow{ID: "srv1", Name: "Alpha", OwnerUserID: "owner1", CreatedAt: time.Now()})
	fs.addUser("owner1", "alice")
	fs.addUser("user2", "bob")
	fs.addMember("srv1", "owner1")
	fs.addMember("srv1", "user2")

	h := newTestHandler(fs)
	w := httptest.NewRecorder()
	h.ListMembers(w, membersReq(t, "srv1", "owner1"))

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	members, ok := resp["members"].([]any)
	if !ok {
		t.Fatalf("expected members array, got %T", resp["members"])
	}
	if len(members) != 2 {
		t.Errorf("expected 2 members, got %d", len(members))
	}
	// Verify fields and that the owner has role = "owner".
	foundOwner := false
	for _, item := range members {
		m := item.(map[string]any)
		for _, field := range []string{"user_id", "username", "joined_at", "role"} {
			if m[field] == nil {
				t.Errorf("missing field %q in member entry", field)
			}
		}
		if m["user_id"] == "owner1" {
			if m["role"] != "owner" {
				t.Errorf("expected owner1 to have role 'owner', got %v", m["role"])
			}
			foundOwner = true
		}
	}
	if !foundOwner {
		t.Error("owner1 not found in member list")
	}
}

func TestListMembers_NonMember404(t *testing.T) {
	fs := newFakeStore()
	fs.addServer(&ServerRow{ID: "srv1", Name: "Alpha", OwnerUserID: "owner1", CreatedAt: time.Now()})
	fs.addMember("srv1", "owner1")

	h := newTestHandler(fs)
	w := httptest.NewRecorder()
	h.ListMembers(w, membersReq(t, "srv1", "outsider"))

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", w.Code)
	}
}

func TestListMembers_UnknownServer404(t *testing.T) {
	fs := newFakeStore()

	h := newTestHandler(fs)
	w := httptest.NewRecorder()
	h.ListMembers(w, membersReq(t, "doesnotexist", "user1"))

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", w.Code)
	}
}

func TestListMembers_Unauthorized(t *testing.T) {
	fs := newFakeStore()

	h := newTestHandler(fs)
	w := httptest.NewRecorder()
	h.ListMembers(w, membersReq(t, "srv1", "")) // no X-User-ID

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", w.Code)
	}
}

// ---- Asset plane tests ----

func uploadInitReq(t *testing.T, userID, body string) *http.Request {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/assets/upload", strings.NewReader(body))
	if userID != "" {
		r.Header.Set("X-User-ID", userID)
	}
	return r
}

func assetResolverReq(t *testing.T, token string) *http.Request {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, "/assets/"+token, nil)
	r.SetPathValue("token", token)
	return r
}

func TestUploadInit_OK(t *testing.T) {
	fs := newFakeStore()
	st := &fakeStorage{putURL: "https://minio.local/bucket/key?sig=abc"}
	h := newTestHandlerWithStorage(fs, st)

	w := httptest.NewRecorder()
	h.UploadInit(w, uploadInitReq(t, "user1",
		`{"filename":"photo.jpg","mime_type":"image/jpeg","size_bytes":4096}`))

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"asset_id", "token", "upload_url", "resolver_url"} {
		if v, ok := resp[field]; !ok || v == "" {
			t.Errorf("expected non-empty field %q in response", field)
		}
	}
	if resp["upload_method"] != "PUT" {
		t.Errorf("expected upload_method=PUT, got %v", resp["upload_method"])
	}
	if resp["upload_url"] != "https://minio.local/bucket/key?sig=abc" {
		t.Errorf("unexpected upload_url: %v", resp["upload_url"])
	}
	token, _ := resp["token"].(string)
	if resolverURL, _ := resp["resolver_url"].(string); resolverURL != "/assets/"+token {
		t.Errorf("resolver_url %q does not match /assets/%s", resolverURL, token)
	}
}

func TestUploadInit_NoUserID(t *testing.T) {
	fs := newFakeStore()
	st := &fakeStorage{putURL: "https://minio.local/bucket/key?sig=abc"}
	h := newTestHandlerWithStorage(fs, st)

	w := httptest.NewRecorder()
	h.UploadInit(w, uploadInitReq(t, "",
		`{"filename":"photo.jpg","mime_type":"image/jpeg","size_bytes":4096}`))

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", w.Code)
	}
}

func TestUploadInit_NoStorage(t *testing.T) {
	fs := newFakeStore()
	h := newTestHandler(fs) // storage = nil

	w := httptest.NewRecorder()
	h.UploadInit(w, uploadInitReq(t, "user1",
		`{"filename":"photo.jpg","mime_type":"image/jpeg","size_bytes":4096}`))

	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", w.Code)
	}
}

func TestUploadInit_SizeZero(t *testing.T) {
	fs := newFakeStore()
	st := &fakeStorage{}
	h := newTestHandlerWithStorage(fs, st)

	w := httptest.NewRecorder()
	h.UploadInit(w, uploadInitReq(t, "user1",
		`{"filename":"photo.jpg","mime_type":"image/jpeg","size_bytes":0}`))

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for size_bytes=0, got %d", w.Code)
	}
}

func TestUploadInit_SizeTooLarge(t *testing.T) {
	fs := newFakeStore()
	st := &fakeStorage{}
	h := newTestHandlerWithStorage(fs, st)

	// 101 MiB > 100 MiB limit (105,906,177 bytes)
	w := httptest.NewRecorder()
	h.UploadInit(w, uploadInitReq(t, "user1",
		`{"filename":"photo.jpg","mime_type":"image/jpeg","size_bytes":105906177}`))

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for oversized upload, got %d", w.Code)
	}
}

func TestAssetResolver_OK(t *testing.T) {
	fs := newFakeStore()
	// Seed an asset with RefCount=1 so GetAssetForResolver succeeds.
	fs.addAsset(&AssetRow{
		ID: "asset1", UploaderID: "user1", StorageKey: "asset1/photo.jpg",
		MimeType: "image/jpeg", SizeBytes: 4096, RefCount: 1, CreatedAt: time.Now(),
	}, "mytoken1")

	st := &fakeStorage{getURL: "https://minio.local/signed?X-Amz-Expires=60"}
	h := newTestHandlerWithStorage(fs, st)

	w := httptest.NewRecorder()
	h.AssetResolver(w, assetResolverReq(t, "mytoken1"))

	if w.Code != http.StatusFound {
		t.Fatalf("expected 302, got %d: %s", w.Code, w.Body.String())
	}
	if loc := w.Header().Get("Location"); loc != "https://minio.local/signed?X-Amz-Expires=60" {
		t.Errorf("unexpected Location header: %q", loc)
	}
	if cc := w.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("expected Cache-Control: no-store, got %q", cc)
	}
}

func TestAssetResolver_UnknownToken(t *testing.T) {
	fs := newFakeStore()
	st := &fakeStorage{getURL: "https://minio.local/signed"}
	h := newTestHandlerWithStorage(fs, st)

	w := httptest.NewRecorder()
	h.AssetResolver(w, assetResolverReq(t, "nosuchtoken"))

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown token, got %d", w.Code)
	}
}

func TestAssetResolver_DeletedAsset(t *testing.T) {
	fs := newFakeStore()
	now := time.Now()
	// Asset with ref_count=0 and deleted_at set — resolver must return 404.
	fs.addAsset(&AssetRow{
		ID: "asset2", UploaderID: "user1", StorageKey: "asset2/photo.jpg",
		MimeType: "image/jpeg", SizeBytes: 4096, RefCount: 0,
		CreatedAt: time.Now(), DeletedAt: &now,
	}, "deletedtoken")

	st := &fakeStorage{getURL: "https://minio.local/signed"}
	h := newTestHandlerWithStorage(fs, st)

	w := httptest.NewRecorder()
	h.AssetResolver(w, assetResolverReq(t, "deletedtoken"))

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for deleted asset, got %d", w.Code)
	}
}

func TestAssetResolver_NoStorage(t *testing.T) {
	fs := newFakeStore()
	h := newTestHandler(fs) // storage = nil

	w := httptest.NewRecorder()
	h.AssetResolver(w, assetResolverReq(t, "anytoken"))

	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", w.Code)
	}
}

// ---- Search tests ----

func makeSearchReq(t *testing.T, h *Handler, uid, serverID, q, limit, before string) *httptest.ResponseRecorder {
	t.Helper()
	path := "/servers/" + serverID + "/search/messages?q=" + q
	if limit != "" {
		path += "&limit=" + limit
	}
	if before != "" {
		path += "&before=" + before
	}
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.SetPathValue("id", serverID)
	if uid != "" {
		r.Header.Set("X-User-ID", uid)
	}
	w := httptest.NewRecorder()
	h.SearchMessages(w, r)
	return w
}

func TestSearchMessages_MemberOK(t *testing.T) {
	fs := newFakeStore()
	fs.addServer(&ServerRow{ID: "s1", Name: "Test"})
	fs.addChannel(&ChannelRow{ID: "c1", ServerID: "s1"})
	now := time.Now()
	fs.addMessage(&MessageRow{ID: "m1", ChannelID: "c1", AuthorUserID: "u1", Content: "hello world foo bar", CreatedAt: now})
	fs.addMessage(&MessageRow{ID: "m2", ChannelID: "c1", AuthorUserID: "u1", Content: "unrelated content", CreatedAt: now.Add(-time.Second)})
	fs.addMessage(&MessageRow{ID: "m3", ChannelID: "c1", AuthorUserID: "u1", Content: "foo baz test", CreatedAt: now.Add(-2 * time.Second)})

	h := newHandler(fs, nil, nil)
	w := makeSearchReq(t, h, "u1", "s1", "foo", "", "")
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var resp struct {
		Results []struct {
			MessageID string `json:"message_id"`
		} `json:"results"`
		NextBefore *string `json:"next_before"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(resp.Results))
	}
	// Sorted newest-first: m1 then m3.
	if resp.Results[0].MessageID != "m1" {
		t.Errorf("expected m1 first, got %s", resp.Results[0].MessageID)
	}
	if resp.Results[1].MessageID != "m3" {
		t.Errorf("expected m3 second, got %s", resp.Results[1].MessageID)
	}
	// Only 2 results; no next page.
	if resp.NextBefore != nil {
		t.Errorf("expected next_before to be null, got %q", *resp.NextBefore)
	}
}

func TestSearchMessages_NonMember404(t *testing.T) {
	fs := newFakeStore()
	fs.addServer(&ServerRow{ID: "s1", Name: "Test"})
	fs.memberOverride = map[string]bool{"s1:alice": false}

	h := newHandler(fs, nil, nil)
	w := makeSearchReq(t, h, "alice", "s1", "hello", "", "")
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", w.Code)
	}
}

func TestSearchMessages_EmptyQ400(t *testing.T) {
	fs := newFakeStore()
	h := newHandler(fs, nil, nil)
	r := httptest.NewRequest(http.MethodGet, "/servers/s1/search/messages?q=", nil)
	r.SetPathValue("id", "s1")
	r.Header.Set("X-User-ID", "u1")
	w := httptest.NewRecorder()
	h.SearchMessages(w, r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestSearchMessages_Unauthorized401(t *testing.T) {
	fs := newFakeStore()
	h := newHandler(fs, nil, nil)
	r := httptest.NewRequest(http.MethodGet, "/servers/s1/search/messages?q=foo", nil)
	r.SetPathValue("id", "s1")
	// No X-User-ID header.
	w := httptest.NewRecorder()
	h.SearchMessages(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", w.Code)
	}
}

func TestSearchMessages_PaginationBefore(t *testing.T) {
	fs := newFakeStore()
	fs.addServer(&ServerRow{ID: "s1", Name: "Test"})
	fs.addChannel(&ChannelRow{ID: "c1", ServerID: "s1"})
	now := time.Now()
	// IDs "m1" < "m2" < "m3" lexicographically; created_at ascending.
	for i, id := range []string{"m1", "m2", "m3"} {
		fs.addMessage(&MessageRow{
			ID: id, ChannelID: "c1", AuthorUserID: "u1",
			Content:   "search_term_x " + id,
			CreatedAt: now.Add(time.Duration(i) * time.Second),
		})
	}

	h := newHandler(fs, nil, nil)

	// Page 1: limit=2.  Sorted newest-first: m3, m2. next_before = "m2".
	w1 := makeSearchReq(t, h, "u1", "s1", "search_term_x", "2", "")
	if w1.Code != http.StatusOK {
		t.Fatalf("page1: expected 200, got %d", w1.Code)
	}
	var page1 struct {
		Results    []struct{ MessageID string `json:"message_id"` } `json:"results"`
		NextBefore *string                                          `json:"next_before"`
	}
	if err := json.NewDecoder(w1.Body).Decode(&page1); err != nil {
		t.Fatal(err)
	}
	if len(page1.Results) != 2 {
		t.Fatalf("page1: expected 2 results, got %d", len(page1.Results))
	}
	if page1.NextBefore == nil {
		t.Fatal("page1: expected next_before to be set")
	}

	// Page 2 with before = last ID from page 1.
	w2 := makeSearchReq(t, h, "u1", "s1", "search_term_x", "2", *page1.NextBefore)
	if w2.Code != http.StatusOK {
		t.Fatalf("page2: expected 200, got %d", w2.Code)
	}
	var page2 struct {
		Results    []struct{ MessageID string `json:"message_id"` } `json:"results"`
		NextBefore *string                                          `json:"next_before"`
	}
	if err := json.NewDecoder(w2.Body).Decode(&page2); err != nil {
		t.Fatal(err)
	}
	if len(page2.Results) != 1 {
		t.Fatalf("page2: expected 1 result, got %d", len(page2.Results))
	}
	if page2.NextBefore != nil {
		t.Errorf("page2: expected next_before null, got %q", *page2.NextBefore)
	}

	// No overlap between pages.
	page1IDs := make(map[string]bool)
	for _, r := range page1.Results {
		page1IDs[r.MessageID] = true
	}
	for _, r := range page2.Results {
		if page1IDs[r.MessageID] {
			t.Errorf("pagination overlap: %s appears in both pages", r.MessageID)
		}
	}
}

func TestSearchMessages_EditedAt(t *testing.T) {
	fs := newFakeStore()
	fs.addServer(&ServerRow{ID: "s1", Name: "Test"})
	fs.addChannel(&ChannelRow{ID: "c1", ServerID: "s1"})
	now := time.Now()
	editedAt := now.Add(time.Minute)
	fs.addMessage(&MessageRow{
		ID: "m1", ChannelID: "c1", AuthorUserID: "u1",
		Content: "edited keyword message", CreatedAt: now, EditedAt: &editedAt,
	})

	h := newHandler(fs, nil, nil)
	w := makeSearchReq(t, h, "u1", "s1", "keyword", "", "")
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var resp struct {
		Results []struct {
			MessageID string  `json:"message_id"`
			EditedAt  *string `json:"edited_at"`
		} `json:"results"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(resp.Results))
	}
	if resp.Results[0].EditedAt == nil {
		t.Error("expected edited_at to be non-null for an edited message")
	}
}

func TestSearchMessages_NoResults(t *testing.T) {
	fs := newFakeStore()
	fs.addServer(&ServerRow{ID: "s1", Name: "Test"})
	fs.addChannel(&ChannelRow{ID: "c1", ServerID: "s1"})
	fs.addMessage(&MessageRow{ID: "m1", ChannelID: "c1", AuthorUserID: "u1", Content: "hello world", CreatedAt: time.Now()})

	h := newHandler(fs, nil, nil)
	w := makeSearchReq(t, h, "u1", "s1", "xyznotfound", "", "")
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var resp struct {
		Results    []json.RawMessage `json:"results"`
		NextBefore *string           `json:"next_before"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Results) != 0 {
		t.Fatalf("expected 0 results, got %d", len(resp.Results))
	}
	if resp.NextBefore != nil {
		t.Errorf("expected next_before null, got %q", *resp.NextBefore)
	}
}
