# 0012 — Mirror zone, delivery/snapshot views, routed shell, server-held origin credential

## Status

Accepted (records current state; branch `feat/webui-mirror-orchestration-20261214`,
reconciled against MC-Contract `cupbearer-webui.yaml` 1.2.0 and Cupbearer
`main@3a08cb1`)

## Context

Before this change the frontend switched its top-level view with a single
`useState` in `App.tsx` (refresh lost the view, nothing was linkable), the
mirror area had no UI at all, and the origin release-maintenance dialog asked
the operator to paste a distribution admin token into the browser.

## Decision

### Routing

`main.tsx` wraps the app in `BrowserRouter`; the view state is derived from the
path instead of `useState` (`frontend/src/App.tsx` — `VIEW_PATHS`,
`pathToView`, `goView`). Routes: `/` (first-run choice), `/wizard`, `/import`,
`/services` (workbench), plus three area pages `/mirrors`,
`/orchestration/deliveries`, `/orchestration/snapshots`. The session gate is
unchanged and still wraps every non-login render. Deep links work because
`internal/server/router.go` (NoRoute) already falls back to `index.html`.

Inside `/mirrors` the six workflows are **tabs, not nested routes** (search
param `?tab=`). Catalog browsing and origin release maintenance are
consolidated into one tab that reuses `DistributionArtifacts` — the artifact
catalog *is* the browse-by-project/channel view, so splitting them would mean
two components over one upstream surface.

### Credential custody (replaces browser passthrough)

The origin distribution admin token exists **only** in panel server config
(`cupbearer.distribution_admin_token`). The browser never sends it and never
sees it:

- `frontend/src/DistributionArtifacts.tsx` has no token field; it reads
  `GET /api/distribution/credential` and disables actions when
  `configured === false`, showing `guidance` instead.
- Actions carry only version, action, optional `reason`, and (for
  `deprecate`) optional `grace_seconds`; the server strips `reason` from the
  upstream body and records it in the local ledger target.
- Without a held credential the server answers 503
  `distribution_credential_missing` (`internal/server/handlers_distribution.go`).
- The status endpoint publishes
  `configured/source/fingerprint/last_used_at/last_outcome/guidance` only; the
  value is not echoed and not written to the ledger
  (`internal/server/mirror_proxy_test.go::TestDistributionCredentialNeverEchoesToken`).

### Mirror contract field names (the part that actually bites)

- Response digest is `digest` (policy view and preview result).
- The apply request binds **`preview_digest`**, and its body is
  `{patch, preview_digest, reason}` while the **preview body is the flat patch
  itself** (no `patch` wrapper) — MC-Contract
  `docs/api/openapi/cupbearer-webui.yaml`
  (`MirrorPolicyApplyRequest`, `POST /api/mirror/policy/preview`).
- `managed_by: "external"` (+ `config_source`) is how read-only is expressed;
  there is no separate `managed_externally` code upstream. The panel maps it to
  `capabilities.policy_edit === false` plus an issue, and still allows sync.
- `POST /api/mirror/nodes` answers **200** whose `data` is the handoff
  (`node_private_key`, `shown_once`); the UI shows it in a modal that can only
  be closed, and warns it cannot be re-read.

### Discretionary shapes (author-side judgement, not upstream facts)

- `storage.disk_budget_bytes` is published as `budget_bytes`;
  `low_space` is derived from any run with `outcome_class == "space_low"`.
- `exposure.mode` becomes `"none"` when the site is switched off;
  `anonymous_reads_enabled` and `origin_root_public_key` are **omitted** rather
  than guessed, because upstream exposes neither.
- Apply receipts drop `config_path` (host path leakage) and rename `run` to
  `sync_run`; delivery apply results are published as `data.execution`.
- Mirror-area responses **skip** the ledger's secret redaction on purpose: a
  node public key and the one-time private key handoff must survive intact, so
  the trade-off is `Cache-Control: no-store` on the handoff instead.
- Locally refused mirror requests use the registered code
  `invalid_mirror_request` with `data{reason, field}`; a missing
  `preview_digest`/empty patch is refused as `invalid_request{field:
  "preview_digest"}` before any upstream call.
- A policy 404 renders as `node_role: "origin"` instead of failing the page,
  and a missing `registration` section no longer reports
  `mirror_registration_unsupported` (absent is not "known to refuse").
- Ledger `data/mirror-ops.json` (0600) is write-only: no read endpoint exists.

### Corrections to earlier notes

- The claim that the WebUI hard-coded `applyEnabled = false` was **not
  reproducible** anywhere in the workspace and is discarded.
- No shipped version put the distribution token in the ledger; the removed
  browser input only ever forwarded it to this service's own `/api/*`.

## Verification

- `go build ./...`, `go vet ./...`, `go test ./... -count=1` — all green
  (incl. `internal/server` mirror/delivery/snapshot contract tests against an
  httptest stub of both upstream faces).
- `npx tsc --noEmit` and `npm run build` in `frontend/` — both exit 0.
- Locale key parity zh-CN/en verified for all nine namespaces (0 failures).
- Not verified: no live Cupbearer was attached, so the mirror tabs and the
  delivery approve/apply chain are covered by stub tests and type checks only,
  not by browser exercise against a real origin.

## Evidence

- `frontend/src/App.tsx`, `frontend/src/main.tsx` — routing.
- `frontend/src/MirrorZone.tsx`, `frontend/src/DeliveriesView.tsx`,
  `frontend/src/SnapshotsView.tsx`, `frontend/src/DistributionArtifacts.tsx`.
- `frontend/src/api.ts` — mirror/delivery/snapshot/credential request layer.
- `internal/server/handlers_mirror.go`, `internal/server/handlers_distribution.go`,
  `internal/server/mirror_proxy_test.go`.
- `frontend/src/i18n/index.ts` + `locales/{zh-CN,en}/{mirror,delivery}.json`.
- [xref] MC-Contract `docs/api/openapi/cupbearer-webui.yaml` (1.2.0),
  `docs/api/error-codes.md` (`invalid_mirror_request`).
