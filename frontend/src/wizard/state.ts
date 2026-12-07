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

export const STEP_META: Record<StepId, { title: string; why: string }> = {
  path: {
    title: "选择部署路径",
    why: "裸金属与容器是两条互斥的链路：裸金属由 Cupbearer 切换版本目录，再通过 Tinyvisor 或宝塔守卫重启；容器由 compose 模板承载，Cupbearer 只做一键触发。配置渲染、基础设施连接形态、执行入口都随路径不同，所以必须先选定、且一次部署只走一条。",
  },
  channel: {
    title: "发布通道",
    why: "走 Grail 取件的裸金属项目共用一个全局发布通道（release / candidate / ci）。开荒时必须显式选择：选「默认」即不覆盖，各项目沿用自家清单声明的渠道；选显式渠道则一次作用于全部项目（下次部署生效，绝不回写任何项目清单）。注意：Docker/容器路径不使用 Grail 渠道（产物走镜像），容器链路下通道锁定为 Release，candidate/ci 不可选。",
  },
  selfcheck: {
    title: "环境与依赖自检",
    why: "部署需要 Cupbearer 编排已启用、清单可装载、基础设施就绪。这一步把问题一次查全，避免走到后面才逐个踩雷。",
  },
  supervisor: {
    title: "主管器",
    why: "裸金属的主管器只管被托管的进程（静态产物与外部依赖各走自己的生命周期）。Tinyvisor 缺失时安装固定版本并保证 tmux 依赖与开机自启；宝塔面板要先拿到插件并通过自检，空面板也要能继续。先定主管器，后面的服务选择才知道按什么注册进程。",
  },
  services: {
    title: "服务选择",
    why: "服务选择必须排在任何会改动的步骤之前：从所选版本的清单解析必需依赖闭包，列出 MySQL / Redis 等外部依赖的连接或供应要求。Armorial Core 与 Armorial WebUI 在新部署和整实例恢复中锁定并说明锁定原因；WebUI SDK 能力未知的服务必须在应用前解决——浏览器端绝不从名称推断。",
  },
  bootstrap: {
    title: "密钥与初始化",
    why: "平台的全部密钥、数据库、签名密钥与配置渲染由后端幂等生成/推导（Cupbearer bootstrap 层）。这一步之后才有可供服务启动的配置与基础设施；重复运行只补齐缺失项，绝不覆盖已有值。开荒流程里它是第三步——在主管器与服务选择之后。",
  },
  network: {
    title: "网络与托管",
    why: "每个服务与命名监听器一行：监听端口、绑定地址、可选公开主机名与托管归属；静态站有公开地址与文档根，只在托管方式需要时才另占端口。重复监听器、冲突主机名与被占端口必须当场拒绝。托管按站点决定，与进程主管器相互独立。",
  },
  source: {
    title: "产物来源",
    why: "部署 = 把产物放到目标机器上。每个项目在清单里声明产物来源（local_path / ci_release / grail；容器路径为镜像引用）。来源的前置条件不满足时，部署会在预检/执行阶段失败，所以先在这里核对。",
  },
  preflight: {
    title: "预检",
    why: "Cupbearer 在运行开局前把能查的问题一次查全（目录/软链可写、端口占用、所需守护进程的可达性、产物在场、磁盘空间、依赖可达）。阻断项会直接拒绝运行——先看到它们，比点了执行再失败省事。",
  },
  review: {
    title: "审查并应用",
    why: "把将要写入的变更摊开给操作员看：生效值与来源、变更文件、受影响消费方、需要 reload/restart 的组件、凭据轮换的影响面。预览只是数据——不启动服务、不写数据库、不生成凭据；应用前重新校验输入，源配置一变预览就失效。改动更早的选择会连带作废依赖它的预览。",
  },
  execute: {
    title: "执行",
    why: "真正触发部署：裸金属按项目逐个 产物落盘→版本切换→重启→健康判定；容器路径一键拉起整个栈。建议先演练（dry-run）看一遍计划。",
  },
  health: {
    title: "健康确认",
    why: "部署完成的标志不是'命令返回了'，而是声明版本=活跃版本、进程活着、健康探测通过。这一步给出终局核对，失败的项目会在这里显形。",
  },
  receipt: {
    title: "完成回执",
    why: "回执记录这次操作的确切结果：选中的版本、数据校验、SDK 构建修订号、公开地址与托管归属。外部托管下要区分“文件就绪待交接”和“主页已验证”；给出的是 Armorial 主页，绝不是 CB 登录页或 SDK Handler 控制端点。次要去处是「开荒后设置」。",
  },
};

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
