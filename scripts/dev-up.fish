#!/usr/bin/env fish
# scripts/dev-up.fish — start the full twopointo dev stack (fish shell)
# Usage: fish scripts/dev-up.fish [--force]
#   --force    kill leftover twopointo processes; switch Docker context if wrong;
#              stop Docker containers holding infra ports
#
# Robustness features (always active):
#   ∙ Docker context guard — aborts if context ≠ "default" (--force auto-fixes it)
#   ∙ DOCKER_HOST guard    — warns if set (--force unsets it)
#   ∙ Port preflight       — warns if infra ports are busy before compose
#                             (for full auto-remap, use the bash variant: ./scripts/dev-up.sh)
#
# Full port-remap (auto-generate compose override) is available in the bash variant:
#   ./scripts/dev-up.sh [--force]

set -l REPO_ROOT (realpath (dirname (status filename))/..)
set -l LOGS_DIR $REPO_ROOT/logs
set -l PIDS_DIR $REPO_ROOT/.pids
set -l COMPOSE_FILE $REPO_ROOT/infra/docker-compose.dev.yml
set -l COMPOSE_OVERRIDE $REPO_ROOT/infra/docker-compose.override.autogen.yml

# ── colour helpers ─────────────────────────────────────────────────────────────
function _bold;  printf '\033[1m%s\033[0m\n' $argv; end
function _green; printf '\033[32m%s\033[0m\n' $argv; end
function _info;  printf '\033[36m[info]\033[0m  %s\n' $argv; end
function _warn;  printf '\033[33m[warn]\033[0m  %s\n' $argv >&2; end
function _die;   printf '\033[31m[error]\033[0m %s\n' $argv >&2; exit 1; end

# ── flag parsing ───────────────────────────────────────────────────────────────
set -l FORCE_UP false
if contains -- --force $argv
    set FORCE_UP true
end

# ── A. Docker Context Guard ────────────────────────────────────────────────────
set -l _ctx (docker context show 2>/dev/null; or echo "unknown")
if test "$_ctx" != "default"
    if test $FORCE_UP = true
        _warn "Docker context is '$_ctx' — switching to 'default'…"
        docker context use default 2>/dev/null
        or _die "Cannot switch to 'default' Docker context. Run: docker context ls"
        # Restart Docker daemon if systemd-managed.
        if command -sq systemctl; and systemctl is-active --quiet docker 2>/dev/null
            _warn "Restarting Docker daemon (systemctl restart docker)…"
            sudo systemctl restart docker 2>/dev/null
            and sleep 2
            or _warn "Could not restart Docker daemon — you may need to do this manually."
        end
    else
        _die "Docker context is '$_ctx' (expected 'default').
       This can cause /host_mnt path issues and compose mount failures.

       Fix options (choose one):
         docker context use default          # switch context, then re-run
         fish scripts/dev-up.fish --force    # switch + restart automatically"
    end
end

if set -q DOCKER_HOST; and test -n "$DOCKER_HOST"
    if test $FORCE_UP = true
        _warn "DOCKER_HOST='$DOCKER_HOST' — unsetting so the default socket is used."
        set -e DOCKER_HOST
    else
        _warn "DOCKER_HOST is set to '$DOCKER_HOST' — this may override the Docker context."
        _warn "Run with --force to auto-unset it, or: set -e DOCKER_HOST"
    end
end

# ── helpers ────────────────────────────────────────────────────────────────────

function port_in_use
    ss -tlnH 2>/dev/null | awk '{print $4}' | grep -q ":$argv[1]\$"
end

function is_running
    set -l pidfile $PIDS_DIR/$argv[1].pid
    test -f $pidfile; and kill -0 (cat $pidfile) 2>/dev/null
end

# start_svc NAME PORT  (call after cd to desired workdir)
function start_svc
    set -l name $argv[1]
    set -l port $argv[2]
    set -l pidfile $PIDS_DIR/$name.pid

    if is_running $name
        echo "  [skip]  $name — already running (pid "(cat $pidfile)")"
        return 0
    end

    if port_in_use $port
        _die "$name: port $port is in use by a process not started by this script.
       Run 'fish scripts/dev-down.fish --force' to clear it, or kill it manually."
    end

    $argv[3..] >>$LOGS_DIR/$name.log 2>&1 &
    set -l pid $last_pid
    echo $pid >$pidfile
    echo "  [start] $name  pid=$pid  port=$port  log=logs/$name.log"
end

