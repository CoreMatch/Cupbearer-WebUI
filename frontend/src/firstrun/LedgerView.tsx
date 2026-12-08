// 执行记录：一次开荒运行的逐项检查点账本。
//
// 规格 knowledge/0009-armorial-first-run.md §Import and execution screens：
//   - 账本按「资源 / 动作 / 状态 / 时间 / 结果」逐行呈现，落服务端存储，
//     换一个浏览器打开同一次运行看到同样的检查点；
//   - 失败步骤给「重试失败步骤」入口：重试沿用同一操作 ID，已完成的步骤
//     （如已恢复的数据库）不重跑，回滚点保持不变；
//   - 「查看回滚点」展示受影响目标与恢复状态。
//
// 本组件是纯展示：不发请求、不做持久化；账本数据与重试动作由调用方
// （向导）通过 props 传入、回调抛出。

import { useTranslation } from "react-i18next";
import { Badge, Banner, Button, Panel } from "@ha/ui";
import { History, RotateCcw, TriangleAlert } from "lucide-react";
import i18n from "../i18n";
import type { LedgerData, OperationRunStep, OperationStepStatus, RollbackPoint } from "../api";

export type LedgerViewProps = {
  /** 服务端执行账本（null = 尚未取到）。 */
  ledger: LedgerData | null;
  /** 账本加载中。 */
  busy?: boolean;
  /** 加载/重试失败提示。 */
  error?: string | null;
  /** 重试某个失败步骤（沿用同一操作 ID 续跑）。 */
  onRetry?: (stepName: string) => void;
  /** 正在重试的步骤名。 */
  retrying?: string | null;
};

// 状态 / 回滚点种类 / 恢复状态 → firstrun 命名空间内的文案 key。
const STEP_STATUS_KEY: Record<OperationStepStatus, string> = {
  waiting_operator: "ledger.stepWaiting",
  running: "ledger.stepRunning",
  completed: "ledger.stepCompleted",
  failed: "ledger.stepFailed",
  recovered: "ledger.stepRecovered",
};

const STEP_STATUS_TONE: Record<OperationStepStatus, "ok" | "warn" | "info" | "neutral"> = {
  waiting_operator: "neutral",
  running: "info",
  completed: "ok",
  failed: "warn",
  recovered: "ok",
};

const ROLLBACK_KIND_KEY: Record<RollbackPoint["kind"], string> = {
  database: "ledger.rollbackDatabase",
  directory: "ledger.rollbackDirectory",
  service: "ledger.rollbackService",
};

const RECOVERY_STATE_KEY: Record<string, string> = {
  available: "ledger.recoveryAvailable",
  restored: "ledger.recoveryRestored",
  discarded: "ledger.recoveryDiscarded",
};

// 账本时间戳呈现：空值显示占位。
function formatTime(value?: string): string {
  if (!value || value.startsWith("0001-")) return "—";
  const parsed = new Date(value);
  if (Number.isNaN(parsed.getTime())) return value;
  return parsed.toLocaleString();
}

export function stepStatusLabel(status: OperationStepStatus): string {
  const key = STEP_STATUS_KEY[status];
  return key ? i18n.t(`firstrun:${key}`) : status;
}

export function rollbackPointLabel(point: RollbackPoint): string {
  const recoveryKey = point.recovery_state ? RECOVERY_STATE_KEY[point.recovery_state] : undefined;
  const recovery = recoveryKey
    ? i18n.t(`firstrun:${recoveryKey}`)
    : i18n.t("firstrun:ledger.recoveryAvailable");
  const kindKey = ROLLBACK_KIND_KEY[point.kind];
  const kind = kindKey ? i18n.t(`firstrun:${kindKey}`) : point.kind;
  return `${kind} · ${point.target} · ${recovery}`;
}

