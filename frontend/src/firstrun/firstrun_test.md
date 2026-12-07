# Armorial 开荒（first-run）前端视图组件 · 行为契约

规格依据：`knowledge/0009-armorial-first-run.md`（Product specification · 2026-12-07）。
类型依据：`frontend/src/api.ts` 里的开荒类型段（与 `internal/models/firstrun.go` 的 JSON 形状一一对应）。

本目录下的六个组件是**独立、可复用、无副作用的展示件**，供向导（主线程）接线使用。

## 0. 通用约定

| 约定 | 说明 |
|---|---|
| 无副作用 | 组件自身不发请求、不读 `localStorage`、不写任何持久化状态；唯一的输出是 props 回调。 |
| 数据只进不出 | 所有数据由 props 传入；表单类组件是**受控**的（`edits` 由调用方持有），组件不自己保存草稿。 |
| 类型来源 | 全部类型从 `../api` 导入，组件目录内不重复定义类型；`index.ts` 统一转出组件与用到的类型。 |
| 文案 | 界面文案一律中文；服务名 / 项目 ID / 路径 / 摘要保持原样（等宽字体）。 |
| 技术栈 | React 19 函数组件 + hooks（`useId` / `useMemo`）；样式用 `@ha/ui` 既有组件 + Tailwind 类名，**不引入新的 npm 依赖**。 |
| 密钥 | 密字段的明文**在任何视图里都不出现**：共享设置表只显示"使用既有"，预览面板只显示固定掩码，文件变更只显示"凭据轮换"与受影响身份。 |
| 可访问性 | 输入框有 `<label htmlFor>` 关联；勾选框有 `aria-label`；徽标用 `aria-describedby` 关联来源位置。 |

### 为什么没有自动化测试

`frontend/package.json` 里没有测试框架与测试脚本，而该文件在本次交付中**禁止修改**（不得引入新的 npm 依赖）。
因此本文件按「组件行为说明文档」的形式，逐个组件写清 **props 契约**与**行为契约**，可作为后续补测试的直接依据。
本批组件已用 `react-dom/server` 做过渲染冒烟验证（见文末「验证记录」）。

---

## 1. FieldSourceBadge

`frontend/src/firstrun/FieldSourceBadge.tsx`

字段来源徽标。把「生效值从哪来」渲染成中文徽标，并给出来源位置。

### Props

| 名称 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `source` | `FieldSource` | 是 | `operator_edit` / `manifest_override` / `service_config` / `declared_default` / `unresolved`。 |
| `origin` | `string` | 否 | 来源位置（配置文件路径或清单条目）。给出时在徽标旁以等宽小字显示，完整值在 `title` 里。 |
| `className` | `string` | 否 | 附加类名。 |

### 行为

* 五级来源映射为固定中文名与配色：

  | `source` | 文案 | 配色 |
  |---|---|---|
  | `operator_edit` | 操作员显式编辑 | 强调色（accent，且加粗——唯一"人主动为之"的来源） |
  | `manifest_override` | 实例清单覆盖 | info |
  | `service_config` | 服务配置读取 | ok |
  | `declared_default` | 声明默认值 | neutral |
  | `unresolved` | 未解析 | danger |

* 遇到后端给出的未知取值时，文案回落为"未知来源"、配色回落为 neutral（不抛错、不吞字段）。
* 辅助导出：`fieldSourceLabel(source)`、`fieldSourceTone(source)`。

---

## 2. SharedSettingsForm

`frontend/src/firstrun/SharedSettingsForm.tsx`

**采纳与恢复共用的同一张设置表**（规格 §One settings form）。
采纳读宿主上当前的服务配置，恢复读备份里带的服务配置，两者打开同一张预填表单。

### Props

