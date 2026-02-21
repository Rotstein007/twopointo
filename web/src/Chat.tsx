import {
  useState,
  useEffect,
  useRef,
  useCallback,
  type ChangeEvent,
  type KeyboardEvent,
  type FormEvent,
  type ReactNode,
} from "react";
import { api, ApiError, isAuthError, BASE, type ServerSummary, type ChannelSummary, type Message, type ServerMember, type SearchResult } from "./api";
import { useWS, type WSEvent } from "./useWS";

// ---- helpers ----

function shortName(name: string): string {
  return name.slice(0, 5).toUpperCase();
}

function fmtTime(iso: string): string {
  return new Date(iso).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
}

// ---- asset rendering ----

// Matches full resolver URLs embedded in message content.
const ASSET_URL_RE = new RegExp(
  `(${BASE.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}/assets/[A-Za-z0-9_-]+)`
);

function AssetEmbed({ url }: { url: string }) {
  const [broken, setBroken] = useState(false);
  return (
    <div className="asset-embed">
      {!broken ? (
        <img
          src={url}
          className="asset-img"
          alt="attachment"
          onError={() => setBroken(true)}
          onClick={() => window.open(url, "_blank", "noreferrer")}
        />
      ) : (
        <a href={url} target="_blank" rel="noreferrer" className="asset-link">
          [attachment — click to open]
        </a>
      )}
      <button
        className="act-btn"
        style={{ marginTop: "3px" }}
        onClick={() => navigator.clipboard.writeText(url).catch(() => {})}
        title="Copy resolver link"
      >
        Copy link
      </button>
    </div>
  );
}

function renderMessageContent(content: string): ReactNode {
  const parts = content.split(ASSET_URL_RE);
  if (parts.length === 1) return content;
  return (
    <>
      {parts.map((part, i) =>
        i % 2 === 1 ? (
          <AssetEmbed key={i} url={part} />
        ) : part ? (
          <span key={i} style={{ whiteSpace: "pre-wrap" }}>{part}</span>
        ) : null
      )}
    </>
  );
}

// ---- Chat root ----

interface ChatProps {
  accessToken: string;
  userId: string;
  onLogout: (msg?: string) => void;
}

