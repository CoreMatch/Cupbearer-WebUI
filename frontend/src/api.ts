// 与后端代理层（internal/models/orchestration.go）一一对齐的类型定义。
// 上游形状以 HA-Cupbearer 编排端点实际实现为准；本文件只做镜像，
// 不臆测字段。

import i18n from "./i18n";

export type SessionStatus = {
  auth_required: boolean;
  authenticated: boolean;
};

export type DistributionStatus =
  | { enabled: false }
  | { enabled: true; role: "root" | "mirror"; listen: string; upstream_host?: string };

export type ArtifactStateAction = "yank" | "unyank" | "deprecate" | "cancel-deprecate";

export type DistributionArtifact = {
  version: string;
  published_at: string;
  state: { yanked: boolean; grace: boolean; remove_at?: string };
  resources: { name: string; platform: string; digest: string; size: number; url: string; stored_locally: boolean }[];
};

export type DistributionCatalog = {
  projects: string[];
  versions: DistributionArtifact[];
  next_cursor: string;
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
  // i18n 伴生：与 errors 同序的结构化文案（validate_ 前缀），装载失败
  // 分项在 /deploy/manifests 上同样成对下发。
  error_messages?: BackendMessage[];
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
  // i18n 伴生：与 blockers 同序的结构化文案（discovery_blocker_ 前缀）。
  blocker_messages?: BackendMessage[];
  importable: boolean;
  settings?: { config: string; port: number; public_origin?: string; version: string; revision: string };
  settings_error?: string;
  // settings_error 的结构化伴生（discovery_settings_ 前缀）。
  settings_code?: string;
  settings_params?: Record<string, unknown>;
  existing_manifest: boolean;
  imported: boolean;
};

export type DiscoveryReport = {
  generated_at: string;
  roots: {
    root: string;
    discovery_depth: number;
    candidates: DiscoveryCandidate[];
    errors: string[];
    // i18n 伴生：与 errors 同序的结构化文案（无 code 时为纯回退 text）。
    error_messages?: BackendMessage[];
    truncated: boolean;
  }[];
  // 发现链路自身的告警（环境读取失败等），与 warning_messages 同序。
  warnings?: string[];
  warning_messages?: BackendMessage[];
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
  skipped: {
    directory: string;
    project?: string;
    reason: string;
    // reason 的结构化伴生（discovery_import_skip_ 前缀）。
    reason_code?: string;
    reason_params?: Record<string, unknown>;
  }[];
};

export type DeployValidation = {
  ok: boolean;
  errors: string[];
  warnings: string[];
  // i18n 伴生：与 errors / warnings 同序的结构化文案（validate_ 前缀），
  // 逐条 {code, params, text}；缺登记时 messageText 回退 text 原文。
  error_messages?: BackendMessage[];
  warning_messages?: BackendMessage[];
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
  // detail 的 i18n 结构化伴生（run_ / container_ / docker_ 前缀）。
  detail_code?: string;
  detail_params?: Record<string, unknown>;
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
  // detail 的 i18n 结构化伴生（run_ / container_ 前缀）。
  detail_code?: string;
  detail_params?: Record<string, unknown>;
};

// outcome 取值：pending | up-to-date | deployed | rolled-back | reachable |
// failed | skipped | foreign | plugin | dry-run
export type RunProjectResult = {
  project: string;
  outcome: string;
  detail?: string;
  // detail 的 i18n 结构化伴生（run_ / container_ 前缀）。
  detail_code?: string;
  detail_params?: Record<string, unknown>;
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
  // detail 的 i18n 结构化伴生（preflight_ / validate_ 前缀）。
  detail_code?: string;
  detail_params?: Record<string, unknown>;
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
  // 与 notes 同序的结构化文案（带 code 可字典翻译，无 code 为纯回退）。
  note_messages?: BackendMessage[];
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
  reason: BackendMessage;
};

// 后端失败响应可能携带的 data 段形态（分项错误 / 前置检查报告 / 闸门拒绝 /
// 结构化错误文案）。
export type UpstreamErrorData = {
  errors?: string[];
  // 与 errors 同序的结构化文案（validate_ 前缀；上游接线前为缺省，
  // pairedMessages 长度不符时自动回落 errors 原文）。
  error_messages?: BackendMessage[];
  preflight?: PreflightReport;
  rejections?: ManagerGateRejection[];
  // 初始化向导：逐项字段人话错误（必填缺失当场拦截）。message 的
  // i18n 结构化伴生随 FieldError 一起下发（bootstrap_validate_ 前缀）。
  field_errors?: { field: string; message: string; code?: string; params?: Record<string, unknown> }[];
  // 设置域 400 信封：InvalidInputError 的结构化文案（code + params + 回退 text）。
  message?: BackendMessage;
  // 设置域 409（settings_blocked）：未解决的阻断项（结构化文案）。
  blockers?: BackendMessage[];
  // discovery 校验拒绝（discovery_validate_ 前缀）：结构化码与参数随
  // field 一起放进 data（顶层 code 缺省时 failureFromEnvelope 消费这里）。
  field?: string;
  code?: string;
  params?: Record<string, unknown>;
};