| 名称 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `fields` | `ResolvedField[]` | 是 | 已按四级优先级解析过的字段。 |
| `edits` | `Record<string, string>` | 是 | 操作员本次的显式编辑，**键为字段的完整 `path`**。组件只读不改。 |
| `onEditChange` | `(project: string, path: string, value: string) => void` | 是 | 字段被改动时回调。`path` 是字段的完整 `path`（与 `edits` 的键一致）。 |
| `onResetField` | `(project: string, path: string) => void` | 是 | "恢复继承值"动作：清掉该字段的操作员显式编辑。 |
| `disabled` | `boolean` | 否 | 禁用全部输入与按钮。默认 `false`。 |
| `project` | `string` | 否 | **（可选扩展）** 这张表覆盖的服务项目 ID。多服务场景请按服务分组渲染并显式传入；缺省时回调里的项目 ID 为空串。 |

> **为什么有可选的 `project`**：`ResolvedField` 里没有服务字段（字段路径形如 `server.http.port`，不带项目前缀），
> 而回调签名要求携带项目 ID。因此服务归属按 **字段级可选 `project` → 表单级 `project` → 空串** 的顺序解析；
> 组件不会去猜字段路径的前缀是不是项目 ID。调用方按服务分组渲染并传 `project` 即可。

### 行为

* **生效值优先级**：`edits[path]` 存在时用编辑值，否则用 `field.value`；编辑值存在即视为该行已被操作员显式编辑，
  来源徽标随之变为"操作员显式编辑"（服务端侧的来源重算由调用方/后端负责）。
* **可编辑字段**：`overridable && !secret` → 渲染输入框；输入即调用 `onEditChange(project, path, value)`；
  空串是合法值（"清空可选域名是一个明确的操作"）。
* **密字段**（`secret === true`）：**只读**，显示"使用既有"徽标 + 来源徽标 + 来源位置；不渲染输入框，
  不回显 `value`（即使后端给的是掩码也不显示）。凭据轮换走独立的轮换流程，不在本表内完成。
* **不可编辑字段**（`overridable === false`）：只读展示生效值，并标注"（不可编辑）"。
* **恢复继承值**：仅当该行存在操作员编辑时出现；点击调用 `onResetField(project, path)`。
  非密行同时显示继承值便于对比；密行**不显示继承值**（只给恢复按钮）。
* **需处理提示**：只对 `source === "unresolved"` 且 `overridable === true`（可处理的必填项）显示"需处理：……"。
  未解析且不可编辑的字段只给一句中性说明（"该项未解析且不可编辑……"），不计入需处理数量。
* **汇总条**：无待处理项时给出"全部 N 个字段均已解析，可在零必填输入的情况下继续"（呼应规格的"零必填输入"）；
  有待处理项时给出警示条并写明剩余数量。
* 空 `fields` → 显示"没有需要配置的字段：来源配置已完整解析，可直接进入审查"。

---

## 3. PreviewPanel

`frontend/src/firstrun/PreviewPanel.tsx`

审查面板：应用之前展示生效值与来源、将要写入的文件变更、受影响消费方与需重载的组件、阻断项。

### Props

| 名称 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `plan` | `PreviewPlan` | 是 | 预览结果（含 `revision` 预览修订号）。 |

### 行为

* 顶部显示**预览修订号**，并说明"源配置或输入变化后该修订号失效，应用前会重新校验"。
* **① 生效值与来源**：逐字段显示标签、字段路径、生效值、来源徽标（复用 `FieldSourceBadge`）。
  * 密字段：值渲染为固定掩码 `••••••••`，并打"密"徽标；**绝不显示明文**。
  * 若该字段在 `plan.changes` 里对应一条 `rotation` 变更，额外打"轮换"徽标。
  * 非密字段若带 `old_value`，显示"变更前：…"。
* **② 将要写入的文件变更**：按 `change.path` 分组；非密字段显示 `旧值 → 新值`（旧值带删除线）；
  密字段**只显示**"凭据轮换"（或"凭据变更"）徽标 + "受影响身份：…"（没有受影响身份时明说"未列出受影响身份"），
  **不显示任何新旧值**。
* **③ 受影响消费方与重载**：左栏 `plan.consumers`，右栏 `plan.reloads`；空列表显示"无"。
* **④ 阻断项**：`plan.blockers` 非空时整块用警示样式（danger 边框/底色 + "本次预览不可应用"徽标）逐条列出；
  为空时显示绿色条"无阻断项，可以进入应用"。
* 附加：`plan.selections` 非空时追加"本次生效的服务集合"（复用 `ServiceSelectionList`）。

