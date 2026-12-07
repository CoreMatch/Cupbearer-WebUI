# 0009 — Armorial first-run setup

Product specification · 2026-12-07. This describes the requested behavior. The implementation inventory below distinguishes shipped capabilities from work needed to deliver the flow. Public HTTP contracts belong in MC-Contract.

## Entry and navigation

After authentication, CB reads the instance setup status from the server. A new instance opens with **开荒部署** and **开荒导入**. Refresh resumes the active operation by its server-side draft or run ID. Completed legacy installations keep their workbench entry. A preview, dry run, historical unrelated deployment, or successful registration of one file in a larger restore cannot complete the current operation.

| User choice | Next screen | Completion evidence |
|---|---|---|
| Fresh deployment → bare metal | Supervisor → services → credentials → network and hosting → review and apply | Selected deployment healthy, expected frontend available or explicitly handed off |
| Fresh deployment → containers | Compose environment → shared service and settings forms → review stack → apply | Selected containers healthy, persistent volumes bound, frontend verified or handed off. See the proposed container screens below. |
| Import | Source → preview → adopt or restore | The operator sees the inventory and the exact effects before deciding |
| Adopt a single service | Read the running installation’s manifest and config → review prefilled settings, optionally edit → confirm | Independent receipt for the registered service, including any degraded health. Core and WebUI may be absent. |
| Restore a deployment | Resolve services, backup contents, credentials, destinations, conflicts, and hosting → review and apply | Restored data verified and the Core + WebUI deployment passes completion checks |

Keep service selection ahead of any mutating bootstrap step. Step three of bare-metal deployment is credentials, after supervisor and services. Editing earlier choices invalidates the dependent preview. Keep unaffected inputs. Show the operator the generated changes and the one action that applies them. Path selection itself never installs software.

## Upstream Cupbearer

The operator specifies the parent CB that supplies the release catalog and artifacts for this instance. Allow an existing parent connection to prefill the field. Preview the parent identity, channel, service version, host architecture and content digest before applying. Tinyvisor comes from the designated parent as a build of the specified source repository. The same parent supplies the base Armorial WebUI and panel plugin. Resolve missing online artifacts there. Reuse pinned content already present in the backup. If the parent lacks the selected version, report the exact missing item and retain the draft. Keep upstream access credentials separate from service credentials.

## Bare-metal supervisor

* **Tinyvisor.** The authoritative source is SamuelCheston/Tinyvisor, checked locally at `/home/lnb/Minivisor`. Probe a configured installation first. If absent, CB installs a pinned build for the host architecture and ensures the required tmux dependency and boot-time supervision are in place. Provision the local control credential once, verify authenticated API access, then register and start the selected processes by project ID. A retry uses the existing installation and registrations.
* **宝塔 / aaPanel.** Supply the versioned ha_service_guard plugin ZIP in the UI and persist the waiting step while the operator imports it. “已安装，继续” invokes the plugin self-test. CB continues deployment after verification. An empty panel must be supported. The current plugin reads existing Go project records and validates the active executable. Provisioning missing panel records through a supported adapter is an implementation dependency. Report the project and failing check when the panel denies an operation.
* Supervisor selection applies only to managed processes. Static artifacts and external dependencies retain their respective lifecycles.

## Service selection

Armorial Core (current project ID `hrpauth`) and **Armorial WebUI** are checked and locked for fresh deployment and whole-instance restore. Cupbearer-WebUI is the control panel. Armorial WebUI is the user-facing static application and needs a selectable artifact even when SDK Handler is absent.

Resolve the transitive closure of required dependencies from the selected version of each service manifest. List external dependencies such as MySQL and Redis with their connection or provisioning requirements. Optional dependencies require a selection. Show why each locked entry was added and which selections require it.

A service producer declares its WebUI SDK contribution in its deployment manifest. The SDK package's own manifest continues to describe its routes and contributions. Proposed additive deployment fact: `facts.webui_sdk` with the SDK package identity when present. The catalog must distinguish a legacy entry lacking capability information from a verified SDK-free release. Migrate first-party releases offered by the new flow. An unknown capability must be resolved before applying that service. Never infer the capability from names or a fallback list in the browser.