export type ApiFailure = {
  status: number;
  message: string;
  code?: string;
  // bootstrap 信封的顶层插值参数（与 code 配套；代理层原样透传）。
  params?: Record<string, unknown>;
  // 上游 i18n 伴生（distribution / webui status / orchestration 拒绝等）：
  // 顶层 message_code/message_params，failureFromEnvelope 优先按它本地化。
  message_code?: string;
  message_params?: Record<string, unknown>;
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

// 界面展示 ApiError 的统一入口：有已登记 code 时用当前语言的错误文案
//（并带上结构化参数插值）；code 缺失或未登记时回落后端原文（分项细节
// 不能丢）。failure.message 已在信封解析时本地化，这里只做再取词以支持
// 语言切换后的重新渲染。
export function describeApiError(err: unknown): string {
  if (err instanceof ApiError) {
    const { code, message, message_params } = err.failure;
    if (code) {
      return i18n.t(`errors:${code}`, {
        defaultValue: message,
        ns: "errors",
        ...(message_params ?? err.failure.params ?? err.failure.data?.params ?? {}),
      });
    }
    return message;
  }
  return err instanceof Error ? err.message : String(err);
}

// 后端结构化文案（internal/models/message.go）：按 code 查 errors 字典并
// 用 params 插值，未登记时回退 text 原文。
export type BackendMessage = {
  code?: string;
  params?: Record<string, unknown>;
  text?: string;
};

export function messageText(m: BackendMessage | null | undefined): string {
  if (!m) return "";
  if (m.code) {
    return i18n.t(`errors:${m.code}`, {
      defaultValue: m.text || m.code,
      ns: "errors",
      ...(m.params ?? {}),
    });
  }
  return m.text ?? "";
}

// 结构化伴生数组与字符串数组按下标配对：仅当伴生数组存在且长度一致时，
// 逐条走 messageText（命中字典用当前语言，未登记回退 text）；否则整体回
// 落原字符串数组——绝不按 index 硬套错位数组。
export function pairedMessages(
  texts: string[] | undefined,
  messages: BackendMessage[] | undefined,
): string[] {
  const list = texts ?? [];
  if (messages && messages.length === list.length) {
    return list.map((_, index) => messageText(messages[index]));
  }
  return list;
}

// 单条 detail 与其结构化伴生（detail_code / detail_params）配对渲染：有 code
// 时走字典（缺登记回退 detail 原文），无 code 时原样返回 detail。
export function detailText(
  detail: string | undefined,
  code?: string,
  params?: Record<string, unknown>,
): string {
  if (code) {
    return messageText({ code, params, text: detail });
  }
  return detail ?? "";
}

// 失败信封 → ApiError：message 在进入界面文案链路前就按结构化码本地化
//（catch 处直接读 err.message 的既有写法因此自动获得翻译）。本地化优先级：
// 顶层 message_code/message_params（dist_/panel_ 伴生，可带参数插值）
// > 注册表 code（errors:<code>，bootstrap 信封的顶层 code 附带 params 插值）
// > data.code/params（discovery 校验拒绝把结构化码放进 data 段）
// > 回退后端原文。
function failureFromEnvelope(
  body: {
    message?: string;
    code?: string;
    // bootstrap 信封：与顶层 code 配套的插值参数（handlers_bootstrap.go）。
    params?: Record<string, unknown>;
    message_code?: string;
    message_params?: Record<string, unknown>;
    upstream_status?: number;
    data?: unknown;
  },
  status: number,
): ApiFailure {
  const data = (body.data ?? undefined) as UpstreamErrorData | undefined;
  const raw = body.message || i18n.t("api:requestFailed", { status });
  let message = raw;
  if (body.message_code) {
    message = i18n.t(`errors:${body.message_code}`, {
      defaultValue: raw,
      ns: "errors",
      ...(body.message_params ?? {}),
    });
  } else if (body.code) {
    message = i18n.t(`errors:${body.code}`, {
      defaultValue: raw,
      ns: "errors",
      ...(body.params ?? {}),
    });
  } else if (data?.code) {
    message = i18n.t(`errors:${data.code}`, {
      defaultValue: raw,
      ns: "errors",
      ...(data.params ?? {}),
    });
  }
  return {
    status,
    message,
    code: body.code || data?.code,
    params: body.params,
    message_code: body.message_code,
    message_params: body.message_params,
    upstream_status: body.upstream_status,
    data,
  };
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
    params?: Record<string, unknown>;
    message_code?: string;
    message_params?: Record<string, unknown>;
    upstream_status?: number;
    data?: unknown;
  };
  try {
    body = await response.json();
  } catch {
    throw new ApiError({ status: response.status, message: i18n.t("api:invalidJson", { status: response.status }) });
  }

  if (!response.ok || body.success === false) {
    throw new ApiError(failureFromEnvelope(body, response.status));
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
  // detail 的 i18n 结构化伴生（bootstrap_infra_ 前缀）。
  detail_code?: string;
  detail_params?: Record<string, unknown>;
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
  webui: {
    mode: string;
    address?: string;
    pid?: number;
    healthy?: boolean;
    detail?: string;
    // detail 的 i18n 结构化伴生（bootstrap_webui_not_wired 等）。
    detail_code?: string;
    detail_params?: Record<string, unknown>;
  };
};

export type PlanItem = {
  step: string;
  action: string;
  target: string;
  // target 的 i18n 伴生（仅占位标签有码，如 bootstrap_plan_target_*）。
  target_code?: string;
  target_params?: Record<string, unknown>;
  detail: string;
  // detail 的 i18n 结构化伴生（bootstrap_plan_ / bootstrap_step_ 前缀）。
  detail_code?: string;
  detail_params?: Record<string, unknown>;
};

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
  // provenance / detail 的 i18n 结构化伴生（bootstrap_hint_ 前缀）。
  provenance_code?: string;
  provenance_params?: Record<string, unknown>;
  detail_code?: string;
  detail_params?: Record<string, unknown>;
  candidates_checked: number;
  detail: string;
};

