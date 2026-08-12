# StayOps API

The API implements the core anonymous guest booking slice: availability search, idempotent reservation creation, ownership-token-protected lookup, and cancellation.

## Local development

1. Copy `.env.example` to `.env` and set environment variables.
2. Start PostgreSQL with `docker compose up -d` from this folder.
3. Run `go run ./cmd/api` with `DATABASE_URL` and `GUEST_TOKEN_SECRET` set.

The seeded demo property is `00000000-0000-0000-0000-000000000001`. Docker initializes a clean PostgreSQL volume with the migration and demo inventory.
