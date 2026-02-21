#!/usr/bin/env bash
# scripts/dev-up.sh — start the full twopointo dev stack (bash)
# Usage: ./scripts/dev-up.sh [--force]
#   --force    force-kill leftover twopointo processes; switch Docker context if wrong;
#              stop Docker containers that are holding infra ports
#
# Robustness features (always active — no flag needed):
#   ∙ Docker context guard  — aborts if context ≠ "default" (--force auto-fixes it)
#   ∙ DOCKER_HOST guard     — warns if set (--force unsets it)
#   ∙ Port preflight        — if infra ports (4222/8222/5432/6379/9000/9001) are busy,
#                              auto-remaps host ports via a generated compose override
#                              (infra/docker-compose.override.autogen.yml)
#   ∙ Port-aware env export — remapped ports are propagated to Go services within this run
#
# What it does:
#   1) docker compose up -d  — infra (with optional port-override when remapped)
#   2) make minio-init       — bucket + CORS (idempotent; skipped if no credentials)
#   3) identity/official/edge — Go services in background (logs/*, .pids/)
#   4) web (Vite)            — in background

set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
LOGS_DIR="$REPO_ROOT/logs"
PIDS_DIR="$REPO_ROOT/.pids"
COMPOSE_FILE="$REPO_ROOT/infra/docker-compose.dev.yml"
COMPOSE_OVERRIDE="$REPO_ROOT/infra/docker-compose.override.autogen.yml"

# ── colour helpers ─────────────────────────────────────────────────────────────
bold()  { printf '\033[1m%s\033[0m\n' "$*"; }
green() { printf '\033[32m%s\033[0m\n' "$*"; }
info()  { printf '\033[36m[info]\033[0m  %s\n' "$*"; }
warn()  { printf '\033[33m[warn]\033[0m  %s\n' "$*" >&2; }
die()   { printf '\033[31m[error]\033[0m %s\n' "$*" >&2; exit 1; }

# ── flag parsing ───────────────────────────────────────────────────────────────
FORCE_UP=false
for arg in "$@"; do
  [[ "$arg" == "--force" ]] && FORCE_UP=true
done

# ── A. Docker Context Guard ────────────────────────────────────────────────────
check_docker_context() {
  local ctx
  ctx=$(docker context show 2>/dev/null || echo "unknown")

  if [[ "$ctx" != "default" ]]; then
    if $FORCE_UP; then
      warn "Docker context is '$ctx' — switching to 'default'…"
      docker context use default 2>/dev/null \
        || die "Cannot switch to 'default' Docker context. Run: docker context ls"
      # Restart Docker daemon if systemd-managed (needed so socket path is correct).
      if command -v systemctl &>/dev/null && systemctl is-active --quiet docker 2>/dev/null; then
        warn "Restarting Docker daemon (systemctl restart docker)…"
        sudo systemctl restart docker 2>/dev/null && sleep 2 \
          || warn "Could not restart Docker daemon — you may need to do this manually."
      fi
    else
      die "Docker context is '$ctx' (expected 'default').
       This can cause /host_mnt path issues and compose mount failures.

       Fix options (choose one):
         docker context use default          # switch context, then re-run
         ./scripts/dev-up.sh --force         # switch + restart automatically"
    fi
  fi

  if [[ -n "${DOCKER_HOST:-}" ]]; then
    if $FORCE_UP; then
      warn "DOCKER_HOST='$DOCKER_HOST' — unsetting so the default socket is used."
      unset DOCKER_HOST
    else
      warn "DOCKER_HOST is set to '$DOCKER_HOST' — this may override the Docker context."
      warn "Run with --force to auto-unset it, or: unset DOCKER_HOST"
    fi
  fi
}

# ── B/C. Infra port preflight + auto remap ────────────────────────────────────
#
# For each infra port:
#   - If free           → nothing to do
#   - If Docker container holds it:
#       --force → stop the container (port freed, no remap needed)
#       normal  → remap to alt port
#   - If regular process holds it:
#       → remap to alt port (never kill unknown processes)
#
# Remap is captured in REMAPPED_PORTS[host_port]=alt_port.
# generate_compose_override() writes infra/docker-compose.override.autogen.yml.
# apply_env_remaps() exports updated env vars so Go services use the right ports.

declare -A REMAPPED_PORTS=()

