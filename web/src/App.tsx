import React, { useState, useEffect } from "react";
import {
  api, ApiError,
  isAuthError, getTokens, setTokens, clearTokens,
  type Setup2FAResult,
} from "./api";
import Chat from "./Chat";
import QRCodeCanvas from "./QRCode";

type View =
  | "login"
  | "register"
  | "2fa_setup"
  | "2fa_verify"
  | "recovery_confirm"
  | "validating"   // startup token probe in-flight
  | "chat";

// ---- tiny helpers ----

function useInput(init = "") {
  const [v, set] = useState(init);
  return [v, (e: React.ChangeEvent<HTMLInputElement>) => set(e.target.value)] as const;
}

function errMsg(ex: unknown): string {
  if (ex instanceof ApiError) return ex.message;
  return String(ex);
}

function Err({ msg }: { msg: string }) {
  return msg ? <div className="error">{msg}</div> : null;
}

function Info({ children }: { children: React.ReactNode }) {
  return <div className="info">{children}</div>;
}

/** Decode JWT subject without verifying signature (Edge already verified it). */
function parseJWTSubject(token: string): string {
  try {
    const payload = JSON.parse(atob(token.split(".")[1])) as { sub?: string };
    return payload.sub ?? "";
  } catch {
    return "";
  }
}

// ---- sub-views ----

function RegisterView({ onDone }: { onDone: () => void }) {
  const [email, setEmail] = useInput();
  const [username, setUsername] = useInput();
  const [pass, setPass] = useInput();
  const [err, setErr] = useState("");
  const [ok, setOk] = useState(false);

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    setErr("");
    try {
      await api.register(email, username, pass);
      setOk(true);
    } catch (ex) {
      setErr(errMsg(ex));
    }
  }

  if (ok) return (
    <div>
      <Info>Registered! Now log in to set up 2FA.</Info>
      <button onClick={onDone}>Go to Login</button>
    </div>
  );

  return (
    <form onSubmit={submit}>
      <h2>Register</h2>
      <input placeholder="email" type="email" value={email} onChange={setEmail} required />
      <input placeholder="username" value={username} onChange={setUsername} required />
      <input placeholder="password" type="password" value={pass} onChange={setPass} required />
      <Err msg={err} />
      <button type="submit">Register</button>
      <button type="button" className="secondary" onClick={onDone}>Back to Login</button>
    </form>
  );
}

function LoginView({ onPartialToken, onFocus }: { onPartialToken: (tok: string) => void; onFocus?: () => void }) {
  const [email, setEmail] = useInput();
  const [pass, setPass] = useInput();
  const [err, setErr] = useState("");
  const [partialTok, setPartialTok] = useState("");

  // Auto-proceed after showing the "password accepted" message.
  useEffect(() => {
    if (!partialTok) return;
    const timer = setTimeout(() => onPartialToken(partialTok), 1200);
    return () => clearTimeout(timer);
  }, [partialTok]); // eslint-disable-line react-hooks/exhaustive-deps

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    setErr("");
    try {
      const res = await api.login(email, pass);
      setPartialTok(res.partial_token);
    } catch (ex) {
      setErr(errMsg(ex));
    }
  }

  if (partialTok) {
    return (
      <div>
        <div className="info" style={{ margin: "0 0 8px" }}>✓ Password accepted.</div>
        <div style={{ fontSize: "13px", color: "#aaa" }}>
          Two-factor authentication (2FA) is required for all accounts.
          <br />
          Checking 2FA status…
        </div>
      </div>
    );
  }

  return (
    <form onSubmit={submit} onFocus={onFocus}>
      <h2>Login</h2>
      <input placeholder="email" type="email" value={email} onChange={setEmail} required />
      <input placeholder="password" type="password" value={pass} onChange={setPass} required />
      <Err msg={err} />
      <button type="submit">Login</button>
    </form>
  );
}

