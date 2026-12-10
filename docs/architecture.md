# Life Events architecture

## HTTP routes and data flow

```mermaid
flowchart TD
    Client["HTTP client"] --> Router["Go router · cmd/api"]
    Router -->|"POST /api/auth/dev-login (dev build)"| DevLogin["Dev login handler · httpapi"]
    Router -->|"POST /api/auth/logout"| Logout["Logout handler · httpapi"]
    DevLogin -->|"DevLoginService"| Service["Auth service · auth.Service"]
    Logout -->|"LogoutService"| Service
    Service -->|"auth.Repository"| Repo["Session repository · auth.SessionRepository"]
    Repo -->|"Typed query parameters"| Queries["Generated sqlc queries · internal/db"]
    Queries -->|"SQL via pgx pool"| DB[("PostgreSQL 17 · users and sessions")]
    Router -->|"GET /api/healthz"| Health["Health handler"]
    Health -->|"Ping via pgx pool"| DB
```

| Boundary | Contract |
| --- | --- |
| Client → HTTP | Dev login requires a `dev` build, `APP_ENV=development`, an empty body and `Origin: http://localhost:8080`; success returns `204` and sets `__Host-session`. Logout requires the exact build `Origin` (`https://events.poulomi-subhayan.click` in normal builds, `http://localhost:8080` in `dev` builds), revokes any presented session cookie, clears `__Host-session`, and returns `204`. Health returns JSON with `200` (`ok`) or `503` (`unavailable`). |
| HTTP → auth service | `DevLogin` takes the server-configured profile (`DevUserConfig`) and returns the raw token and expiry (`TokenData`) for the cookie. `Logout` takes the raw cookie token (no-op if empty) and deletes its hashed session row. |
| Auth service → repository | `UpsertUser` creates or updates the fixed identity (issuer `dev`, subject `local`) and returns the user UUID. `InsertSession` saves the token's SHA-256 hash, user UUID and expiry. `DeleteSession` removes a session by SHA-256 token hash. |
| Repository → PostgreSQL | The repository converts auth types into sqlc parameters and maps query results back. `sessions.user_id` references `users.id`. |

Local Compose runs goose migrations before starting the API. [Compose configuration](../docker-compose.yml)

## Interface contracts

```mermaid
classDiagram
    direction TB
    class DevLoginHandler["httpapi.DevLoginHandler"]
    class LogoutHandler["httpapi.LogoutHandler"]
    class RequireSession["httpapi.RequireSession"]
    class DevLoginService["auth.DevLoginService"] {
        <<interface>>
        DevLogin(ctx, config DevUserConfig) TokenData, error
    }
    class LogoutService["httpapi.LogoutService"] {
        <<interface>>
        Logout(ctx, rawToken string) error
    }
    class SessionAuthenticator["httpapi.SessionAuthenticator"] {
        <<interface>>
        AuthenticateSession(ctx, rawToken string) AuthenticatedSession, error
    }
    class Service["*auth.Service"] {
        CreateSession(ctx, userID uuid.UUID) TokenData, error
    }
    class Repository["auth.Repository"] {
        <<interface>>
        UpsertUser(ctx, identity UserIdentity) uuid.UUID, error
        InsertSession(ctx, details TokenDetails) error
        AuthenticateSession(ctx, tokenHash []byte, now time.Time) AuthenticatedSession, error
        DeleteSession(ctx, tokenHash []byte) error
    }
    class SessionRepository["*auth.SessionRepository"]
    DevLoginHandler ..> DevLoginService : requires
    LogoutHandler ..> LogoutService : requires
    RequireSession ..> SessionAuthenticator : requires
    DevLoginService <|.. Service
    LogoutService <|.. Service
    SessionAuthenticator <|.. Service
    Service ..> Repository : requires
    Repository <|.. SessionRepository
```

A hollow triangle points to an interface the concrete type implements. `ctx` is a `context.Context` in every method.

## Session verification

`RequireSession` is currently exercised in unit and full HTTP+PostgreSQL tests and is ready to wrap upcoming protected routes. It passes the raw cookie token to the auth service, which sends the SHA-256 hash and current time to the repository. SQL refreshes `last_seen_at` and returns the user profile and expiry as long as the session is within its 24-hour idle limit and seven-day lifetime. The middleware passes `AuthenticatedSession` in the request context, returns `401` for a missing or invalid session, or returns `500` for a backend error.

[Route wiring](../api/cmd/api/main.go) · [Dev route](../api/cmd/api/devroutes_dev.go) · [Logout handler](../api/internal/httpapi/logout.go) · [Session middleware](../api/internal/httpapi/session.go) · [Auth service](../api/internal/auth/service.go) · [Repository](../api/internal/auth/repository.go) · [SQL](../api/db/queries/auth.sql) · [Schema](../api/db/migrations/00001_users_sessions.sql)
