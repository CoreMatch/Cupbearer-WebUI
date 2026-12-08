// 首次使用向导的步骤定义与持久化状态。
//
// 设计边界（作者要求）：
//   - 部署路径显式单选：一次部署只走一条路径（裸金属 / 容器）；
//   - 步骤 + 非敏感输入持久化（localStorage），刷新/重开断点续跑；
//     后端运行记录（bootstrap runs / deploy runs）的续跑由服务端负责，
//     前端只恢复"人这一侧"的状态；
//   - 每步可回退、可跳过（跳过留痕），并附"为什么需要这一步"。
//
// 步骤体系（规格 knowledge/0009-armorial-first-run.md）：
//   既有步骤 id 保持不变（path/channel/selfcheck/bootstrap/source/
//   preflight/execute/health），以免破坏既有组件引用；新增开荒步骤
//   supervisor/services/network/review/receipt，并按规格顺序插入：
//   「服务选择必须排在任何会改动的步骤之前」「裸金属部署的第三步是凭据，
//   在主管器与服务选择之后」（规格 §Entry and navigation）。

import i18n from "../i18n";
import type { FieldEdits, HostingOwner, ImportSource } from "../api";

export type DeployPath = "baremetal" | "container";

// 全局发布通道（契约 1.11.0）：null = 向导内尚未选择；"default" = 显式
// 选择"不覆盖"（各项目沿用清单声明的 Grail 渠道）。
export type ReleaseChannel = "default" | "release" | "candidate" | "ci";

export const RELEASE_CHANNELS: ReleaseChannel[] = ["default", "release", "candidate", "ci"];

export type StepId =
  | "path"
  | "channel"
  | "selfcheck"
  | "supervisor"
  | "services"
  | "bootstrap"
  | "network"
  | "source"
  | "preflight"
  | "review"
  | "execute"
  | "health"
  | "receipt";

export const STEP_ORDER: StepId[] = [
  "path",
  "channel",
  "selfcheck",
  "supervisor",
  "services",
  "bootstrap",
  "network",
  "source",
  "preflight",
  "review",
  "execute",
  "health",
  "receipt",
];

// 步骤标题与「为什么需要这一步」文案存放在 wizard 命名空间
// （steps.<id>.title / steps.<id>.why）。这里按调用即时取词而不是在模块
// 加载时固化，切换语言后组件重渲染就能拿到新词条。
export function stepMeta(id: StepId): { title: string; why: string } {
  return {
    title: i18n.t(`wizard:steps.${id}.title`),
    why: i18n.t(`wizard:steps.${id}.why`),
  };
}

// 既有应用账号/库冲突的处置（契约 1.6.0：database.policy）。
// 默认 skip：最保守——不动任何既有对象；无冲突时该值不生效（照常创建）。
export type DbPolicy = "" | "skip" | "reuse" | "takeover";

// 开荒草稿（规格 §One settings form / §Import, adoption and restore）：
// 只保存"人这一侧"的输入与服务端引用。持久化时必须剔除任何明文密钥——
// 浏览器侧的持久化草稿永远不带密钥值（规格 §Credentials and configuration：
// 「浏览器的持久化草稿、公共 WebUI 产物、运行日志、计划与状态响应都不携带
// 密钥值」）。
export type FirstRunDraft = {
  // 根实例清单路径（服务器侧）。
  root_manifest_path: string;
  // 导入根目录（服务器侧路径）；检视只允许在该根内。
  source_root: string;
  // 已勾选的服务项目 ID 集合。
  selected_projects: string[];
  // 操作员本次的显式编辑：字段路径 → 新值。
  // 密钥类字段（路径含 password/secret/token/api_key/key）在持久化时被剔除。
  edits: FieldEdits;
  // 服务端操作 ID（刷新后按它续跑）。
  operation_id: string;
  // 导入来源（服务器端路径或上传暂存区条目）。
  import_source: ImportSource | null;
  // 最近一次预览的修订号；应用请求必须带回它。
  preview_revision: string;
  // 主管器选择（tinyvisor / aapanel）。
  supervisor: string;
  // 本次分支：baremetal / adopt / restore。
  mode: string;
  // 按站点 / 监听器给出的托管归属选择。
  hosting: Record<string, HostingOwner>;
};

// 密钥类键名（大小写不敏感）。api_key 已被 "key" 覆盖。
// 规格 §Credentials and configuration：草稿、产物、日志、计划、状态响应
// 都不得携带密钥明文。
const SECRET_KEY_PATTERN = /password|secret|token|key/i;

// 键名是否属于密钥类。
export function isSecretKey(key: string): boolean {
  return SECRET_KEY_PATTERN.test(key);
}

// 递归剔除密钥类键（对象与数组逐层处理）。
export function stripSecretFields<T>(value: T): T {
  if (Array.isArray(value)) {
    return value.map((item) => stripSecretFields(item)) as unknown as T;
  }
  if (value !== null && typeof value === "object") {
    const result: Record<string, unknown> = {};
    for (const [key, item] of Object.entries(value as Record<string, unknown>)) {
      if (isSecretKey(key)) continue;
      result[key] = stripSecretFields(item);
    }
    return result as unknown as T;
  }
  return value;
}

// 可持久化的开荒草稿（剔除密钥类字段）。
export function publicFirstRunDraft(draft: FirstRunDraft | undefined): FirstRunDraft {
  return stripSecretFields(draft ?? defaultFirstRunDraft());
}

