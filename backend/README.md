# StayOps API

The API implements the core anonymous guest booking slice: availability search, idempotent reservation creation, ownership-token-protected lookup, and cancellation.

## Local development

1. Optionally copy `.env.example` to `.env` and change `GUEST_TOKEN_SECRET`.
2. Run `docker compose up -d` from this folder to build and start PostgreSQL and the API.
3. Verify the services with `docker compose ps` and `Invoke-RestMethod http://localhost:8080/healthz`.

The seeded demo property is `00000000-0000-0000-0000-000000000001`. Docker initializes a clean PostgreSQL volume with the migration and demo inventory.
