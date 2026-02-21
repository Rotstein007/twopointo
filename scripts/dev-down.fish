#!/usr/bin/env fish
# scripts/dev-down.fish — stop the twopointo dev stack (fish shell)
# Usage: fish scripts/dev-down.fish [--docker] [--force]
#   --docker   also runs `docker compose down` to stop Docker infra
#   --force    kill any twopointo process on known ports, even without a pidfile
#              (safe: skips unrelated processes whose cmdline doesn't match)

set -l REPO_ROOT (realpath (dirname (status filename))/..)
set -l PIDS_DIR $REPO_ROOT/.pids
set -l COMPOSE_FILE $REPO_ROOT/infra/docker-compose.dev.yml
set -l COMPOSE_OVERRIDE $REPO_ROOT/infra/docker-compose.override.autogen.yml

function _bold;  printf '\033[1m%s\033[0m\n' $argv; end
function _green; printf '\033[32m%s\033[0m\n' $argv; end
function _info;  printf '\033[36m[info]\033[0m  %s\n' $argv; end
function _warn;  printf '\033[33m[warn]\033[0m  %s\n' $argv >&2; end

set -l DOCKER_DOWN false
set -l FORCE_KILL false
if contains -- --docker $argv
    set DOCKER_DOWN true
end
if contains -- --force $argv
    set FORCE_KILL true
end

# ── A. Docker Context Guard (soft — warn only for down, don't abort) ──────────
set -l _ctx (docker context show 2>/dev/null; or echo "unknown")
if test "$_ctx" != "default"
    if test $FORCE_KILL = true
        _warn "Docker context is '$_ctx' — switching to 'default'…"
        docker context use default 2>/dev/null
        or _warn "Cannot switch Docker context."
    else
        _warn "Docker context is '$_ctx' (expected 'default'). Docker operations may fail."
        _warn "Fix: docker context use default   OR run with --force to auto-switch."
    end
end

if set -q DOCKER_HOST; and test -n "$DOCKER_HOST"
    if test $FORCE_KILL = true
        _warn "DOCKER_HOST='$DOCKER_HOST' — unsetting."
        set -e DOCKER_HOST
    else
        _warn "DOCKER_HOST is set — Docker operations may target wrong daemon."
    end
end

# ── force-kill by port ─────────────────────────────────────────────────────────

function force_kill_port
    set -l port    $argv[1]
    set -l name    $argv[2]
    set -l pattern $argv[3]

    set -l pids (ss -tlnp "sport = :$port" 2>/dev/null \
        | grep -oE 'pid=[0-9]+' | grep -oE '[0-9]+')

    if test (count $pids) -eq 0
        echo "  [force] $name (port $port) — nothing listening"
        return 0
    end

    for pid in $pids
        set -l cmdline (tr '\0' ' ' </proc/$pid/cmdline 2>/dev/null)
        if string match -rq -- $pattern $cmdline
            if kill $pid 2>/dev/null
                echo "  [force] killed $name  pid=$pid  ("(string sub -l 70 -- $cmdline)")"
            else
                _warn "$name pid=$pid — kill failed (already gone?)"
            end
        else
            _warn "port $port occupied by unrelated process pid=$pid — skipping"
            _warn "  cmdline: "(string sub -l 80 -- $cmdline)
        end
    end
end

if test $FORCE_KILL = true
    _bold "Force-killing twopointo processes on known ports"
    force_kill_port 8081  identity "identity"
    force_kill_port 8080  official "official"
    force_kill_port 60420 edge     "edge"
    force_kill_port 5173  web      "vite|node"
end

# ── stop via pidfiles ──────────────────────────────────────────────────────────
_bold "Stopping twopointo dev services"

function stop_svc
    set -l name $argv[1]
    set -l pidfile $PIDS_DIR/$name.pid
    if not test -f $pidfile
        echo "  [skip]  $name — no pidfile"
        return 0
    end
    set -l pid (cat $pidfile)
    if kill -0 $pid 2>/dev/null
        kill $pid 2>/dev/null
        echo "  [stop]  $name  pid=$pid"
    else
        echo "  [skip]  $name — not running (stale pidfile cleaned up)"
    end
    rm -f $pidfile
end

stop_svc web
stop_svc edge
stop_svc official
stop_svc identity

# ── D. Cleanup autogen override ────────────────────────────────────────────────
if test -f $COMPOSE_OVERRIDE
    rm -f $COMPOSE_OVERRIDE
    _info "Removed port override: "(basename $COMPOSE_OVERRIDE)
end

# ── optional Docker down ───────────────────────────────────────────────────────
if test $DOCKER_DOWN = true
    _bold "Stopping Docker infra"
    cd $REPO_ROOT
    docker compose -f $COMPOSE_FILE down
end

_green "Done."
