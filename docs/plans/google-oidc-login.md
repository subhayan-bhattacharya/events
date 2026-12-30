# Life Events · Google OIDC login (Ticket 19)

Pulls **Ticket 19 (Real Google login)** ahead of the remaining Telegram tickets (`10–13`) so production (`!dev`) builds have a real authentication path before deployment. Uses the existing `users` and `sessions` schema (`D4`, `D28`, `D30`) and shares `auth.Service.CreateSession` with dev login. [Execution map](../../.scratch/api-db-layer/map.md) · [Ticket 19](../../.scratch/api-db-layer/issues/19-google-login.md) · [Dev-login design (Ticket 03)](../../.scratch/api-db-layer/issues/03-dev-login.md)

## 1. Scope

- **In scope:** `GET /api/auth/login` and `GET /api/auth/callback`, PostgreSQL-backed single-use login attempts (`state_hash`, `nonce`, `code_verifier`), browser CSRF binding cookie (`__Host-oidc-state`), Google discovery + ID-token validation with PKCE (`S256`), `email_verified` + allow-list enforcement, canonical issuer normalization, `time_zone`-preserving OIDC upsert, shared D28/D30 `__Host-session` cookie, structured `log/slog` logging (redacting all tokens/secrets), and full unit + PostgreSQL integration tests.
- **Out of scope:** Storing Google access/refresh tokens (`D27`), separate account-linking UI, removing `POST /api/auth/dev-login` from `-tags dev` builds, and Kubernetes/Traefik deployment manifests.

## 2. Settled decisions