function StepRow({
  step,
  onRetry,
  retrying,
}: {
  step: OperationRunStep;
  onRetry?: (name: string) => void;
  retrying?: string | null;
}) {
  const { t } = useTranslation("firstrun");
  return (
    <li className="flex flex-wrap items-center gap-x-3 gap-y-1 border-b border-edge px-4 py-2 text-sm last:border-b-0">
      <span className="min-w-[7rem] font-mono text-xs text-ink">{step.resource}</span>
      <span className="min-w-[8rem] text-xs text-ink-muted">{step.action}</span>
      <Badge tone={STEP_STATUS_TONE[step.status] ?? "neutral"}>{stepStatusLabel(step.status)}</Badge>
      {step.staged_credential ? <Badge tone="info">{t("ledger.stagedCred")}</Badge> : null}
      {step.rollback_point_ref ? <Badge tone="neutral">{t("ledger.rollbackBadge", { ref: step.rollback_point_ref })}</Badge> : null}
      <span className="ml-auto text-xs text-ink-faint tabular-nums">
        {formatTime(step.started_at)}
        {step.finished_at && !step.finished_at.startsWith("0001-") ? ` → ${formatTime(step.finished_at)}` : ""}
      </span>
      {step.result ? <span className="w-full text-xs text-ink-muted">{step.result}</span> : null}
      {step.status === "failed" && onRetry ? (
        <Button variant="outline" size="sm" disabled={Boolean(retrying)} onClick={() => onRetry(step.name)}>
          <RotateCcw size={14} aria-hidden />
          {retrying === step.name ? t("ledger.retrying") : t("ledger.retry")}
        </Button>
      ) : null}
    </li>
  );
}

export function LedgerView({ ledger, busy = false, error = null, onRetry, retrying = null }: LedgerViewProps) {
  const { t } = useTranslation("firstrun");
  const failed = (ledger?.run_steps ?? []).filter((step) => step.status === "failed");
  const points = ledger?.rollback_points ?? [];
  return (
    <Panel className="overflow-hidden">
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-edge px-5 py-3">
        <div className="flex flex-wrap items-center gap-2">
          <h3 className="text-base font-bold text-ink">{t("ledger.title")}</h3>
          {ledger ? <Badge tone="neutral">{t("ledger.operationBadge", { id: ledger.operation_id })}</Badge> : null}
        </div>
        {busy ? (
          <span className="flex items-center gap-1 text-xs text-ink-faint">
            <History size={14} className="animate-pulse" aria-hidden />
            {t("ledger.loading")}
          </span>
        ) : null}
      </div>
      <div className="px-5 py-3 text-xs text-ink-faint">
        {t("ledger.explain")}
      </div>
      {error ? (
        <div className="px-5 pb-4">
          <Banner tone="warn">
            <span>{t("ledger.error", { error })}</span>
          </Banner>
        </div>
      ) : null}
      {ledger && ledger.run_steps.length > 0 ? (
        <ul>
          {ledger.run_steps.map((step) => (
            <StepRow key={step.name} step={step} onRetry={onRetry} retrying={retrying} />
          ))}
        </ul>
      ) : (
        !error && (
          <div className="px-5 pb-4 text-sm text-ink-muted">{t("ledger.empty")}</div>
        )
      )}
      {failed.length > 0 ? (
        <p className="flex items-center gap-1 px-5 pb-3 text-xs text-warn">
          <TriangleAlert size={13} aria-hidden />
          {t("ledger.failedNote", { n: failed.length })}
        </p>
      ) : null}
      {points.length > 0 ? (
        <div className="border-t border-edge px-5 py-3">
          <div className="mb-1 text-xs font-semibold uppercase tracking-wide text-ink-faint">{t("ledger.rollbackPoints")}</div>
          <ul className="space-y-1">
            {points.map((point) => (
              <li key={point.id} className="flex flex-wrap items-center gap-2 text-xs text-ink-muted">
                <span className="font-mono text-ink">{point.id}</span>
                <span>{rollbackPointLabel(point)}</span>
                {point.backup_identity ? <span className="text-ink-faint">{t("ledger.backupOf", { id: point.backup_identity })}</span> : null}
                <span className="ml-auto text-ink-faint tabular-nums">{formatTime(point.created_at)}</span>
              </li>
            ))}
          </ul>
        </div>
      ) : null}
    </Panel>
  );
}