export type CredentialHintsReport = {
  generated_at: string;
  hints: CredentialHint[];
};

export type BootstrapStep = {
  name: string;
  status: string;
  detail?: string;
  // detail 的 i18n 结构化伴生（bootstrap_step_ 前缀）。
  detail_code?: string;
  detail_params?: Record<string, unknown>;
  updated_at: string;
};

export type BootstrapRun = {
  id: string;
  state: string; // running | done | failed
  dry_run: boolean;
  steps: Record<string, BootstrapStep>;
  step_order: string[];
  secrets?: Record<string, string>;
  notes?: string[];
  // 与 notes 同序的结构化文案（bootstrap_step_ 前缀）。
  note_messages?: BackendMessage[];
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

  cupbearerHealthz: (signal?: AbortSignal) =>
    requestEnvelope<{ data?: { distribution?: DistributionStatus } }>("/api/cupbearer/healthz", { signal }),
  distributionArtifacts: (query: URLSearchParams, signal: AbortSignal) =>
    requestEnvelope<DistributionCatalog>(`/api/distribution/artifacts?${query.toString()}`, { signal }),
  changeArtifactState: (project: string, channel: string, version: string, action: ArtifactStateAction, adminToken: string) =>
    requestEnvelope<unknown>(`/api/distribution/artifacts/${[project, channel, version, action].map(encodeURIComponent).join("/")}`, {
      method: "POST",
      headers: { Authorization: `Bearer ${adminToken}` },
    }),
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

  // 开荒（Armorial first-run）：预览/应用设置、服务选择解析、导入检视与
  // 操作（operation）生命周期。见 knowledge/0009-armorial-first-run.md。
  settingsPreview: postSettingsPreview,
  settingsApply: postSettingsApply,
  selectionResolve: postSelectionResolve,
  importInspect: postImportInspect,
  importUpload: postImportUpload,
  createOperation,
  getOperation,
  getOperationReceipt,
  completeOperation,
  verifyOperationHomepage,
  createCompleteDraft,
  getOperationLedger,
  postLedgerStep,
  retryLedgerStep,
  postRollbackPoint,
  getRollbackPoints,
  postContainerEnvironment,
  postContainerPlan,
  postSetupOverview,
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
  return manager === "aapanel" ? i18n.t("api:aapanelName") : "Tinyvisor";
}

export function managerLabel(manager: string, kind?: string): string {
  if (kind === "external" || manager === "") return i18n.t("api:managerExternal");
  if (kind === "plugin" || manager === "plugin") return i18n.t("api:managerPlugin");
  if (manager === "tinyvisor") return i18n.t("api:managerTinyvisor");
  if (manager === "aapanel") return i18n.t("api:managerAapanel");
  if (manager === "manual") return i18n.t("api:managerManual");
  return i18n.t("api:managerOther", { manager });
}

// ---------------------------------------------------------------------------
// Armorial 开荒（first-run）——规格 knowledge/0009-armorial-first-run.md
//
// 类型逐字段镜像 internal/models/firstrun.go（只读参考），snake_case 与后端
// JSON 完全一致；前端只做镜像，不臆测字段。
// ---------------------------------------------------------------------------

// 字段生效值的来源，对应规格 §One settings form 的四级优先级：
// 操作员显式编辑 > 根实例清单显式覆盖 > 服务配置读值 > 声明的默认值；
// 四级都没解析出可用值才是 unresolved（只有这种才需要操作员关注）。
export type FieldSource =
  | "operator_edit"
  | "manifest_override"
  | "service_config"
  | "declared_default"
  | "unresolved";

// 站点托管归属（每个站点独立于进程主管器）。
export type HostingOwner = "none" | "caddy" | "external" | "panel";

// WebUI SDK 能力事实。必须由服务生产者的部署清单随版本声明，浏览器端
// 绝不从名称推断（规格 §Service selection）。
export type SDKCapability = "unknown" | "declared" | "sdk_free";

// 操作种类：全新裸金属部署 / 导入既有安装。
export type OperationKind = "baremetal" | "import";

// 操作模式：导入分支下的采纳 / 恢复（裸金属分支为空串）。
export type OperationMode = "adopt" | "restore";

// 操作生命周期状态；规格要求同一操作 ID 续跑，只有分支特定的检查通过
// 才产生完成回执。
export type OperationStatus =
  | "draft"
  | "previewed"
  | "applied"
  | "completed"
  | "failed"
  | "cancelled";

// 导入来源的四种显式输入（服务器端 / 上传 × 清单 / 归档）。
export type ImportSourceKind =
  | "server_manifest_path"
  | "server_archive_path"
  | "uploaded_manifest"
  | "uploaded_archive";

