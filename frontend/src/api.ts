// 与后端代理层（internal/models/orchestration.go）一一对齐的类型定义。
// 上游形状以 HA-Cupbearer 编排端点实际实现为准；本文件只做镜像，
// 不臆测字段。

export type SessionStatus = {
  auth_required: boolean;
  authenticated: boolean;
};

export type DeployManifestEntry = {
  project: string;
  kind: string; // service | external | plugin
  display_name: string;
  group: string;
  service_version: string;
  manager: string; // tinyvisor | aapanel | manual | plugin | ""(external)
  source_path: string;
  can_deploy: boolean;
  can_rollback: boolean;
  available_versions?: string[];
  // 契约 1.5.0：清单声明的裸金属产物来源（local_path | ci_release | grail；
  // external/plugin 类与未声明为空）。
  artifact_source: string;
  // 产物实际更新后、切换 current 前执行的钩子数量。
  file_update_hook_count: number;
};

export type DeployManifests = {
  count: number;
  projects: DeployManifestEntry[];
  errors: string[];
};

export type DiscoveryCandidate = {
  directory: string;
  project: string;
  display_name: string;
  detected_manager: string;
  import_manager: string;
  runtime: string;
  binary_path?: string;
  ports: number[];
  port?: number;
  health_path?: string;
  health_status?: number;
  confidence: string;
  evidence: string[];
  blockers: string[];
  importable: boolean;
  settings?: { config: string; port: number; public_origin?: string; version: string; revision: string };
  settings_error?: string;
  existing_manifest: boolean;
  imported: boolean;
};

export type DiscoveryReport = {
  generated_at: string;
  roots: { root: string; discovery_depth: number; candidates: DiscoveryCandidate[]; errors: string[]; truncated: boolean }[];
};

export type DiscoveryPreview = { report: DiscoveryReport; warnings: string[] };

export type DiscoveryImportItem = {
  directory: string;
  project: string;
  display_name: string;
  manager: string;
  port: number;
  health_path: string;
  health_status: number;
};

export type DiscoveryImportRequest = { root: string; items?: DiscoveryImportItem[]; import_manifests?: boolean; configured_directory?: string; settings_revision?: string };

export type DiscoveryImportResult = {
  imported: { project: string; source_path: string }[];
  skipped: { directory: string; project?: string; reason: string }[];
};

export type DeployValidation = {
  ok: boolean;
  errors: string[];
  warnings: string[];
};

export type DeployProjectStatus = {
  project: string;
  kind: string;
  group: string;
  manager: string;
  foreign: boolean;
  declared_version: string;
  active_version?: string;
  tinyvisor_state?: string;
  healthy?: boolean;
  detail?: string;
};

export type ProcessManagerStatus = {
  manager: "tinyvisor" | "aapanel";
  reachable: boolean;
};

export type DeployStatusReport = {
  generated_at: string;
  tinyvisor_reachable: boolean;
  process_managers?: ProcessManagerStatus[];
  projects: DeployProjectStatus[];
};

export type RunOptions = {
  projects?: string[];
  target_versions?: Record<string, string>;
  group?: string;
  dry_run?: boolean;
  auto_rollback_on_fail?: boolean;
};

export type RollbackRequest = {
  project: string;
  to: string;
  cascade: boolean;
};

export type RunStep = {
  name: string;
  ok: boolean;
  detail?: string;
};

// outcome 取值：pending | up-to-date | deployed | rolled-back | reachable |
// failed | skipped | foreign | plugin | dry-run
export type RunProjectResult = {
  project: string;
  outcome: string;
  detail?: string;
  declared_version: string;
  active_version?: string;
  steps?: RunStep[];
  started_at: string;
  finished_at: string;
};

export type CheckResult = {
  project?: string;
  name: string;
  level?: string; // blocker | warning
  ok: boolean;
  detail: string;
};

export type PreflightReport = {
  checked_at: string;
  mode: string; // deploy | rollback
  scope: string[];
  results: CheckResult[];
  blockers: CheckResult[];
  warnings: CheckResult[];
};

// state 取值：running | done | failed；type：deploy | rollback
export type Run = {
  id: string;
  type: string;
  state: string;
  options: RunOptions;
  order: string[];
  results: Record<string, RunProjectResult>;
  preflight?: PreflightReport;
  notes?: string[];
  started_at: string;
  finished_at?: string;
};

