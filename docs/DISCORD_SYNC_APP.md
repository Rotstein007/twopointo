# Discord Sync App

## Purpose

The Discord Sync App is a first-party bridge that allows communities to migrate from Discord
to twopointo gradually, with bidirectional message sync during the transition period.

It runs as an **operator-deployed Docker container** on the server admin's own hardware.
It is not twopointo-managed infrastructure.

---

## MVP Scope (Fixed)

| Feature | Included | Notes |
|---|---|---|
| Bidirectional text message sync | Yes | Discord ↔ twopointo |
| Standard Unicode emojis | Yes | Noto rendering on twopointo side |
| File attachments | **No** | Explicit MVP cut (Discord API risk + complexity) |
| Thread sync | **No** | Explicit MVP cut |
| Slash commands / interactions | **No** | Explicit MVP cut |
| Reactions | **No** | Future |
| Embeds / link previews | **No** | Future |
| Voice sync | **No** | Not feasible (different protocols) |
| User avatars / profiles | **No** | Future |

---

## Architecture

```
┌──────────────────────────────────────────────────────────────────┐
│               OPERATOR HARDWARE                                  │
│                                                                  │
│   ┌──────────────────────────────────────────────────────────┐   │
│   │  Discord Sync Bridge (Docker container)                  │   │
│   │                                                          │   │
│   │  ┌──────────────────┐   ┌───────────────────────────┐   │   │
│   │  │  Discord Client   │   │  twopointo Client          │   │   │
│   │  │  (discord.py or  │   │  (twopointo REST + WS API) │   │   │
│   │  │   discord.js)    │   │                             │   │   │
│   │  └────────┬─────────┘   └─────────────┬──────────────┘   │   │
│   │           │                           │                   │   │
│   │   ┌───────▼───────────────────────────▼──────────────┐   │   │
│   │   │              Bridge Core                         │   │   │
│   │   │  - Channel mapping (Discord ↔ twopointo)         │   │   │
│   │   │  - Message correlation (ID tracking)             │   │   │
│   │   │  - Deduplication guard                           │   │   │
│   │   │  - Backoff / retry logic                         │   │   │
│   │   │  - Dead-letter log                               │   │   │
│   │   └──────────────────────────────────────────────────┘   │   │
│   │                                                          │   │
│   │   ┌──────────────────────────────────────────────────┐   │   │
│   │   │  SQLite DB (local)                               │   │   │
│   │   │  - ChannelMapping                                │   │   │
│   │   │  - MessageCorrelation                            │   │   │
│   │   │  - RetryQueue / DeadLetterLog                    │   │   │
│   │   └──────────────────────────────────────────────────┘   │   │
│   └──────────────────────────────────────────────────────────┘   │
└──────────────────────────────────────────────────────────────────┘
       │                                     │
       ▼                                     ▼
  Discord API                        twopointo Edge
  (Discord.com)                      (twopointo API)
```

---

## Channel Mapping

Configured via a YAML file (`channel-map.yaml`):

```yaml
server_mapping:
  discord_guild_id: "123456789"
  twopointo_server_id: "srv_01HXZ..."

channels:
  - discord_channel_id: "987654321"
    twopointo_channel_id: "chn_01HXZ..."
    label: "general"

  - discord_channel_id: "111222333"
    twopointo_channel_id: "chn_02HXZ..."
    label: "announcements"
    sync_direction: "discord_to_twopointo"  # optional: one-way sync
```

`sync_direction` options:
- `bidirectional` (default)
- `discord_to_twopointo` (Discord → twopointo only)
- `twopointo_to_discord` (twopointo → Discord only)

---

## Data Models (SQLite, local to bridge)

```sql
CREATE TABLE channel_mappings (
  id                    TEXT PRIMARY KEY,
  discord_channel_id    TEXT NOT NULL UNIQUE,
  twopointo_channel_id  TEXT NOT NULL UNIQUE,
  sync_direction        TEXT NOT NULL DEFAULT 'bidirectional',
  active                BOOL NOT NULL DEFAULT TRUE
);

CREATE TABLE message_correlations (
  id                    TEXT PRIMARY KEY,
  discord_message_id    TEXT,
  twopointo_message_id  TEXT,
  channel_mapping_id    TEXT NOT NULL REFERENCES channel_mappings(id),
  direction             TEXT NOT NULL CHECK (direction IN ('d2t', 't2d')),
  synced_at             TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (discord_message_id),
  UNIQUE (twopointo_message_id)
);

CREATE TABLE retry_queue (
  id            TEXT PRIMARY KEY,
  payload       TEXT NOT NULL,         -- JSON serialized message
  direction     TEXT NOT NULL,
  attempts      INT NOT NULL DEFAULT 0,
  next_retry_at TIMESTAMPTZ NOT NULL,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE dead_letter_log (
  id            TEXT PRIMARY KEY,
  payload       TEXT NOT NULL,
  direction     TEXT NOT NULL,
  error         TEXT NOT NULL,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

---

## Message Flow

### Discord → twopointo
```
1. Discord fires MESSAGE_CREATE event (via Gateway, MESSAGE_CONTENT intent).
2. Bridge checks:
   a. Is channel mapped? (lookup ChannelMapping by discord_channel_id)
   b. Is this message authored by the bridge bot? → SKIP (prevent echo loop)
   c. Is discord_message_id already in MessageCorrelation? → SKIP (dedup)
