# 0002 — Dependencies and Data Flow

## Status

Accepted (records current state)

## Context

The service is a thin host around data owned by HA-Cupbearer. It
consumes the Cupbearer's `/api/v1/*` surface.

## Decision

Record the verified dependency and data-flow shape:

- **Upstream: HA-Cupbearer (hard dependency).**
  `cupbearer.base_url` (default `http://127.0.0.1` + `:2700`,
  `internal/models/config.go::DefaultConfig`). The client calls exactly
  three endpoints (`internal/cupbearer/client.go::Healthz`,
  `internal/cupbearer/client.go::Manifest`,
  `internal/cupbearer/client.go::Projects`):
  - `GET /api/v1/healthz` (proxied as `GET /api/cupbearer/healthz`)
  - `GET /api/v1/manifest` (proxied as `GET /api/cupbearer/manifest`)
  - `GET /api/v1/projects` (the binary-only projection; consumed by
    `GET /api/projects` and by the deployment/precheck/initialize handlers)
  HTTP client timeout is 10 seconds (`internal/cupbearer/client.go::NewClient`).
  Cupbearer unreachable → the affected endpoints return 502
  (`internal/server/handlers.go::GetProjects`).
- **Local state: one JSON file.** Per-project `deploy_dir`/`port` settings in
  `state.projects_path` (default `./data/projects.json`,
  `internal/models/config.go::DefaultConfig`), loaded and saved as a whole
  (`internal/state/store.go::Load`, `internal/state/store.go::Save`). Note:
  `Save` writes the file directly without temp-file + rename
  (`internal/state/store.go::Save`) — not atomic; recorded as-is.
- **Frontend build artifact.** The Go server serves `server.frontend_dist`
  (default `./frontend/dist`, `internal/models/config.go::DefaultConfig`).
  `frontend/dist` is git-ignored and **not committed**; a local `npm install
  && npm run build` (React 19 + Vite 7, `frontend/package.json`) or the
  Docker multi-stage build (`Dockerfile:L5-L19 fp=40fd5a7b`) must produce it. Without it
  the server still runs but answers 503 with a build hint for non-API routes
  (`internal/server/router.go::NewRouter`).
- **No database, no Redis, no auth provider** — the only runtime dependency
  beyond the Cupbearer is the local filesystem.

## Consequences

- Starting the Cupbearer first is a real prerequisite: without it the project
  list is unavailable (the quick-start step said so at `README.md:L18-L18 @ 6f718d2`
  before `9baa49c` rewrote the README opening).
- Losing `data/projects.json` loses all saved deploy dirs/ports; there is no
  backup mechanism.
- Download URLs shown in the UI are built by joining `cupbearer.base_url`
  with `/api/v1/artifacts/<project>/<download_path>`
  (`internal/server/handlers.go::buildDownloadURL`); they point browsers
  **directly at the Cupbearer**, not through this service.
- The `/api/config` endpoint returns the whole runtime config to any caller
  (`internal/server/handlers.go::GetConfig`); it contains no secrets today,
  but the endpoint is unauthenticated (see 0001).

## Evidence

- `internal/cupbearer/client.go::Healthz`, `internal/cupbearer/client.go::Manifest`,
  `internal/cupbearer/client.go::Projects` — endpoints;
  `internal/cupbearer/client.go::NewClient` — timeout.
- `internal/server/handlers.go::GetCupbearerHealthz`,
  `internal/server/handlers.go::GetCupbearerManifest`,
  `internal/server/handlers.go::GetProjects` — cupbearer proxies and project view.
- `internal/state/store.go::Load`, `internal/state/store.go::Save` — projects.json load/save.
- `internal/models/config.go::DefaultConfig` — defaults.
- `internal/server/router.go::NewRouter` — SPA fallback and 503 hint.
- `frontend/package.json` — React 19 / Vite 7 / `tsc && vite build`.
- `Dockerfile:L5-L19 fp=40fd5a7b`, `Dockerfile:L36-L37 fp=ef2e13fc` — frontend build stage and copy.
