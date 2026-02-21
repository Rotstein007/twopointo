# Web Client Strategy

## Scope

The first and only client in MVP is a **web desktop-in-browser** application. No native
mobile or desktop clients in MVP. The web client must feel like a desktop app: fast,
keyboard-navigable, responsive to realtime events.

---

## Technology

| Layer | Choice | Rationale |
|---|---|---|
| Framework | React 18 + TypeScript | Stable, large ecosystem, good tooling |
| Build tool | Vite | Fast HMR, ES modules, good production output |
| State management | Zustand | Lightweight, no boilerplate, good DevTools support |
| Styling | CSS Modules + CSS custom properties | No runtime overhead; themeable |
| Emoji font | Noto Emoji (WOFF2, bundled) | Cross-platform consistency |
| E2EE crypto | libsodium WASM (in Web Worker) | Audited, non-blocking |
| Local DM search | wa-sqlite (WASM) in OPFS | Standards-based, persistent |
| Realtime | Native WebSocket | Single connection to Edge |
| HTTP client | fetch + lightweight wrapper | No Axios bloat |
| Routing | React Router v6 | SPA navigation |

---

## Layout

```
┌──────────────────────────────────────────────────────────────────────────┐
│  Left Sidebar      │  Channel List   │  Main Chat Area   │  Right Panel  │
│  (72px fixed)      │  (240px fixed)  │  (flex grow)      │  (240px, opt) │
│                    │                 │                   │               │
│  Server icons      │  Category       │  Message list     │  Member list  │
│  (vertical list)   │  ├── #general   │  (virtual scroll) │  (online/off) │
│                    │  ├── #announce  │                   │               │
│  ──────            │  Category       │  Message input    │  App info     │
│  DMs               │  ├── #gaming    │  (multiline)      │  (optional)   │
│  Settings          │                 │                   │               │
│  (bottom icons)    │  Voice channels │  Typing indicator │               │
│                    │  └── 🔊 general │                   │               │
└──────────────────────────────────────────────────────────────────────────┘
```

### Left Sidebar (72px)
- Server icons (circular avatars), stacked vertically.
- Unread / mention badges on server icons.
- DM icon (envelope) at top.
- Settings / user info at bottom.
- Click server → load channel list.

### Channel List (240px)
- Channel categories (collapsible).
- Text channels: `#channel-name` with unread indicator.
- Voice channels: `🔊 channel-name` with connected member count.
- Direct Messages section: recent DM threads.
- Search bar at top (server search or jump-to).

### Main Chat Area
- Virtual scrolled message list (windowed rendering, only DOM elements in viewport).
- Infinite scroll up: load older messages as user scrolls near top.
- Message groups: consecutive messages from same author grouped (compact style).
- Markdown subset rendering (see below).
- Typing indicator at bottom.
- Message input: multiline textarea; `/` prefix opens slash command picker.

### Right Panel (optional, toggleable)
- Member list: grouped by role, showing online/offline status.
- Thread list (when threads land in v1.0).
- App info / pinned messages.

---

## State Model (Zustand)

```typescript
interface AppState {
  // Identity
  currentUser: User | null;
  sessionToken: string | null;

  // Navigation
  activeServerId: string | null;
  activeChannelId: string | null;
  activeDMThreadId: string | null;

  // Data caches
  servers: Record<string, Server>;
  channels: Record<string, Channel>;         // keyed by channel_id
  messages: Record<string, Message[]>;        // keyed by channel_id, ordered
  members: Record<string, Member[]>;          // keyed by server_id
  roles: Record<string, Role[]>;              // keyed by server_id
  dmThreads: Record<string, DMThread>;
  dmMessages: Record<string, EncryptedMessage[]>;  // keyed by thread_id

  // Realtime
  presenceMap: Record<string, PresenceStatus>;     // user_id → status
  typingMap: Record<string, string[]>;             // channel_id → [user_id]
  websocketStatus: 'connected' | 'reconnecting' | 'offline';

  // Emoji
  serverEmojis: Record<string, ServerEmoji[]>;     // server_id → emojis
}
```

---

## Realtime WebSocket

Single WebSocket connection to Edge per client session.