| Area | Decision | Source |
|---|---|---|
| Identity key | Match by `(oidc_issuer, oidc_subject)`, never by email. `uq_users_email` stays as-is (collision fails rather than silently linking). | D4, Ticket 05 |
| Canonical issuer | Accept Google's `https://accounts.google.com` or `accounts.google.com` during verification; always store `"https://accounts.google.com"`. | D4, 2026-12-31 |
| Google tokens | Do not store access or refresh tokens. Request `openid email profile` only (online; no `access_type=offline`, no `hd`). | D27, 2026-12-31 |
| Who may sign in | Require `email_verified == true` and case-insensitive match against `ALLOWED_LOGIN_EMAILS`. Reject unlisted or unverified accounts with `403`. | 2026-12-31 |
| Login-attempt state | Store single-use rows in PostgreSQL (`oidc_login_attempts`, 10-minute TTL) **plus** a short-lived `__Host-oidc-state` cookie for login-CSRF browser binding. | RFC 9700, 2026-12-31 |
| Sessions & cookies | Reuse `auth.Service.CreateSession` (SHA-256 hash, 7d absolute / 24h idle) and `__Host-session; Secure; HttpOnly; SameSite=Lax; Path=/` (no `Domain`). | D28, D30, Ticket 05 |
| Repeat login `time_zone` | Add `UpsertOIDCUserByIdentity` that inserts `'Europe/Berlin'` for new users and preserves existing `time_zone` on conflict (do not change dev-login's `UpsertUserByIdentity`). | 2026-12-31 |
| Routes & dev boundary | `GET /api/auth/login` and `GET /api/auth/callback` live alongside `POST /api/auth/logout`. `POST /api/auth/dev-login` remains `-tags dev` + `APP_ENV=development` only. | Ticket 03 |
| Go libraries | `golang.org/x/oauth2` **v0.38.0** and `github.com/coreos/go-oidc/v3` **v3.22.0** (remember: `go-oidc` `Verify` does **not** check `nonce` — check it explicitly). | 2026-12-31 |
| Callback responses | On success: set `__Host-session`, clear `__Host-oidc-state`, redirect `302` to `/`. On disallowed/unverified email: `403`. On invalid/expired/mismatched state or failed token validation: redirect to `/?auth_error=<code>` (or return `400`/`401` JSON until `web/` lands — decide exact status if testing before `web/`). | 2026-12-31 |
| Env vars | `GOOGLE_OIDC_CLIENT_ID`, `GOOGLE_OIDC_CLIENT_SECRET`, `GOOGLE_OIDC_REDIRECT_URL`, `ALLOWED_LOGIN_EMAILS` (comma-separated). Local dev uses `.env`; production uses Kubernetes Secrets. | 2026-12-31 |

## 3. PostgreSQL schema (`00004_oidc_login_attempts.sql`)

```mermaid
erDiagram
    oidc_login_attempts {
        bytea state_hash PK "SHA-256 of raw state token"
        text nonce "Random 256-bit base64url nonce"
        text code_verifier "PKCE verifier (RFC 7636)"
        timestamptz created_at "Default now()"
        timestamptz expires_at "10 minutes after creation"
        timestamptz consumed_at "Nullable; set once on callback"
    }
```

- **Why a separate table without a FK to `users`:** Login starts before the user is authenticated.
- **Why hash `state`:** Same pattern as `sessions.token_hash` (`D28`) — a database read never exposes a live callback state token.
- **Why keep `nonce` and `code_verifier` readable:** Both must be sent/compared verbatim on callback (Google ID token `nonce` claim and token-endpoint PKCE `code_verifier`).
- **Index:** `idx_oidc_login_attempts_expiry ON oidc_login_attempts (expires_at)` for cheap periodic/opportunistic cleanup of expired rows.
- **Atomic single-use consumption (`api/db/queries/auth.sql`):**
  ```sql
  -- name: ConsumeOIDCLoginAttempt :one
  UPDATE oidc_login_attempts
  SET consumed_at = @now::timestamptz
  WHERE state_hash = @state_hash
    AND consumed_at IS NULL
    AND expires_at > @now::timestamptz
  RETURNING nonce, code_verifier;
  ```
- **Additional sqlc queries:**
  - `CreateOIDCLoginAttempt :exec` — inserts `state_hash`, `nonce`, `code_verifier`, `expires_at`.
  - `DeleteExpiredOIDCLoginAttempts :exec` — deletes rows where `expires_at <= @now::timestamptz` (opportunistically run on login or future cleanup).
  - `UpsertOIDCUserByIdentity :one` — inserts with `time_zone = @default_time_zone` (`Europe/Berlin`) and updates only `email` and `display_name` on conflict with `uq_users_oidc_identity`.

## 4. Protocol flow

Reference specs: [Google OpenID Connect](https://developers.google.com/identity/openid-connect/openid-connect) · [Google discovery](https://accounts.google.com/.well-known/openid-configuration) · [OIDC Core 1.0 §3.1.3.7](https://openid.net/specs/openid-connect-core-1_0.html) · [RFC 9700](https://www.rfc-editor.org/rfc/rfc9700.html) · [RFC 7636](https://www.rfc-editor.org/rfc/rfc7636.html) · [MDN Set-Cookie](https://developer.mozilla.org/en-US/docs/Web/HTTP/Reference/Headers/Set-Cookie)

1. **`GET /api/auth/login`:**
   - Generate cryptographically random `state` (32 bytes, base64url) and `nonce` (32 bytes, base64url).
   - Generate PKCE `code_verifier` via `oauth2.GenerateVerifier()` (RFC 7636).
   - Store `{state_hash: sha256(state), nonce, code_verifier, expires_at: now + 10m}` via `CreateOIDCLoginAttempt`.
   - Set `__Host-oidc-state=<raw state>; Secure; HttpOnly; SameSite=Lax; Path=/api/auth/callback; Max-Age=600` (no `Domain`).
   - Redirect `302` to Google's `authorization_endpoint` (from discovery doc) with `state`, `nonce`, `code_challenge` (`S256` via `oauth2.S256ChallengeOption(verifier)`), `scope=openid email profile`, and exact configured `redirect_uri`.
2. **User authenticates at Google** and is redirected back to `GET /api/auth/callback?code=...&state=...` (or `?error=...&state=...`).
3. **Clear `__Host-oidc-state` immediately** on every callback response (matching `Path=/api/auth/callback`, `Max-Age=-1`, `Secure`, `HttpOnly`, `SameSite=Lax`).
4. **Handle provider error:** if `?error=` is non-empty (e.g. `access_denied`), log reason at `WARN` (without `code`/`state`) and reject/redirect with `auth_error=access_denied`.
5. **Login-CSRF & single-use state check:**
   - Read `state` query param and `__Host-oidc-state` cookie; require both non-empty and equal using `subtle.ConstantTimeCompare`.
   - Atomically consume `sha256(state)` via `ConsumeOIDCLoginAttempt`. If missing, already consumed, or expired (`pgx.ErrNoRows`), fail without calling Google.
6. **Token exchange (outside any DB transaction):**
   - Exchange `?code=` at Google's `token_endpoint` using `oauth2.VerifierOption(attempt.CodeVerifier)` (with an outbound HTTP timeout context, e.g. 10s).
   - Extract `id_token` from the token response; fail if absent.
7. **ID-token verification (local, never `tokeninfo`):**
   - Verify signature against Google's `jwks_uri`, `aud == clientID`, `iss` in `{https://accounts.google.com, accounts.google.com}`, and `exp` via `go-oidc`'s `IDTokenVerifier.Verify`.
   - Explicitly compare `idToken.Nonce` against `attempt.Nonce` using `subtle.ConstantTimeCompare`.
   - Parse claims: `email`, `email_verified`, `name`, `sub`, `iss`. Require `sub != ""`, `email != ""`, and `email_verified == true`.
8. **Allow-list check:**
   - Normalize email (`strings.ToLower(strings.TrimSpace(email))`). If not in the configured `ALLOWED_LOGIN_EMAILS` set, log `WARN` (without email if keeping logs minimal, or generic denial) and return `403`.
9. **Identity upsert & session creation:**
   - Normalize issuer to `"https://accounts.google.com"`.
   - Call `UpsertOIDCUserByIdentity` (keyed by `(issuer, sub)`; preserves existing `time_zone`; sets `Europe/Berlin` on first login). Map `uq_users_email` unique violation to an explicit conflict/error (never merge accounts by email).
   - Call existing `auth.Service.CreateSession(ctx, userID)`.
   - Set `__Host-session` cookie with D30 attributes and redirect `302` to `/`.

## 5. Logging hygiene

Reuse `internal/logging` and `httpapi.RequestLogger`.
- **Log:** `login started`, `login attempt consumed`, `callback rejected` (with categorical reason: `missing_state_cookie`, `state_mismatch`, `invalid_state`, `provider_error`, `exchange_failed`, `invalid_id_token`, `nonce_mismatch`, `email_unverified`, `email_not_allowed`, `email_conflict`), `user upserted` (`user_id`), `session created` (`user_id`, `expires_at`).
- **Never log:** `code`, `state`, `state_hash`, `nonce`, `code_verifier`, `id_token`, `access_token`, `GOOGLE_OIDC_CLIENT_SECRET`, raw `Cookie` headers, or query strings.

## 6. Build steps (for `/teach`)

1. **Schema & sqlc** *(agent writes, user reviews)*: add `api/db/migrations/00004_oidc_login_attempts.sql`, extend `api/db/queries/auth.sql`, verify `migrate-up`/`down`/`up` and `make sqlc`.
2. **Dependencies & config** *(user approves/runs)*: add `golang.org/x/oauth2` v0.38.0 and `github.com/coreos/go-oidc/v3` v3.22.0; update `.env.example`; load & validate OIDC env vars (fail fast on missing/empty values in `!dev` builds; allow omitting in `-tags dev` if unused locally — confirm during Step 2).
3. **Repository layer**: extend `auth.SessionRepository` (or `OIDCRepository`) with `CreateLoginAttempt`, `ConsumeLoginAttempt`, `DeleteExpiredLoginAttempts`, and `UpsertOIDCUser`, plus PostgreSQL rollback tests.
4. **OIDC client interface & auth service**: wrap discovery/exchange/ID-token verification behind a small interface (so tests stay 100% offline with `oidc.StaticKeySet` and a fake HTTP/OAuth client); implement `StartGoogleLogin` and `CompleteGoogleLogin` with explicit `nonce`, `email_verified`, allow-list, and issuer normalization.
5. **HTTP handlers & routing**: add `GoogleLoginHandler` and `GoogleCallbackHandler` in `internal/httpapi`, wire `GET /api/auth/login` and `GET /api/auth/callback` in `cmd/api/main.go`, verify `!dev` builds exclude `POST /api/auth/dev-login`.
6. **Tests & verification**: full unit + integration suite, optional live Google Cloud Console test (use the `wizard` skill for Console setup only you can do), and `reviewer` pass.

## 7. Test matrix

- **Repository (PostgreSQL 17):** create & consume returns `nonce` + `code_verifier`; second consume fails; expired attempt fails; `UpsertOIDCUser` inserts `Europe/Berlin`, updates `email`/`display_name` on repeat `(issuer, sub)` while preserving a customized `time_zone`, and fails cleanly on `uq_users_email` conflict for a different `sub`.
- **Service (offline fake + `StaticKeySet`):** happy path (normalizes `accounts.google.com` and `https://accounts.google.com`); wrong `nonce`; wrong `aud`; expired token; unknown `kid`/bad signature; missing `email_verified` or `false`; email not in allow-list (`403`); case-insensitive allow-list match; repeat login with changed email updates profile on same `user_id`; PKCE `code_verifier` forwarded to exchange.
- **HTTP handlers & routes:** `/login` sets `__Host-oidc-state` cookie (`Secure`, `HttpOnly`, `SameSite=Lax`, `Path=/api/auth/callback`) and redirects `302`; `/callback` clears cookie on both success and failure; missing/mismatched state cookie rejects before hitting exchange; provider `?error=access_denied` handled cleanly; logs never contain `code`, `state`, `nonce`, `code_verifier`, or `id_token`; `!dev` build has no `/api/auth/dev-login`.

## 8. Done when

- `GET /api/auth/login` redirects to Google with PKCE (`S256`), `state`, and `nonce`, and persists a hashed login attempt in PostgreSQL.
- `GET /api/auth/callback` enforces CSRF cookie match, single-use DB consumption, token exchange with `code_verifier`, local ID-token validation including `nonce`, `email_verified`, and `ALLOWED_LOGIN_EMAILS`, upserts by `(issuer, subject)` preserving `time_zone`, and sets the D28/D30 `__Host-session` cookie.
- `!dev` builds contain Google login and exclude dev login.
- From `api/`: `make migrate-up`, `make migrate-down`, `make migrate-up`, `make sqlc`, `go build ./...`, `go build -tags dev ./...`, `go vet ./...`, and full Docker `go test -count=1 ./...` and `go test -count=1 -tags dev ./cmd/api ./internal/httpapi` all pass.