# Infra ports to check: "host_port:alt_port:compose_service:description"
INFRA_PORT_DEFS=(
  "4222:14222:nats:NATS client"
  "8222:18222:nats:NATS monitoring"
  "5432:15432:postgres:PostgreSQL"
  "6379:16379:redis:Redis"
  "9000:19000:minio:MinIO API"
  "9001:19001:minio:MinIO console"
)

port_in_use() {
  (echo >/dev/tcp/localhost/"$1") 2>/dev/null
}

# Print the Docker container name that has host-port PORT mapped, or "".
# Handles both single-port (":9000->") and range-port (":9000-9001->") formats.
docker_container_on_port() {
  docker ps --format '{{.Names}}\t{{.Ports}}' 2>/dev/null \
    | awk -v port="$1" -F'\t' '
        $2 ~ ":"port"->" || $2 ~ ":"port"-[0-9]" {print $1; exit}
      ' \
    || true
}

# Print the PID listening on PORT (via ss), or "".
pid_on_port() {
  # Never fail: return empty if pid not visible or ss lacks permissions.
  ss -tlnpH 2>/dev/null \
    | grep -E ":$1[[:space:]]" \
    | grep -oE 'pid=[0-9]+' \
    | grep -oE '[0-9]+' \
    | head -1 \
    || true
}



port_preflight() {
  local any_conflict=false

  for def in "${INFRA_PORT_DEFS[@]}"; do
    local port alt_port svc desc
    IFS=: read -r port alt_port svc desc <<< "$def"

    if ! port_in_use "$port"; then
      continue
    fi
    any_conflict=true

    local container
    container=$(docker_container_on_port "$port")

    if [[ -n "$container" ]]; then
      if $FORCE_UP; then
        info "Port $port ($desc): held by Docker container '$container' — stopping it…"
        docker stop "$container" 2>/dev/null \
          && info "  stopped '$container'" \
          || warn "  could not stop '$container'"
        # Container is stopped; port will be free → no remap needed for this port.
      else
        info "Port $port ($desc): held by Docker container '$container' → remapping to $alt_port"
        REMAPPED_PORTS[$port]=$alt_port
      fi
    else
      local pid procname
      pid=$(pid_on_port "$port")
      if [[ -n "$pid" ]]; then
        procname=$(ps -p "$pid" -o comm= 2>/dev/null || echo "pid=$pid")
        info "Port $port ($desc): held by '$procname' (pid $pid) → remapping to $alt_port"
      else
        info "Port $port ($desc): held by unknown process → remapping to $alt_port"
      fi
      REMAPPED_PORTS[$port]=$alt_port
    fi
  done

  # Verify alt ports are also free.
  for port in "${!REMAPPED_PORTS[@]}"; do
    local alt="${REMAPPED_PORTS[$port]}"
    if port_in_use "$alt"; then
      die "Port $port is busy AND alt port $alt is also busy. Free one of them manually."
    fi
  done

  $any_conflict || true  # suppress "unused" warning
}

