// All requests go to the Edge at :60420.
// Identity endpoints live under /id/*, official API under /api/*.
export const BASE = "http://localhost:60420";

// ---- types ----

export interface LoginResult {
  "2fa_required": boolean;
  /** true = TOTP already enrolled → go straight to verify; false = first-time setup needed */
  "2fa_enrolled": boolean;
  partial_token: string;
}

export interface Setup2FAResult {
  totp_uri: string;
  totp_secret: string;
  recovery_codes: string[];
}

export interface TokenResult {
  access_token: string;
  refresh_token: string;
  /** true only on first verify (before recovery codes are acknowledged). */
  recovery_needs_confirmation: boolean;
}

export interface ServerSummary {
  id: string;
  name: string;
  owner_user_id: string;
  created_at: string;
  member_count: number;
}

export interface ServerMember {
  user_id: string;
  username: string;
  joined_at: string;
  role: "owner" | "member";
}

export interface ChannelSummary {
  id: string;
  server_id: string;
  name: string;
  type: string;
  position: number;
  created_at: string;
}

export interface Message {
  id: string;
  channel_id: string;
  author_user_id: string;
  content: string;
  created_at: string;
  edited_at: string | null;
}

export interface SearchResult {
  message_id: string;
  channel_id: string;
  author_user_id: string;
  content: string;
  /** Contextual excerpt; matched terms are wrapped in **double asterisks** (plain text). */
  snippet: string;
  created_at: string;
  edited_at: string | null;
}

export interface UploadInitResult {
  asset_id: string;
  token: string;
  upload_url: string;
  upload_method: string;
  upload_headers: Record<string, string>;
  resolver_url: string; // e.g. "/assets/<token>" — relative path on the Edge
}

// ---- error type ----

/** Thrown for non-2xx HTTP responses. Carries the raw status code. */
export class ApiError extends Error {
  constructor(public readonly status: number, message: string) {
    super(message);
    this.name = "ApiError";
  }
}

// ---- auth error helper ----

/**
 * Returns true for 401 Unauthorized or 403 Forbidden errors.
 * When this is true the caller should force a logout rather than show
 * an inline error — the token is invalid and no further API calls will work.
 */
export function isAuthError(ex: unknown): boolean {
  return ex instanceof ApiError && (ex.status === 401 || ex.status === 403);
}

// ---- token storage ----

/** Reads stored tokens from localStorage. Returns empty strings when absent. */
export function getTokens(): { accessToken: string; refreshToken: string } {
  return {
    accessToken: localStorage.getItem("access_token") ?? "",
    refreshToken: localStorage.getItem("refresh_token") ?? "",
  };
}

/** Persists access + refresh tokens to localStorage. */
export function setTokens(accessToken: string, refreshToken: string): void {
  localStorage.setItem("access_token", accessToken);
  localStorage.setItem("refresh_token", refreshToken);
}

/** Removes all auth tokens from localStorage. */
export function clearTokens(): void {
  localStorage.removeItem("access_token");
  localStorage.removeItem("refresh_token");
}

// ---- core fetch helper ----

async function req<T>(
  method: string,
  path: string,
  body?: unknown,
  token?: string
): Promise<T> {
  const headers: Record<string, string> = {};
  if (body !== undefined) headers["Content-Type"] = "application/json";
  if (token) headers["Authorization"] = `Bearer ${token}`;

  const res = await fetch(`${BASE}${path}`, {
    method,
    headers,
    body: body !== undefined ? JSON.stringify(body) : undefined,
  });

  // 204 No Content has no body — catch the parse error and return {} as T.
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    const d = data as { message?: string; error?: string };
    throw new ApiError(res.status, d.message ?? d.error ?? `HTTP ${res.status}`);
  }
  return data as T;
}

// ---- API calls ----