// 已解析字段的生效值与来源。
export type ResolvedField = {
  path: string;
  // label 是界面展示名（结构化文案：code + params + 中文回退 text）。
  label: BackendMessage;
  // Value 是生效值；secret 为真时后端只给掩码，不给明文。
  value?: string;
  // old_value 仅非密字段返回。
  old_value?: string;
  secret: boolean;
  source: FieldSource;
  // origin 指出来源位置（文件路径或清单条目；结构化时为中文回退文本）。
  origin?: string;
  // origin_code 是 origin 为结构化文案时的机器键（如操作员显式编辑）。
  origin_code?: string;
  // overridable 表示操作员是否可编辑该字段。
  overridable: boolean;
};

// 预览中的一处文件变更；密字段只给 secret=true，不给明文新旧值。
export type PlanFileChange = {
  path: string;
  field: string;
  old_value?: string;
  new_value?: string;
  secret?: boolean;
  // rotation 标记该变更属于凭据轮换（规格 §Rotation）。
  rotation?: boolean;
  // affected_clients 列出受影响的消费方身份。
  affected_clients?: string[];
};

// 命名监听器（规格 §Ports, domains and serving the WebUI）。
export type Listener = {
  name: string;
  port: number;
  bind?: string;
  public_hostname?: string;
  hosting_owner: HostingOwner;
  // static 标记静态站点（静态站有公开地址与文档根）。
  static?: boolean;
  document_root?: string;
};

// 服务选择模型中的一个服务。
export type ServiceSelection = {
  project: string;
  version: string;
  // required 标记该服务在依赖闭包中是必需项。
  required: boolean;
  // locked 表示该条目被勾选并锁定（Core 与 Armorial WebUI 在新部署与整实例恢复中锁定）。
  locked: boolean;
  // lock_reason 说明为何被锁定（结构化文案；规格要求可解释）。
  lock_reason?: BackendMessage;
  // sdk 是声明的 SDK 身份（若有）。
  sdk?: string;
  sdk_capability: SDKCapability;
  // digest 是内容摘要。
  digest?: string;
  // depends_on 是该服务声明的依赖项目 ID。
  depends_on?: string[];
  // listeners 是该服务声明的命名监听器。
  listeners?: Listener[];
  // data_dirs 是声明的持久目录。
  data_dirs?: string[];
  // external 标记外部依赖（MySQL / Redis 等）。
  external?: boolean;
  // external_requirement 描述外部依赖的连接或供应要求。
  external_requirement?: string;
};

// 审查并应用前的预览结果（规格 §One settings form、§Adopt）。
export type PreviewPlan = {
  // revision 是预览修订号；输入或源配置变化后失效，应用请求必须带回。
  revision: string;
  fields: ResolvedField[];
  changes: PlanFileChange[];
  consumers: string[];
  reloads: string[];
  // blockers 为空表示可应用（结构化文案）。
  blockers: BackendMessage[];
  // adoption_gaps 是采纳分支登记的接管缺口（规格 §Adoption gaps）。
  adoption_gaps?: MissingComponent[];
  // selections 是本次生效的服务集合快照。
  selections?: ServiceSelection[];
};

// 一个"已接管但组件缺失"的缺口条目。
export type MissingComponent = {
  project: string;
  // reason 说明缺口来源（结构化文案）。
  reason: BackendMessage;
};

// 应用预览后的结果。
export type ApplyResult = {
  operation_id: string;
  applied: boolean;
  written_files?: string[];
  // inventory_only 表示零变更计划：只写清单，不动运行中的进程。
  inventory_only: boolean;
  // pending_actions 是需要操作员手工完成的动作（如外部管理器的手工 reload；结构化文案）。
  pending_actions?: BackendMessage[];
  // adoption_gaps 是本次应用登记的接管缺口（仅采纳分支）。
  adoption_gaps?: MissingComponent[];
};

// 导入检视出的一个服务。
export type ImportService = {
  // path 是清单给出的源路径（相对实例清单解析）。
  path: string;
  // project 是项目 ID，来自开发者清单；目录名不携带身份。
  project: string;
  version: string;
  depends_on?: string[];
  listeners?: Listener[];
  data_dirs?: string[];
  sdk_capability: SDKCapability;
  sdk?: string;
  // manifest_path 是开发者清单在源内的实际路径。
  manifest_path?: string;
  // config_path 是随附的服务配置文件路径（若存在）。
  config_path?: string;
  // hosting 是实例清单给出的托管选择。
  hosting?: HostingOwner;
  // install_dir 是部署目标目录。
  install_dir?: string;
  // public_url 是实例清单给出的公开地址。
  public_url?: string;
};

// 导入检视出的一个备份项（MySQL 转储等）。
export type ImportBackup = {
  // service 是所属服务项目 ID。
  service: string;
  // path 是备份文件路径（相对实例清单解析）。
  path: string;
  // database 是声明的目标数据库名；绝不从文件名推断。
  database?: string;
};

// 导入检视的统一清单：两种传输（服务器端 / 上传）喂同一个检视器，
// 相同内容返回相同清单。
export type ImportInventory = {
  source_kind: ImportSourceKind;
  // digest 是输入内容摘要；相同内容必须得到相同摘要。
  digest: string;
  manifest_version: number;
  // kind 是清单种类（instance / service）。
  kind: string;
  supervisor?: string;
  services: ImportService[];
  backups: ImportBackup[];
  // missing 是缺失的产物 / 备份项。
  missing?: string[];
  // unsupported 是不受支持的声明。
  unsupported?: string[];
  required_credentials?: string[];
  // errors 是检视期拒绝原因（归档穿越、逃链、重复目标、无效清单、超限展开、校验和不符）。
  errors?: string[];
};

