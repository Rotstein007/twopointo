import { useEffect, useRef, useCallback } from "react";

const WS_URL = "ws://localhost:60420/ws";

export interface WSEvent {
  t: string;
  d: unknown;
}

/**
 * useWS — manages a single WebSocket connection to the Edge realtime gateway.
 *
 * - Connects when accessToken is set; disconnects on cleanup.
 * - Sends HEARTBEAT on the interval advertised in the HELLO frame.
 * - Queues SUBSCRIBE calls made before the connection is open.
 * - Always calls the latest onEvent callback (via ref) — no stale closures.
 * - Calls onAuthError if the connection is closed before HELLO is received
 *   (indicates the server rejected the token with HTTP 401).
 */
export function useWS(
  accessToken: string,
  onEvent: (e: WSEvent) => void,
  onAuthError?: () => void,
): { subscribe: (serverId: string, channelIds: string[]) => void } {
  const wsRef = useRef<WebSocket | null>(null);
  const hbRef = useRef<ReturnType<typeof setInterval> | null>(null);
  const onEventRef = useRef(onEvent);
  onEventRef.current = onEvent;
  const onAuthErrorRef = useRef(onAuthError);
  onAuthErrorRef.current = onAuthError;

  // Queues the last subscribe payload when the socket is not yet open.
  const pendingSubRef = useRef<string | null>(null);

  const subscribe = useCallback((serverId: string, channelIds: string[]) => {
    const msg = JSON.stringify({
      op: "SUBSCRIBE",
      d: { server_id: serverId, channel_ids: channelIds },
    });
    if (wsRef.current?.readyState === WebSocket.OPEN) {
      wsRef.current.send(msg);
    } else {
      // Will be sent in onopen.
      pendingSubRef.current = msg;
    }
  }, []);

  useEffect(() => {
    if (!accessToken) return;

    // Track whether we received HELLO — used to detect auth rejection on close.
    let helloReceived = false;
    // Set before intentional cleanup to avoid false auth-error signals.
    let intentionalClose = false;
    // Guard so onAuthError fires at most once per connection attempt.
    let authErrorFired = false;

    const ws = new WebSocket(`${WS_URL}?token=${encodeURIComponent(accessToken)}`);
    wsRef.current = ws;

    ws.onopen = () => {
      if (pendingSubRef.current) {
        ws.send(pendingSubRef.current);
        pendingSubRef.current = null;
      }
    };

    ws.onmessage = (e: MessageEvent<string>) => {
      let frame: { op: string; t?: string; d?: unknown };
      try {
        frame = JSON.parse(e.data) as typeof frame;
      } catch {
        return;
      }

      if (frame.op === "HELLO") {
        helloReceived = true;
        const interval =
          (frame.d as { heartbeat_interval?: number } | undefined)
            ?.heartbeat_interval ?? 30_000;
        hbRef.current = setInterval(() => {
          if (ws.readyState === WebSocket.OPEN) {
            ws.send(JSON.stringify({ op: "HEARTBEAT" }));
          }
        }, interval);
      } else if (frame.op === "EVENT" && frame.t) {
        onEventRef.current({ t: frame.t, d: frame.d });
      }
    };

    ws.onclose = () => {
      if (hbRef.current) {
        clearInterval(hbRef.current);
        hbRef.current = null;
      }
      // If the connection closed before HELLO (and we didn't close it ourselves),
      // the server rejected the token (HTTP 401 during WS upgrade).
      // authErrorFired guards against onclose being called more than once.
      if (!helloReceived && !intentionalClose && !authErrorFired) {
        authErrorFired = true;
        onAuthErrorRef.current?.();
      }
    };

    return () => {
      intentionalClose = true;
      if (hbRef.current) {
        clearInterval(hbRef.current);
        hbRef.current = null;
      }
      ws.close();
    };
  }, [accessToken]);

  return { subscribe };
}
