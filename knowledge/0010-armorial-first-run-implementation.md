# 0010 — Armorial first-run: what this panel implements, and what it does not

## Status

Partially implemented (2026-12-07; adoption-gap, static-handoff,
execution-ledger, container-review and post-setup surfaces added the same
day). This entry records the **current state** of
the Armorial first-run work in this repository against the specification in
[0009](0009-armorial-first-run.md). It is not a feature announcement: the
project is explicitly a work in progress and is not covered by MC-Contract
(see [README](README.md)).

## Context

[0009](0009-armorial-first-run.md) specifies the Armorial first-run flow:
bare-metal deployment and container entry points, a four-source import
inspector, one shared settings form for adoption and restore, service
selection with dependency closure and locked entries, credential rotation,
per-site hosting, and a branch-specific completion receipt.

The specification assigns parts of the flow to **other owners** and says so
explicitly (§Implementation boundaries): MC-Contract registration, the Core
OAuth rotation implementation, the Cupbearer-side restore journal and
per-site activation, the supervisor provisioning, and the Armorial WebUI base
artifact. This entry therefore covers **only what this panel can own and
verify locally**, and lists the rest as blocked on external work.

> **Note on the spec version.** This entry was written against 0009 as it
> stood at `191fb98`. Upstream then grew the spec in `0eb1c60`
> ("Specify first-run handoffs, Compose screens and post-setup settings"),
> which added four sections: *Adoption gaps and external handoffs*,
> *Import and execution screens*, *Container setup screens — proposed first
> version* and *Post-setup settings — proposed first version*, and turned the
> container entry from "deferred" into a specified Compose branch. Nothing in
> the implementation contradicts the growth — the new material is additional
> scope — but the new items are recorded as not implemented below.

## What this panel now implements

### 1. Operation ledger and branch-specific receipt

`internal/state/operations.go:36` — `OperationsStore` persists first-run
operations to `state.operations_path` (default `./data/operations.json`).
Writes are atomic (temp file + rename) with mode `0600`.

`internal/server/handlers_operations.go` exposes four endpoints, wired in
`internal/server/router.go:110`:

| Endpoint | Behaviour |
|---|---|
| `POST /api/operations` | Creates an operation, or **resumes** an existing one. Resuming is what makes a refresh, a double submit, a dry run or a failed health check continue under the same operation ID instead of producing a second one (`handlers_operations.go:286`). |
| `GET /api/operations/{id}` | Reads the operation back (refresh resumes by ID). |
| `GET /api/operations/{id}/receipt}` | Returns the receipt only when the operation is completed and carries a non-empty homepage. |
| `POST /api/operations/{id}/complete` | Registers the receipt. The operation identity and branch come from the server-side record; the request body cannot rewrite them (`handlers_operations.go:257`). The homepage must be an absolute http/https URL and must not be the panel's own login address (`handlers_operations.go:230`, `handlers_operations.go:394`). |

### 2. Corrected completion semantics

`internal/server/handlers_setup.go:77` — `GET /api/setup` previously treated
"any historical successful deploy run" or "any imported project" as proof that
the instance is set up. Now, **as soon as the instance has any operation
record**, completion means only: an operation with status `completed` and a
non-empty homepage (`handlers_setup.go:86`). A dry run, a preview, an
unrelated historical deployment, or a single successful file registration in a
larger restore no longer completes the flow.

Instances that have **never** run the new flow keep the legacy marker-based
judgement (`handlers_setup.go:98`) so existing installations do not fall back
into the wizard.

### 3. Secret redaction

`internal/server/secrets.go:81` — `redactSecrets` rewrites any response body
on its way to the browser: keys whose name contains `password`, `secret`,
`token`, `api_key` or `key` (case-insensitive) have their value replaced by
`opaque:<sha256 前 8 位>`. Values that are already opaque references are kept
as-is so a redaction pass does not break the reference. The same rule applies
recursively inside nested objects and arrays.

It is applied to the orchestration and bootstrap passthrough responses
(`internal/server/handlers_orchestration.go`), which is where the plan, run
and status bodies come from. The server-side outbound `X-Deploy-Token`
injection in `internal/cupbearer/client.go` is untouched — redaction applies
to the browser-facing response only.

`internal/server/handlers_operations.go` additionally redacts the operation
draft before it is persisted, so a plaintext credential never reaches disk.

Known gap: `/api/bootstrap/credential-hints` is deliberately **not** redacted
— it is the existing "reuse the stored password" prefill outlet from
[0008](0008-bootstrap-wizard-loopback-session-autostart.md), and 0009 does
not name it.