export type RunSummary = {
  id: string;
  type: string;
  state: string;
  started_at: string;
  finished_at?: string;
  outcomes: Record<string, number>;
};

export type RunsList = {
  runs: RunSummary[];
};

export type ManagerGateRejection = {
  project: string;
  reason: string;
};

// 后端失败响应可能携带的 data 段形态（分项错误 / 前置检查报告 / 闸门拒绝）。
export type UpstreamErrorData = {
  errors?: string[];
  preflight?: PreflightReport;
  rejections?: ManagerGateRejection[];
  // 初始化向导：逐项字段人话错误（必填缺失当场拦截）。
  field_errors?: { field: string; message: string }[];
};

export type ApiFailure = {
  status: number;
  message: string;
  code?: string;
  upstream_status?: number;
  data?: UpstreamErrorData;
};

export class ApiError extends Error {
  failure: ApiFailure;

  constructor(failure: ApiFailure) {
    super(failure.message);
    this.failure = failure;
  }
}

// requestEnvelope 调用本进程 /api/*：成功返回 data 段；失败抛出 ApiError，
// 保留后端翻译后的 message 与上游 data 段（分项错误必须读得到）。
export async function requestEnvelope<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(path, {
    headers: { "Content-Type": "application/json", ...(init?.headers ?? {}) },
    ...init,
  });

  let body: {
    success?: boolean;
    message?: string;
    code?: string;
    upstream_status?: number;
    data?: unknown;
  };
  try {
    body = await response.json();
  } catch {
    throw new ApiError({ status: response.status, message: `响应不是合法 JSON (HTTP ${response.status})` });
  }

  if (!response.ok || body.success === false) {
    throw new ApiError({
      status: response.status,
      message: body.message || `请求失败 (HTTP ${response.status})`,
      code: body.code,
      upstream_status: body.upstream_status,
      data: body.data as UpstreamErrorData | undefined,
    });
  }
  return body.data as T;
}

// 上游 Go 端 nil slice 会序列化成 JSON null（如校验无错误时的 errors）；
// 界面一律按空数组消费，归一化集中在这一层。
function normalizeValidation(v: DeployValidation): DeployValidation {
  return { ...v, errors: v.errors ?? [], warnings: v.warnings ?? [] };
}

function normalizeManifests(m: DeployManifests): DeployManifests {
  return {
    ...m,
    projects: (m.projects ?? []).map((project) => ({
      ...project,
      file_update_hook_count: project.file_update_hook_count ?? 0,
    })),
    errors: m.errors ?? [],
  };
}

function normalizePreflight(p?: PreflightReport): PreflightReport | undefined {
  if (!p) {
    return undefined;
  }
  return {
    ...p,
    scope: p.scope ?? [],
    results: p.results ?? [],
    blockers: p.blockers ?? [],
    warnings: p.warnings ?? [],
  };
}

function normalizeRun(run: Run): Run {
  return {
    ...run,
    order: run.order ?? [],
    results: run.results ?? {},
    notes: run.notes ?? [],
    preflight: normalizePreflight(run.preflight),
  };
}

function normalizeSummary(summary: RunSummary): RunSummary {
  return { ...summary, outcomes: summary.outcomes ?? {} };
}

// ---- 首次运行初始化（向导）----

export type BootstrapInfraInstance = {
  kind: string;
  mode: string; // container | external | absent
  container_name?: string;
  compose_service?: string;
  image?: string;
  host_port?: number;
  container_port?: number;
  baremetal_address?: string;
  compose_address?: string;
  data_volume?: string;
  healthy: boolean;
  detail?: string;
};

export type BootstrapInfra = {
  mysql: BootstrapInfraInstance;
  redis: BootstrapInfraInstance;
};

export type BootstrapStatus = {
  state_exists: boolean;
  secrets: Record<string, string>;
  signing_key_fingerprint?: string;
  artifacts: { env_file: boolean; signing_private_key: boolean; signing_public_key: boolean };
  deploy_token_configured: boolean;
  templates: string[];
  infra: BootstrapInfra;
  defaults: {
    client_ids: Record<string, string>;
    db_names: Record<string, string>;
    app_db_user: string;
    config_files: Record<string, string>;
    baremetal_outputs: Record<string, string>;
  };
  webui: { mode: string; address?: string; pid?: number; healthy?: boolean; detail?: string };
};

