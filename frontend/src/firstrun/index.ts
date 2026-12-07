// Armorial 开荒（first-run）前端视图组件的统一出口。
//
// 规格 knowledge/0009-armorial-first-run.md。这些组件全部是 props 驱动的
// 展示件：自身不发请求、不读 localStorage、不做任何持久化；数据与变更
// 一律由调用方（向导）通过 props 传进来、通过回调抛回去。
//
// 用法：
//   import { PreviewPanel, type PreviewPlan } from "./firstrun";

export { FieldSourceBadge, fieldSourceLabel, fieldSourceTone } from "./FieldSourceBadge";
export type { FieldSourceBadgeProps } from "./FieldSourceBadge";

export { SharedSettingsForm } from "./SharedSettingsForm";
export type { SharedSettingsFormProps } from "./SharedSettingsForm";

export { PreviewPanel } from "./PreviewPanel";
export type { PreviewPanelProps } from "./PreviewPanel";

export { ServiceSelectionList, hostingOwnerLabel, sdkCapabilityLabel, sdkCapabilityTone } from "./ServiceSelectionList";
export type { ServiceSelectionListProps } from "./ServiceSelectionList";

export { ImportInspector, importSourceKindLabel, manifestKindLabel, supervisorLabel } from "./ImportInspector";
export type { ImportInspectorProps } from "./ImportInspector";

export { ReceiptView, operationKindLabel, operationModeLabel } from "./ReceiptView";
export type { ReceiptViewProps } from "./ReceiptView";

export { LedgerView, stepStatusLabel, rollbackPointLabel } from "./LedgerView";
export type { LedgerViewProps } from "./LedgerView";

export { ContainerPlanView } from "./ContainerPlanView";
export type { ContainerPlanViewProps } from "./ContainerPlanView";

export { ContainerSetupFlow } from "./ContainerSetupFlow";
export type { ContainerSetupFlowProps } from "./ContainerSetupFlow";

export { PostSetupPanel } from "./PostSetupPanel";
export type { PostSetupPanelProps } from "./PostSetupPanel";

// 组件用到的共享类型一并转出，调用方不必再去 ../api 单独引。
export type {
  FieldSource,
  HostingOwner,
  SDKCapability,
  OperationKind,
  OperationMode,
  ImportSourceKind,
  ResolvedField,
  PlanFileChange,
  Listener,
  ServiceSelection,
  PreviewPlan,
  ImportService,
  ImportBackup,
  ImportInventory,
  ImportSource,
  Receipt,
  LedgerData,
  LedgerStepInput,
  OperationRunStep,
  OperationStepStatus,
  RollbackPoint,
  ContainerEnvironment,
  ContainerPlan,
  PostSetupOverview,
  PostSetupPendingItem,
} from "../api";
