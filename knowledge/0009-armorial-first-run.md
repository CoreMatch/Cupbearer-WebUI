# 0009 — Armorial first-run setup

Product specification · 2026-12-07. This describes the requested behavior. The implementation inventory below distinguishes shipped capabilities from work needed to deliver the flow. Public HTTP contracts belong in MC-Contract.

## Entry and navigation

After authentication, CB reads the instance setup status from the server. A new instance opens with **开荒部署** and **开荒导入**. Refresh resumes the active operation by its server-side draft or run ID. Completed legacy installations keep their workbench entry. A preview, dry run, historical unrelated deployment, or successful registration of one file in a larger restore cannot complete the current operation.

| User choice | Next screen | Completion evidence |
|---|---|---|
| Fresh deployment → bare metal | Supervisor → services → credentials → network and hosting → review and apply | Selected deployment healthy, expected frontend available or explicitly handed off |
| Fresh deployment → containers | Container entry, with a way back | The new container workflow is deferred. The existing advanced Compose operation remains accessible. |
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

A completion receipt records the operation, exact selected versions, data verification, SDK build revision when applicable, public URL and hosting owner. With external hosting, distinguish “files ready for handoff” from “homepage verified”. Give the operator the configured Armorial **homepage**, never the CB login or SDK Handler control endpoint. The secondary destination is **开荒后设置**. Reserve the entry and return navigation. Its settings are a later design.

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

## Implementation boundaries

* The current discovery screen offers a **use existing config** action for one discovered service directory. This implementation supports eligible manual/aaPanel HTTP services whose developer manifest declares a recognized server config. Confirmation re-reads the effective HTTP port and checks the preview revision. The shared override editor and apply engine, credential rotation, four-source archive inspector, instance restore and full new deployment wizard remain implementation work.
* Existing CB seams include bootstrap plan/run, scoped orchestration preflight/run, authenticated Tinyvisor control, panel guard, and read-only discovery/import. The legacy bootstrap requires six public URLs and provisions fixed service sets. It needs a selected-service path for this flow.
* The WebUI's current completion marker accepts an imported project or successful historical run. The new operation needs a branch-specific receipt. Wizard preferences persist locally. On reading an older draft, remove stored database and Redis passwords.
* Armorial WebUI currently has no root deploy-manifest.yaml in this workspace. Supply a base static release and service metadata. SDK-bearing producers must publish the capability alongside each version.
* Implement the v1 instance schema in the staged importer and add the restore journal, supervisor provisioning, per-site activation, selected-service config rendering and receipt contracts to the appropriate owners. Preserve existing APIs for current callers. Register public API changes and stable errors in MC-Contract before wiring the panel.