If any selected additional service, including a required dependency, declares a WebUI SDK, include and lock `ha-webui-sdkhandler`. Removing the last such service releases the automatic selection. Snapshot service IDs, versions, SDK identities and artifact digests in the plan. The backend recomputes and checks this set. Preflight, credentials, config generation, artifact fetching, deployment, SDK build and health checks all consume the same set. An empty selection cannot expand to the entire catalog.

## Credentials and configuration

For a fresh deployment, generate required application database passwords, service client secrets, and internal keys on the server. Distinguish a newly provisioned MySQL administrator password from the existing administrator credential used to connect to an adopted database. A verified existing credential is reused. Read the OAuth super client ID and secret from the selected Core configuration when present. Generate missing credentials once and reuse them on retry.

The operator can accept defaults, supply a password or secret, and assign a scoped client to a selected service. Show the client ID, service, allowed scopes, value source and destination config field. Preflight validates a manifest-supported config binding for that service. Record an opaque secret reference in the plan. Render the same resolved client ID and secret into the Core seed and the private service configuration before first startup. The browser's persistent draft, public WebUI assets, run logs, plan, and status responses carry no secret values. Restore verifies saved identities, signing keys, and database access before starting dependants.

Core accepts optional `oauth2.service_clients[].scopes`. First insertion checks every requested scope against Core's known service scopes and the allowlist for the client ID. Omitted scopes give an empty grant. Existing rows retain their grants and secrets. The wizard must report an assignment mismatch against an existing row before marking it applied. Verify the new client can obtain a token with its intended scope. A fresh deployment of a minimal selection must create only the required databases, seeds and configs. Old bootstrap callers retain their defaults.

### Rotation of existing MySQL and OAuth credentials

The same rules apply to adoption and restore. An explicitly supplied replacement for an existing account or client initiates a rotation. Reusing an existing credential is the default. Preview names the issuing MySQL account or Core OAuth client, every known service consuming it, the config binding on each consumer, and any external consumer the operator must coordinate. Show the scope change separately from the secret change. A draft, preview or cancelled operation never rotates a credential.

On explicit apply, take a recoverable snapshot of the active issuer and consumer configuration. Stage the new references, perform the issuer update using the authorized database or Core operation, switch the affected private configurations and perform required reloads. Record progress per consumer under the same run ID. Authenticate using the new database credential or request an OAuth client-credentials token and verify its intended scopes. Verify the affected service health before reporting success. On failure, restore the previous issuer and consumer state where supported, verify recovery, and expose any unresolved targets. Retry uses the same staged credential. For database restore, import the declared dump first and rotate against the restored account/client state before dependent processes start. The existing Core config seed only creates missing clients. Rotation of an existing client requires a separate authorized Core implementation.

## Ports, domains and serving the WebUI

Show one row per selected service and named listener, with editable listen port, bind address, optional public hostname, and hosting owner. Prepopulate from the selected service version. A static site has a public address and a document root. It only needs a separate listening port when its hosting mode uses one. Reject duplicate listeners, conflicting hostnames and occupied ports in the chosen configuration. Propagate changes to service listeners, peer URLs, health checks, public frontend config, OAuth issuer and callback origins.

