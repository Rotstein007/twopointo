.PHONY: gen-permissions identity-keygen dev-up dev-down dev-up-all minio-init \
        migrate-up migrate-down \
        dev-delete-user dev-reset-db \
        build-identity build-official build-edge build-all \
        run-identity run-official run-edge \
        web-install web-dev web-build \
        tidy test check-gen

# Load .env from repo root if present (for run-* targets).
-include .env
export

# ── Code generation ────────────────────────────────────────────────────────────

gen-permissions:
	go run ./cmd/gen-permissions

check-gen: gen-permissions
	git diff --exit-code internal/permissions/constants.go web/src/permissions/constants.ts

# ── Identity key (persistent, dev) ────────────────────────────────────────────

# Generate a persistent RSA key for the identity service (run once).
# Idempotent: skips generation if the file already exists.
# The key is loaded via IDENTITY_RSA_PRIVATE_KEY_FILE in .env.
identity-keygen:
	mkdir -p infra/keys
	@test -f infra/keys/identity_rsa.pem \
	  && echo "Key already exists: infra/keys/identity_rsa.pem (skipping)" \
	  || (openssl genrsa -out infra/keys/identity_rsa.pem 2048 \
	      && chmod 600 infra/keys/identity_rsa.pem \
	      && echo "Key generated: infra/keys/identity_rsa.pem")

# ── Dev infrastructure ─────────────────────────────────────────────────────────

# Start infra only (Postgres, Redis, NATS, MinIO + migrations).
dev-up:
	docker compose -f infra/docker-compose.dev.yml up -d

# Start infra + all three app services (via Docker build).
dev-up-all:
	docker compose -f infra/docker-compose.dev.yml --profile app up -d --build

dev-down:
	docker compose -f infra/docker-compose.dev.yml down

# Creates the MinIO bucket and sets browser-upload CORS policy.
# Run once after make dev-up. Idempotent — safe to re-run.
# Reads MINIO_ENDPOINT, MINIO_ACCESS_KEY/MINIO_ROOT_USER, STORAGE_BUCKET, etc. from .env.
minio-init:
	go run ./cmd/minio-init

migrate-up:
	migrate -path infra/migrations -database "$(DATABASE_URL)" up

migrate-down:
	migrate -path infra/migrations -database "$(DATABASE_URL)" down

# ── Dev DB helpers (DEV ONLY — irreversible) ───────────────────────────────

# Delete a single user and all their data from the local dev DB.
# Usage: make dev-delete-user EMAIL=user@example.com
dev-delete-user:
	@test -n "$(EMAIL)" || { echo "Usage: make dev-delete-user EMAIL=user@example.com"; exit 1; }
	@bash scripts/dev-delete-user.sh "$(EMAIL)"

# Truncate ALL app tables (empty DB, schema intact, no migrate-up needed).
# Prompts for confirmation — type RESET when asked.
dev-reset-db:
	@bash scripts/dev-reset-db.sh

# ── Build ──────────────────────────────────────────────────────────────────────

build-identity:
	go build -o bin/identity ./cmd/identity

build-official:
	go build -o bin/official ./cmd/official

build-edge:
	go build -o bin/edge ./cmd/edge

build-all: gen-permissions
	go build -o bin/identity ./cmd/identity
	go build -o bin/official ./cmd/official
	go build -o bin/edge ./cmd/edge

# ── Run (local binaries, reads .env from repo root) ───────────────────────────

run-identity:
	go run ./cmd/identity

run-official:
	go run ./cmd/official

run-edge:
	go run ./cmd/edge

# ── Web dev client ─────────────────────────────────────────────────────────────

web-install:
	cd web && npm install

web-dev:
	cd web && npm run dev

web-build:
	cd web && npm run build

# ── Quality ────────────────────────────────────────────────────────────────────

tidy:
	go mod tidy

test:
	go test ./...
