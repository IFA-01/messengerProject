# Messenger

A full-stack one-on-one messenger with a glassmorphism UI inspired by Telegram and iOS.
The backend is a Go REST API backed by PostgreSQL; the frontend is a React + TypeScript single-page app.

| Sign in | Chats | Mobile |
| --- | --- | --- |
| ![Login screen](docs/screenshots/login.png) | ![Messenger screen](docs/screenshots/messenger.png) | ![Mobile chat](docs/screenshots/mobile.png) |

## Features

- Registration and sign-in with bcrypt-hashed passwords and JWT authentication
- Protected API routes and protected frontend routes
- Sign-out that clears the stored token
- One-on-one chats created by the other user's username, titled with the other participant's name
- Duplicate protection: opening a chat with the same person returns the existing chat
- Chat list persisted per user and loaded on sign-in
- Sending and reading messages, with your own messages highlighted
- Glass-style UI with gradient background
- Collapsible chat list on desktop; on mobile it becomes a slide-out drawer that closes when a chat is opened

## Tech stack

| Layer | Technologies |
| --- | --- |
| Backend | Go, [chi](https://github.com/go-chi/chi) router, [pgx](https://github.com/jackc/pgx), [sqlc](https://sqlc.dev), JWT, bcrypt |
| Database | PostgreSQL, [goose](https://github.com/pressly/goose) migrations |
| Frontend | React 19, TypeScript, Vite, React Router |
| Testing | Go `testing` + `httptest`, Vitest, React Testing Library |
| Tooling | ESLint, Prettier, GitHub Actions |

## Project structure

```
.
├── cmd/app/              # API entry point: wiring, routes, graceful shutdown
├── internal/
│   ├── auth/             # password hashing and JWT helpers
│   ├── config/           # environment configuration
│   ├── handlers/         # HTTP layer: decode requests, encode responses
│   ├── middleware/       # JWT auth, request logging, panic recovery, body limit
│   ├── models/           # domain types and errors shared by all layers
│   ├── service/          # business rules, behind small store interfaces
│   ├── store/            # PostgreSQL data access, transactions, error mapping
│   ├── repository/queries/  # sqlc-generated database code
│   └── testdb/, testlog/ # helpers for tests
├── sql/
│   ├── migrations/       # goose migrations
│   └── queries/          # SQL queries compiled by sqlc
└── web/                  # React + TypeScript frontend
    └── src/
        ├── api/          # typed API client
        ├── components/   # shared components (ProtectedRoute)
        ├── hooks/        # useMediaQuery
        ├── pages/        # Login, Register, Messenger
        ├── types/        # API types
        └── utils/
```

### Backend layers

A request passes through three layers, and each depends only on the one below it:

```
handlers  ->  service  ->  store  ->  PostgreSQL
```

- **handlers** decode the request, call a service and turn the result or error into an HTTP response.
- **service** holds the rules: who may post to a chat, how a direct chat is found or created, how login hides which credential was wrong. Services depend on small interfaces, so they are unit-tested with an in-memory store.
- **store** runs the SQL, owns transactions and converts database errors such as "no rows" or a unique violation into domain errors.

Expected failures are `models.Error` values with a kind (invalid, unauthorized, forbidden, not found, conflict). One function in `handlers` maps the kind to a status code; any other error is logged and returned as a generic `500`.

### Operations

- **Logs** are structured JSON on stdout (`log/slog`): one line per request with method, path, status, size, duration and a request ID. The same ID is returned in the `X-Request-Id` response header and attached to internal errors, so a failed request can be traced. Query strings and headers are never logged.
- **Panics** in a handler are recovered, logged with a stack trace and answered with a `500`.
- **Request bodies** are limited to 1 MiB; larger ones get `413`.
- **Timeouts** are set on the HTTP server, and shutdown on `SIGINT`/`SIGTERM` lets in-flight requests finish.
- **Probes**: `/healthz` reports that the process is up, `/readyz` also checks the database.

## Getting started

### Prerequisites

- Go 1.26+
- Node.js 22+
- PostgreSQL
- [goose](https://github.com/pressly/goose) for migrations
- [sqlc](https://sqlc.dev) (only if you change SQL queries)

### 1. Configure the backend

```bash
cp .env.example .env
```

| Variable | Required | Description |
| --- | --- | --- |
| `DATABASE_URL` | yes | PostgreSQL connection string |
| `JWT_SECRET` | yes | Token signing key, at least 32 characters |
| `SERVER_PORT` | no | Port to listen on, `8080` by default |
| `CORS_ALLOWED_ORIGINS` | no | Comma-separated frontend origins allowed to call the API from a browser, `http://localhost:5173` by default |

The server refuses to start if a required variable is missing.

### 2. Run migrations

```bash
goose -dir sql/migrations postgres "$DATABASE_URL" up
```

### 3. Start the API

```bash
go run ./cmd/app
```

The API listens on `http://localhost:8080`.

### 4. Start the frontend

```bash
cd web
npm install
npm run dev
```

Open `http://localhost:5173`. In development, Vite proxies `/v1/*` requests to the API, so no CORS setup is needed.

To try a conversation, register two users (for example in a normal and a private browser window) and create a chat using the other user's username.

## API

All routes except registration and login require an `Authorization: Bearer <token>` header.

| Method | Route | Body | Description |
| --- | --- | --- | --- |
| `POST` | `/v1/users` | `{ username, nickname, email, password }` | Register a user |
| `POST` | `/v1/login` | `{ email, password }` | Returns `{ token, user }` |
| `GET` | `/v1/users/me` | | Current user |
| `GET` | `/v1/chats` | | Returns `{ chats }` for the current user |
| `POST` | `/v1/chats` | `{ username, name }` | Create a chat, or return the existing one with that user |
| `POST` | `/v1/messages` | `{ chat_id, content }` | Send a message |
| `GET` | `/v1/messages/{chatID}` | | Returns `{ messages }` for a chat you belong to |
| `GET` | `/healthz` | | Liveness probe, no authentication |
| `GET` | `/readyz` | | Readiness probe: `503` while the database is unreachable |

Errors are returned as `{ "error": "message" }`, including unknown routes; a missing or invalid token gets a plain-text `401` from the auth middleware.

## Testing

Backend:

```bash
go test ./cmd/... ./internal/...
```

The unit tests need no database. They cover the business rules in `internal/service` against an in-memory store, plus configuration, password hashing, JWT generation and validation, the middleware, the router (authentication, CORS, body limit, panic recovery), and how handlers decode requests and map errors to responses.

Integration tests run against a real PostgreSQL and are skipped unless `TEST_DATABASE_URL` is set. Point it at a separate database with the migrations applied, never at your development database:

```bash
export TEST_DATABASE_URL="postgres://postgres:postgres@localhost:5432/messenger_test?sslmode=disable"
goose -dir sql/migrations postgres "$TEST_DATABASE_URL" up
go test ./cmd/... ./internal/...
```

They cover what needs a database: the store's queries and error mapping, concurrent requests creating exactly one chat per pair, rollback of a failed chat creation, duplicate registration, login failures being indistinguishable, a full conversation through the HTTP handlers, and graceful shutdown finishing an in-flight request. Each test removes the rows it creates.

Frontend:

```bash
cd web
npm run test:run     # single run
npm test             # watch mode
npm run test:coverage
```

The frontend tests cover routing and the protected route redirect, the login flow, chat titles, sign-out and the collapsible chat list on the messenger page, the API client, and chat helpers.

GitHub Actions runs linting, both test suites (the Go tests with the race detector and a PostgreSQL service for the integration tests), and the production build on every push and pull request.

## Regenerating database code

After editing files in `sql/queries/`:

```bash
sqlc generate
```

## Roadmap

- Real-time delivery with WebSockets
- Last message preview and sorting chats by activity
- Token refresh
- Docker Compose setup
