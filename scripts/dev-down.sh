#!/usr/bin/env bash
# scripts/dev-down.sh — stop the twopointo dev stack (bash)
# Usage: ./scripts/dev-down.sh [--docker] [--force]
#   --docker   also runs `docker compose down` to stop Docker infra
#   --force    kill any twopointo process on known ports, even without a pidfile
#              (safe: skips unrelated processes whose cmdline doesn't match)

set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PIDS_DIR="$REPO_ROOT/.pids"
COMPOSE_FILE="$REPO_ROOT/infra/docker-compose.dev.yml"
COMPOSE_OVERRIDE="$REPO_ROOT/infra/docker-compose.override.autogen.yml"

bold()  { printf '\033[1m%s\033[0m\n' "$*"; }
green() { printf '\033[32m%s\033[0m\n' "$*"; }
info()  { printf '\033[36m[info]\033[0m  %s\n' "$*"; }
warn()  { printf '\033[33m[warn]\033[0m  %s\n' "$*" >&2; }

DOCKER_DOWN=false
FORCE_KILL=false
for arg in "$@"; do
  [[ "$arg" == "--docker" ]] && DOCKER_DOWN=true
  [[ "$arg" == "--force"  ]] && FORCE_KILL=true
done

# ── A. Docker Context Guard (soft — only warn for down, don't abort) ───────────
check_docker_context() {
  local ctx
  ctx=$(docker context show 2>/dev/null || echo "unknown")

  if [[ "$ctx" != "default" ]]; then
    if $FORCE_KILL; then
      warn "Docker context is '$ctx' — switching to 'default'…"
      docker context use default 2>/dev/null \
        || warn "Cannot switch to 'default' Docker context."
    else
      warn "Docker context is '$ctx' (expected 'default')."
      warn "Docker operations may not work correctly."
      warn "Fix: docker context use default   OR run with --force to auto-switch."
    fi
  fi

  if [[ -n "${DOCKER_HOST:-}" ]]; then
    if $FORCE_KILL; then
      warn "DOCKER_HOST='$DOCKER_HOST' — unsetting."
      unset DOCKER_HOST
    else
      warn "DOCKER_HOST is set to '$DOCKER_HOST' — Docker operations may target wrong daemon."
    fi
  fi
}

check_docker_context

# ── force-kill by port (only if --force) ──────────────────────────────────────

force_kill_port() {
  local port="$1" name="$2" pattern="$3"

  local pids
  pids=$(ss -tlnp "sport = :$port" 2>/dev/null \
         | grep -oE 'pid=[0-9]+' | grep -oE '[0-9]+' || true)

  if [[ -z "$pids" ]]; then
    echo "  [force] $name (port $port) — nothing listening"
    return 0
  fi

  for pid in $pids; do
    local cmdline
    cmdline=$(tr '\0' ' ' </proc/"$pid"/cmdline 2>/dev/null || true)
    if echo "$cmdline" | grep -qE "$pattern"; then
      if kill "$pid" 2>/dev/null; then
        echo "  [force] killed $name  pid=$pid  (${cmdline:0:70})"
      else
        warn "$name pid=$pid — kill failed (already gone?)"
      fi
    else
      warn "port $port occupied by unrelated process pid=$pid — skipping"
      warn "  cmdline: ${cmdline:0:80}"
    fi
  done
}

if $FORCE_KILL; then
  bold "Force-killing twopointo processes on known ports"
  force_kill_port 8081  identity "identity"
  force_kill_port 8080  official "official"
  force_kill_port 60420 edge     "edge"
  force_kill_port 5173  web      "vite|node"
fi

# ── stop via pidfiles ──────────────────────────────────────────────────────────
bold "Stopping twopointo dev services"

stop_svc() {
  local name="$1"
  local pidfile="$PIDS_DIR/$name.pid"
  if [[ ! -f "$pidfile" ]]; then
    echo "  [skip]  $name — no pidfile"
    return 0
  fi
  local pid
  pid=$(cat "$pidfile")
  if kill -0 "$pid" 2>/dev/null; then
    kill "$pid" 2>/dev/null
    echo "  [stop]  $name  pid=$pid"
  else
    echo "  [skip]  $name — not running (stale pidfile cleaned up)"
  fi
  rm -f "$pidfile"
}

stop_svc web
stop_svc edge
stop_svc official
stop_svc identity

# ── D. Cleanup autogen override ────────────────────────────────────────────────
if [[ -f "$COMPOSE_OVERRIDE" ]]; then
  rm -f "$COMPOSE_OVERRIDE"
  info "Removed port override: $(basename "$COMPOSE_OVERRIDE")"
fi

# ── optional Docker down ───────────────────────────────────────────────────────
if $DOCKER_DOWN; then
  bold "Stopping Docker infra"
  (cd "$REPO_ROOT" && docker compose -f "$COMPOSE_FILE" down)
fi

green "Done."