export function defaultFirstRunDraft(): FirstRunDraft {
  return {
    root_manifest_path: "",
    source_root: "",
    selected_projects: [],
    edits: {},
    operation_id: "",
    import_source: null,
    preview_revision: "",
    supervisor: "",
    mode: "",
    hosting: {},
  };
}

// 向导持久化状态（人这一侧）；后端运行记录的续跑不依赖它。
export type WizardState = {
  step: StepId;
  path: DeployPath | null;
  // 全局发布通道：null = 尚未选择（开荒必选步未完成）。
  releaseChannel: ReleaseChannel | null;
  skipped: StepId[];
  // bootstrap 步骤的人填输入（刷新不丢）。
  bootstrapInputs: {
    urls: Record<string, string>;
    adminHost: string;
    adminPort: string;
    adminUser: string;
    adminPassword: string;
    mysqlHostPort: string;
    redisHostPort: string;
    redisPassword: string;
    launchAllowed: boolean;
    dbPolicy: DbPolicy;
    existingPassword: string;
    bmRoot: string;
    bmOutputs: Record<string, string>;
  };
  // 开荒草稿（预览 / 应用 / 导入 / 服务选择的输入）。
  firstRun: FirstRunDraft;
  updatedAt: string;
};

const STORAGE_KEY = "webui-wizard-state-v1";
const LEGACY_STORAGE_KEY = "mv-wizard-state-v1";

export function defaultWizardState(): WizardState {
  return {
    step: "path",
    path: null,
    releaseChannel: null,
    skipped: [],
    bootstrapInputs: {
      urls: {},
      adminHost: "",
      adminPort: "",
      adminUser: "",
      adminPassword: "",
      mysqlHostPort: "",
      redisHostPort: "",
      redisPassword: "",
      launchAllowed: true,
      dbPolicy: "skip",
      existingPassword: "",
      bmRoot: "",
      bmOutputs: {},
    },
    firstRun: defaultFirstRunDraft(),
    updatedAt: new Date().toISOString(),
  };
}

export function loadWizardState(): WizardState {
  try {
    const current = window.localStorage.getItem(STORAGE_KEY);
    const legacy = window.localStorage.getItem(LEGACY_STORAGE_KEY);
    const raw = current ?? legacy;
    if (!raw) {
      return defaultWizardState();
    }
    const parsed = JSON.parse(raw) as Partial<WizardState>;
    const base = defaultWizardState();
    // Scrub legacy password values on the first read of an older draft.
    const savedInputs = parsed.bootstrapInputs;
    const savedFirstRun = parsed.firstRun;
    // 既有约定：读旧草稿时清掉已存的数据库 / Redis 口令；开荒草稿同样
    // 按同一条规则剔除密钥类字段（不引入任何新的密文存储）。
    const publicInputs = publicBootstrapInputs(savedInputs ?? base.bootstrapInputs);
    const publicDraft = publicFirstRunDraft(savedFirstRun ?? base.firstRun);
    const needsScrub =
      legacy !== null ||
      Boolean(savedInputs && (savedInputs.adminPassword || savedInputs.existingPassword || savedInputs.redisPassword)) ||
      JSON.stringify(publicInputs) !== JSON.stringify(savedInputs ?? base.bootstrapInputs) ||
      JSON.stringify(publicDraft) !== JSON.stringify(savedFirstRun ?? base.firstRun);
    if (needsScrub) {
      const scrubbed = { ...parsed, bootstrapInputs: publicInputs, firstRun: publicDraft };
      window.localStorage.setItem(STORAGE_KEY, JSON.stringify(scrubbed));
      window.localStorage.removeItem(LEGACY_STORAGE_KEY);
    }
    return {
      ...base,
      ...parsed,
      releaseChannel: RELEASE_CHANNELS.includes(parsed.releaseChannel as ReleaseChannel)
        ? (parsed.releaseChannel as ReleaseChannel)
        : null,
      bootstrapInputs: { ...base.bootstrapInputs, ...publicInputs },
      firstRun: { ...base.firstRun, ...publicDraft },
      skipped: Array.isArray(parsed.skipped) ? parsed.skipped : [],
      step: STEP_ORDER.includes(parsed.step as StepId) ? (parsed.step as StepId) : "path",
    };
  } catch {
    return defaultWizardState();
  }
}

function publicBootstrapInputs(inputs: WizardState["bootstrapInputs"]) {
  const { adminPassword, existingPassword, redisPassword, ...preferences } = inputs;
  return stripSecretFields(preferences);
}

export function saveWizardState(state: WizardState): void {
  try {
    window.localStorage.setItem(
      STORAGE_KEY,
      JSON.stringify({
        ...state,
        bootstrapInputs: publicBootstrapInputs(state.bootstrapInputs),
        firstRun: publicFirstRunDraft(state.firstRun),
        updatedAt: new Date().toISOString(),
      })
    );
  } catch {
    // 存储不可用（隐私模式等）：向导仍可用，只是不续跑。不静默吞掉
    // 运行状态——后端记录仍在。
  }
}

export function clearWizardState(): void {
  try {
    window.localStorage.removeItem(STORAGE_KEY);
    window.localStorage.removeItem(LEGACY_STORAGE_KEY);
  } catch {
    // 同上：忽略。
  }
}