### 4. Shared settings form: resolve, preview, apply

`internal/settings/` implements the four-level field priority of 0009
§One settings form:

1. the operator's latest explicit edit in this draft;
2. an explicit deployment override in the root instance manifest;
3. the value read from the service configuration;
4. a declared default.

A field that resolves to none of them is `unresolved`; only a genuinely
unresolved **required** field becomes a blocker. Secret fields are masked in
the preview and never carry an old value.

`internal/settings/preview.go:40` — `Preview` is side-effect free: it writes
no file, starts no service, creates no credential and touches no database.
It returns a `revision` computed over the inputs **and** the content digest
of every source configuration that was read, so a changed source
configuration invalidates the preview.

`internal/settings/apply.go:23` — `Apply` recomputes the preview and
compares it with the submitted `preview_revision` before writing anything.
A mismatch is refused (`409`, `stale_preview`). A plan with **zero changes**
writes CB inventory only and leaves running processes alone
(`inventory_only=true`). Otherwise only the configuration files declared by
the service manifest are written, the target must stay inside the allowed
write roots, and unrelated keys plus unset optional fields are preserved. The
engine never starts or stops a process, never writes a database and never
generates or rotates a credential; reloads and restarts are returned as
pending actions for the operator.

### 5. Service selection, dependency closure and SDK capability

`internal/settings/selection.go:306` — `ResolveSelection` resolves the
transitive closure of required dependencies from the selected version of each
service manifest. `hrpauth` (Armorial Core) and the Armorial WebUI are
checked and locked for a fresh deployment and for a whole-instance restore,
and the response explains why each locked entry was added.

The WebUI SDK capability comes from the service producer's deployment manifest
(`facts.webui_sdk`). A missing capability fact is `unknown` and **blocks**
the apply — the capability is never inferred from names or from a
browser-side fallback list. When any selected service declares an SDK,
`ha-webui-sdkhandler` is included and locked; removing the last such service
releases the automatic selection. An empty selection never expands to the
whole catalog.

`internal/manifests/manifest.go` parses both manifest shapes: the service
deployment manifest (`deploy-manifest v1`: identity, version, named
listeners, dependencies, data roots, config bindings, external requirements)
and the instance manifest (`instance manifest v1`, the structural contract in
MC-Contract `cupbearer-instance-v1.schema.json`). Directory names carry no
identity — identity always comes from the developer manifest.

### 6. Four-source import inspector

`internal/import/inspector.go:112` — `Inspect` accepts the four explicit
inputs (server-side manifest path, uploaded manifest, server-side archive
path, uploaded archive) and feeds them into **one** inspector, so identical
content produces an identical inventory regardless of transport.

Safety rules enforced during preview:

- server-side paths must resolve inside a configured `server.import_roots`;
  with no import root configured, server-side sources are refused outright
  (`internal/import/paths.go:77`);
- archive entries with `..` traversal, absolute paths, links escaping the
  bundle, oversized expansions, too many entries or mismatched checksums are
  rejected, and the reasons are returned in the inventory (`internal/import/paths.go:137`,
  `internal/import/archive.go`);
- a missing developer manifest, and two paths that resolve to the same
  project, are reported with the conflicting paths;
- the MySQL target database is taken **only** from the manifest declaration —
  never inferred from the dump filename;
- an uploaded standalone manifest cannot reference files next to it on the
  operator's machine (`internal/import/paths.go:300`).

Preview writes nothing except the private upload staging area
(`internal/import/staging.go`); uploads get an ID, a content digest and a
size, and the ID maps back to the staged file without path traversal.

### 7. Adoption gaps and static-site handoff

`internal/settings/selection.go::resolveSelection` now takes the branch mode.
For `adopt`, a missing required dependency and a missing SDK Handler are
recorded as **gaps** (`SelectionResult.Gaps`, `PreviewPlan.AdoptionGaps`,
`ApplyResult.AdoptionGaps`) instead of blocking, and no synthetic
handler-less entry is injected into the set; `baremetal` and `restore` keep
the dependency-closure block. Consequently `POST /api/selection/resolve` now
requires `mode` (400 without it).

`internal/server/handlers_firstrun_gaps.go`:

| Endpoint | Behaviour |
|---|---|
| `POST /api/operations/{id}/complete-draft` | Derives the scoped **补齐部署** draft: an independent `import/adopt` operation (`draft.purpose=complete_deployment`, `draft.source_operation`) preselected with the missing component(s) plus their required closure; components still absent from the catalog are listed verbatim in `still_missing` (nothing invented). |
| `POST /api/operations/{id}/verify-homepage` | Read-only public-site probe. Verified only on positive evidence (expected revision in the body, or a fetchable asset path); the panel's own login address always stays pending even on HTTP 200. Records the independent timestamps `files_published_at` / `homepage_checked_at` / `homepage_verified_at` plus the outcome note. |

`CompleteOperation` merges the server-recorded gaps into the receipt
(`Receipt.MissingComponents` — the 已接管 · 缺少 SDK Handler badge) and stamps
`files_published_at` once on first handoff; the client cannot forge or drop
gaps. `internal/settings/preview.go::staticPublicationBlockers` refuses to
apply when an external-hosted static publication root is missing or empty.
Frontend: `frontend/src/firstrun/ReceiptView.tsx` renders the gap badge, the
two independently timestamped results, and the 复制网站根目录 / 访问 Armorial
首页 / 重新验证首页 actions; `frontend/src/wizard/FirstRunSteps.tsx::ReceiptStep`
wires 补齐部署 to the draft endpoint.

### 8. Execution ledger (per-resource checkpoints)

`internal/server/handlers_firstrun_ledger.go` adds the 执行记录 surface from
0009 §Import and execution screens. The ledger lives on the operation record
(`Operation.RunSteps`, `Operation.RollbackPoints` in
`internal/models/firstrun.go`), so a different browser opening the same run
sees the same checkpoints; the panel registers state, times and results — it
never executes steps itself.

| Endpoint | Behaviour |
|---|---|
| `GET /api/operations/{id}/ledger` | Returns the per-resource checkpoints (resource / action / status / time / result) plus rollback points. |
| `POST /api/operations/{id}/ledger/steps` | Idempotent upsert keyed by step name (replay updates, never duplicates); a `failed` step flips the operation to `failed`; an existing step keeps its first-seen `started_at`. |
| `POST /api/operations/{id}/ledger/retry` | Only `failed` steps are retryable (409 otherwise). Retry reuses the same operation ID, flips the step to `running` with `staged_credential=true` (plaintext never enters the ledger) and leaves completed steps and rollback points untouched — the 0009 acceptance example ("database restored, SDK build failed") is covered by `internal/server/firstrun_ledger_test.go::TestLedgerResumeExample`. |
| `POST /api/operations/{id}/ledger/rollback` | Records a pre-replacement rollback point (kind database/directory/service, target, Cupbearer-side backup identity reference, recovery state available/restored/discarded). |
| `GET /api/operations/{id}/rollback-points` | 查看回滚点: affected targets with recovery states. |

Statuses are `waiting_operator / running / completed / failed / recovered`
(`OperationStepStatus`). Frontend: `frontend/src/firstrun/LedgerView.tsx`
renders the checkpoint rows, the per-failed-step 重试失败步骤 button and the
rollback-point list; `frontend/src/wizard/FirstRunSteps.tsx::ReceiptStep`
loads the ledger from the server and rewires retry through
`api.retryLedgerStep`.

### 9. Container review screens (read-only five-screen surface)

`internal/container/plan.go` + `internal/server/handlers_container.go`
implement the panel side of 0009 §Container setup screens as pure reads
(`POST /api/container/environment`, `POST /api/container/plan`):

- 容器环境: injectable `container.Prober` runs `docker info` / `docker
  compose version` / project-label container and volume collision probes;
  a missing runtime returns 200 with failed prerequisites so the draft
  stays intact and 重新检测 re-runs the probes.
- 服务与镜像: rows carry the selection reason, architecture and blocked
  state. Image references resolve to nothing today because no parent
  release metadata exists anywhere in this workspace (verified by search),
  so every non-static row is honestly blocked with a pointer back to the
  version / parent selection instead of inventing an image. The base
  static WebUI row keeps its artifacts and hosting destination even
  without an SDK handler.
- 网络与存储: container listen ports are kept separate from host bind and
  published ports; peers get internal `http://<service>:<port>` addresses;
  mounts reuse existing named volumes (marked 复用既有) — a retry must not
  discard them.
- 确认容器编排: `revision` binds probes + selection + preview revision;
  no pull and no start happen on this path. `apply_enabled` is false by
  design until Cupbearer-side compose-override execution lands
  (`apply_note` says so).
- 运行与交付: defers to the §8 execution ledger endpoints.