---

## 4. ServiceSelectionList

`frontend/src/firstrun/ServiceSelectionList.tsx`

服务集合清单：装什么、为什么被锁上、每个服务要哪些端口与外部依赖。

### Props

| 名称 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `selections` | `ServiceSelection[]` | 是 | 服务集合（依赖闭包 + 可选依赖）。 |
| `onToggle` | `(project: string, checked: boolean) => void` | 否 | 勾选变化回调；不传则纯只读展示。 |

### 行为

* 每条显示：项目 ID、版本、"依赖闭包必需"徽标（`required`）、"已锁定"徽标（`locked`）、
  "外部依赖"徽标（`external`）、内容摘要（`digest`）。
* **锁定说明**：`locked` 时给出一条"为何被锁定：<lock_reason>"；`lock_reason` 缺失时给出兜底说明
  "该条目按规格固定选中，不可取消"。锁定条目的勾选框被禁用。
* **SDK 能力**：`unknown` 显示"能力未知"徽标（danger）并给出一整条警示：
  "能力未知，应用前必须解决：清单未声明 WebUI SDK 能力（可能是 legacy 条目）。浏览器端不会按名称或兜底列表推断"。
  `declared` 显示"已声明 SDK" + SDK 身份；`sdk_free` 显示"已验证无 SDK"。
* **外部依赖**：显示"供应要求：<external_requirement>"，缺失时提示"未声明；请自行确认连接方式与凭据"。
* **依赖**：以徽标列出 `depends_on`。
* **命名监听器**：逐条显示监听器名、端口、绑定地址、公开主机名、托管归属；
  `static` 的静态站额外打"静态站点"徽标并显示文档根。
* **持久目录**：以 `data_dirs` 原文列出。
* 空集合 → 提示"还没有选择任何服务"。
* 辅助导出：`hostingOwnerLabel(owner)`、`sdkCapabilityLabel(capability)`、`sdkCapabilityTone(capability)`。

---

## 5. ImportInspector

`frontend/src/firstrun/ImportInspector.tsx`

导入预览：来源类型、摘要、清单版本/种类/主管器、服务清单、备份项、缺失项、不受支持的声明、所需凭据、拒绝原因。

### Props

| 名称 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `inventory` | `ImportInventory \| null` | 是 | 检视结果；`null` 表示还没生成预览。 |
| `onSelectMode` | `(mode: "adopt" \| "restore") => void` | 否 | 操作员选择分支；不传时两个分支按钮禁用。 |

### 行为

* `inventory === null` → 空状态："尚未生成导入预览"，并明确说明"预览阶段不会安装软件、启动服务、写入数据库或生成凭据"。
* **拒绝原因必须醒目**：`inventory.errors` 非空 → 顶部整块 danger 横幅，标题"导入被拒绝：N 条原因"，
  逐条列出（不截断、不折叠），并提示"修正输入后重新检视；被拒绝的预览不能进入采纳或恢复"；
  此时"采纳 / 恢复"按钮禁用。`errors` 为空 → 绿色条"检视通过：内容完整，可以选择采纳或恢复"。
* **来源摘要**：来源类型（服务器端清单路径 / 服务器端归档路径 / 上传清单 / 上传归档）、清单种类
  （实例清单 / 单服务清单）、清单版本、主管器（Tinyvisor / 宝塔 / aaPanel / 人工管理）、内容摘要（digest）。
* **服务清单**：逐条显示项目 ID、版本、SDK 能力徽标、托管归属徽标、源路径、开发者清单路径、服务配置路径、
  部署目标目录、公开地址、SDK 身份、依赖、声明的持久目录、命名监听器（端口/绑定/公开主机名/托管归属/文档根）。
* **备份项**：逐条显示所属服务、备份文件路径、**清单声明的目标数据库**；
  清单没声明数据库时明说"（清单未声明，不会从文件名推断）"。
* **缺失项 / 不受支持的声明 / 所需凭据**：三栏并列，缺失项与不受支持项用 warn 色；所需凭据去重后展示。
* **分支选择**：两个按钮（采纳既有安装 / 恢复既有部署），只通过 `onSelectMode` 抛给调用方；
  组件本身不做任何安装、启动、写入或凭据生成。