export default function Chat({ accessToken, userId, onLogout }: ChatProps) {
  // ---- auth / error helpers ----

  function errMsg(ex: unknown): string {
    if (ex instanceof ApiError) return `${ex.status}: ${ex.message}`;
    return String(ex);
  }

  /**
   * Returns true when ex is an auth failure (401 or 403) and forces logout.
   * Callers skip setting an inline error when this returns true.
   */
  function handleAuthError(ex: unknown): boolean {
    if (isAuthError(ex)) {
      onLogout("Session expired — please log in again.");
      return true;
    }
    return false;
  }

  // ---- server / channel selection ----
  const [servers, setServers] = useState<ServerSummary[]>([]);
  const [selServerId, setSelServerId] = useState<string | null>(null);
  const [channels, setChannels] = useState<ChannelSummary[]>([]);
  const [selChanId, setSelChanId] = useState<string | null>(null);

  // ---- messages ----
  const [messages, setMessages] = useState<Message[]>([]);
  const [hasOlder, setHasOlder] = useState(false);
  const [loadingOlder, setLoadingOlder] = useState(false);

  // ---- editing ----
  const [editingId, setEditingId] = useState<string | null>(null);
  const [editContent, setEditContent] = useState("");

  // ---- composer ----
  const [draft, setDraft] = useState("");
  const lastTypingRef = useRef(0);
  const composerRef = useRef<HTMLTextAreaElement>(null);

  // ---- typing indicators ----
  const [typingUsers, setTypingUsers] = useState<Set<string>>(new Set());
  const typingTimers = useRef<Map<string, ReturnType<typeof setTimeout>>>(new Map());

  // ---- members ----
  const [members, setMembers] = useState<ServerMember[]>([]);
  const [membersErr, setMembersErr] = useState("");

  // ---- presence ----
  const [presenceMap, setPresenceMap] = useState<Map<string, "online" | "offline">>(new Map());

  // ---- loading states ----
  const [serversLoading, setServersLoading] = useState(true);
  const [channelsLoading, setChannelsLoading] = useState(false);
  const [messagesLoading, setMessagesLoading] = useState(false);
  const [membersLoading, setMembersLoading] = useState(false);

  // ---- search ----
  const [searchQuery, setSearchQuery] = useState("");
  const [searchResults, setSearchResults] = useState<SearchResult[] | null>(null);
  const [searchNextBefore, setSearchNextBefore] = useState<string | null>(null);
  const [searchLoading, setSearchLoading] = useState(false);
  const [searchErr, setSearchErr] = useState("");

  // ---- highlight ----
  const [highlightMsgId, setHighlightMsgId] = useState<string | null>(null);

  // ---- new server/channel forms ----
  const [newServerName, setNewServerName] = useState("");
  const [newChanName, setNewChanName] = useState("");

  // ---- upload ----
  const [uploadingAsset, setUploadingAsset] = useState(false);
  const [pendingAsset, setPendingAsset] = useState<{
    assetId: string;
    resolverUrl: string;
    filename: string;
  } | null>(null);
  const fileInputRef = useRef<HTMLInputElement>(null);

  // ---- misc ----
  const [err, setErr] = useState("");
  const bottomRef = useRef<HTMLDivElement>(null);

  // Refs to avoid stale closures in WS callback.
  const selChanRef = useRef<string | null>(null);
  const selServRef = useRef<string | null>(null);
  useEffect(() => { selChanRef.current = selChanId; }, [selChanId]);
  useEffect(() => { selServRef.current = selServerId; }, [selServerId]);

  // ---- WebSocket ----

  const handleWSEvent = useCallback((e: WSEvent) => {
    const curChan = selChanRef.current;

    if (e.t === "MESSAGE_CREATE") {
      const msg = e.d as Message;
      if (msg.channel_id !== curChan) return;
      setMessages((prev) =>
        prev.find((m) => m.id === msg.id) ? prev : [...prev, msg]
      );
      setTimeout(() => bottomRef.current?.scrollIntoView({ behavior: "smooth" }), 30);
    } else if (e.t === "MESSAGE_UPDATE") {
      const msg = e.d as Message;
      if (msg.channel_id !== curChan) return;
      setMessages((prev) => prev.map((m) => (m.id === msg.id ? msg : m)));
    } else if (e.t === "MESSAGE_DELETE") {
      const { id, channel_id } = e.d as { id: string; channel_id: string };
      if (channel_id !== curChan) return;
      setMessages((prev) => prev.filter((m) => m.id !== id));
    } else if (e.t === "TYPING_START") {
      const { channel_id, user_id } = e.d as { channel_id: string; user_id: string };
      if (channel_id !== curChan || user_id === userId) return;
      setTypingUsers((prev) => new Set([...prev, user_id]));
      const existing = typingTimers.current.get(user_id);
      if (existing) clearTimeout(existing);
      const t = setTimeout(() => {
        setTypingUsers((prev) => {
          const next = new Set(prev);
          next.delete(user_id);
          return next;
        });
        typingTimers.current.delete(user_id);
      }, 5000);
      typingTimers.current.set(user_id, t);
    } else if (e.t === "PRESENCE_UPDATE") {
      const { user_id, status } = e.d as { user_id: string; status: "online" | "offline" };
      setPresenceMap((prev) => {
        const next = new Map(prev);
        next.set(user_id, status);
        return next;
      });
    }
  }, [userId]);

  const { subscribe } = useWS(
    accessToken,
    handleWSEvent,
    () => onLogout("Session expired — please log in again."),
  );

  // ---- data loading ----

  useEffect(() => {
    setServersLoading(true);
    api.listServers(accessToken)
      .then((r) => setServers(r.servers))
      .catch((e: unknown) => { if (!handleAuthError(e)) setErr(errMsg(e)); })
      .finally(() => setServersLoading(false));
  }, [accessToken]); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    if (!selServerId) { setChannels([]); setSelChanId(null); return; }
    setChannelsLoading(true);
    api.listChannels(accessToken, selServerId)
      .then((r) => setChannels(r.channels))
      .catch((e: unknown) => { if (!handleAuthError(e)) setErr(errMsg(e)); })
      .finally(() => setChannelsLoading(false));
  }, [selServerId, accessToken]); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    if (!selServerId) {
      setMembers([]); setMembersErr(""); setPresenceMap(new Map());
      setSearchResults(null); setSearchQuery(""); setSearchNextBefore(null); setSearchErr("");
      return;
    }
    setMembersErr("");
    setMembersLoading(true);
    setPresenceMap(new Map());
    api.listMembers(accessToken, selServerId)
      .then((r) => setMembers(r.members))
      .catch((e: unknown) => { if (!handleAuthError(e)) setMembersErr(errMsg(e)); })
      .finally(() => setMembersLoading(false));
  }, [selServerId, accessToken]); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    if (!selChanId || !selServerId) {
      setMessages([]);
      setHasOlder(false);
      for (const t of typingTimers.current.values()) clearTimeout(t);
      typingTimers.current.clear();
      setTypingUsers(new Set());
      return;
    }
    setErr("");
    setMessagesLoading(true);
    api.listMessages(accessToken, selChanId, undefined, 50)
      .then((r) => {
        setMessages(r.messages.slice().reverse());
        setHasOlder(r.messages.length === 50);
        setTimeout(() => bottomRef.current?.scrollIntoView({ behavior: "instant" }), 0);
      })
      .catch((e: unknown) => { if (!handleAuthError(e)) setErr(errMsg(e)); })
      .finally(() => setMessagesLoading(false));
    subscribe(selServerId, [selChanId]);
  }, [selChanId, selServerId, accessToken, subscribe]); // eslint-disable-line react-hooks/exhaustive-deps

  // Auto-focus the composer textarea when a channel is selected.
  useEffect(() => {
    if (selChanId) setTimeout(() => composerRef.current?.focus(), 80);
  }, [selChanId]);

  // ---- search actions ----

  async function doSearch() {
    if (!selServerId || !searchQuery.trim()) return;
    setSearchLoading(true);
    setSearchErr("");
    setSearchResults(null);
    setSearchNextBefore(null);
    try {
      const r = await api.searchMessages(accessToken, selServerId, searchQuery.trim());
      setSearchResults(r.results);
      setSearchNextBefore(r.next_before);
    } catch (ex) {
      if (!handleAuthError(ex)) setSearchErr(errMsg(ex));
    } finally {
      setSearchLoading(false);
    }
  }

  async function loadMoreSearch() {
    if (!selServerId || !searchNextBefore || searchLoading) return;
    setSearchLoading(true);
    try {
      const r = await api.searchMessages(accessToken, selServerId, searchQuery.trim(), 20, searchNextBefore);
      setSearchResults((prev) => [...(prev ?? []), ...r.results]);
      setSearchNextBefore(r.next_before);
    } catch (ex) {
      if (!handleAuthError(ex)) setSearchErr(errMsg(ex));
    } finally {
      setSearchLoading(false);
    }
  }

  function clearSearch() {
    setSearchQuery("");
    setSearchResults(null);
    setSearchNextBefore(null);
    setSearchErr("");
    setHighlightMsgId(null);
  }

  function handleResultClick(res: SearchResult) {
    if (res.channel_id !== selChanId) setSelChanId(res.channel_id);
    setHighlightMsgId(res.message_id);
    setTimeout(() => {
      const el = document.getElementById(`msg-${res.message_id}`);
      if (el) el.scrollIntoView({ behavior: "smooth", block: "center" });
      setTimeout(() => setHighlightMsgId(null), 2000);
    }, 150);
  }

  // ---- actions ----

  async function loadOlder() {
    if (!selChanId || !hasOlder || loadingOlder) return;
    const oldestId = messages[0]?.id;
    if (!oldestId) return;
    setLoadingOlder(true);
    try {
      const r = await api.listMessages(accessToken, selChanId, oldestId, 50);
      setMessages((prev) => [...r.messages.slice().reverse(), ...prev]);
      setHasOlder(r.messages.length === 50);
    } catch (e: unknown) {
      if (!handleAuthError(e)) setErr(errMsg(e));
    } finally {
      setLoadingOlder(false);
    }
  }

  async function handleFileChange(e: ChangeEvent<HTMLInputElement>) {
    const file = e.target.files?.[0];
    e.target.value = "";
    if (!file || !selChanId) return;
    setUploadingAsset(true);
    setErr("");
    try {
      const init = await api.uploadInit(
        accessToken,
        file.name,
        file.type || "application/octet-stream",
        file.size,
      );
      const putHeaders: Record<string, string> = {
        "Content-Type": file.type || "application/octet-stream",
        ...init.upload_headers,
      };
      const putRes = await fetch(init.upload_url, {
        method: "PUT",
        headers: putHeaders,
        body: file,
      });
      if (!putRes.ok) throw new Error(`Storage upload failed (HTTP ${putRes.status})`);
      setPendingAsset({
        assetId: init.asset_id,
        resolverUrl: init.resolver_url,
        filename: file.name,
      });
    } catch (ex: unknown) {
      if (!handleAuthError(ex)) setErr(errMsg(ex));
    } finally {
      setUploadingAsset(false);
    }
  }

  async function sendMessage() {
    if (!selChanId) return;
    const assetToSend = pendingAsset;
    const origDraft = draft.trim();
    let content = origDraft;
    if (!content && !assetToSend) return;

    if (assetToSend) {
      const fullUrl = `${BASE}${assetToSend.resolverUrl}`;
      content = content ? `${content}\n${fullUrl}` : fullUrl;
    }

    setDraft("");
    setPendingAsset(null);
    try {
      const msg = await api.createMessage(
        accessToken,
        selChanId,
        content,
        assetToSend ? [assetToSend.assetId] : undefined,
      );
      setMessages((prev) =>
        prev.find((m) => m.id === msg.id) ? prev : [...prev, msg]
      );
      setTimeout(() => bottomRef.current?.scrollIntoView({ behavior: "smooth" }), 30);
    } catch (ex: unknown) {
      if (!handleAuthError(ex)) setErr(errMsg(ex));
      setDraft(origDraft);
      if (assetToSend) setPendingAsset(assetToSend);
    }
  }

  async function deleteMessage(id: string) {
    if (!confirm("Delete this message?")) return;
    try {
      await api.deleteMessage(accessToken, id);
      setMessages((prev) => prev.filter((m) => m.id !== id));
    } catch (e: unknown) {
      if (!handleAuthError(e)) setErr(errMsg(e));
    }
  }

  function startEdit(msg: Message) {
    setEditingId(msg.id);
    setEditContent(msg.content);
  }

  async function saveEdit(id: string) {
    if (!editContent.trim()) return;
    try {
      const updated = await api.editMessage(accessToken, id, editContent.trim());
      setMessages((prev) => prev.map((m) => (m.id === updated.id ? updated : m)));
      setEditingId(null);
    } catch (e: unknown) {
      if (!handleAuthError(e)) setErr(errMsg(e));
    }
  }

  function onComposerKey(e: KeyboardEvent<HTMLTextAreaElement>) {
    if (e.key === "Enter" && !e.shiftKey) {
      e.preventDefault();
      void sendMessage();
      return;
    }
    if (selChanId) {
      const now = Date.now();
      if (now - lastTypingRef.current > 3000) {
        lastTypingRef.current = now;
        api.startTyping(accessToken, selChanId).catch(() => {});
      }
    }
  }

  async function createServer(e: FormEvent) {
    e.preventDefault();
    if (!newServerName.trim()) return;
    try {
      const s = await api.createServer(accessToken, newServerName.trim());
      setServers((prev) => [...prev, s]);
      setNewServerName("");
    } catch (ex: unknown) {
      if (!handleAuthError(ex)) setErr(errMsg(ex));
    }
  }

  async function createChannel(e: FormEvent) {
    e.preventDefault();
    if (!selServerId || !newChanName.trim()) return;
    try {
      await fetch(
        `http://localhost:60420/api/servers/${selServerId}/channels`,
        {
          method: "POST",
          headers: { "Content-Type": "application/json", Authorization: `Bearer ${accessToken}` },
          body: JSON.stringify({ name: newChanName.trim() }),
        }
      );
      setNewChanName("");
      const r = await api.listChannels(accessToken, selServerId);
      setChannels(r.channels);
    } catch (ex: unknown) {
      if (!handleAuthError(ex)) setErr(errMsg(ex));
    }
  }

  // ---- render ----

  const selServer = servers.find((s) => s.id === selServerId);
  const selChan   = channels.find((c) => c.id === selChanId);
  const charCount = draft.length;

  return (
    <div className="chat-layout">
      {/* ── Left: server icons ── */}
      <div className="srv-bar">
        {serversLoading && (
          <div className="loading-text" style={{ fontSize: "9px", textAlign: "center", padding: "4px 0" }}>…</div>
        )}
        {servers.map((s) => (
          <button
            key={s.id}
            className={`srv-icon${selServerId === s.id ? " active" : ""}`}
            title={s.name}
            onClick={() => { setSelServerId(s.id); setSelChanId(null); }}
          >
            {shortName(s.name)}
          </button>
        ))}
        <form onSubmit={createServer} className="srv-add-form" title="Create server">
          <input
            className="srv-add-input"
            placeholder="name"
            value={newServerName}
            onChange={(e) => setNewServerName(e.target.value)}
            maxLength={50}
          />
          <button className="srv-add-btn" type="submit">+srv</button>
        </form>
        <button
          className="srv-icon logout"
          title="Logout"
          onClick={() => onLogout()}
          style={{ marginTop: "auto" }}
        >
          ⏻
        </button>
      </div>

      {/* ── Middle: channel list ── */}
      <div className="ch-bar">
        {selServer ? (
          <>
            <h3>{selServer.name}</h3>
            {channelsLoading ? (
              <div className="loading-text">Loading…</div>
            ) : channels.length === 0 ? (
              <div className="empty-state">
                <strong>No channels yet</strong>
                <p>Create one below.</p>
              </div>
            ) : (
              channels.map((c) => (
                <button
                  key={c.id}
                  className={`ch-btn${selChanId === c.id ? " active" : ""}`}
                  onClick={() => setSelChanId(c.id)}
                >
                  # {c.name}
                </button>
              ))
            )}
            <form className="ch-new-form" onSubmit={createChannel}>
              <input
                placeholder="+ channel"
                value={newChanName}
                onChange={(e) => setNewChanName(e.target.value)}
                maxLength={50}
              />
              <button type="submit">Add</button>
            </form>
          </>
        ) : (
          <div className="empty-state">
            <strong>No server</strong>
            <p>Select or create one.</p>
          </div>
        )}
      </div>

      {/* ── Right: message pane ── */}
      <div className="msg-area">
        <div className="msg-header">
          <span className="msg-header-title">
            {selChan
              ? `# ${selChan.name}`
              : selServer
              ? "— select a channel"
              : "twopointo"}
          </span>
          {selServerId && (
            <form
              className="search-form"
              onSubmit={(e) => { e.preventDefault(); void doSearch(); }}
            >
              <input
                className="search-input"
                placeholder="Search messages…"
                value={searchQuery}
                onChange={(e) => setSearchQuery(e.target.value)}
                onKeyDown={(e) => { if (e.key === "Escape") clearSearch(); }}
                maxLength={100}
              />
              <button
                type="submit"
                className="search-btn"
                disabled={searchLoading || !searchQuery.trim()}
              >
                {searchLoading ? "…" : "Search"}
              </button>
              {searchResults !== null && (
                <button type="button" className="search-clear-btn" onClick={clearSearch}>✕</button>
              )}
            </form>
          )}
        </div>

        {/* Global error banner — dismissible */}
        {err && (
          <div className="error" style={{ borderRadius: 0, border: "none", borderBottom: "1px solid rgba(180,50,50,.3)", margin: 0, flexShrink: 0 }}>
            {err}
            <button
              onClick={() => setErr("")}
              style={{ float: "right", background: "none", border: "none", color: "inherit", cursor: "pointer", padding: "0 2px", font: "inherit" }}
            >✕</button>
          </div>
        )}

        {/* ── Search results panel ── */}
        {searchResults !== null && (
          <div className="search-panel">
            <div className="search-panel-hdr">
              {searchErr
                ? <span style={{ color: "#ff7070" }}>{searchErr}</span>
                : searchResults.length === 0
                  ? "No results"
                  : `${searchResults.length} result${searchResults.length !== 1 ? "s" : ""} — click to navigate`}
            </div>
            <div className="search-results">
              {searchResults.map((res) => {
                const ch = channels.find((c) => c.id === res.channel_id);
                return (
                  <div
                    key={res.message_id}
                    className="search-result-item"
                    onClick={() => handleResultClick(res)}
                  >
                    <div className="search-result-meta">
                      <span style={{ color: "var(--accent-text)" }}>#{ch?.name ?? res.channel_id.slice(0, 8)}</span>
                      {" · "}
                      <span>{res.author_user_id.slice(0, 8)}</span>
                      {" · "}
                      <span>{new Date(res.created_at).toLocaleString([], { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" })}</span>
                      {res.edited_at && <span> (edited)</span>}
                    </div>
                    <div className="search-snippet">{res.snippet}</div>
                  </div>
                );
              })}
              {searchNextBefore !== null && (
                <button
                  className="load-older-btn"
                  onClick={() => void loadMoreSearch()}
                  disabled={searchLoading}
                >
                  {searchLoading ? "loading…" : "Load more results"}
                </button>
              )}
            </div>
          </div>
        )}

        <div className="msg-list">
          {selChanId && hasOlder && (
            <button
              className="load-older-btn"
              onClick={() => void loadOlder()}
              disabled={loadingOlder}
            >
              {loadingOlder ? "loading…" : "↑ Load older messages"}
            </button>
          )}

          {messagesLoading ? (
            <div className="loading-text" style={{ margin: "auto", textAlign: "center", padding: "2rem" }}>
              Loading messages…
            </div>
          ) : selChanId && messages.length === 0 ? (
            <div className="empty-state" style={{ margin: "auto" }}>
              <strong>No messages yet</strong>
              <p>Be the first to say something.</p>
            </div>
          ) : (
            messages.map((msg) => {
              const isOwn    = msg.author_user_id === userId;
              const isEditing = editingId === msg.id;
              return (
                <div key={msg.id} id={`msg-${msg.id}`} className={`msg-item${highlightMsgId === msg.id ? " highlighted" : ""}`}>
                  <div className="msg-meta">
                    <span
                      className="msg-meta-author"
                      style={{ color: isOwn ? "var(--accent-text)" : "var(--text-muted)" }}
                    >
                      {isOwn ? "you" : msg.author_user_id.slice(0, 8)}
                    </span>
                    <span className="msg-meta-time">{fmtTime(msg.created_at)}</span>
                  </div>
                  {isEditing ? (
                    <div className="edit-form">
                      <input
                        value={editContent}
                        onChange={(e) => setEditContent(e.target.value)}
                        onKeyDown={(e) => {
                          if (e.key === "Enter") void saveEdit(msg.id);
                          if (e.key === "Escape") setEditingId(null);
                        }}
                        maxLength={2000}
                        autoFocus
                      />
                      <button onClick={() => void saveEdit(msg.id)}>Save</button>
                      <button className="cancel" onClick={() => setEditingId(null)}>✕</button>
                    </div>
                  ) : (
                    <>
                      <div className="msg-content">
                        {renderMessageContent(msg.content)}
                        {msg.edited_at && (
                          <span className="msg-edited"> (edited)</span>
                        )}
                      </div>
                      {isOwn && (
                        <div className="msg-actions">
                          <button className="act-btn" onClick={() => startEdit(msg)}>edit</button>
                          <button className="act-btn danger" onClick={() => void deleteMessage(msg.id)}>del</button>
                        </div>
                      )}
                    </>
                  )}
                </div>
              );
            })
          )}
          <div ref={bottomRef} />
        </div>

        {selChanId && (
          <div className="composer-area">
            <div className="typing-bar">
              {typingUsers.size > 0 &&
                `${[...typingUsers].map((u) => u.slice(0, 8)).join(", ")} ${typingUsers.size === 1 ? "is" : "are"} typing…`}
            </div>
            {pendingAsset && (
              <div className="pending-asset">
                📎 <span title={pendingAsset.filename}>{pendingAsset.filename}</span>
                <button
                  className="act-btn"
                  onClick={() => setPendingAsset(null)}
                  title="Remove attachment"
                >
                  ✕
                </button>
              </div>
            )}
            <div className="composer-row">
              <input
                ref={fileInputRef}
                type="file"
                style={{ display: "none" }}
                onChange={handleFileChange}
              />
              <button
                type="button"
                className="upload-btn"
                title="Attach file"
                disabled={uploadingAsset}
                onClick={() => fileInputRef.current?.click()}
              >
                {uploadingAsset ? "…" : "📎"}
              </button>
              <textarea
                ref={composerRef}
                placeholder={`Message #${selChan?.name ?? ""}  (Enter to send, Shift+Enter for newline)`}
                value={draft}
                onChange={(e) => setDraft(e.target.value.slice(0, 2000))}
                onKeyDown={onComposerKey}
              />
              <button
                className="send-btn"
                onClick={() => void sendMessage()}
                disabled={!draft.trim() && !pendingAsset}
              >
                Send
              </button>
            </div>
            <div className={`char-counter${charCount > 1950 ? " at-limit" : charCount > 1800 ? " near-limit" : ""}`}>
              {charCount}/2000
            </div>
          </div>
        )}
      </div>

      {/* ── Far-right: member list ── */}
      {selServerId && (
        <div className="member-bar">
          <h3>Members</h3>
          {membersLoading ? (
            <div className="loading-text">Loading…</div>
          ) : membersErr ? (
            <div className="error" style={{ fontSize: "11px", margin: "4px 8px" }}>{membersErr}</div>
          ) : members.length === 0 ? (
            <div className="loading-text">No members</div>
          ) : (
            <>
              {members.filter((m) => m.role === "owner").map((m) => (
                <div key={m.user_id} className="member-item owner">
                  <span className={`presence-dot${presenceMap.get(m.user_id) === "online" ? " online" : ""}`} />
                  <span className="member-badge">👑</span>
                  <span className="member-name" title={m.user_id}>{m.username}</span>
                </div>
              ))}
              {members.filter((m) => m.role !== "owner").map((m) => (
                <div key={m.user_id} className="member-item">
                  <span className={`presence-dot${presenceMap.get(m.user_id) === "online" ? " online" : ""}`} />
                  <span className="member-name" title={m.user_id}>{m.username}</span>
                </div>
              ))}
            </>
          )}
        </div>
      )}
    </div>
  );
}