// 一次导入检视的输入。
export type ImportSource = {
  kind: ImportSourceKind;
  // path 用于服务器端两种来源；必须是配置导入根内的路径。
  path?: string;
  // upload_id 用于上传两种来源，指向暂存区条目。
  upload_id?: string;
};

// 分支特定的完成回执（规格 §Completion and acceptance）。
export type Receipt = {
  operation_id: string;
  kind: OperationKind;
  mode: OperationMode | "";
  // versions 记录确切选中的版本。
  versions?: Record<string, string>;
  service_ids?: string[];
  // sdk_build_revision 记录 SDK 构建修订号（适用时）。
  sdk_build_revision?: Record<string, string>;
  // data_verified 记录已校验的数据项。
  data_verified?: string[];
  public_url?: string;
  hosting_owner?: HostingOwner;
  // homepage 是给操作员的主页（绝不能是 CB 登录页或 SDK Handler 控制端点）。
  homepage?: string;
  // files_ready_for_handoff 表示外部托管下"文件就绪待交接"。
  files_ready_for_handoff?: boolean;
  // published_root / published_revision：静态发布根与已发布修订号。
  published_root?: string;
  published_revision?: string;
  // 静态文件已发布 / 首页待验证 / 首页已验证 是各自独立时间戳的结果。
  files_published_at?: string;
  homepage_checked_at?: string;
  homepage_verified_at?: string;
  homepage_verify_note?: string;
  // homepage_verified 表示主页已验证。
  homepage_verified?: boolean;
  // missing_components：已接管 · 缺少 <组件>（规格 §Adoption gaps）。
  missing_components?: MissingComponent[];
  // degraded 记录降级项（某个服务缺席或健康降级）。
  degraded?: string[];
  completed_at: string;
};

// 一次开荒操作的持久化记录。
export type Operation = {
  id: string;
  kind: OperationKind;
  mode: OperationMode | "";
  status: OperationStatus;
  // draft 是操作员输入；不得含明文密钥。
  draft?: Record<string, unknown>;
  // preview_revision 是最近一次预览的修订号。
  preview_revision?: string;
  // inventory 是导入检视结果（导入分支）。
  inventory?: ImportInventory;
  // receipt 是完成回执。
  receipt?: Receipt;
  // adoption_gaps 是最近一次应用登记的接管缺口。
  adoption_gaps?: MissingComponent[];
  // settings 是最近一次预览/应用的清单上下文（补齐部署草稿复用）。
  settings?: {
    mode: string;
    root_manifest_path?: string;
    source_root?: string;
    selected_projects?: string[];
  };
  // run_steps / rollback_points 是执行账本（服务端落盘，跨浏览器一致）。
  run_steps?: OperationRunStep[];
  rollback_points?: RollbackPoint[];
  blockers?: string[];
  created_at: string;
  updated_at: string;
};

// ---- 请求体 / 响应体辅助类型 ----

// 操作员显式编辑：字段路径 → 新值。持久化时密钥类字段会被剔除。
export type FieldEdits = Record<string, string | number | boolean | null>;

// 预览 / 应用的公共输入。
export type SettingsInput = {
  // mode 是本次开荒分支（baremetal / adopt / restore）。
  mode: string;
  // root_manifest_path 是服务器侧的根实例清单路径。
  root_manifest_path?: string;
  // source_root 是服务器侧的导入根目录。
  source_root?: string;
  // selected_projects 是已勾选的服务项目 ID 集合。
  selected_projects?: string[];
  // edits 是操作员本次的显式编辑。
  edits?: FieldEdits;
};

// 应用请求 = 预览输入 + 预览修订号（防止拿旧预览应用新输入）。
export type SettingsApplyInput = SettingsInput & {
  preview_revision?: string;
};

// 服务选择解析的输入（解析依赖闭包与外部依赖）。
export type SelectionResolveInput = {
  root_manifest_path?: string;
  source_root?: string;
  selected_projects?: string[];
};

// 服务选择解析的结果。
export type SelectionResolveResult = {
  selections: ServiceSelection[];
  // blockers 是解析出的阻断项（结构化文案）。
  blockers: BackendMessage[];
};

// 上传暂存结果。
export type ImportUploadResult = {
  upload_id: string;
  digest: string;
  size: number;
};

// 创建操作的请求体。
export type CreateOperationInput = {
  kind: OperationKind;
  mode?: OperationMode;
  // draft 是操作员输入；服务端持久化时不得含明文密钥。
  draft?: Record<string, unknown>;
};

// ---------------------------------------------------------------------------
// 开荒请求函数
// ---------------------------------------------------------------------------