# ── B. Port Preflight (warn only — for auto-remap use the bash variant) ────────
# Check infra ports before compose up; warn about conflicts but don't abort.
# The bash script (dev-up.sh) has full auto-remap with compose override generation.
function preflight_warn_port
    set -l port $argv[1]
    set -l label $argv[2]
    if port_in_use $port
        set -l container (docker ps --format '{{.Names}}\t{{.Ports}}' 2>/dev/null \
            | awk -v p=":$port->" -F'\t' '$2 ~ p {print $1}' | head -1)
        if test -n "$container"
            _warn "Port $port ($label): held by Docker container '$container'."
            if test $FORCE_UP = true
                _warn "  Stopping container '$container'…"
                docker stop $container 2>/dev/null
                or _warn "  Could not stop '$container'."
            else
                _warn "  Use --force to stop it, or: docker stop $container"
            end
        else
            _warn "Port $port ($label): held by another process."
            _warn "  For auto-remap, use: ./scripts/dev-up.sh [--force]"
        end
    end
end

_info "Checking infra ports…"
preflight_warn_port 4222 "NATS client"
preflight_warn_port 8222 "NATS monitoring"
preflight_warn_port 5432 "PostgreSQL"
preflight_warn_port 6379 "Redis"
preflight_warn_port 9000 "MinIO API"
preflight_warn_port 9001 "MinIO console"

# ── load .env ──────────────────────────────────────────────────────────────────
if test -f $REPO_ROOT/.env
    for line in (grep -v '^\s*#' $REPO_ROOT/.env | grep '=')
        set -l kv (string split -m1 '=' -- $line)
        if test (count $kv) -ge 2
            set -gx $kv[1] $kv[2]
        end
    end
end

# ── dirs ───────────────────────────────────────────────────────────────────────
mkdir -p $LOGS_DIR $PIDS_DIR

# ── 0. Force-stop leftover processes (optional) ────────────────────────────────
if test $FORCE_UP = true
    _bold "0/4  Force-stopping any leftover twopointo processes"
    fish $REPO_ROOT/scripts/dev-down.fish --force
end

# ── 1. Docker infra ────────────────────────────────────────────────────────────
_bold "1/4  Docker infra (Postgres · Redis · NATS · MinIO + migrations)"
cd $REPO_ROOT

# Use compose override if it exists (generated by a previous bash dev-up.sh --force run).
set -l compose_args -f $COMPOSE_FILE
if test -f $COMPOSE_OVERRIDE
    set compose_args $compose_args -f $COMPOSE_OVERRIDE
    _info "Port override active: "(basename $COMPOSE_OVERRIDE)
end
docker compose $compose_args up -d

# ── 2. MinIO bootstrap ─────────────────────────────────────────────────────────
_bold "2/4  MinIO bucket + CORS"
if test -z "$MINIO_ROOT_USER" -a -z "$STORAGE_ACCESS_KEY"
    _warn "MINIO_ROOT_USER / STORAGE_ACCESS_KEY not set in .env — skipping minio-init"
    _warn "Copy infra/.env.example to .env and re-run, or run: make minio-init"
else
    make minio-init
    or _warn "minio-init failed — browser uploads may not work (check credentials)"
end

# ── 3. Go services ─────────────────────────────────────────────────────────────
_bold "3/4  Go services (compiling…)"
cd $REPO_ROOT
start_svc identity 8081  go run ./cmd/identity
start_svc official 8080  go run ./cmd/official
start_svc edge     60420 go run ./cmd/edge

# ── 4. Web dev server ──────────────────────────────────────────────────────────
_bold "4/4  Web dev server (Vite)"
cd $REPO_ROOT/web
start_svc web 5173 npm run dev
cd $REPO_ROOT

# ── summary ────────────────────────────────────────────────────────────────────
echo
_green "╔══════════════════════════════════════╗"
_green "║  twopointo dev stack is starting up  ║"
_green "╚══════════════════════════════════════╝"
echo "  Web client    →  http://localhost:5173"
echo "  Edge API      →  http://localhost:60420"
echo "  MinIO console →  http://localhost:9001"
echo
echo "  Go services take ~5 s to compile — wait before making API calls."
echo "  Logs: tail -f $LOGS_DIR/identity.log"
echo "        tail -f $LOGS_DIR/official.log"
echo "        tail -f $LOGS_DIR/edge.log"
echo "        tail -f $LOGS_DIR/web.log"
echo
echo "  Stop:              fish scripts/dev-down.fish"
echo "  Stop + Docker:     fish scripts/dev-down.fish --docker"
echo "  Force-kill ports:  fish scripts/dev-down.fish --force"
echo
echo "  Note: for auto port-remap (port conflicts), use the bash variant:"
echo "        ./scripts/dev-up.sh [--force]"