* 辅助导出：`importSourceKindLabel(kind)`、`manifestKindLabel(kind)`、`supervisorLabel(supervisor)`。

---

## 6. ReceiptView

`frontend/src/firstrun/ReceiptView.tsx`

分支特定的完成回执。

### Props

| 名称 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `receipt` | `Receipt` | 是 | 完成回执。 |

### 行为

* **操作与模式**：显示操作种类徽标（全新裸金属部署 / 导入既有安装）、模式徽标
  （采纳既有安装 / 恢复既有部署；裸金属分支显示"不适用（全新部署分支）"）、操作 ID、完成时间、托管归属、公开地址。
* **确切选中的版本**：`versions` 逐条列出（项目 → 版本），并列出 `service_ids`。
* **数据校验项**：`data_verified` 逐条列出；**SDK 构建修订**：`sdk_build_revision` 逐条列出；两者分开两栏。
* **给操作员的主页**（独立强调块）：
  * 显示 `homepage`（可点击，新标签打开）与"主页已验证 / 主页未验证"徽标；
  * 明确写出"这是配置好的 Armorial 应用主页，**不是 Cupbearer 登录页，也不是 SDK Handler 控制端点**"；
  * 若地址里出现 `sdk-handler` / `sdkhandler` 字样，额外给一条黄色提示"这个地址看起来像 SDK Handler 的控制端点，请核对"
    （纯展示层启发式，真正的判定在后端）。
* **外部托管下的两种状态**（`hosting_owner === "external"` 时单独成块）：
  * "文件就绪待交接"：`files_ready_for_handoff` → 已就绪 / 未就绪；
  * "主页已验证"：`homepage_verified` → 已验证 / 未验证；
  * 两者**分开显示**，并写明"文件就绪不等于主页可用"；
  * 只就绪未验证时补一句"当前只有「文件就绪待交接」：产物已备好，但主页尚未验证通过"。
* **降级项**：非空时用 warn 横幅逐条列出。
* **次要入口**：显示"开荒后设置（该页面的设置项尚未设计；返回导航由向导接线）"。
* 辅助导出：`operationKindLabel(kind)`、`operationModeLabel(mode)`。

---

## 7. 统一出口

`frontend/src/firstrun/index.ts` 转出：

* 组件：`FieldSourceBadge`、`SharedSettingsForm`、`PreviewPanel`、`ServiceSelectionList`、`ImportInspector`、`ReceiptView`；
* 组件 props 类型：`FieldSourceBadgeProps`、`SharedSettingsFormProps`、`PreviewPanelProps`、
  `ServiceSelectionListProps`、`ImportInspectorProps`、`ReceiptViewProps`；
* 文案辅助：`fieldSourceLabel`、`fieldSourceTone`、`hostingOwnerLabel`、`sdkCapabilityLabel`、
  `sdkCapabilityTone`、`importSourceKindLabel`、`manifestKindLabel`、`supervisorLabel`、
  `operationKindLabel`、`operationModeLabel`；
* 用到的共享类型：`FieldSource`、`HostingOwner`、`SDKCapability`、`OperationKind`、`OperationMode`、
  `ImportSourceKind`、`ResolvedField`、`PlanFileChange`、`Listener`、`ServiceSelection`、`PreviewPlan`、
  `ImportService`、`ImportBackup`、`ImportInventory`、`ImportSource`、`Receipt`。

每个组件文件同时提供具名导出与默认导出。

## 8. 接线示例（供主线程参考）

```tsx
import { ImportInspector, PreviewPanel, ReceiptView, SharedSettingsForm, ServiceSelectionList }
  from "./firstrun";
import { api, postSettingsPreview, type PreviewPlan, type Receipt } from "./api";

// 1) 导入检视：组件只渲染，"采纳 / 恢复"由向导决定下一步。
<ImportInspector inventory={inventory} onSelectMode={(mode) => setMode(mode)} />

// 2) 共享设置表：草稿由向导持有，组件是受控的。
<SharedSettingsForm
  fields={plan.fields}
  edits={edits}
  project="hrpauth"                       // 建议按服务分组渲染时显式传入
  onEditChange={(project, path, value) => setEdits((prev) => ({ ...prev, [path]: value }))}
  onResetField={(project, path) =>
    setEdits((prev) => {
      const next = { ...prev };
      delete next[path];
      return next;
    })
  }
/>

// 3) 审查：改动早期选择会让预览失效，改完后重新 postSettingsPreview 取新 revision。
<PreviewPanel plan={plan} />

// 4) 回执：完成分支检查通过后由后端给出。
<ReceiptView receipt={receipt} />
```

