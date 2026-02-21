# Search

## Two Search Domains

| Domain | Where | Why |
|---|---|---|
| Server chat messages | Server-side full-text index | Messages are plaintext; server can index |
| E2EE DM messages | Client-side only | Server never has plaintext; cannot index |

---

## Server Chat Search

### Technology
- **PostgreSQL FTS (tsvector / tsquery)** for MVP.
- **Meilisearch** as an optional upgrade for large servers (configurable via env flag).
- Both approaches use cursor-based pagination.

### Index Strategy
```sql
-- Add FTS column to messages table
ALTER TABLE messages ADD COLUMN fts_vector tsvector
  GENERATED ALWAYS AS (to_tsvector('simple', COALESCE(content, ''))) STORED;

CREATE INDEX messages_fts_idx ON messages USING GIN (fts_vector);
```

Messages are indexed on insert/update. Deleted messages are removed from the index
(hard-deleted rows disappear; soft-deleted rows have content replaced with empty string).

### Search Endpoint
```
GET /channels/:id/messages/search?q=hello+world&before=msg_01HXZ...&limit=25
```

Server-side query:
```sql
SELECT id, channel_id, author_id, content, created_at,
       ts_headline('simple', content, query) AS headline
FROM messages, to_tsquery('simple', $1) AS query
WHERE channel_id = $2
  AND deleted_at IS NULL
  AND fts_vector @@ query
  AND ($3 IS NULL OR id < $3)    -- cursor
ORDER BY created_at DESC
LIMIT $4;
```

Response:
```json
{
  "results": [
    {
      "id": "msg_01HXZ...",
      "content": "Hello world, how are you?",
      "headline": "Hello <b>world</b>, how are you?",
      "author": { "user_id": "usr_01HXZ...", "username": "alice" },
      "created_at": "2026-02-19T12:00:00Z"
    }
  ],
  "next_cursor": "msg_00HXZ..."
}
```

`next_cursor` is the `id` of the last result (used as `before` in the next page request).
If fewer results than `limit` are returned, there is no next page.

### Permissions
Search results are filtered server-side: only messages in channels the user has
`VIEW_CHANNEL` + `READ_MESSAGE_HISTORY` permissions for are returned.

### Indexing Backfill
On first install, a background worker indexes all existing messages in batches.
Index is eventually consistent; new messages are indexed within 1 second of creation.

---

## DM Search (Client-Side)

E2EE DMs cannot be searched server-side. The client maintains a local full-text search
index for each DM thread.

### Technology
- **SQLite FTS5** via **wa-sqlite** (WebAssembly SQLite) running in a Web Worker.
- Storage: **OPFS** (Origin Private File System) — browser-native, persistent, fast.
- One SQLite database file per DM thread, stored at:
  `opfs://twopointo/dm-index/<thread_id>.db`
- Database encrypted with a key derived from: `HKDF(thread_sender_key, "dm-search-index")`

### FTS5 Schema
```sql
CREATE VIRTUAL TABLE IF NOT EXISTS fts USING fts5(
  message_id UNINDEXED,
  sender_id UNINDEXED,
  created_at UNINDEXED,
  content,
  tokenize = 'unicode61'
);
```

### Incremental Sync

Client tracks `last_synced_message_id` per thread in a metadata table in the same SQLite file.

On session start (or thread open):
```
1. Read last_synced_message_id from local metadata.
2. Fetch messages newer than last_synced_message_id from server (paginated, latest-first).
3. For each batch: decrypt in Web Worker → insert into FTS table.
4. Update last_synced_message_id to the newest processed message ID.
```

This is non-blocking: the Web Worker runs in the background; the user can read the DM
while indexing proceeds.

### "Load Entire Chat" (Full Rebuild)

Triggered by user in thread settings ("Rebuild search index").

```
1. Show progress UI: "Downloading and indexing messages…"
2. DELETE FROM fts;  -- clear existing index
3. Fetch all message pages in ascending order (?before= cursor walking backward).
4. For each page: decrypt batch in Web Worker → INSERT into FTS.
5. Update last_synced_message_id to the newest message ID.
6. Show: "Search index complete — N messages indexed."
```

This can take minutes for large threads. The Web Worker runs it as a background task;
the main thread remains responsive.

### Search Query
```sql
-- Web Worker
SELECT message_id, sender_id, created_at,
       snippet(fts, 3, '<b>', '</b>', '…', 15) AS snippet
FROM fts
WHERE fts MATCH ?
ORDER BY created_at DESC
LIMIT 25;
```

Results returned to main thread as `{ message_id, snippet }`. Full message objects are
loaded from the in-memory DM thread cache or fetched from the server (ciphertext → decrypt).

### DM Search Limitations
- Index only contains messages that have been decrypted by this device.
- New device: no index until "Load Entire Chat" is run.
- Deleted messages: removed from FTS on next sync (client re-fetches and detects deletion).
- The server cannot enforce DM search access; this is purely client-side.

---

## Failure Modes

### Server-Side FTS Index Corruption
- Background worker re-indexes the affected channel on startup.
- Partial results returned during re-indexing; no error shown to user.

### Client-Side OPFS Unavailable
- OPFS not supported (old browser): DM search unavailable; UI shows "Search not available in this browser."
- OPFS full (disk quota): "Load Entire Chat" fails gracefully; incremental sync continues for new messages.

### DM Decryption Failure During Indexing
- Individual message decryption errors are skipped and logged locally.
- Worker continues with remaining messages; failed messages not added to index.
