# ChangeBoard

A change-management web app for operations teams written in **pure Go**: engineers file a
**change request** ("upgrade payments to v2.4, Saturday 02:00–04:00, rollback = redeploy v2.3"),
approvers review it, and the change can only be carried out inside its approved window. Every
step is recorded in an atomic audit trail.

**Stack:** Go 1.26, stdlib `net/http`, `html/template` + `embed.FS`, MongoDB (`mongo-driver/v2`),
JWT (HS256 pinned), bcrypt, Docker Compose, GitHub Actions.

## Features

- **Server-enforced workflow state machine** (`server/internal/changes/workflow.go`): pure,
  unit-tested transitions (`draft → submitted → approved → in_progress → completed`, plus
  `reject`/`revise`, `fail`/`rollback`, `cancel`). Both the JSON API and the embedded Go
  `html/template` web UI reuse the exact same service and rules.
- **RBAC:** `requester`, `approver`, `admin`. Self-registration always creates a `requester`.
- **Separation of duties:** nobody can approve their own change, admins included.
  **High-risk changes require two different approvers.**
- **Change windows:** changes can only start between `windowStart` and `windowEnd`.
- **Optimistic concurrency:** conditional updates on `version` (`409 Conflict` on race).
- **Atomic audit trail:** embedded `history` updated in the same single-document MongoDB write.
- **Keyset (cursor) pagination** on `_id` backed by compound indexes.
- **Security hardening:** bcrypt password hashing, HS256-pinned JWT (Bearer header for `/api`,
  HttpOnly `SameSite=Lax` cookie for the web UI), per-IP login rate limiter, security headers,
  strict JSON decoding, identical errors for unknown email and wrong password.

## Development & Tests

```bash
docker run -d -p 27017:27017 mongo:7
cd server && MONGO_URL="mongodb://127.0.0.1:27017/changeboard_test" go test -race -v ./...   # 26 tests
cd server && JWT_SECRET="dev-secret-that-is-at-least-32-chars" MONGO_URL="mongodb://127.0.0.1:27017/changeboard" go run ./cmd/api
# Open http://localhost:4000
```

## Docker

```bash
docker compose up -d --build
docker compose exec api /app/changeboard-seed
# Open http://localhost:8080
```