## 9. 本批**未**覆盖的规格条目（及原因）

| 规格条目 | 原因 |
|---|---|
| §Rotation：凭据轮换的预览 / 应用界面（发行方、每个消费方、作用域变化、快照与回滚） | 本批交付的是"共享设置表 + 预览 + 回执"三件套视图件；轮换有独立的状态机与失败恢复语义（快照、按消费者记录进度、回滚），需要单独的组件与后端接口，不宜塞进共享设置表。共享设置表对密字段按契约只读（"使用既有"）。 |
| §Ports, domains and serving the WebUI：Caddy / 宝塔的托管配置界面（路由生成、站点激活、reload） | 属于站点激活流程，需要服务端生成 Caddyfile 与校验；本批只负责**展示**监听器与托管归属。 |
| §Bare-metal supervisor：主管器选择与面板插件导入界面 | 属于向导的另外两个步骤，由主线程在向导里接线。 |
| §Entry and navigation：步骤流转、断点续跑、返回导航 | 由向导（`frontend/src/wizard/**`）负责；本批组件不持有导航状态。回执里只保留"开荒后设置"这个次要入口的文案。 |
| ~~外部托管下的**文档根**出现在回执里~~（已实现） | 后端已补 `published_root` / `published_revision`（knowledge/0010 §7），`ReceiptView` 展示发布根并提供「复制网站根目录」。 |
| 自动化单元测试 | `frontend/package.json` 禁止修改且不得新增依赖，没有测试框架；改为本行为契约文档 + 渲染冒烟验证。 |

## 10. 回执：接管缺口与静态交接（knowledge/0009 §Adoption gaps，2026-12-07 增补）

- `ReceiptView` 在 `receipt.missing_components` 非空时渲染「已接管 · 缺少 SDK Handler」徽标与逐项原因；纯展示，不发请求（除下述「重新验证首页」动作）。
- 「重新验证首页」调用 `api.verifyOperationHomepage(operation_id)`，成功后以本地结果覆盖回执快照的验证态（`homepage_verified` / 时间戳 / 结论），并回调 `onVerification` 交回向导。
- 「静态文件已发布」与「首页待验证 / 首页已验证」是**各自独立时间戳**的两行结果；面板欢迎页 200 仍显示待验证（判据在服务端）。
- 「复制网站根目录」仅在 `published_root` 存在时出现；「访问 Armorial 首页」仅在 `homepage` 存在时出现。
- `ReceiptStep` 在缺口存在时提供「补齐部署」按钮，调用 `api.createCompleteDraft`，把新草稿操作 ID 通过 `onCompleteDraft` 交回，并如实展示 `still_missing`（待上游产物就绪）。

## 11. 执行记录（LedgerView，knowledge/0009 §Import and execution screens，2026-12-07 增补）

- `LedgerView` 是纯展示件：账本数据 `LedgerData`（`run_steps` / `rollback_points`）由 `ReceiptStep` 经
  `api.getOperationLedger` 取回后以 props 传入；换一个浏览器打开同一操作 ID 必须看到同样的检查点（数据在服务端）。
- 每个检查点一行：资源 / 动作 / 状态徽标（等待操作员 / 运行中 / 完成 / 失败 / 已恢复）/ 时间 / 结果；
  `staged_credential` 为真时附「使用暂存凭据」徽标（明文永不入账）。
- 只有 `failed` 步骤出现「重试失败步骤」按钮；`onRetry` 调 `api.retryLedgerStep`，沿用同一操作 ID，
  已完成步骤与回滚点不变（规格验收例：数据库已恢复 + SDK 构建失败 → 重试只重跑构建）。
