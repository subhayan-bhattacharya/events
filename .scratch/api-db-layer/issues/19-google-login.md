# Chunk 11: Real Google login

Type: task
Status: open
Blocked by:

## Plan

[Google OIDC login plan](../../../docs/plans/google-oidc-login.md) (pulled ahead of tickets 10–13 on 2026-12-31 so production builds can authenticate).

## Question

Replace the dev login with Google OIDC.

## Design decisions (agreed 2026-12-31)

- Require `email_verified == true` and case-insensitive match against `ALLOWED_LOGIN_EMAILS` (`403` for unlisted/unverified accounts).
- Store single-use login attempts (`state_hash`, `nonce`, `code_verifier`, 10-minute TTL, `consumed_at`) in PostgreSQL (`00004_oidc_login_attempts.sql`), bound to the initiating browser with a short-lived `__Host-oidc-state` cookie (`Secure; HttpOnly; SameSite=Lax; Path=/api/auth/callback`).
- Accept `https://accounts.google.com` or `accounts.google.com`; always store canonical `"https://accounts.google.com"`.
- Adopt `golang.org/x/oauth2` v0.38.0 and `github.com/coreos/go-oidc/v3` v3.22.0; explicitly verify `nonce` (not checked by `go-oidc` `Verify`).
- Scopes `openid email profile`, online only (D27), no `hd`.
- Add `UpsertOIDCUserByIdentity` defaulting new users to `Europe/Berlin` and preserving existing `time_zone` on conflict; keep `uq_users_email` as-is (D4).
- Env vars: `GOOGLE_OIDC_CLIENT_ID`, `GOOGLE_OIDC_CLIENT_SECRET`, `GOOGLE_OIDC_REDIRECT_URL`, `ALLOWED_LOGIN_EMAILS`.
- Success redirects `302` to `/` after setting `__Host-session` and clearing `__Host-oidc-state`.

## Done when

- Login redirects to Google; the callback at `/api/auth/callback` validates state, nonce, PKCE verifier, and ID token
- A user is matched by issuer and subject, not by email, preserving `time_zone` on repeat login
- Unverified or non-allow-listed accounts are rejected with `403`
- The session cookie is set per D28/D30
- Dev login is absent from production builds

## Plan decisions to check

D4, D27, D28, D30