# Generate infra/docker-compose.override.autogen.yml from REMAPPED_PORTS.
generate_compose_override() {
  if [[ ${#REMAPPED_PORTS[@]} -eq 0 ]]; then
    rm -f "$COMPOSE_OVERRIDE"
    return
  fi

  {
    echo "# AUTO-GENERATED by scripts/dev-up.sh — do not edit, do not commit."
    echo "# Deleted automatically by scripts/dev-down.sh."
    echo "services:"

    if [[ -v "REMAPPED_PORTS[4222]" || -v "REMAPPED_PORTS[8222]" ]]; then
      local nc="${REMAPPED_PORTS[4222]:-4222}"
      local nm="${REMAPPED_PORTS[8222]:-8222}"
      printf "  nats:\n    ports:\n      - \"%s:4222\"\n      - \"%s:8222\"\n" "$nc" "$nm"
    fi

    if [[ -v "REMAPPED_PORTS[5432]" ]]; then
      local pg="${REMAPPED_PORTS[5432]}"
      printf "  postgres:\n    ports:\n      - \"%s:5432\"\n" "$pg"
    fi

    if [[ -v "REMAPPED_PORTS[6379]" ]]; then
      local rd="${REMAPPED_PORTS[6379]}"
      printf "  redis:\n    ports:\n      - \"%s:6379\"\n" "$rd"
    fi

    if [[ -v "REMAPPED_PORTS[9000]" || -v "REMAPPED_PORTS[9001]" ]]; then
      local ma="${REMAPPED_PORTS[9000]:-9000}"
      local mc="${REMAPPED_PORTS[9001]:-9001}"
      printf "  minio:\n    ports:\n      - \"%s:9000\"\n      - \"%s:9001\"\n" "$ma" "$mc"
    fi
  } > "$COMPOSE_OVERRIDE"
}

# Export updated env vars so Go services and minio-init inherit the right ports.
apply_env_remaps() {
  [[ ${#REMAPPED_PORTS[@]} -eq 0 ]] && return

  echo
  bold "  ── Active port remaps (host-port only; Docker-internal stays the same) ──"

  if [[ -v "REMAPPED_PORTS[5432]" ]]; then
    local p="${REMAPPED_PORTS[5432]}"
    DATABASE_URL="${DATABASE_URL//:5432/:${p}}"
    export DATABASE_URL
    printf "  postgres  5432 → %-5s  DATABASE_URL updated\n" "$p"
  fi

  if [[ -v "REMAPPED_PORTS[6379]" ]]; then
    local p="${REMAPPED_PORTS[6379]}"
    REDIS_URL="${REDIS_URL//:6379/:${p}}"
    export REDIS_URL
    printf "  redis     6379 → %-5s  REDIS_URL updated\n" "$p"
  fi

  if [[ -v "REMAPPED_PORTS[4222]" ]]; then
    local p="${REMAPPED_PORTS[4222]}"
    NATS_URL="nats://localhost:${p}"
    export NATS_URL
    printf "  nats      4222 → %-5s  NATS_URL updated\n" "$p"
  fi

  if [[ -v "REMAPPED_PORTS[9000]" ]]; then
    local p="${REMAPPED_PORTS[9000]}"
    MINIO_ENDPOINT="http://localhost:${p}"
    STORAGE_ENDPOINT="http://localhost:${p}"
    STORAGE_PUBLIC_BASE_URL="http://localhost:${p}"
    export MINIO_ENDPOINT STORAGE_ENDPOINT STORAGE_PUBLIC_BASE_URL
    printf "  minio     9000 → %-5s  MINIO_ENDPOINT / STORAGE_ENDPOINT updated\n" "$p"
  fi

  if [[ -v "REMAPPED_PORTS[9001]" ]]; then
    printf "  minio con 9001 → %-5s  (MinIO console)\n" "${REMAPPED_PORTS[9001]}"
  fi

  echo "  ─────────────────────────────────────────────────────────────────────"
  warn "Remapped ports are active for this run only."
  warn "To make them permanent, update your .env file."
  echo
}

# ── service helpers ────────────────────────────────────────────────────────────

is_running() {
  local pidfile="$PIDS_DIR/$1.pid"
  [[ -f "$pidfile" ]] && kill -0 "$(cat "$pidfile")" 2>/dev/null
}

start_svc() {
  local name="$1" port="$2" workdir="$3"; shift 3
  local pidfile="$PIDS_DIR/$name.pid"

  if is_running "$name"; then
    echo "  [skip]  $name — already running (pid $(cat "$pidfile"))"
    return 0
  fi

  if port_in_use "$port"; then
    die "$name: port $port is in use by a process not started by this script.
       Run './scripts/dev-down.sh --force' to clear it."
  fi

  (cd "$workdir" && exec "$@") >>"$LOGS_DIR/$name.log" 2>&1 &
  local pid=$!
  echo "$pid" >"$pidfile"
  echo "  [start] $name  pid=$pid  port=$port  log=logs/$name.log"
}

# ── load .env ──────────────────────────────────────────────────────────────────
if [[ -f "$REPO_ROOT/.env" ]]; then
  set -a
  # shellcheck disable=SC1091
  source "$REPO_ROOT/.env"
  set +a
fi

mkdir -p "$LOGS_DIR" "$PIDS_DIR"

# ══════════════════════════════════════════════════════════════════════════════
# Main flow
# ══════════════════════════════════════════════════════════════════════════════

# ── 0. Force-stop leftover twopointo processes (optional) ─────────────────────
if $FORCE_UP; then
  bold "0/4  Force-stopping any leftover twopointo processes"
  "$REPO_ROOT/scripts/dev-down.sh" --force
fi

# ── A. Docker Context Guard ────────────────────────────────────────────────────
check_docker_context

# ── B. Port Preflight + Remap ─────────────────────────────────────────────────
port_preflight
generate_compose_override
apply_env_remaps

# ── 1. Docker infra ────────────────────────────────────────────────────────────
bold "1/4  Docker infra (Postgres · Redis · NATS · MinIO + migrations)"

COMPOSE_ARGS=(-f "$COMPOSE_FILE")
if [[ -f "$COMPOSE_OVERRIDE" ]]; then
  COMPOSE_ARGS+=(-f "$COMPOSE_OVERRIDE")
  info "Port override active: $COMPOSE_OVERRIDE"
fi

# Self-check: verify that the merged compose config contains the remapped ports.
# docker compose config emits ports in long-format YAML, e.g.:
#   published: "14222"   or   published: 14222
# We also accept short-format ("14222:4222") in case compose normalises it differently.
if [[ ${#REMAPPED_PORTS[@]} -gt 0 ]]; then
  merged_config=$(cd "$REPO_ROOT" && docker compose "${COMPOSE_ARGS[@]}" config 2>/dev/null || true)
  remap_ok=true
  for orig_port in "${!REMAPPED_PORTS[@]}"; do
    alt="${REMAPPED_PORTS[$orig_port]}"
    # Match long-format:  published: "14222"  or  published: 14222
    # Match short-format: "14222:  (e.g. "14222:4222")
    if ! echo "$merged_config" | grep -qE "published:[[:space:]]+\"?${alt}\"?|\"${alt}:"; then
      warn "Remap self-check: alt port $alt not found in merged compose config (orig=$orig_port)"
      remap_ok=false
    fi
  done
  if ! $remap_ok; then
    warn "── autogen override (first 80 lines) ──────────────────────────────────────"
    head -80 "$COMPOSE_OVERRIDE" >&2 || true
    warn "── docker compose config (ports sections) ──────────────────────────────────"
    echo "$merged_config" | grep -A2 -E "^\s+ports:|published:|target:" >&2 || true
    die "Port remap override did not take effect. Check $COMPOSE_OVERRIDE and re-run."
  fi
  info "Port remap self-check passed."
fi

(cd "$REPO_ROOT" && docker compose "${COMPOSE_ARGS[@]}" up -d)

# ── 2. MinIO bootstrap ─────────────────────────────────────────────────────────
bold "2/4  MinIO bucket + CORS"
if [[ -z "${MINIO_ROOT_USER:-}${STORAGE_ACCESS_KEY:-}" ]]; then
  warn "MINIO_ROOT_USER / STORAGE_ACCESS_KEY not set in .env — skipping minio-init"
  warn "Copy infra/.env.example to .env and re-run, or run: make minio-init"
else
  (cd "$REPO_ROOT" && make minio-init) \
    || warn "minio-init failed — browser uploads may not work (check credentials)"
fi

# ── 3. Go services ─────────────────────────────────────────────────────────────
bold "3/4  Go services (compiling…)"
start_svc identity 8081  "$REPO_ROOT"      go run ./cmd/identity
start_svc official 8080  "$REPO_ROOT"      go run ./cmd/official
start_svc edge     60420 "$REPO_ROOT"      go run ./cmd/edge

# ── 4. Web dev server ──────────────────────────────────────────────────────────
bold "4/4  Web dev server (Vite)"
start_svc web 5173 "$REPO_ROOT/web" npm run dev

# ── summary ────────────────────────────────────────────────────────────────────
echo
green "╔══════════════════════════════════════╗"
green "║  twopointo dev stack is starting up  ║"
green "╚══════════════════════════════════════╝"
echo "  Web client    →  http://localhost:5173"
echo "  Edge API      →  http://localhost:60420"

# Show remapped infra URLs if any
if [[ -v "REMAPPED_PORTS[9000]" ]]; then
  echo "  MinIO console →  http://localhost:${REMAPPED_PORTS[9001]:-9001}  ← remapped"
else
  echo "  MinIO console →  http://localhost:9001"
fi
if [[ -v "REMAPPED_PORTS[4222]" ]]; then
  echo "  NATS          →  nats://localhost:${REMAPPED_PORTS[4222]}        ← remapped"
fi
if [[ -v "REMAPPED_PORTS[5432]" ]]; then
  echo "  PostgreSQL    →  localhost:${REMAPPED_PORTS[5432]}               ← remapped"
fi

echo
echo "  Go services take ~5 s to compile — wait before making API calls."
echo "  Logs: tail -f $LOGS_DIR/identity.log"
echo "        tail -f $LOGS_DIR/official.log"
echo "        tail -f $LOGS_DIR/edge.log"
echo "        tail -f $LOGS_DIR/web.log"
echo
echo "  Stop:              ./scripts/dev-down.sh"
echo "  Stop + Docker:     ./scripts/dev-down.sh --docker"
echo "  Force-kill ports:  ./scripts/dev-down.sh --force"
