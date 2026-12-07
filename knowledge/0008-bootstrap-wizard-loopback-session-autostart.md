# 0008 — One-Click Bootstrap Wizard, Loopback Session, Cupbearer-Supervised Form (2026-11-12)

## Status

Accepted (implemented + measured in the Cupbearer's clean-environment E2E)

## Context

The author ruled that first-run initialization must be "one entry, one click"
and live in THIS panel (the Cupbearer's operation surface), with the Cupbearer
auto-launching the panel so operators never deploy it separately. This entry
records the WebUI side of that work; the engine semantics are normative in
HA-Cupbearer
`knowledge/0016-first-run-bootstrap-mv-autostart-infra.md`.

## Decision

### Wizard (`frontend/src/WizardView.tsx` + `frontend/src/wizard/`)

First-use wizard, default tab ("首次使用向导"); the advanced
"编排操作（高级）" tab stays as the direct entry for experienced users.
Seven steps (`frontend/src/wizard/state.ts::STEP_ORDER`): deploy path
(explicit single choice bare-metal/container — one deployment walks one
path, and the choice drives which target forms/execution entry render) →
environment self-check (aggregates the read-only endpoints; 503 and probe
failures become checklist items with an actionable next step) → secrets &
initialization (the original bootstrap form — infra cards with BOTH
connection forms and one-click launch, the six public URLs as the only
human inputs, preview (`POST /api/bootstrap/plan`) and one-click run
(`POST /api/bootstrap/run`) with per-step progress, masked fingerprints,
notes, retry-as-resume; target forms follow the chosen path, no more dual
checkboxes; since contract 1.6.0 a database-conflict disposition — three
selectable cards skip/reuse/takeover with plain-language consequences, skip
preselected and reasoned, reuse revealing a required existing-password
field, plus full admin connection / MySQL / Redis host-port overrides in the
advanced section, so a pre-existing app account on a different password is
resolved explicitly instead of failing mid-run) → artifact sources
(declared `artifact_source` per project
since contract 1.5.0, four-source prerequisite guide, manifest-gap /
validation-failure detection with schema pointers and an in-UI
deploy-manifest skeleton generator with inferred scan roots) → preflight
(blockers carry per-name next actions) → execute (bare-metal deploy runs
with dry-run default, or the container stack trigger) → health
confirmation (declared=active + healthy as the terminal check). Every step
goes back, can be skipped (tracked and shown), and explains why it exists.
Wizard state (current step + human inputs) persists in localStorage
(`webui-wizard-state-v1`) so refresh/reopen resumes; backend run records stay
the server's resume mechanism. The whole panel is keyboard-operable:
Enter/Space on a focused button/checkbox activates it through an explicit
app-level keydown handler (`frontend/src/App.tsx`) that adopts the default
action (preventDefault first, so normal browsers never double-fire).
Client-side blocking: empty/invalid URLs
show plain-language errors on submit attempt; server-side field errors
(upstream 400 `data.field_errors`) render as a blocker list. URL validation
branches on form (`frontend/src/wizard/BootstrapStep.tsx::classifyUrl`):
loopback + port is a valid local-practice address (never blocked by a
domain-format rule), distinct from a public domain. Advanced
section collapsed (external-MySQL admin password; everything else
backend-derived).

The six public-URL fields prefill local defaults instead of opening empty
(`BootstrapStep.tsx::PUBLIC_URL_FIELDS`): each default is loopback + the
service's default port taken from the Cupbearer config templates — the
single source of truth is HA-Cupbearer `internal/bootstrap/render.go`'s
variable dictionary (`HRPAUTH_PORT=2778`, `YGG_PORT=2770`,
`HASKINPROXY_PORT=2702`, `WINNERPROXY_PORT=2777`,
`CUPBEARER_WEBUI_PORT=2771`, `WEBUI_PORT=8080`), matching
`deploy/.env.example` and `deploy/docker-compose.yml`. (The panel's port was
unified onto 2771 — its bare-metal production port; the former `18081` was a
typo. `WEBUI_PORT=8080` is the HRPAuth frontend, a different service.)
Prefill only fills
EMPTY fields (persisted / human-edited values are never overwritten); a
"恢复默认" button explicitly resets all six. Every field labels its service,
when it is used, and how to fill it for local practice; production replaces
them with real domains. If a template port ever changes, update
`PUBLIC_URL_FIELDS` and this entry together.

Password fields prefill under the same "fill empty fields only" discipline
when adopting/reusing pre-existing instances (contract 1.7.0). On step load
the wizard asks `POST /api/bootstrap/credential-hints` (proxied like the
other bootstrap endpoints, deploy-token injected server-side) and prefills
the reuse existing-password, the advanced MySQL admin password, and the
advanced Redis password — each only when the backend found a credential THIS
tool generated and can still trace, verified against the target account.
Every prefilled field shows a source badge
(`frontend/src/wizard/BootstrapStep.tsx::CredentialHintNote`; managed
container env / this instance's state / this instance's `.env` / historical
artifacts, with the concrete provenance); the
badge disappears once the value is edited. When nothing traceable is found
the fields show contextual copy instead of staying blank (managed-but-
unreadable vs external-instance), and the infra cards carry the same notes.
A "重新探测凭据预填" button re-runs the detection after target-address
changes. The backend never echoes external/unverifiable passwords and
audit-logs every plaintext echo (semantics normative in HA-Cupbearer
`knowledge/0016-first-run-bootstrap-mv-autostart-infra.md`).

### Proxy layer (`internal/server/handlers_bootstrap.go`)

`/api/bootstrap/*` mirrors the Cupbearer's `/api/v1/deploy/bootstrap/*`
(contract: ha-cupbearer.yaml v1.7.0) with the established pattern:
server-side token injection (`X-Deploy-Token`), raw `data` passthrough,
typed upstream-error translation, request log metadata only. Infra one-click
endpoints get a 5-minute client timeout (they wait for real readiness).

### Loopback session (`server.loopback_session`, config additive)

Default false (zero regression for standalone deployments). When true — the
form generated by the Cupbearer's WebUI manager — requests from loopback
addresses skip the login gate (`authMiddleware`, `SessionStatus` report
`auth_required=false` to them). Trust model: the panel is pinned to
127.0.0.1 in this form; loopback trust equals the operator's local/SSH-tunnel
access, the same level as the historical no-token mode. The deploy token is
still injected server-side into mutating proxy calls and never reaches the
browser; the Cupbearer's endpoints stay fail-closed regardless.

### Proxy trust & cookie hardening (`server.trusted_proxies`, `server.cookie_secure`)

Loopback exemption decides by `Context.ClientIP()`, so who is "loopback" is
only as trustworthy as gin's proxy handling. gin's default trusts ALL proxies
(`ClientIP()` parses `X-Forwarded-For`), which let a forged
`X-Forwarded-For: 127.0.0.1` masquerade as loopback and skip login — harmless
while bound to 127.0.0.1, a one-shot bypass once bound to 0.0.0.0 or placed
behind a reverse proxy. `NewRouter` therefore calls
`SetTrustedProxies(nil)` by default (`internal/server/router.go`): no proxy is
trusted, `ClientIP()` is the direct remote address, and the XFF header is
ignored. A reverse-proxy deployment must set `server.trusted_proxies` to the
proxy's IP/CIDR explicitly, AND that proxy must overwrite `X-Forwarded-For`
with the real client IP while the firewall admits only the proxy origin —
otherwise spoofing rights are handed to anyone who can connect directly. An
invalid CIDR fails startup loud (security config is never silently ignored).
Locked by `internal/server/auth_security_test.go` (spoofed XFF rejected
without trusted proxies; honored only from a configured proxy; genuine
loopback still exempt).

Session cookie `Secure` is `server.cookie_secure` (default false for local
HTTP; set true when exposing over HTTPS); `HttpOnly` is always on.

Login rate limiting is deliberately NOT added: the credential is a 64-hex
(256-bit) deploy token compared in constant time, so online brute force is
impractical; a lockout/backout layer would add denial-of-service surface for
no realistic gain. Revisit only if the credential model ever weakens.

### Cupbearer-supervised lifecycle (WebUI side responsibilities)

The WebUI needs nothing special to be supervised: it reads `config.yaml` from its
working directory (generated by the Cupbearer: listen address,
`cupbearer.base_url`, `cupbearer.token`, `frontend_dist`,
`loopback_session: true`), serves the frontend from `frontend_dist`, and
exposes `/healthz` for the supervisor's probes. Shutdown on SIGTERM is
graceful (gin server exit). Standalone form (compose service or manual) is
unchanged.

## Consequences

- Measured E2E (clean environment, 2026-11-12): panel auto-launched by the
  Cupbearer (managed child, pid reported at `/api/v1/deploy/webui`),
  no login screen on loopback, wizard one-click ran infra → secrets →
  databases → keys → `.env` → renders; composed service stack came up healthy
  against the ha-infra MySQL/Redis; re-run fully idempotent; mid-run kill resumed.
- The supervised WebUI's deploy token comes from the Cupbearer's credentials
  file (auto-generated there on first start) — operators never type it.
- The legacy `BootstrapView.tsx` was removed (2026-11-12) once the wizard
  replaced it; its backend endpoints stay for compatibility this revision.
  The old WIP knowledge entries (0001/0004/0006) are archival snapshots with
  anchors demoted to plain text.

## Evidence

- `frontend/src/WizardView.tsx` — wizard page.
- `frontend/src/wizard/BootstrapStep.tsx::CredentialHintNote` — credential
  prefill badge and contextual empty-state copy.
- `internal/server/handlers_bootstrap.go` — proxy endpoints.
- `internal/server/auth.go::loopbackTrusted` — loopback session gate.
- `internal/models/config.go::ServerConfig.LoopbackSession` — config field.
- `internal/server/router.go::NewRouter` — proxy-trust setup (`SetTrustedProxies`).
- `internal/models/config.go::TrustedProxies`, `::CookieSecure` — hardening fields.
- `internal/server/auth_security_test.go::TestXFFSpoofRejectedWithoutTrustedProxies`
  — XFF-spoof / trusted-proxy / cookie-Secure regression locks.
- Cupbearer side: HA-Cupbearer
  `knowledge/0016-first-run-bootstrap-mv-autostart-infra.md`.
