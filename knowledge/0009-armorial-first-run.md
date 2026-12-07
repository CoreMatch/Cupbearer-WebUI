# 0009 — Armorial first-run setup

Product specification · 2026-12-07. This describes the requested behavior. The implementation inventory below distinguishes shipped capabilities from work needed to deliver the flow. Public HTTP contracts belong in MC-Contract.

## Entry and navigation

After authentication, CB reads the instance setup status from the server. A new instance opens with **开荒部署** and **开荒导入**. Refresh resumes the active operation by its server-side draft or run ID. Completed legacy installations keep their workbench entry. A preview, dry run, historical unrelated deployment, or successful registration of one file in a larger restore cannot complete the current operation.

| User choice | Next screen | Completion evidence |
|---|---|---|
| Fresh deployment → bare metal | Supervisor → services → credentials → network and hosting → review and apply | Selected deployment healthy, expected frontend available or explicitly handed off |
| Fresh deployment → containers | Container entry, with a way back | The new container workflow is deferred. The existing advanced Compose operation remains accessible. |
| Import | Source → preview → adopt or restore | The operator sees the inventory and the exact effects before deciding |
| Adopt a single service | Verify its identity, location, manager, and available health check → register | Independent receipt for the registered service, including any degraded health. Core and WebUI may be absent. |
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

## Ports, domains and serving the WebUI

Show one row per selected service and named listener, with editable listen port, bind address, optional public hostname, and hosting owner. Prepopulate from the selected service version. A static site has a public address and a document root. It only needs a separate listening port when its hosting mode uses one. Reject duplicate listeners, conflicting hostnames and occupied ports in the chosen configuration. Propagate changes to service listeners, peer URLs, health checks, public frontend config, OAuth issuer and callback origins.

Hosting is per site and independent of the process supervisor. **CB-managed Caddy** installs or reuses Caddy, generates route entries for opted-in sites, validates the combined configuration, then reloads. Preserve unrelated sites and restore the previous working configuration if activation fails. Reverse-proxy backend services to their chosen listeners. Serve static Armorial files from the published root with SPA fallback. Keep backend routes separate from the SPA fallback. See [Caddy's routing patterns](https://caddyserver.com/docs/caddyfile/patterns).

**External hosting** records the URL and gives the operator a copyable absolute document root or backend upstream. A BaoTa static site can point directly at SDK Handler's configured `build.artifacts_dir`. This choice performs no Caddy installation, configuration, or reload for the site. If no site opts in, exclude Caddy entirely. With SDKs, wait for a successful build, verify the expected SDK identities and published files, and use the actual publish directory. Without SDKs, serve the base WebUI artifact and validate its runtime configuration.

## Import, adoption and restore

Support four explicit inputs: server-side manifest path, uploaded manifest, server-side archive path, uploaded archive. “Server” means the Cupbearer host. Both transports feed one inspector and return the same inventory for identical content. Single-service deployment manifests and whole-instance manifests are first-class inputs. Preview lists services and versions, backup items and destinations, included or missing artifacts, required credentials and unsupported declarations. A lone service manifest can seed a restore draft. Resolve the other mandatory components before running a whole deployment.

The operator supplies a root instance manifest that explicitly maps each service directory to a project. Each directory contains the developer's service manifest and may contain configuration, artifacts or persistent files. Directory names are arbitrary. Project ID mismatches, duplicate service IDs, undeclared required files and ambiguous mappings are reported in preview. Unmapped directories never enter the execution plan. A MySQL backup is optional. Read its exact relative path and target database from the root manifest and import that logical dump into the designated database. Preserve application-level data from the dump. Avoid schema or row-level reconstruction in CB.

Proposed ZIP layout and YAML spelling (the owner confirmed the two levels of manifest and declared MySQL paths):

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
services:
  - project: hrpauth
    directory: auth-service
  - project: armorial-webui
    directory: frontend
  - project: haskinlib
    directory: skin-service
    persistent_dirs:
      - storage
mysql:
  - project: hrpauth
    database: hrpa
    path: database/hrpa.sql
```

Resolve these paths relative to the instance root, except that each persistent directory is relative to its service directory and must match the service's declared data roots. Carry a service's topology or hosting overrides when present and prompt for missing decisions. A standalone root manifest on the server can resolve adjacent files. An uploaded standalone manifest cannot read siblings on the operator's computer. Request the missing files as a bundle or resolve available published artifacts from the parent. Preview computes digests for the selected inputs and verifies declared digests when present. A plain directory-based archive is a supported input. Password-protected backup generation is outside this specification.

Treat preview inputs as data. Inspect within configured import roots or private upload staging. Reject archive traversal, links escaping the bundle, duplicate destinations, invalid manifests, oversized expansions, and mismatched checksums. No hooks, service starts, database writes, or credential generation during preview. Bind the apply request to the checked content and destinations. Recheck if the input or running host changes.

**Adopt** registers the existing deployment and verifies that the selected target matches the manifest. Report missing services and identity conflicts. Adoption preserves the running processes, contents and credentials. Single-service adoption can finish independently and returns a service receipt when there is no Armorial homepage.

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
| Adopt one service twice | A single registration and receipt, no process restart and no database or file replacement. |
| Restore over existing data | Default blocks replacement. Explicit replacement produces a verified rollback point. Simulated interruption resumes or restores the previous data and files. |
| Mixed Caddy and BaoTa static hosting | Only opted-in routes are applied. BaoTa receives the real WebUI document root. Both sites use configured addresses. |
| Restart, double-submit, dry run or failed health check | Same operation ID resumes. No duplicate password, service start or restore. Only the successful branch-specific checks create a completion receipt. |

## Implementation boundaries

* Existing CB seams include bootstrap plan/run, scoped orchestration preflight/run, authenticated Tinyvisor control, panel guard, and read-only discovery/import. The legacy bootstrap requires six public URLs and provisions fixed service sets. It needs a selected-service path for this flow.
* The WebUI's current completion marker accepts an imported project or successful historical run. The new operation needs a branch-specific receipt. The legacy wizard persists bootstrap inputs to localStorage. A migration must clear historical password fields.
* Armorial WebUI currently has no root deploy-manifest.yaml in this workspace. Supply a base static release and service metadata. SDK-bearing producers must publish the capability alongside each version.
* Add the instance and backup schema, staged import, restore journal, supervisor provisioning, per-site activation, selected-service config rendering and receipt contracts to the appropriate owners. Preserve existing APIs for current callers. Register public API changes and stable errors in MC-Contract before wiring the panel.