export type PlanItem = { step: string; action: string; target: string; detail: string };

export type BootstrapPlan = { items: PlanItem[]; secrets: Record<string, string> };

// 凭据预填提示（契约 1.7.0）：仅"本工具生成且可追溯、并对目标验证通过"的
// 凭据才会携带 value；source 标明来源类别，provenance 指明具体出处。
export type CredentialHint = {
  target: "mysql_admin" | "app_user" | "redis";
  account: string;
  address: string;
  found: boolean;
  source: "managed_container_env" | "bootstrap_state" | "env_file" | "historical" | "none";
  value?: string;
  provenance?: string;
  candidates_checked: number;
  detail: string;
};

export type CredentialHintsReport = {
  generated_at: string;
  hints: CredentialHint[];
};

export type BootstrapStep = { name: string; status: string; detail?: string; updated_at: string };

export type BootstrapRun = {
  id: string;
  state: string; // running | done | failed
  dry_run: boolean;
  steps: Record<string, BootstrapStep>;
  step_order: string[];
  secrets?: Record<string, string>;
  notes?: string[];
  started_at: string;
  finished_at?: string;
};

// 全局发布通道（契约 1.11.0）：一个常驻值，作用于所有走 Grail 取件的
// 裸金属项目；"default" = 不覆盖（各项目沿用清单声明）。容器路径不使用
// Grail 渠道，界面锁定为 Release。
export type ReleaseChannel = "default" | "release" | "candidate" | "ci";

export type ReleaseChannelView = {
  channel: string;
  available: string[];
};