3. Format message:
   - content: Discord username + ": " + message text
   - Convert :discord_emoji: to Unicode equivalent (where mapping exists)
4. POST /channels/:twopointo_channel_id/messages via twopointo API
5. Store MessageCorrelation { discord_message_id, twopointo_message_id, direction: "d2t" }
```

### twopointo → Discord
```
1. twopointo fires MESSAGE_CREATE realtime event (via WS).
2. Bridge checks:
   a. Is channel mapped? (lookup ChannelMapping by twopointo_channel_id)
   b. Is this message from the bridge bot account? → SKIP (prevent echo loop)
   c. Is twopointo_message_id already in MessageCorrelation? → SKIP (dedup)
3. Format message: "[twopointo] username: message text"
4. POST to Discord webhook or bot POST /channels/:id/messages
5. Store MessageCorrelation { discord_message_id, twopointo_message_id, direction: "t2d" }
```

---

## Emoji Handling

- Unicode standard emojis: preserved as-is across the bridge.
- On twopointo side: rendered using Noto Emoji (standard rendering).
- On Discord side: rendered using Discord's standard emoji rendering.
- Discord custom emojis (`:custom_emoji_name:`): stripped or replaced with `:emoji_name:` text.
  Not synced — Discord custom emojis cannot be reproduced on twopointo.
- twopointo custom emojis: synced as `:emoji_name:` text to Discord (image not included in MVP).

---

## Discord API Constraints

| Constraint | Detail |
|---|---|
| `MESSAGE_CONTENT` privileged intent | Required to read message text. Must be enabled in Discord Developer Portal. Discord may revoke for bots in 100+ servers without verification. |
| Global rate limit | 50 requests/second. Bridge must track and respect. |
| Per-channel rate limit | 5 messages/second per channel (webhook or bot). Bridge queues and throttles. |
| Bot verification | At 75 server threshold: Discord requires bot verification (manual application). This may affect ability to run unverified bridge. |
| Webhook vs. bot | Webhook: simpler for twopointo→Discord. Bot required for Discord→twopointo (reading messages). Bridge uses both. |
| Message history | Discord API allows fetching history; bridge does NOT backfill history (sync starts from bridge startup). |

---

## Backoff & Retry

On transient failure (network error, rate limit, 5xx):

```
max_attempts = 5
base_delay_s = 2
max_delay_s = 300

delay = min(base * 2^attempt + jitter, max_delay)
jitter = random(0, delay * 0.2)
```

After `max_attempts` failures: move to `dead_letter_log`. Do not retry further.

On 429 (rate limited): respect `Retry-After` header (Discord) or `X-RateLimit-Reset-After`.

Dead-letter entries are logged for operator review but not automatically retried.
Operator can inspect and manually re-trigger via a CLI command (`tpbridge retry --id <id>`).

---

## Echo Loop Prevention

Both sides of the bridge have a dedup guard:
1. All messages sent by the bridge bot account are tagged internally (source: "bridge").
2. On receiving a message authored by the bridge bot: skip without further processing.
3. MessageCorrelation lookup before processing: if the message ID is already recorded, skip.

This prevents the bridge from bouncing messages in a loop:
```
Discord message → twopointo post → twopointo event → (bridge skips: it's the bot) ✓
```

---

## Admin Setup

### docker-compose.yml (bridge only)
```yaml
version: "3.9"
services:
  discord-sync:
    image: ghcr.io/twopointo/discord-sync:latest
    restart: unless-stopped
    env_file: .env
    volumes:
      - ./channel-map.yaml:/app/channel-map.yaml:ro
      - ./volumes/bridge-db:/app/data
```

### .env
```dotenv
DISCORD_BOT_TOKEN=your_discord_bot_token
TWOPOINTO_BOT_TOKEN=your_twopointo_app_token
CHANNEL_MAP_FILE=/app/channel-map.yaml
LOG_LEVEL=info
```

### Setup Steps
1. Create a Discord bot in the Discord Developer Portal.
2. Enable `MESSAGE_CONTENT` privileged intent.
3. Invite bot to your Discord server with `Send Messages` + `Read Message History` permissions.
4. Create a twopointo App in the twopointo Admin Portal.
5. Install the App on your twopointo server.
6. Configure `channel-map.yaml`.
7. Fill in `.env`.
8. `docker compose up -d`.

---

## Limitations & Known Issues

- **No backfill.** Sync starts from bridge startup; historical messages are not synced.
- **Message edits and deletes** are not synced in MVP (complex correlation, deferred).
- **Attachment-free.** Images/files from Discord are not mirrored to twopointo.
- **Discord outage:** Bridge queues messages with backoff; resumes on reconnect.
- **twopointo Edge outage:** Bridge queues messages; resumes on Edge recovery.
- **Bot rate limiting:** If the Discord bot is in many servers, Discord may rate-limit or require verification.
- **MESSAGE_CONTENT revocation risk:** Discord could revoke the privileged intent if terms are violated; this would break Discord→twopointo sync. Operators must comply with Discord ToS.