Tests: `internal/container/plan_test.go` (collision probes, blocked image
rows, port separation, revision tracking, runtime-missing draft integrity).
Frontend: `frontend/src/firstrun/ContainerPlanView.tsx` (the five screens,
display-only) and `frontend/src/firstrun/ContainerSetupFlow.tsx` (project
name input + probing), rendered by `frontend/src/WizardView.tsx` on the
container execute path.

### 10. Post-setup overview (开荒后设置)

`internal/server/handlers_postsetup.go` implements
`POST /api/postsetup/overview`: an instance-scoped, read-only aggregation
(待处理事项 / 服务与依赖 / 访问与托管 / 凭据与授权 / 运行与恢复) over the
operations store and the settings preview engine. Operations are matched
to the instance through their persisted draft settings; foreign instances
are excluded. Pending items carry precise remedy pointers
(`complete_draft` / `verify_homepage` / `ledger_retry` / `edit_settings`),
credentials expose field names only (never plaintext), and runs report
failed steps and rollback points with an `interrupted` flag. The overview
performs no mutation — `internal/server/postsetup_test.go` asserts the
store is unchanged across calls. Frontend:
`frontend/src/firstrun/PostSetupPanel.tsx`, wired into the receipt step's
entry in `WizardView.tsx` (complete-draft and homepage re-verification run
in place; ledger retry and settings edit navigate back to the owning
step). Editing still reuses the first-run editor; rotation issuance stays
Core-side (see the rotation row below).

### 11. Frontend

`frontend/src/api.ts` carries the typed client for the new surface
(`postSettingsPreview`, `postSettingsApply`, `postSelectionResolve`,
`postImportInspect`, `postImportUpload`, `createOperation`, `getOperation`,
`getOperationReceipt`, `completeOperation`, `verifyOperationHomepage`,
`createCompleteDraft`, `getOperationLedger`, `postLedgerStep`,
`retryLedgerStep`, `postRollbackPoint`, `getRollbackPoints`,
`postContainerEnvironment`, `postContainerPlan`, `postSetupOverview`) plus
the shared types.

`frontend/src/wizard/state.ts` extends the step machine with `supervisor`,
`services`, `network`, `review` and `receipt`, keeping the existing step IDs
and their order untouched. The new steps sit **before** any mutating step,
as 0009 §Entry requires. The persisted draft (`webui-wizard-state-v1`) is
stripped of any key whose name contains `password`, `secret`, `token`,
`api_key` or `key` before it is written, and stored database/Redis passwords
are cleared when an older draft is read.

`frontend/src/firstrun/` holds the display components (source badge, shared
settings form, preview panel, service selection list, import inspector,
receipt view). `frontend/src/wizard/FirstRunSteps.tsx` holds the five step
components, and `frontend/src/ImportView.tsx` implements the four-source
import flow: upload → stage → inspect, or server-side path → inspect, then
adopt or restore.

The review step carries the preview revision back on apply and treats a
`409` as "the preview is invalidated — re-preview before applying"
(`frontend/src/wizard/FirstRunSteps.tsx:852`). Steps whose capability is not
available yet say so in the UI ("待上游产物就绪") instead of pretending the
action succeeded.

## Public contract

The new surface is registered in MC-Contract as
`docs/api/openapi/cupbearer-webui.yaml`, with the stable error codes
in `docs/api/error-codes.md` (`invalid_operation_request`,
`operation_not_found`, `receipt_not_found`, `invalid_receipt`,
`operation_store_failed`, `invalid_settings_request`, `stale_preview`,
`settings_blocked`, `settings_failed`, `invalid_import_request`,
`import_source_rejected`, `import_root_not_configured`,
`import_upload_too_large`, `import_upload_empty`, `import_upload_failed`,
plus the adoption-gap codes `complete_draft_conflict`,
`invalid_verification_request`, `homepage_fetch_failed`, the ledger code
`invalid_ledger_request` and the container code
`invalid_container_request`).

**This registration is published.** Both repositories were pushed to
`CoreMatch` on the `main` branch: this repository at `8569ca7`
("feat: implement armorial first-run setup spec") and MC-Contract at `895f3ae`
("docs(api): register cupbearer-webui first-run endpoints"). The
adoption-gap surface (§7) was registered and pushed afterwards (MC-Contract
`55c1614`, this repository `798e23e`); the execution-ledger surface (§8)
followed (MC-Contract `ed5d0b8`, this repository `ccc4a8b`); the container
review and post-setup surfaces (§9–§10) were registered and pushed next
(MC-Contract `234bedb`, this repository `bf75b3d` / `6f8caaa` / `4d90902`).