Hosting is per site and independent of the process supervisor. **CB-managed Caddy** installs or reuses Caddy, generates route entries for opted-in sites, validates the combined configuration, then reloads. Preserve unrelated sites and restore the previous working configuration if activation fails. Reverse-proxy backend services to their chosen listeners. Serve static Armorial files from the published root with SPA fallback. Keep backend routes separate from the SPA fallback. See [Caddy's routing patterns](https://caddyserver.com/docs/caddyfile/patterns).

**External hosting** records the URL and gives the operator a copyable absolute document root or backend upstream. A BaoTa static site can point directly at SDK Handler's configured `build.artifacts_dir`. This choice performs no Caddy installation, configuration, or reload for the site. If no site opts in, exclude Caddy entirely. With SDKs, wait for a successful build, verify the expected SDK identities and published files, and use the actual publish directory. Without SDKs, serve the base WebUI artifact and validate its runtime configuration.

## Import, adoption and restore

Support four explicit inputs: server-side manifest path, uploaded manifest, server-side archive path, uploaded archive. “Server” means the Cupbearer host. Both transports feed one inspector and return the same inventory for identical content. Single-service deployment manifests and whole-instance manifests are first-class inputs. Preview lists services and versions, backup items and destinations, included or missing artifacts, required credentials and unsupported declarations. A lone service manifest can seed a restore draft. Resolve the other mandatory components before running a whole deployment.

The operator lists service **source paths**. For each path, CB opens the directory's developer-provided `deploy-manifest.yaml` and reads the project ID, version, dependencies, named ports, SDK capability and declared persistent directories. Directory names carry no identity. The root manifest needs only a path for each service. Keep optional target settings with the service they affect. A single developer manifest can enter the same flow directly.

### One settings form for both import actions

The developer manifest identifies the service and its capabilities. For adoption, CB reads the current service configuration on the host. For restoration, it reads the service configuration supplied with the backup. Both actions open the same prefilled settings form. A complete source config can proceed to review with **zero required typing**. Each service row shows the source path, project, version and a way to edit the deployment destination, named ports, public URL, hosting and credential assignments.

Resolve each editable field independently, in descending priority:

1. The operator's latest explicit edit in this draft.
2. An explicit deployment override in the operator's root instance manifest.
3. The value read from the service configuration.
4. A declared default, when the field permits it.

Preserve unrelated keys and unset optional fields. A credential field displays “use existing” and its source. Leaving a masked field untouched retains the existing secret. Resetting an edit restores the inherited value. Clearing an optional domain is an explicit action. Only a genuinely unresolved required value needs attention. Directory names and edits never override identity, version, dependencies or SDK facts from the service manifest.

Preview presents the effective value and its source, changed files, affected consumers and required reloads or restarts. Non-secret fields show old and new values. Secret changes show a rotation and the affected identities. Revalidate inputs before apply. A changed source configuration invalidates the preview. Missing developer manifests, duplicate canonical paths or duplicate resolved projects identify the conflicting paths.

### Example bundle

```text
armorial.zip
  instance-manifest.yaml
  auth-service/deploy-manifest.yaml
  auth-service/config.yaml
  frontend/deploy-manifest.yaml
  skin-service/deploy-manifest.yaml
  skin-service/storage/
  database/hrpa.sql
```

```yaml
manifest_version: 1
kind: instance
supervisor: tinyvisor
services:
  - path: auth-service
    install_dir: /srv/armorial/core
    ports: {http: 2778}
    public_url: https://auth.example.org
    hosting: caddy
    mysql:
      - path: database/hrpa.sql
        database: hrpa
  - path: frontend
    public_url: https://armorial.example.org
    hosting: external
  - path: skin-service
```

The last entry is complete for discovery. CB reads the service identity and declared data roots from `skin-service/deploy-manifest.yaml`. If a saved service config sets HTTP to 2778, the root manifest gives 8778 and the operator enters 9778, both actions preview and apply 9778. Changing that port leaves all other inherited fields intact. If the operator supplies no override, adoption retains the current port and restoration reproduces it. For an externally hosted frontend the receipt includes its actual document root.

The source path locates material to read. The install directory locates the deployment on the target. In a ZIP, service and MySQL dump paths are relative to the instance manifest and must resolve inside the bundle. For a manifest already on the CB host, relative paths resolve from that manifest and absolute source paths must be inside a configured import root. An uploaded standalone manifest cannot access adjacent files on the operator's computer. Offer to upload the bundle or explicitly bind the referenced directory on the server. Pin developer manifests and artifacts from the parent for missing release materials only. A missing declared backup requires the actual backup file.

MySQL backups are optional per service. Import each declared dump into its specified database. Never infer a target from the SQL filename or import an unlisted dump. Data directories come from the developer manifest and are resolved against the source service directory. Validate space, source identity, destination conflicts and content digests before applying. The structural contract is [the instance manifest schema in MC-Contract](https://github.com/CoreMatch/MC-Contract/blob/main/docs/api/schemas/cupbearer-instance-v1.schema.json). Filesystem containment, uniqueness of resolved projects, named listeners and actual credential bindings require runtime validation.

Treat preview inputs as data. Inspect within configured import roots or private upload staging. Reject archive traversal, links escaping the bundle, duplicate destinations, invalid manifests, oversized expansions, and mismatched checksums. No hooks, service starts, database writes, or credential generation during preview. Bind the apply request to the checked content and destinations. Recheck if the input or running host changes.

**Adopt** registers an existing installation. A plan with zero changes writes only CB inventory and leaves running processes alone. When the operator changes settings, confirmation applies the reviewed changes to the live installation, rewires affected consumers and reloads only the affected components. A single-service adoption can complete independently. An external manager that requires a manual reload is shown as a pending action until verified.

**Restore** includes business data, MySQL backups and declared persistent directories. Review shows each source snapshot, target schema or directory, estimated size, current occupancy, restore action and rollback location. Default to a new or empty target. Explicit replacement of a populated target requires a verified CB backup before the first destructive write. Coordinate affected writers and shared directories, validate sufficient space, restore data before application startup/migrations, verify database and file integrity, then start in dependency order. Checkpoint each item and its digest. Retrying cannot reapply a completed import or invalidate the pre-restore backup. A failed apply records whether rollback succeeded and which targets still need attention. Preserve the pre-replacement backup for the operator's rollback action.

## Completion and acceptance

A completion receipt records the operation, exact selected versions, data verification, SDK build revision when applicable, public URL and hosting owner. With external hosting, distinguish “files ready for handoff” from “homepage verified”. Give the operator the configured Armorial **homepage**, never the CB login or SDK Handler control endpoint. The secondary destination is **开荒后设置**. Open the instance settings described below. Returning to the workbench preserves the receipt and outstanding actions.

| Scenario | Observable result |
|---|---|
| Fresh host, Tinyvisor, Core + WebUI only | CB installs or reuses Tinyvisor, provisions required infrastructure and a base WebUI, and opens the configured homepage without deploying SDK Handler. |
| Add a service with SDK, then remove it | Handler locks with the provider's name, remains locked while another selected service needs it, then unlocks. API submission cannot omit a required handler. |
| Select an SDK-free service | Its manifest and ordinary dependencies determine the plan. |
| Manual scoped secret | Core issues the requested allowed grant, only the assigned service receives the credential, and reopening the wizard exposes no plaintext. |
| Fresh panel | Download ZIP, interrupt, resume, self-test, provision projects and continue. A failed self-test leaves the draft actionable. |
| Any of the four import sources | Identical contents produce identical preview, with both adoption and restore choices. Missing backups and ambiguous or corrupt inputs identify the affected item. |
| Rename a service folder and update only its path | The resolved project, version, SDK capability and dependencies stay the same. A directory with a missing manifest yields a path-specific error. |
| Import path-only and prefilled entries together | In adoption and restore, both reach the shared deployment settings. Explicit overrides prefill the named rows and omitted settings use recovered values, defaults or prompts. |
| Same service config used in adoption and restore | Both forms prefill the same values. With zero edits neither prompts for fields already resolved. With only a port edit both select the last entered port and preserve all other fields. |
| Rotate a shared credential | Preview lists the issuer and every affected consumer. Cancelling preserves old access. Confirming updates the issuer and configs, verifies real authentication and affected services, and records the outcome. |
| Rotation fails after one consumer switches | The run identifies that consumer, recovers consistently or identifies the outstanding recovery action, and retries using the staged credential. |
| Adopt one service twice | A single registration and receipt, no process restart and no database or file replacement. |
| Restore over existing data | Default blocks replacement. Explicit replacement produces a verified rollback point. Simulated interruption resumes or restores the previous data and files. |
| Mixed Caddy and BaoTa static hosting | Only opted-in routes are applied. BaoTa receives the real WebUI document root. Both sites use configured addresses. |
| Restart, double-submit, dry run or failed health check | Same operation ID resumes. No duplicate password, service start or restore. Only the successful branch-specific checks create a completion receipt. |

## Adoption gaps and external handoffs

When adopting an SDK provider whose handler is absent, **确认接管** registers the observed installation. The receipt shows **已接管 · 缺少 SDK Handler**, the affected service and the unavailable frontend contribution. **补齐部署** opens a separate deployment draft preselected with the missing component and its required dependencies. Closing the receipt leaves the service registered. Fresh deployment and whole-instance restore must satisfy the selected dependency closure before workload completion. Apply the same distinction to a missing required backend dependency. Offer Caddy installation only for sites explicitly assigned to CB.

For an external static site, show two independently timestamped results: **静态文件已发布** (published root and build revision) and **首页待验证 / 首页已验证** (configured public URL). Provide **复制网站根目录**, **访问 Armorial 首页** when an address exists, and **重新验证首页**. Check the expected frontend revision or matching asset at that URL. A panel welcome page returning HTTP 200 leaves verification pending. Show the failed check and time. Retrying this check performs only the public-site check. A single-service adoption with no frontend links to its service details.

For a rotation with known external consumers, the proposed default is to allow the operator to proceed after explicitly acknowledging the named consumers and the expected interruption in the rotation preview. Each has its own **等待外部更新** action. CB verifies managed consumers automatically. An external consumer offers **验证连接** if a probe is available, otherwise **记录人工确认** with actor and time. Distinguish manual attestation from a successful probe. Leave overall verification pending until all listed consumers have an outcome. Cancellation before apply preserves the issuer and all client configs.

## Import and execution screens

| Screen | Controls and feedback |
|---|---|
| **选择导入来源** | Choose **服务器上的文件** or **从电脑上传**. Both accept a manifest or an archive. For a host path offer **检查文件**. For an upload show filename, transferred bytes, cancel and retry. After inspection show the recognized format. A standalone manifest that references unavailable siblings identifies their exact paths and offers **改用压缩包**. |
| **核对服务** | Each row shows the source directory, resolved project and version, config availability and any declared database dump. Expand a row for evidence. Show duplicate or missing manifests against the actual paths. After inspection offer **接管已有服务** and **恢复到目标环境**, with their target and write effects. |
| **部署设置** | Prefilled service rows expand into the common editor. Mark explicit changes with the inherited value and **恢复原值**. Keep secrets masked. Unchanged rows stay collapsed. An inline validation error links to the service and field. Returning from preview preserves edits. |
| **确认变更** | Group the diff by affected service and shared resource. Surface replacements, rotations, external handoffs, required reloads and rollback destinations before the apply button. Zero-change adoption uses **确认接管**. Restore uses **确认恢复**. A stale source offers **重新比较** and preserves compatible edits. |
| **执行记录** | Each row names the resource, action, status, time and result. Distinguish waiting for operator action, running, completed, failed and recovered. Opening the run from another browser shows the same checkpoints. **重试失败步骤** resumes the run; **查看回滚点** shows the affected targets and recovery state. |

Acceptance example: the MySQL import completes, then the SDK build fails and the browser closes. On reopen show **数据库已恢复** with the target database and backup identity, and **SDK 构建失败** with its cause. Retrying builds and verifies the frontend using the staged credentials. The database import count and the pre-replacement rollback point remain unchanged. If a completed step's inputs changed, preview the affected downstream steps before running them again.

## Container setup screens — proposed first version

Use single-host Docker Compose as the initial design. Share service selection, SDK rules, credential editing, per-site hosting and receipts with bare-metal setup. After **开荒部署 → 容器编排**, replace the supervisor screen with **容器环境**.

| Screen | Operator experience and transition |
|---|---|
| **容器环境** | Show the target CB host, Docker daemon connectivity, Compose availability and project name. Prefill the project name. **重新检测** retries probes. If the project name already exists, identify its containers and volumes, then offer another name or the import flow. A missing runtime gives the failing prerequisite and leaves the draft intact. |
| **服务与镜像** | Show chosen service, reason for inclusion, architecture and resolved image reference from the parent-supplied release metadata. Expand to inspect the digest. A missing compatible image or Compose service mapping blocks that row and links back to version or parent selection. The base static WebUI has an artifact and hosting destination even when SDK Handler is absent. |
| **网络与存储** | Show the container listener separately from its host bind address and published port. Display the internal service address used by peers. For each persistent mount show owning service, container path and existing or new host directory/named volume. Reuse the backup conflict review for populated restore targets. For external hosting of SDK output, show a path readable by the host web server and validate the mount before apply. |
| **确认容器编排** | Show the exact service set, images, port publications, volumes to create or reuse, and external MySQL/Redis connections. Expanding a service shows its effective configuration with secret references. Applying starts only the reviewed set and its required dependencies. Opening the preview performs no pulls or starts. |
| **运行与交付** | Show pull, create or reuse, startup, service health, SDK publication and homepage handoff as applicable. A started container remains in the health step until its declared check passes. Retrying a failed pull reuses verified images and preserves existing volumes. |

The existing Cupbearer container trigger operates on a Compose stack. The selective wizard needs backend support for the reviewed service set and mounts before enabling **应用编排**. Acceptance: choosing Core, WebUI and a single SDK provider includes its handler, omits unrelated optional services, and preserves a pre-existing volume across a failed pull and retry.

## Post-setup settings — proposed first version

**开荒后设置** is reachable from the completion receipt and the instance workbench. Open the current instance, with its service inventory and any pending handoffs. Returning later reloads effective server state. Opening the page performs reads only.

| Section | What the operator sees and can do |
|---|---|
| **待处理事项** | Show actionable items from this instance: missing SDK Handler, external homepage awaiting verification, external credential consumer, or interrupted run. Each row opens the precise remedy or original run. Hide this section when empty. |
| **服务与依赖** | List installed version, manager, health, declared SDK and missing dependencies per service. **补齐部署** opens a scoped plan. Refresh the dependency result after the plan succeeds. |
| **访问与托管** | List each public address, listener or static root, hosting owner, revision and last verification. **编辑** reuses the setup editor. For an external site, **复制根目录** and **重新验证** are available independently of editing. |
| **凭据与授权** | List client or database account, scopes where applicable, assigned services and last verification. **轮换** opens the issuer/consumer preview. A failed verification links to the affected consumer's run step. |
| **运行与恢复** | Show recent runs and rollback points for this instance. Reopen an interrupted run at its last checkpoint. Selecting a rollback point previews the target databases, directories and services before a separate restore confirmation. |

An edit starts an instance-scoped draft. **取消** discards that draft. **预览变更** shows the same diff used during first run. On success return to the originating section with updated values and a link to the receipt. If server state changed during editing, show the conflicting fields and offer to recompute the preview. A user returning solely to verify a BaoTa site can finish that task without reopening setup.

## Implementation boundaries

* The current discovery screen offers a **use existing config** action for one discovered service directory. This implementation supports eligible manual/aaPanel HTTP services whose developer manifest declares a recognized server config. Confirmation re-reads the effective HTTP port and checks the preview revision. The shared override editor and apply engine, credential rotation, four-source archive inspector, instance restore and full new deployment wizard remain implementation work.
* Existing CB seams include bootstrap plan/run, scoped orchestration preflight/run, authenticated Tinyvisor control, panel guard, and read-only discovery/import. The legacy bootstrap requires six public URLs and provisions fixed service sets. It needs a selected-service path for this flow.
* The WebUI's current completion marker accepts an imported project or successful historical run. The new operation needs a branch-specific receipt. Wizard preferences persist locally. On reading an older draft, remove stored database and Redis passwords.
* Armorial WebUI currently has no root deploy-manifest.yaml in this workspace. Supply a base static release and service metadata. SDK-bearing producers must publish the capability alongside each version.
* Implement the v1 instance schema in the staged importer and add the restore journal, supervisor provisioning, per-site activation, selected-service config rendering and receipt contracts to the appropriate owners. Preserve existing APIs for current callers. Register public API changes and stable errors in MC-Contract before wiring the panel.
