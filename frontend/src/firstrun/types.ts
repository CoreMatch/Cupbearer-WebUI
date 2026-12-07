// Armorial 开荒（first-run）的前端共享类型入口。
//
// 定义体住在 frontend/src/api.ts（与后端 internal/models/firstrun.go
// 逐字段对齐，规格 knowledge/0009-armorial-first-run.md）；本文件只做
// re-export，让导入视图 / 向导步骤等按领域引用，不必记住类型放在哪。
//
// 用法：import type { PreviewPlan, ServiceSelection } from "../firstrun/types";

export type {
  // 字段来源与优先级
  FieldSource,
  // 托管归属
  HostingOwner,
  // SDK 能力事实
  SDKCapability,
  // 已解析字段
  ResolvedField,
  // 预览中的文件变更
  PlanFileChange,
  // 命名监听器
  Listener,
  // 服务选择
  ServiceSelection,
  // 预览计划
  PreviewPlan,
  // 应用结果
  ApplyResult,
  // 导入检视
  ImportService,
  ImportBackup,
  ImportInventory,
  ImportSource,
  ImportSourceKind,
  // 操作与回执
  Operation,
  OperationKind,
  OperationMode,
  OperationStatus,
  Receipt,
  // 请求 / 响应辅助类型
  FieldEdits,
  SettingsInput,
  SettingsApplyInput,
  SelectionResolveInput,
  SelectionResolveResult,
  ImportUploadResult,
  CreateOperationInput,
} from "../api";