- `rollback_points` 非空时渲染「回滚点」区：ID、受影响目标（数据库 / 目录 / 服务）、恢复状态
  （可回滚 / 已用它回滚 / 已丢弃）与登记时间。
- 账本为空时如实提示"这次运行还没有登记任何检查点"，不臆造进度。

## 12. 容器编排五屏（ContainerPlanView / ContainerSetupFlow，knowledge/0009 §Container setup screens，2026-12-07 增补）

- `ContainerPlanView` 是纯展示件：环境探针结果与计划由 `ContainerSetupFlow` 经
  `api.postContainerEnvironment` / `api.postContainerPlan` 取得后传入；取数路径全部为只读，
  界面上没有任何 pull / start / 写盘动作（规格：打开预览不做任何拉取或启动）。
- ① 容器环境：Docker / Compose 连通徽标；运行时缺失时展示「失败的前置条件」并明示
  草稿保持不变，「重新检测」重跑探针。项目名不合规（非 `^[a-z0-9][a-z0-9_-]*$`）或同名
  占用（既有容器 / 卷）都有独立徽标，占用时给出「换一个名字，或走导入流程」。
- ② 服务与镜像：每行给出入选原因、架构、镜像引用（或阻断原因并指回版本 / 父级选择）；
  当前父级发布元数据不存在，未解析到镜像的行如实显示「阻断」，不臆造镜像名。
  基础静态 WebUI 行在 SDK Handler 缺席时仍展示产物与托管去处。
- ③ 网络与存储：容器监听端口与主机绑定 / 发布端口分列呈现；同伴访问走内部服务地址；
  持久挂载标出既有（复用既有）与新建，命名卷归属本次 Compose 项目。
- ④ 确认容器编排：修订徽标 + 阻断清单 + 外部依赖清单；`apply_enabled` 为假时按钮固定禁用
  并标注「应用编排（待上游就绪）」，附 `apply_note` 说明。
- ⑤ 运行与交付：明确逐项检查点走 §11 的执行账本（含失败 pull 重试复用已验证镜像、保留既有卷）。

## 13. 开荒后设置总览（PostSetupPanel，knowledge/0009 §Post-setup settings，2026-12-07 增补）

- 数据来自服务端只读聚合 `api.postSetupOverview`（实例范围：按草稿的根清单 / 导入根匹配运行，
  其他实例的运行不出现）；打开页面不产生任何写操作（服务端有不变性断言）。
- 五个分区各自成面板：待处理事项 / 服务与依赖 / 访问与托管 / 凭据与授权 / 运行与恢复。
  待处理事项为空时隐藏列表，仅显示"没有待处理事项"的说明，不臆造待办。
- 每条待处理事项带补救入口：补齐部署与重新验证首页就地调用
  `api.createCompleteDraft` / `api.verifyOperationHomepage` 后刷新总览；续跑失败步骤跳回
  收据步（§11 账本），编辑设置跳回审阅步——导航不伪造执行。
- 凭据区只出现字段名与种类（数据库账号 / 客户端凭据 / 密字段）及受影响服务，
  永不显示明文；轮换的发行与外部消费方确认仍属上游（见 §9 表格与本批 knowledge/0010）。

## 14. 验证记录

| 检查 | 结果 |
|---|---|
| `cd frontend && npx tsc --noEmit -p tsconfig.json` | 通过（exit 0），`strict: true`、无 `any` 泄漏 |
| `cd frontend && npm run build`（`tsc && vite build`） | 通过 |
| 渲染冒烟（`react-dom/server`，14 组断言） | 全部通过；其中包含"密字段明文不得出现在渲染结果里"的反向断言 |
| `git status --short` | 仅新增 `frontend/src/firstrun/` 下的文件（未改动任何既有文件） |
| `cd frontend && npx tsc --noEmit` + `npx vite build`（§12–§13 组件接线后，2026-12-07） | 通过 |
| `go build ./... && go vet ./... && go test -count=1 ./...`（容器 / 开荒后设置端点落地后） | 通过；`gofmt -l` 仅剩既有 `internal/server/auth_persistence_test.go` |