// multipart 上传用的信封读取：与 requestEnvelope 同样的成功/失败语义，
// 但绝不设置 Content-Type —— 浏览器必须自己带 multipart/form-data 边界。
async function requestFormEnvelope<T>(path: string, form: FormData): Promise<T> {
  const response = await fetch(path, { method: "POST", body: form });

  let body: {
    success?: boolean;
    message?: string;
    code?: string;
    params?: Record<string, unknown>;
    message_code?: string;
    message_params?: Record<string, unknown>;
    upstream_status?: number;
    data?: unknown;
  };
  try {
    body = await response.json();
  } catch {
    throw new ApiError({ status: response.status, message: i18n.t("api:invalidJson", { status: response.status }) });
  }

  if (!response.ok || body.success === false) {
    throw new ApiError(failureFromEnvelope(body, response.status));
  }
  return body.data as T;
}

// 预览开荒设置：把当前草稿解析成"生效值 + 来源 + 将要写入的变更"，
// 返回预览修订号。对应规格 §One settings form「预览呈现生效值及其来源、
// 变更文件、受影响消费方与所需 reload」与 §Import, adoption and restore
// 「预览期间不得有任何钩子、启动、数据库写入或凭据生成」。
export async function postSettingsPreview(input: SettingsInput): Promise<PreviewPlan> {
  const plan = await requestEnvelope<PreviewPlan>("/api/settings/preview", {
    method: "POST",
    body: JSON.stringify(input),
  });
  return {
    ...plan,
    fields: plan.fields ?? [],
    changes: plan.changes ?? [],
    consumers: plan.consumers ?? [],
    reloads: plan.reloads ?? [],
    blockers: plan.blockers ?? [],
    selections: plan.selections ?? [],
  };
}

// 应用预览：带上预览修订号提交一次变更；后端重新校验输入后才写入。
// 对应规格 §One settings form「向操作员展示生成的变更与唯一的应用动作」
// 与 §Adopt「零变更计划只写清单，不动运行中的进程」。
export async function postSettingsApply(input: SettingsApplyInput): Promise<ApplyResult> {
  const result = await requestEnvelope<ApplyResult>("/api/settings/apply", {
    method: "POST",
    body: JSON.stringify(input),
  });
  return {
    ...result,
    written_files: result.written_files ?? [],
    pending_actions: result.pending_actions ?? [],
  };
}

// 解析服务选择：从所选版本的清单解析依赖闭包、外部依赖与 SDK 能力事实。
// 对应规格 §Service selection「解析每个所选服务清单版本的必需依赖闭包；
// 未知 SDK 能力必须在应用前解决；浏览器端不得推断」。
export async function postSelectionResolve(input: SelectionResolveInput): Promise<SelectionResolveResult> {
  const result = await requestEnvelope<SelectionResolveResult>("/api/selection/resolve", {
    method: "POST",
    body: JSON.stringify(input),
  });
  return {
    selections: result.selections ?? [],
    blockers: result.blockers ?? [],
  };
}

// 导入检视：四种显式输入（服务器端清单路径 / 上传清单 / 服务器端归档 /
// 上传归档）喂同一个检视器，返回同一份清单。对应规格 §Import, adoption
// and restore「两种传输喂一个检视器，相同内容返回相同清单」。
export async function postImportInspect(source: ImportSource): Promise<ImportInventory> {
  const inventory = await requestEnvelope<ImportInventory>("/api/import/inspect", {
    method: "POST",
    body: JSON.stringify({ source }),
  });
  return {
    ...inventory,
    services: inventory.services ?? [],
    backups: inventory.backups ?? [],
    missing: inventory.missing ?? [],
    unsupported: inventory.unsupported ?? [],
    required_credentials: inventory.required_credentials ?? [],
    errors: inventory.errors ?? [],
  };
}

// 上传归档 / 清单到服务器暂存区，返回暂存区 ID 与内容摘要。
// 对应规格 §Import, adoption and restore「上传的清单无法访问操作员电脑上
// 的相邻文件」与「绑定 apply 请求到被检查过的内容」。
export async function postImportUpload(file: File): Promise<ImportUploadResult> {
  const form = new FormData();
  form.append("file", file);
  const result = await requestFormEnvelope<ImportUploadResult>("/api/import/upload", form);
  return {
    upload_id: result.upload_id,
    digest: result.digest,
    size: result.size ?? 0,
  };
}

// 创建一次开荒操作（裸金属部署或导入），拿到可续跑的操作 ID。
// 对应规格 §Entry and navigation「刷新按服务端草稿或运行 ID 续跑」
// 与 §Completion and acceptance「同一操作 ID 续跑」。
export async function createOperation(input: CreateOperationInput): Promise<Operation> {
  const operation = await requestEnvelope<Operation>("/api/operations", {
    method: "POST",
    body: JSON.stringify(input),
  });
  return { ...operation, blockers: operation.blockers ?? [] };
}

// 读取操作当前状态（草稿 / 预览 / 已应用 / 已完成 / 失败）。
// 对应规格 §Entry and navigation「刷新恢复进行中的操作」。
export async function getOperation(id: string): Promise<Operation> {
  const operation = await requestEnvelope<Operation>(`/api/operations/${encodeURIComponent(id)}`);
  return { ...operation, blockers: operation.blockers ?? [] };
}

// 读取操作的完成回执（未完成时后端返回错误）。
// 对应规格 §Completion and acceptance「完成回执记录操作、确切版本、
// 数据校验、SDK 构建修订号、公开地址与托管归属」。
export async function getOperationReceipt(id: string): Promise<Receipt> {
  return requestEnvelope<Receipt>(`/api/operations/${encodeURIComponent(id)}/receipt`);
}

