# Emojis

## Unicode Emojis

### Rendering
- Unicode emojis are rendered using the **Noto Emoji** font, bundled with the web client.
- The OS system emoji font is **not used**. This ensures consistent cross-platform appearance
  (Windows, macOS, Linux, mobile web all show identical emoji glyphs).
- Font format: WOFF2, loaded via `@font-face` with `unicode-range` restricted to emoji code points.

```css
@font-face {
  font-family: 'NotoEmoji';
  src: url('/fonts/NotoEmoji-Regular.woff2') format('woff2');
  unicode-range: U+1F000-1FFFF, U+2600-27BF, U+2300-23FF, U+FE0F, U+200D;
}
```

- Emoji code points in message text are wrapped in `<span class="emoji">` and rendered with
  the `NotoEmoji` font family.
- Emoji version: Noto Emoji tracks Unicode Emoji 15.x; updated with client releases.

### Input
- Emoji picker UI (bottom-right of message input): searchable, organized by category.
- Keyboard shortcut: `:` triggers inline autocomplete for emoji by name (e.g., `:smile:` → 😄).

---

## Custom Server Emojis

### Overview
- Each server can have its own set of custom emojis.
- Custom emojis are uploaded as image assets (`image/png`, `image/gif`, `image/webp`).
- Custom emojis are referenced in messages using `:emoji_name:` syntax.
- They are resolved client-side using the server's emoji list.

### Data Model
```sql
CREATE TABLE server_emojis (
  id           TEXT PRIMARY KEY,           -- ULID
  server_id    TEXT NOT NULL REFERENCES servers(id),
  name         TEXT NOT NULL,              -- alphanumeric + underscores, max 32 chars
  asset_id     TEXT NOT NULL REFERENCES assets(id),
  uploader_id  TEXT NOT NULL REFERENCES users(id),
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  deleted_at   TIMESTAMPTZ,
  UNIQUE (server_id, name)                 -- names unique per server
);
```

### Asset Handling
- Custom emojis are stored as regular assets with a `MessageAssetRef`-equivalent binding.
- `ref_count` on the underlying asset is incremented when the emoji is created and decremented
  when the emoji is deleted.
- Emoji assets use the standard resolver: `GET /assets/:token` → 302 to presigned URL.
- Recommended emoji size: 128×128 px. Maximum file size: 256 KB.
- Animated emojis (GIF, APNG): supported; play on hover by default; always-animate setting available.

### Permissions
- **Upload / create custom emoji:** requires `MANAGE_EMOJIS_AND_STICKERS` permission bit (bit 30 in permissions.json).
- **Delete any emoji:** requires `MANAGE_EMOJIS_AND_STICKERS`.
- **Use custom emojis from other servers:** requires `USE_EXTERNAL_EMOJIS` permission bit (bit 18).
- All members can use custom emojis within the server they are in by default.

### API

#### GET /servers/:id/emojis
List all custom emojis for a server.
```json
{
  "emojis": [
    {
      "id": "emo_01HXZ...",
      "name": "pogchamp",
      "url": "/assets/tkn_01HXZ...",
      "animated": false,
      "uploader_id": "usr_01HXZ...",
      "created_at": "2026-02-19T10:00:00Z"
    }
  ]
}
```

#### POST /servers/:id/emojis
Upload a new custom emoji. Requires `MANAGE_EMOJIS_AND_STICKERS`.
```json
// Request (multipart/form-data OR asset_id of pre-uploaded asset)
{
  "name": "pogchamp",
  "asset_id": "ast_01HXZ..."
}

// Response 201
{
  "id": "emo_01HXZ...",
  "name": "pogchamp",
  "url": "/assets/tkn_01HXZ...",
  "animated": false
}
```

#### PATCH /servers/:id/emojis/:emoji_id
Rename an emoji. Requires `MANAGE_EMOJIS_AND_STICKERS`.
```json
// Request
{ "name": "poggers" }
// Response 200
```

#### DELETE /servers/:id/emojis/:emoji_id
Delete a custom emoji. Requires `MANAGE_EMOJIS_AND_STICKERS`.
- On deletion: emoji record soft-deleted, asset ref_count decremented.
- If asset ref_count reaches 0: asset hard-deleted (see MEDIA_AND_STORAGE.md).
```
// Response 204
```

---

## Message Rendering

### Syntax
- Unicode emojis: rendered inline as Noto glyphs.
- Custom emojis: `:emoji_name:` in message content.
- Cross-server emojis (external): `:server_id:emoji_name:` syntax (future, not MVP).

### Resolution
1. Client fetches server emoji list on server join (cached, updated via `EMOJI_UPDATE` WS event).
2. During message render, `:emoji_name:` tokens are looked up in the local emoji cache.
3. If found: replaced with `<img src="/assets/:token" class="custom-emoji" alt=":emoji_name:">`.
4. If not found: rendered as literal `:emoji_name:` text (emoji was deleted or user has no access).

### Realtime Updates
- `EMOJI_CREATE` event: new emoji added → update local cache.
- `EMOJI_UPDATE` event: emoji renamed → update local cache.
- `EMOJI_DELETE` event: emoji removed → remove from cache, re-render affected messages to literal text.

---

## Emoji Picker

The emoji picker is a floating panel with:
1. **Unicode emoji** tab: organized by standard categories (Smileys, People, Nature, Food, etc.); search by name.
2. **Server emoji** tab (if in a server): lists all custom emojis for the current server; search by name.
3. **Recent** section: last 20 used emojis, persistent in localStorage.

Emoji picker search uses trigram matching on emoji names (client-side, no server call).