export const api = {
  // ---- Identity ----

  /** POST /id/auth/register */
  register(email: string, username: string, password: string) {
    return req<{ id: string; username: string }>(
      "POST", "/id/auth/register", { email, username, password }
    );
  },

  /** POST /id/auth/login — always returns partial_token (2FA mandatory) */
  login(email: string, password: string) {
    return req<LoginResult>("POST", "/id/auth/login", { email, password });
  },

  /** POST /id/auth/2fa/setup — generates a new TOTP secret */
  setup2fa(partialToken: string) {
    return req<Setup2FAResult>("POST", "/id/auth/2fa/setup", undefined, partialToken);
  },

  /** POST /id/auth/2fa/verify — exchange partial_token + TOTP code for real tokens */
  verify2fa(partialToken: string, code: string) {
    return req<TokenResult>("POST", "/id/auth/2fa/verify", { code }, partialToken);
  },

  // ---- Servers ----

  /** GET /api/me/servers */
  listServers(token: string) {
    return req<{ servers: ServerSummary[] }>("GET", "/api/me/servers", undefined, token);
  },

  /** GET /api/servers/{id}/members */
  listMembers(token: string, serverId: string) {
    return req<{ members: ServerMember[] }>(`GET`, `/api/servers/${serverId}/members`, undefined, token);
  },

  /** POST /api/servers */
  createServer(token: string, name: string) {
    return req<ServerSummary>("POST", "/api/servers", { name }, token);
  },

  // ---- Channels ----

  /** GET /api/servers/{id}/channels */
  listChannels(token: string, serverId: string) {
    return req<{ channels: ChannelSummary[] }>(
      "GET", `/api/servers/${serverId}/channels`, undefined, token
    );
  },

  // ---- Messages ----

  /** GET /api/channels/{id}/messages?limit=50&before=<id> */
  listMessages(token: string, channelId: string, before?: string, limit = 50) {
    const qs = new URLSearchParams({ limit: String(limit) });
    if (before) qs.set("before", before);
    return req<{ messages: Message[] }>(
      "GET", `/api/channels/${channelId}/messages?${qs}`, undefined, token
    );
  },

  /** POST /api/assets/upload — returns presigned PUT URL for direct storage upload */
  uploadInit(token: string, filename: string, mimeType: string, sizeBytes: number) {
    return req<UploadInitResult>("POST", "/api/assets/upload", {
      filename,
      mime_type: mimeType,
      size_bytes: sizeBytes,
    }, token);
  },

  /** POST /api/channels/{id}/messages — assetIds optional for ref-counting */
  createMessage(token: string, channelId: string, content: string, assetIds?: string[]) {
    const body: { content: string; asset_ids?: string[] } = { content };
    if (assetIds && assetIds.length > 0) body.asset_ids = assetIds;
    return req<Message>("POST", `/api/channels/${channelId}/messages`, body, token);
  },

  /** DELETE /api/messages/{id} — 204 No Content */
  deleteMessage(token: string, messageId: string) {
    return req<void>("DELETE", `/api/messages/${messageId}`, undefined, token);
  },

  /** PUT /api/messages/{id} */
  editMessage(token: string, messageId: string, content: string) {
    return req<Message>("PUT", `/api/messages/${messageId}`, { content }, token);
  },

  /** POST /api/channels/{id}/typing — 204 No Content */
  startTyping(token: string, channelId: string) {
    return req<void>("POST", `/api/channels/${channelId}/typing`, undefined, token);
  },

  /** GET /servers/{id}/search/messages?q=&limit=&before= */
  searchMessages(token: string, serverId: string, q: string, limit = 20, before = "") {
    const qs = new URLSearchParams({ q, limit: String(limit) });
    if (before) qs.set("before", before);
    return req<{ results: SearchResult[]; next_before: string | null }>(
      "GET", `/api/servers/${serverId}/search/messages?${qs}`, undefined, token
    );
  },

  /**
   * POST /id/auth/2fa/recovery/confirm — marks recovery codes as acknowledged.
   * Call once after the user ticks "I have saved my codes". 204 No Content.
   * Requires a full access token (scope = api).
   */
  confirmRecovery(token: string) {
    return req<void>("POST", "/id/auth/2fa/recovery/confirm", undefined, token);
  },
};