function TwoFASetupView({
  partialToken,
  onDone,
  onAlreadyEnrolled,
}: {
  partialToken: string;
  onDone: (data: Setup2FAResult) => void;
  onAlreadyEnrolled: () => void;
}) {
  const [data, setData] = useState<Setup2FAResult | null>(null);
  const [err, setErr] = useState("");
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    api.setup2fa(partialToken)
      .then(setData)
      .catch((ex) => {
        // 409 = 2FA already enabled → skip setup, go straight to verify.
        if (ex instanceof ApiError && ex.status === 409) {
          onAlreadyEnrolled();
          return;
        }
        setErr(errMsg(ex));
      });
  }, [partialToken]); // eslint-disable-line react-hooks/exhaustive-deps

  function copyURI() {
    if (!data) return;
    navigator.clipboard.writeText(data.totp_uri).catch(() => {});
    setCopied(true);
    setTimeout(() => setCopied(false), 2000);
  }

  if (err) return <div><Err msg={err} /></div>;
  if (!data) return <div className="info">Loading 2FA setup…</div>;

  return (
    <div>
      <h2>Set Up Two-Factor Authentication</h2>
      <p style={{ fontSize: "13px", color: "#aaa", margin: "0 0 16px" }}>
        2FA is required for all accounts. This screen appears once on your first sign-in.
      </p>

      {/* QR code — scan with any TOTP app */}
      <QRCodeCanvas value={data.totp_uri} size={256} />
      <p style={{ margin: "4px 0 8px", fontSize: "12px", color: "#aaa", textAlign: "center" }}>
        Scan with Google Authenticator, Aegis, 1Password, …
      </p>

      {/* otpauth URI — copyable */}
      <div style={{ display: "flex", gap: "6px", alignItems: "flex-start", margin: "8px 0" }}>
        <code
          className="info"
          style={{ flex: 1, fontSize: "10px", wordBreak: "break-all", margin: 0, padding: "6px 8px" }}
        >
          {data.totp_uri}
        </code>
        <button className="secondary" style={{ flexShrink: 0 }} onClick={copyURI}>
          {copied ? "Copied!" : "Copy URI"}
        </button>
      </div>

      {/* secret — manual entry fallback */}
      <p style={{ margin: "10px 0 4px", fontSize: "12px" }}>
        Or enter the secret manually:
      </p>
      <Info>Secret: {data.totp_secret}</Info>

      {/* recovery codes */}
      <p style={{ margin: "14px 0 4px", fontSize: "12px" }}>
        Recovery codes — save these before continuing (each works once):
      </p>
      <Info>{data.recovery_codes.join("\n")}</Info>
      <button
        className="secondary"
        style={{ marginBottom: "10px" }}
        onClick={() => navigator.clipboard.writeText(data.recovery_codes.join("\n")).catch(() => {})}
      >
        Copy codes
      </button>

      <button onClick={() => onDone(data)}>I've saved my codes → Verify</button>
    </div>
  );
}

function TwoFAVerifyView({
  partialToken,
  onTokens,
}: {
  partialToken: string;
  onTokens: (access: string, refresh: string, recoveryNeedsConfirmation: boolean) => void;
}) {
  const [code, setCode] = useInput();
  const [err, setErr] = useState("");

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    setErr("");
    try {
      const res = await api.verify2fa(partialToken, code);
      // Persist tokens through the central helper — single source of truth.
      setTokens(res.access_token, res.refresh_token);
      onTokens(res.access_token, res.refresh_token, res.recovery_needs_confirmation);
    } catch (ex) {
      setErr(errMsg(ex));
    }
  }

  return (
    <form onSubmit={submit}>
      <h2>Two-Factor Authentication</h2>
      <p style={{ fontSize: "13px", color: "#aaa", margin: "0 0 16px" }}>
        2FA is required by policy. Enter the 6-digit code from your authenticator app.
      </p>
      <input
        placeholder="6-digit TOTP code"
        value={code}
        onChange={setCode}
        maxLength={6}
        required
      />
      <Err msg={err} />
      <button type="submit">Verify</button>
    </form>
  );
}

/** Shown after first-time 2FA verify — makes the user explicitly confirm they saved the codes. */
function RecoveryConfirmView({
  data,
  accessToken,
  onDone,
}: {
  data: Setup2FAResult;
  accessToken: string;
  onDone: () => void;
}) {
  const [confirmed, setConfirmed] = useState(false);
  const [saving, setSaving] = useState(false);
  const [err, setErr] = useState("");

  async function handleConfirm() {
    setSaving(true);
    setErr("");
    try {
      await api.confirmRecovery(accessToken);
    } catch {
      // Server-side persistence failed — still let the user proceed.
      // On next login recovery_needs_confirmation will be true again until confirmed.
      setErr("Could not save confirmation to server — codes displayed above. Proceeding anyway.");
    } finally {
      setSaving(false);
      onDone();
    }
  }

  return (
    <div>
      <h2>Save Your Recovery Codes</h2>
      <div className="error" style={{ margin: "0 0 10px", color: "#fa3" }}>
        ⚠ These codes are shown <strong>exactly once</strong> and cannot be retrieved later.
        After confirming, 2FA cannot be changed. Store them somewhere safe.
      </div>
      <p style={{ fontSize: "13px", color: "#aaa" }}>
        Use these if you lose access to your authenticator app. Each code works once.
      </p>
      <Info>{data.recovery_codes.join("\n")}</Info>
      <button
        className="secondary"
        style={{ marginBottom: "14px" }}
        onClick={() => navigator.clipboard.writeText(data.recovery_codes.join("\n")).catch(() => {})}
      >
        Copy all codes
      </button>
      {err && <div className="error" style={{ marginBottom: "8px" }}>{err}</div>}
      <label style={{ display: "flex", alignItems: "center", gap: "8px", margin: "4px 0 12px", cursor: "pointer" }}>
        <input
          type="checkbox"
          checked={confirmed}
          onChange={(e) => setConfirmed(e.target.checked)}
        />
        I have saved my recovery codes — I understand they will not be shown again
      </label>
      <button disabled={!confirmed || saving} onClick={() => void handleConfirm()}>
        {saving ? "Saving…" : "Continue to chat →"}
      </button>
    </div>
  );
}