## Verification

Run from the repository root with `GOTOOLCHAIN=auto GOPROXY=https://goproxy.cn,direct`:

```
gofmt -l internal/ main.go      # only the pre-existing internal/server/auth_persistence_test.go
go build ./...                   # ok
go vet ./...                     # ok
go test -count=1 ./...           # ok
```

Frontend: `npx tsc --noEmit -p tsconfig.json` and `npm run build` in
`frontend/`. The frontend has no test framework in this repository, so the
first-run components document their behaviour contract in
`frontend/src/firstrun/firstrun_test.md` and were additionally checked with
out-of-tree render smoke assertions.

## Not implemented here, and why

These are 0009 items that belong to other owners or that need an artifact
this repository does not have. They are **not** silently approximated.

| 0009 item | Owner / blocker |
|---|---|
| `facts.webui_sdk` as a first-class deploy-manifest field | Proposed additive fact; the upstream deploy-manifest v1 does not carry it yet. The parser reads it when present and reports `unknown` when absent. |
| The Armorial WebUI base artifact and its root `deploy-manifest.yaml` | No base release exists in this workspace, so the "base WebUI" scenario cannot be exercised end to end. |
| `ha_service_guard` versioned plugin ZIP (aaPanel supervisor) | The versioned ZIP is not published; the supervisor step therefore shows "待上游产物就绪" rather than a download link. |
| Tinyvisor install / boot supervision / panel record provisioning | Supervisor provisioning is an execution-layer concern (0009 §Bare-metal supervisor); the Tinyvisor API is available but has no arm64 asset and no credential-provisioning API. |
| Credential generation and MySQL / OAuth rotation | 0009 assigns rotation of an existing Core OAuth client to a separate authorized Core implementation; the Core config seed only creates missing clients. This panel only identifies secret fields, masks them, and reports rotation as an affected-consumer list. |
| Caddy install, route generation, validation and reload; BaoTa site activation | Per-site activation is an execution-layer concern; the settings engine emits the plan and the pending actions, it does not install or reload a web server. |
| Restore journal, per-item checkpoints, pre-replacement backup | 0009 assigns the restore journal to the Cupbearer side; this panel implements the read-only inventory of what a restore would consume. |
| The upstream parent CB (release catalog / artifacts) | The upstream identity and channel fields are not in any contract this panel can read yet; no field was invented for them. |
| **Rotation with external consumers** (0009 §Adoption gaps) | Rotation itself is assigned to the Core side (see above), so the 等待外部更新 / 验证连接 / 记录人工确认 acknowledgment surface is not built; the panel still only lists affected consumers. |
| **Import and execution screens** (0009 §Import and execution screens) | 选择导入来源, 核对服务, 部署设置 and 确认变更 are covered by the four-source flow, the inspector, the shared settings form and the preview panel; **执行记录** now exists on the panel side (§8): server-side per-resource checkpoints, 重试失败步骤 and 查看回滚点, including the "database restored but SDK build failed" resume example. What remains external: the actual step execution and restore journal belong to Cupbearer (see the restore-journal row). |
| **Container setup screens** (0009 §Container setup screens) | The panel-side five screens now exist as pure reads (§9): environment probes, service/image rows, port and mount separation, revision-bound confirmation, ledger-backed delivery. What remains external: image references need parent release metadata (rows stay blocked until then), and 应用编排 stays disabled until the Cupbearer side can execute compose overrides for the reviewed set. |
| **Post-setup settings** (0009 §Post-setup settings) | The page (待处理事项 / 服务与依赖 / 访问与托管 / 凭据与授权 / 运行与恢复) now exists read-only (§10) with remedy routing into the existing draft-completion, homepage-verification, ledger-retry and settings-edit paths. What remains external: credential rotation issuance (Core side) and any execution the pending items ultimately hand to Cupbearer. |

## Configuration added

`config.example.yaml` documents four new keys: `server.import_roots`,
`server.import_max_bytes`, `state.operations_path` and
`state.import_staging_dir`.

## Maintenance notes

- The completion judgement and the import inspector are the two places where
  a wrong answer is dangerous (a half-set-up instance must not look finished;
  a hostile archive must not be expanded). Both are covered by tests in
  `internal/server/operations_test.go`, `internal/import/inspector_test.go` and
  `internal/import/archive_test.go`.
- When 0009 gains a concrete value for a field the resolver currently treats
  as `unresolved`, add the field to `internal/settings/resolve.go` rather than
  defaulting it silently.