// 提交完成回执（回执字段即请求体），由后端校验分支特定的完成检查。
// 对应规格 §Completion and acceptance「只有分支特定的检查通过才产生完成回执」。
export async function completeOperation(id: string, receipt: Partial<Receipt>): Promise<Receipt> {
  return requestEnvelope<Receipt>(`/api/operations/${encodeURIComponent(id)}/complete`, {
    method: "POST",
    body: JSON.stringify(receipt ?? {}),
  });
}

// 重新验证首页的结果（规格 §Adoption gaps：两个独立时间戳的结果）。
export type HomepageVerification = {
  homepage_verified: boolean;
  homepage_checked_at: string;
  homepage_verified_at?: string;
  homepage_verify_note: string;
  files_ready_for_handoff?: boolean;
  files_published_at?: string;
  published_root?: string;
  published_revision?: string;
};

export async function verifyOperationHomepage(
  id: string,
  input?: { homepage?: string; expected_revision?: string; asset_path?: string },
): Promise<HomepageVerification> {
  return requestEnvelope<HomepageVerification>(
    `/api/operations/${encodeURIComponent(id)}/verify-homepage`,
    { method: "POST", body: JSON.stringify(input ?? {}) },
  );
}

// 补齐部署草稿：独立操作 + 预选缺失组件与其必需依赖（规格 §Adoption gaps）。
export type CompleteDraftResult = {
  operation: Operation;
  projects: string[];
  added: string[];
  still_missing: string[];
  selections: ServiceSelection[];
  // blockers 是新集合的阻断项（结构化文案）。
  blockers: BackendMessage[];
};

export async function createCompleteDraft(
  id: string,
  missingProjects?: string[],
): Promise<CompleteDraftResult> {
  return requestEnvelope<CompleteDraftResult>(
    `/api/operations/${encodeURIComponent(id)}/complete-draft`,
    { method: "POST", body: JSON.stringify(missingProjects?.length ? { missing_projects: missingProjects } : {}) },
  );
}

// ---- 执行记录账本（规格 §Import and execution screens）----
//
// 账本在服务端：换一个浏览器打开同一次运行必须看到同样的检查点。
// 面板不执行步骤本身（执行归 Cupbearer / 操作员），只登记状态、时间与结果。

// 单个资源步骤的状态。
export type OperationStepStatus =
  | "waiting_operator"
  | "running"
  | "completed"
  | "failed"
  | "recovered";

// 执行账本里的一条逐项检查点：资源、动作、状态、时间与结果。
export type OperationRunStep = {
  name: string;
  resource: string;
  action: string;
  status: OperationStepStatus;
  result?: string;
  started_at?: string;
  finished_at?: string;
  rollback_point_ref?: string;
  staged_credential?: boolean;
};

// 替换/恢复前留下的回滚点引用（备份本体归 Cupbearer 侧）。
export type RollbackPoint = {
  id: string;
  target: string;
  kind: "database" | "directory" | "service";
  backup_identity?: string;
  created_at: string;
  recovery_state?: "available" | "restored" | "discarded" | "";
};

// 账本统一响应形状。
export type LedgerData = {
  operation_id: string;
  operation_status: OperationStatus;
  run_steps: OperationRunStep[];
  rollback_points: RollbackPoint[];
};

// 步骤登记请求体（同一 name 重复登记视为覆盖更新，幂等）。
export type LedgerStepInput = {
  name: string;
  resource: string;
  action: string;
  status: OperationStepStatus;
  result?: string;
  started_at?: string;
  finished_at?: string;
  rollback_point_ref?: string;
  staged_credential?: boolean;
};

function normalizeLedger(data: LedgerData): LedgerData {
  return {
    ...data,
    run_steps: data.run_steps ?? [],
    rollback_points: data.rollback_points ?? [],
  };
}

// 读取执行账本（跨浏览器一致：数据在服务端）。
export async function getOperationLedger(id: string): Promise<LedgerData> {
  return normalizeLedger(
    await requestEnvelope<LedgerData>(`/api/operations/${encodeURIComponent(id)}/ledger`),
  );
}

// 登记/更新一个资源步骤的检查点。
export async function postLedgerStep(id: string, step: LedgerStepInput): Promise<LedgerData> {
  return normalizeLedger(
    await requestEnvelope<LedgerData>(`/api/operations/${encodeURIComponent(id)}/ledger/steps`, {
      method: "POST",
      body: JSON.stringify(step),
    }),
  );
}

// 重试失败步骤：沿用同一操作 ID 与既有检查点续跑，回滚点不变。
export async function retryLedgerStep(id: string, stepName: string): Promise<LedgerData> {
  return normalizeLedger(
    await requestEnvelope<LedgerData>(`/api/operations/${encodeURIComponent(id)}/ledger/retry`, {
      method: "POST",
      body: JSON.stringify({ step: stepName }),
    }),
  );
}

// 登记替换前的回滚点引用。
export async function postRollbackPoint(
  id: string,
  input: { id?: string; target: string; kind: RollbackPoint["kind"]; backup_identity?: string; recovery_state?: string },
): Promise<LedgerData> {
  return normalizeLedger(
    await requestEnvelope<LedgerData>(`/api/operations/${encodeURIComponent(id)}/ledger/rollback`, {
      method: "POST",
      body: JSON.stringify(input),
    }),
  );
}

