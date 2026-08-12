# StayOps

StayOps is a hotel reservation and property-operations platform. This repository is intentionally organized as a small monorepo: the backend and frontend are separate applications, while the backend is a modular monolith with explicit domain boundaries.

## Required versions

| Tool | Required version | Purpose |
| --- | --- | --- |
| Go | **1.25.12** | Backend API and tests |
| Node.js | **20.x or newer** | Frontend tooling |
| npm | Bundled with Node.js | Frontend dependencies |
| PostgreSQL | **17** (Docker image) | Transactional source of truth |
| Docker Desktop | Current | Local PostgreSQL environment |

The backend declares Go `1.25.12` in `backend/go.mod` and builds with `golang:1.25.12-alpine` in `backend/Dockerfile`.

## Repository structure

```text
stayops/
├── backend/                         Go modular monolith
│   ├── cmd/api/                     HTTP application entrypoint
│   ├── internal/httpapi/            REST routing and request validation
│   ├── internal/reservation/        Booking transaction and state logic
│   ├── internal/apierror/            Stable API error envelope
│   ├── migrations/                  PostgreSQL schema, seed data, partitions
│   ├── docker-compose.yml           Local PostgreSQL service
│   └── Dockerfile                   Production-style API image
├── frontend/                        Vue 3 + TypeScript application
│   ├── src/App.vue                  Guest search, checkout, confirmation UI
│   ├── src/api.ts                   Typed booking API client
│   └── src/api.test.ts              API-client tests
├── StayOps_Complete_Technical_PRD.docx
└── StayOps_Low_Level_Design_v1.0.docx
```

## Monorepo and modular-monolith assessment

The implementation follows the requested principle at the repository level:

- `backend` and `frontend` live in one top-level repository and can be developed, tested, and deployed independently.
- The backend is one deployable Go process, not a collection of microservices.
- Backend domain code is kept under `internal`, so it cannot be imported by unrelated external Go modules.
- HTTP handlers call the reservation service; SQL and transaction ownership remain in the backend service/repository layer rather than in frontend code.
- PostgreSQL is the authority for inventory. Redis, SQS, WebSockets, AWS infrastructure, and staff operations are deliberately outside this first booking slice.
- There is no shared frontend/backend package yet. API payloads are currently documented by the handler contract; OpenAPI/client generation is a later work package.

This is therefore a **monorepo containing a modular monolith backend and a separate SPA frontend**, which matches the PRD/LLD architecture. It is not a multi-service microservice repository.

## Backend setup (PowerShell)

From the repository root:

```powershell
cd backend
docker compose up -d
```

This builds and starts both services:

- `postgres`: PostgreSQL 17 on `localhost:5432`.
- `api`: the Go API on `http://localhost:8080`.

The API waits for PostgreSQL to pass its health check before starting. The PostgreSQL container creates the `stayops` database and applies the SQL files in `backend/migrations` to a new volume. The migrations create demo data:

- Property: `00000000-0000-0000-0000-000000000001`
- Room type: `00000000-0000-0000-0000-000000000011`
- Rate plan: `00000000-0000-0000-0000-000000000021`

Confirm both containers are healthy/running and test the API:

```powershell
docker compose ps
Invoke-RestMethod http://localhost:8080/healthz
```

To run the API directly with Go instead of its container, stop only the Compose API service and then start the local process:

```powershell
cd backend
docker compose stop api
$env:DATABASE_URL = "postgres://stayops:stayops@localhost:5432/stayops?sslmode=disable"
$env:HTTP_ADDR = ":8080"
$env:GUEST_TOKEN_SECRET = "local-development-secret-change-me"
go run ./cmd/api
```

If you need to re-run the initialization migrations from scratch, stop the stack and remove only this project volume:

```powershell
docker compose down -v
docker compose up -d
```

Do not use `down -v` if you need to preserve local reservation data.

## Frontend setup

In another PowerShell window:

```powershell
cd frontend
Copy-Item .env.example .env
npm install
npm run dev
```

Open the Vite URL shown in the terminal, normally `http://localhost:5173`. The frontend uses `VITE_API_URL=http://localhost:8080` by default.

The implemented guest journey is:

1. Search the seeded property by dates and occupancy.
2. Select an available room type and rate.
3. Enter anonymous guest contact information.
4. Submit a reservation with an `Idempotency-Key`.
5. View the confirmation and ownership token.
6. Cancel the reservation from the same browser session.

## API contract

### Availability

```http
GET /api/v1/properties/{propertyId}/availability?checkIn=2026-09-01&checkOut=2026-09-03&adults=2
```

### Create reservation

```http
POST /api/v1/reservations
Idempotency-Key: a-unique-key-for-this-submission
Content-Type: application/json

{
  "propertyId": "00000000-0000-0000-0000-000000000001",
  "guest": { "name": "Ada Lovelace", "email": "ada@example.test", "phone": "" },
  "checkInDate": "2026-09-01",
  "checkOutDate": "2026-09-03",
  "rooms": [{
    "roomTypeId": "00000000-0000-0000-0000-000000000011",
    "ratePlanId": "00000000-0000-0000-0000-000000000021",
    "quantity": 1
  }]
}
```

The response contains an opaque `ownershipToken`. Send it as `X-Guest-Token` when reading or cancelling the reservation. The token is intentionally not derived from the guest email.

### Reservation operations

```http
GET  /api/v1/reservations/{id}
POST /api/v1/reservations/{id}/cancel
X-Guest-Token: {ownershipToken}
```

The server returns stable error codes such as `ROOM_UNAVAILABLE`, `IDEMPOTENCY_KEY_REUSED`, `REQUEST_IN_PROGRESS`, and `VALIDATION_ERROR`.

## Correctness design

- PostgreSQL inventory rows are locked with `SELECT ... FOR UPDATE` in deterministic room-type order.
- Reservation creation, guest upsert, inventory increment, reservation history, outbox insertion, and idempotency response persistence share one transaction.
- Inventory uses hotel-local date ranges `[checkIn, checkOut)`.
- Reservations are range-partitioned by `created_at`; the unpartitioned `reservation_identity` table enforces global confirmation-code and reservation-ID uniqueness.
- Cancellation locks the reservation and decrements the same inventory dates transactionally.
- The 100-client acceptance test is in `backend/internal/reservation/concurrency_integration_test.go` and expects exactly one successful reservation for one remaining unit.

## Tests and builds

Frontend:

```powershell
cd frontend
npm run build
npm test
```

Backend:

```powershell
cd backend
go test ./...
```

The concurrency integration test runs when `DATABASE_URL` is set and the migrations have been applied. It skips when no database URL is available. Docker must be running for the local PostgreSQL stack.

## Current scope

Implemented now: the core anonymous guest booking slice, database inventory correctness, idempotency, cancellation, ownership tokens, seed data, frontend booking UI, and tests.

Planned next: Redis availability caching and ETags, authenticated staff/RBAC workflows, room assignment and check-in/out, WebSockets, transactional-outbox publishing to SQS, OpenTelemetry, AWS Terraform, and analytics export.