// ---- root App ----

export default function App() {
  const storedToken = getTokens().accessToken;

  // If a token exists in storage, start in "validating" so we probe it
  // before rendering the chat. This catches stale/revoked tokens immediately
  // on page load without waiting for the first user action.
  const [view, setView] = useState<View>(storedToken ? "validating" : "login");
  const [partialToken, setPartialToken] = useState("");
  const [setupData, setSetupData] = useState<Setup2FAResult | null>(null);
  const [accessToken, setAccessToken] = useState(storedToken);
  const [userId, setUserId] = useState(() => parseJWTSubject(storedToken));

  // Message shown on the login screen after a forced logout (e.g. session expired).
  const [sessionMsg, setSessionMsg] = useState("");

  // ---- central token management ----

  /** Force-logout: clear all tokens, reset state, redirect to login with optional banner. */
  function handleLogout(msg?: string) {
    clearTokens();
    setAccessToken("");
    setUserId("");
    setSetupData(null);
    setSessionMsg(msg ?? "");
    setView("login");
  }

  // ---- startup token probe ----
  // Fired once on mount when a stored token exists. Validates it against the
  // Edge before entering the chat view, so the user never sees a broken chat
  // caused by a stale/revoked token.
  useEffect(() => {
    if (!accessToken) return; // no token → view is already "login"

    api.listServers(accessToken)
      .then(() => {
        // Token is valid — proceed to chat.
        setView("chat");
      })
      .catch((ex: unknown) => {
        if (isAuthError(ex)) {
          // Token rejected by the server — clear it and force back to login.
          handleLogout("Session expired — please log in again.");
        } else {
          // Network error / server down: let the chat surface it gracefully.
          // (The server list will show an error, but no WS loop or silent failure.)
          setView("chat");
        }
      });
  }, []); // eslint-disable-line react-hooks/exhaustive-deps

  // ---- navigation callbacks ----

  function handlePartialToken(tok: string) {
    setPartialToken(tok);
    // Always try setup first. TwoFASetupView redirects to verify on 409.
    setView("2fa_setup");
  }

  function handleSetupDone(data: Setup2FAResult) {
    setSetupData(data);
    setView("2fa_verify");
  }

  function handleTokens(access: string, _refresh: string, recoveryNeedsConfirmation: boolean) {
    setAccessToken(access);
    setUserId(parseJWTSubject(access));
    if (recoveryNeedsConfirmation && setupData) {
      setView("recovery_confirm");
    } else {
      setSetupData(null);
      setView("chat");
    }
  }

  function handleRecoveryConfirmed() {
    setSetupData(null);
    setView("chat");
  }

  // ---- render ----

  // Probe in flight — prevent flashing the chat or login form.
  if (view === "validating") {
    return (
      <div className="auth-shell">
        <p className="auth-hint">twopointo dev client · edge: http://localhost:60420</p>
        <div className="info" style={{ textAlign: "center" }}>Checking session…</div>
      </div>
    );
  }

  if (view === "chat") {
    return <Chat accessToken={accessToken} userId={userId} onLogout={handleLogout} />;
  }

  // Clear the session message as soon as the user interacts with the login form.
  const clearSessionMsg = () => setSessionMsg("");

  return (
    <div className="auth-shell">
      <p className="auth-hint">twopointo dev client · edge: http://localhost:60420</p>
      {view === "register" && (
        <RegisterView onDone={() => setView("login")} />
      )}
      {view === "login" && (
        <>
          {sessionMsg && (
            <div className="error" style={{ marginBottom: "10px" }}>⚠ {sessionMsg}</div>
          )}
          <LoginView onPartialToken={handlePartialToken} onFocus={clearSessionMsg} />
          <button className="secondary" onClick={() => setView("register")}>
            Register new account
          </button>
        </>
      )}
      {view === "2fa_setup" && (
        <TwoFASetupView
          partialToken={partialToken}
          onDone={handleSetupDone}
          onAlreadyEnrolled={() => setView("2fa_verify")}
        />
      )}
      {view === "2fa_verify" && (
        <TwoFAVerifyView
          partialToken={partialToken}
          onTokens={handleTokens}
        />
      )}
      {view === "recovery_confirm" && setupData && (
        <RecoveryConfirmView
          data={setupData}
          accessToken={accessToken}
          onDone={handleRecoveryConfirmed}
        />
      )}
    </div>
  );
}