export const api = {
  setupStatus: (signal?: AbortSignal) => requestEnvelope<{ complete: boolean }>("/api/setup", { signal }),
  session: () => requestEnvelope<SessionStatus>("/api/session"),
  login: (token: string) =>
    requestEnvelope<{ auth_required: boolean }>("/api/session/login", {
      method: "POST",
      body: JSON.stringify({ token }),
    }),
  logout: () => requestEnvelope<never>("/api/session/logout", { method: "POST" }),

  cupbearerHealthz: () => requestEnvelope<Record<string, unknown>>("/api/cupbearer/healthz"),
  orchestrationManifests: async () => normalizeManifests(await requestEnvelope<DeployManifests>("/api/orchestration/manifest")),
  orchestrationValidation: async () => normalizeValidation(await requestEnvelope<DeployValidation>("/api/orchestration/validation")),
  orchestrationDiscovery: async () => {
    const preview = await requestEnvelope<DiscoveryPreview>("/api/orchestration/discovery");
    return {
      ...preview,
      warnings: preview.warnings ?? [],
      report: {
        ...preview.report,
        roots: (preview.report.roots ?? []).map((root) => ({
          ...root,
          discovery_depth: root.discovery_depth ?? 1,
          candidates: (root.candidates ?? []).map((candidate) => ({
            ...candidate,
            ports: candidate.ports ?? [],
            evidence: candidate.evidence ?? [],
            blockers: candidate.blockers ?? [],
          })),
          errors: root.errors ?? [],
        })),
      },
    };
  },
  orchestrationDiscoveryImport: async (selection: DiscoveryImportRequest) => {
    const result = await requestEnvelope<DiscoveryImportResult>("/api/orchestration/discovery/import", {
      method: "POST",
      body: JSON.stringify(selection),
    });
    return { imported: result.imported ?? [], skipped: result.skipped ?? [] };
  },
  orchestrationPreflight: async (scope?: { projects?: string; group?: string; target_versions?: Record<string, string> }) => {
    const query = new URLSearchParams();
    if (scope?.projects) query.set("projects", scope.projects);
    if (scope?.group) query.set("group", scope.group);
    if (scope?.target_versions) query.set("target_versions", JSON.stringify(scope.target_versions));
    const suffix = query.size > 0 ? `?${query.toString()}` : "";
    return normalizePreflight(await requestEnvelope<PreflightReport>(`/api/orchestration/preflight${suffix}`))!;
  },
  orchestrationStatus: () => requestEnvelope<DeployStatusReport>("/api/orchestration/status"),
  orchestrationRuns: async () => {
    const list = await requestEnvelope<RunsList>("/api/orchestration/runs");
    return { runs: (list.runs ?? []).map(normalizeSummary) };
  },
  orchestrationRun: async (id: string) =>
    normalizeRun(await requestEnvelope<Run>(`/api/orchestration/runs/${encodeURIComponent(id)}`)),
  triggerDeploy: async (options: RunOptions) =>
    normalizeRun(
      await requestEnvelope<Run>("/api/orchestration/deploy", {
        method: "POST",
        body: JSON.stringify(options),
      })
    ),
  triggerRollback: async (request: RollbackRequest) =>
    normalizeRun(
      await requestEnvelope<Run>("/api/orchestration/rollback", {
        method: "POST",
        body: JSON.stringify(request),
      })
    ),
  triggerContainerDeploy: async () =>
    normalizeRun(
      await requestEnvelope<Run>("/api/orchestration/container-trigger", {
        method: "POST",
        body: JSON.stringify({}),
      })
    ),

  // 全局发布通道（一次改全部项目，下次部署生效）。
  releaseChannelGet: async () => {
    const view = await requestEnvelope<ReleaseChannelView>("/api/orchestration/release-channel");
    return { ...view, available: view.available ?? [] };
  },
  releaseChannelSet: (channel: ReleaseChannel) =>
    requestEnvelope<ReleaseChannelView>("/api/orchestration/release-channel", {
      method: "POST",
      body: JSON.stringify({ channel }),
    }),

  // 首次运行初始化（向导）。
  bootstrapStatus: () => requestEnvelope<BootstrapStatus>("/api/bootstrap/status"),
  bootstrapInfra: () => requestEnvelope<BootstrapInfra>("/api/bootstrap/infra"),
  bootstrapInfraMySQL: (body: unknown) =>
    requestEnvelope<BootstrapInfraInstance>("/api/bootstrap/infra/mysql", {
      method: "POST",
      body: JSON.stringify(body ?? {}),
    }),
  bootstrapInfraRedis: (body: unknown) =>
    requestEnvelope<BootstrapInfraInstance>("/api/bootstrap/infra/redis", {
      method: "POST",
      body: JSON.stringify(body ?? {}),
    }),
  bootstrapCredentialHints: async (body: unknown) => {
    const report = await requestEnvelope<CredentialHintsReport>("/api/bootstrap/credential-hints", {
      method: "POST",
      body: JSON.stringify(body ?? {}),
    });
    return { ...report, hints: report.hints ?? [] };
  },
  bootstrapPlan: (inputs: unknown) =>
    requestEnvelope<BootstrapPlan>("/api/bootstrap/plan", {
      method: "POST",
      body: JSON.stringify(inputs),
    }),
  bootstrapRun: (inputs: unknown) =>
    requestEnvelope<BootstrapRun>("/api/bootstrap/run", {
      method: "POST",
      body: JSON.stringify(inputs),
    }),
  bootstrapRunById: (id: string) =>
    requestEnvelope<BootstrapRun>(`/api/bootstrap/runs/${encodeURIComponent(id)}`),
};

export function isDeployable(entry: DeployManifestEntry): boolean {
  return entry.can_deploy === true;
}

export function processManagers(status: DeployStatusReport): ProcessManagerStatus[] {
  if (status.process_managers) return status.process_managers;
  // Older Cupbearer servers only report Tinyvisor reachability.
  return status.projects.some((project) => project.manager === "tinyvisor" && !project.foreign)
    ? [{ manager: "tinyvisor", reachable: status.tinyvisor_reachable }]
    : [];
}

export function processManagerLabel(manager: ProcessManagerStatus["manager"]): string {
  return manager === "aapanel" ? "宝塔 / aaPanel" : "Tinyvisor";
}

export function managerLabel(manager: string, kind?: string): string {
  if (kind === "external" || manager === "") return "外部依赖";
  if (kind === "plugin" || manager === "plugin") return "插件产物(只登记)";
  if (manager === "tinyvisor") return "Tinyvisor 管理";
  if (manager === "aapanel") return "宝塔面板管理";
  if (manager === "manual") return "人工管理";
  return `${manager} 管理`;
}