### Connection lifecycle
```
1. Open WSS connection to Edge: wss://edge.twopointo.app/gateway?v=1
   Authorization: Bearer <jwt> (via query param or initial handshake message)
2. Receive HELLO event → start heartbeat every 30s
3. Receive READY event → initial state (server list, DM list, presence map)
4. Process incoming events → update Zustand store
5. On disconnect: exponential backoff reconnect; show "offline" banner
```

### Optimistic Updates
- Message send: optimistically insert message into local store; confirm on `MESSAGE_CREATE` event.
- On send failure: remove optimistic message; show error inline.

---

## Message Rendering

### Markdown Subset
Supported:
- `**bold**`, `*italic*`, `~~strikethrough~~`
- `` `inline code` ``
- ` ```code block``` ` with syntax highlighting (Prism.js, lazy loaded)
- `> blockquote`
- `[link text](url)` (external links open in new tab with `rel="noopener noreferrer"`)
- `@username`, `@role`, `@everyone`, `#channel` mention highlighting
- `:emoji_name:` custom emoji resolution (see EMOJIS.md)
- Unicode emoji → Noto Emoji rendering

Not supported (no rendering):
- Tables
- Images in markdown syntax (assets are handled via `asset_ids`, not markdown)
- HTML tags (stripped)

### Virtual List (Windowed Scroll)
- Only messages within ±500px of viewport are in the DOM.
- Scroll position maintained across renders (anchored to bottom message).
- Loading more: detected when user scrolls within 200px of the top; fetch older page.
- New message indicator: "New message ↓" button when user is scrolled up and new messages arrive.

---

## E2EE Crypto in Web Worker

All cryptographic operations for E2EE DMs run in a dedicated Web Worker:
- Key generation (identity key, pre-keys)
- Session establishment (X3DH)
- Message encryption / decryption (Double Ratchet)
- Read receipt encryption / decryption

Communication between main thread and worker via `postMessage` / `MessageChannel`.
The main thread never has access to raw key material.

Worker is loaded lazily (only when user opens a DM thread).

---

## Local DM Search (SQLite WASM in OPFS)

Runs in the same Web Worker as E2EE operations (or a separate dedicated worker).
See SEARCH.md for full specification.

---

## Edge-Down Behavior

When the WebSocket disconnects and reconnection fails:

1. `websocketStatus` → `'offline'`
2. Banner shown at top: `"Connection lost – showing cached content. Reconnecting…"`
3. All interactive actions (send message, load older history, join channel) are disabled.
4. The message input is disabled with tooltip: "You're offline."
5. Previously loaded messages remain visible from Zustand in-memory state.
6. Reconnect attempts run in background (exponential backoff, max 60s interval).
7. On reconnect:
   - Fetch missed messages for active channel (since last known message ID).
   - Resume realtime event stream.
   - Hide banner.

**No "read-only mode with degraded functionality" pretense.** The client is honest: it
cannot operate normally without Edge. The only value without connection is reading cached
content from the current session's memory.

---

## Performance Targets

| Metric | Target |
|---|---|
| Time to interactive (fresh load) | < 3s on fast 3G |
| First message render (active channel) | < 500ms after navigation |
| Message send → appear | < 200ms (optimistic) |
| Emoji picker open | < 100ms |
| DM decrypt (single message, Web Worker) | < 10ms |
| Virtual list scroll (60fps) | 0 dropped frames at 1000 messages |

---

## Content Security Policy

```
Content-Security-Policy:
  default-src 'self';
  script-src 'self';
  style-src 'self';
  img-src 'self' /assets/;
  connect-src 'self' wss://edge.twopointo.app https://edge.twopointo.app;
  worker-src 'self' blob:;
  font-src 'self';
  frame-src 'none';
  object-src 'none';
```

No inline scripts or styles. No eval. Web Workers use bundled scripts only.

---

## Progressive Loading

1. **Initial load:** Fetch server list + active server channels → render shell immediately.
2. **Messages:** Fetch latest 50 messages on channel open; load more on scroll.
3. **Member list:** Fetch on right panel open; not loaded by default (reduces initial payload).
4. **Voice/video components:** Lazy imported; not bundled in main chunk.
5. **Emoji picker:** Lazy imported; loaded on first open.
6. **E2EE worker + libsodium WASM:** Loaded when first DM thread opened.
7. **SQLite WASM:** Loaded when first DM search triggered.