// 查看回滚点（受影响目标与恢复状态）。
export async function getRollbackPoints(id: string): Promise<RollbackPoint[]> {
  const result = await requestEnvelope<{ rollback_points?: RollbackPoint[] }>(
    `/api/operations/${encodeURIComponent(id)}/rollback-points`,
  );
  return result.rollback_points ?? [];
}

// ---- 容器编排开荒（规格 §Container setup screens）----

export type ContainerEnvironment = {
  host: string;
  docker_ok: boolean;
  // docker_detail / compose_detail 是结构化文案（命令原始输出为回退 text）。
  docker_detail?: BackendMessage;
  compose_ok: boolean;
  compose_detail?: BackendMessage;
  project_name: string;
  project_name_valid: boolean;
  existing_containers?: string[];
  existing_volumes?: string[];
  collides: boolean;
};

export type ContainerServiceRow = {
  project: string;
  version?: string;
  // reason 是入选原因（结构化文案）。
  reason: BackendMessage;
  architecture?: string;
  image?: string;
  digest?: string;
  base_webui?: boolean;
  hosting_destination?: string;
  blocked?: boolean;
  // block_reason 指回版本 / 父级选择的修复路径（结构化文案）。
  block_reason?: BackendMessage;
};

export type ContainerListenerRow = {
  project: string;
  name: string;
  container_port: string;
  host_bind: string;
  published_port: string;
  internal_address: string;
};

export type ContainerMountRow = {
  project: string;
  container_path: string;
  host_path?: string;
  named_volume?: string;
  existing: boolean;
};

export type ContainerPlan = {
  revision: string;
  environment: ContainerEnvironment;
  services: ContainerServiceRow[];
  listeners: ContainerListenerRow[];
  mounts: ContainerMountRow[];
  external: { project: string; requirement?: string }[];
  // blockers 是应用编排前必须解决的事项（结构化文案）。
  blockers: BackendMessage[];
  apply_enabled: boolean;
  // apply_note / run_steps_note 是结构化文案。
  apply_note?: BackendMessage;
  run_steps_note?: BackendMessage;
};

// 容器环境探针（重新检测 = 再调一次）。
export async function postContainerEnvironment(projectName: string): Promise<ContainerEnvironment> {
  return requestEnvelope<ContainerEnvironment>("/api/container/environment", {
    method: "POST",
    body: JSON.stringify({ project_name: projectName }),
  });
}

// 容器编排计划：纯读，无 pull / 无 start。
export async function postContainerPlan(input: SettingsInput & { project_name: string }): Promise<ContainerPlan> {
  const plan = await requestEnvelope<ContainerPlan>("/api/container/plan", {
    method: "POST",
    body: JSON.stringify(input),
  });
  return {
    ...plan,
    services: plan.services ?? [],
    listeners: plan.listeners ?? [],
    mounts: plan.mounts ?? [],
    external: plan.external ?? [],
    blockers: plan.blockers ?? [],
  };
}

// ---- 开荒后设置（规格 §Post-setup settings）----

export type PostSetupPendingItem = {
  kind: "missing_component" | "homepage_pending" | "external_credential_consumer" | "interrupted_run" | "blocker";
  // title / detail 是结构化文案（detail 引用上游原文时为纯回退 text）。
  title: BackendMessage;
  detail?: BackendMessage;
  operation_id?: string;
  remedy: "complete_draft" | "verify_homepage" | "ledger_retry" | "edit_settings";
};

export type PostSetupServiceRow = {
  project: string;
  version?: string;
  manager?: string;
  health?: string;
  sdk?: string;
  sdk_capability: SDKCapability;
  missing_dependencies?: string[];
  locked?: boolean;
};

export type PostSetupSiteRow = {
  project: string;
  public_url?: string;
  hosting: HostingOwner;
  static_root?: string;
  revision?: string;
  homepage_verified: boolean;
  last_checked_at?: string;
  verified_at?: string;
  operation_id?: string;
};

export type PostSetupCredentialRow = {
  service: string;
  field: string;
  kind: string;
  assigned_services?: string[];
  last_verified?: string;
};

export type PostSetupRunRow = {
  operation_id: string;
  kind: OperationKind;
  mode: OperationMode | "";
  status: OperationStatus;
  updated_at?: string;
  failed_steps?: string[];
  rollback_points?: RollbackPoint[];
  interrupted?: boolean;
};

export type PostSetupOverview = {
  instance: { mode: string; root_manifest_path?: string; source_root?: string };
  pending_items: PostSetupPendingItem[];
  services: PostSetupServiceRow[];
  sites: PostSetupSiteRow[];
  credentials: PostSetupCredentialRow[];
  runs: PostSetupRunRow[];
  // note 说明读取边界与尚未接线的上游（结构化文案）。
  note?: BackendMessage;
};

// 开荒后设置总览：打开页面只发生读取。
export async function postSetupOverview(input: SettingsInput): Promise<PostSetupOverview> {
  const overview = await requestEnvelope<PostSetupOverview>("/api/postsetup/overview", {
    method: "POST",
    body: JSON.stringify(input),
  });
  return {
    ...overview,
    pending_items: overview.pending_items ?? [],
    services: overview.services ?? [],
    sites: overview.sites ?? [],
    credentials: overview.credentials ?? [],
    runs: overview.runs ?? [],
  };
}
