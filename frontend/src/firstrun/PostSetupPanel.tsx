// 开荒后设置面板：实例范围的五个板块总览。
//
// 规格 knowledge/0009-armorial-first-run.md §Post-setup settings：
//   待处理事项（空则隐藏）/ 服务与依赖 / 访问与托管 / 凭据与授权 / 运行与恢复。
//   打开页面只发生读取；每行待处理事项指向精确补救或原始运行。
//
// 本组件是纯展示：数据由调用方经 api.postSetupOverview 取回后传入；
// 补救动作通过回调交回（补齐部署草稿 / 重新验证首页 / 续跑失败步骤 / 编辑）。

import { useTranslation } from "react-i18next";
import { Badge, Banner, Button, Panel } from "@ha/ui";
import { hostingOwnerLabel, sdkCapabilityLabel, sdkCapabilityTone } from "./ServiceSelectionList";
import { messageText, type PostSetupOverview, type PostSetupPendingItem } from "../api";

export type PostSetupPanelProps = {
  overview: PostSetupOverview;
  /** 补救动作的交接口（向导/工作台接线）。 */
  onRemedy?: (item: PostSetupPendingItem) => void;
  /** 忙碌标记（按操作 ID）。 */
  busyRemedy?: string | null;
};

// 补救动作 → firstrun 命名空间内的文案 key。
const REMEDY_KEY: Record<PostSetupPendingItem["remedy"], string> = {
  complete_draft: "postSetup.remedyCompleteDraft",
  verify_homepage: "postSetup.remedyVerifyHome",
  ledger_retry: "postSetup.remedyLedgerRetry",
  edit_settings: "postSetup.remedyEditSettings",
};

const ITEM_TONE: Record<PostSetupPendingItem["kind"], "warn" | "info" | "danger"> = {
  missing_component: "warn",
  homepage_pending: "info",
  external_credential_consumer: "info",
  interrupted_run: "warn",
  blocker: "danger",
};

function formatTime(value?: string): string {
  if (!value || value.startsWith("0001-")) return "—";
  const parsed = new Date(value);
  if (Number.isNaN(parsed.getTime())) return value;
  return parsed.toLocaleString();
}

export function PostSetupPanel({ overview, onRemedy, busyRemedy = null }: PostSetupPanelProps) {
  const { t } = useTranslation("firstrun");
  const remedyLabel = (item: PostSetupPendingItem) => {
    const key = REMEDY_KEY[item.remedy];
    return key ? t(key) : t("postSetup.remedyFallback");
  };
  return (
    <div className="space-y-4">
      {/* 待处理事项：为空即隐藏（规格原文）。 */}
      {overview.pending_items.length > 0 ? (
        <Panel className="px-5 py-4">
          <h3 className="text-base font-bold text-ink">{t("postSetup.pendingTitle")}</h3>
          <ul className="mt-2 space-y-2">
            {overview.pending_items.map((item, index) => (
              <li key={`${item.kind}-${item.operation_id ?? ""}-${index}`} className="flex flex-wrap items-start gap-2 border-b border-edge pb-2 last:border-b-0 last:pb-0">
                <Badge tone={ITEM_TONE[item.kind] ?? "neutral"}>{remedyLabel(item)}</Badge>
                <span className="text-sm text-ink">{messageText(item.title)}</span>
                {item.detail ? <span className="w-full text-xs text-ink-muted">{messageText(item.detail)}</span> : null}
                {item.operation_id ? <span className="font-mono text-xs text-ink-faint">{item.operation_id}</span> : null}
                {onRemedy ? (
                  <Button variant="outline" size="sm" className="ml-auto" disabled={Boolean(busyRemedy)} onClick={() => onRemedy(item)}>
                    {busyRemedy === item.operation_id ? t("postSetup.processing") : remedyLabel(item)}
                  </Button>
                ) : null}
              </li>
            ))}
          </ul>
        </Panel>
      ) : (
        <Banner tone="info">
          <span>{t("postSetup.pendingEmpty")}</span>
        </Banner>
      )}

      {/* 服务与依赖 */}
      <Panel className="px-5 py-4">
        <h3 className="text-base font-bold text-ink">{t("postSetup.servicesTitle")}</h3>
        {overview.services.length === 0 ? (
          <p className="mt-2 text-sm text-ink-muted">{t("postSetup.noServices")}</p>
        ) : (
          <ul className="mt-2 space-y-1 text-sm">
            {overview.services.map((svc) => (
              <li key={svc.project} className="flex flex-wrap items-center gap-2 border-b border-edge pb-1 last:border-b-0">
                <span className="font-mono text-xs text-ink">{svc.project}</span>
                <span className="text-xs text-ink-muted">{svc.version || t("shared.versionUnrecorded")}</span>
                <Badge tone={sdkCapabilityTone(svc.sdk_capability)}>{sdkCapabilityLabel(svc.sdk_capability)}</Badge>
                {svc.locked ? <Badge tone="accent">{t("postSetup.locked")}</Badge> : null}
                {svc.missing_dependencies && svc.missing_dependencies.length > 0 ? (
                  <Badge tone="warn">{t("postSetup.missingDeps", { list: svc.missing_dependencies.join("、") })}</Badge>
                ) : null}
                <span className="ml-auto text-xs text-ink-faint">
                  {t("postSetup.managerHealth", {
                    manager: svc.manager || t("postSetup.notCollected"),
                    health: svc.health || t("postSetup.notCollected"),
                  })}
                </span>
              </li>
            ))}
          </ul>
        )}
        <p className="mt-2 text-xs text-ink-faint">{t("postSetup.servicesNote")}</p>
      </Panel>

      {/* 访问与托管 */}
      <Panel className="px-5 py-4">
        <h3 className="text-base font-bold text-ink">{t("postSetup.accessTitle")}</h3>
        {overview.sites.length === 0 ? (
          <p className="mt-2 text-sm text-ink-muted">{t("postSetup.noSites")}</p>
        ) : (
          <ul className="mt-2 space-y-1 text-sm">
            {overview.sites.map((site) => (
              <li key={site.project} className="flex flex-wrap items-center gap-2 border-b border-edge pb-1 last:border-b-0">
                <span className="font-mono text-xs text-ink">{site.project}</span>
                <span className="break-all font-mono text-xs text-ink-muted">{site.public_url || t("postSetup.noPublicUrl")}</span>
                <Badge tone="neutral">{hostingOwnerLabel(site.hosting)}</Badge>
                {site.homepage_verified ? <Badge tone="ok">{t("postSetup.homeVerified")}</Badge> : <Badge tone="warn">{t("postSetup.homeUnverified")}</Badge>}
                <span className="ml-auto text-xs text-ink-faint tabular-nums">{t("postSetup.lastChecked", { time: formatTime(site.last_checked_at) })}</span>
              </li>
            ))}
          </ul>
        )}
        <p className="mt-2 text-xs text-ink-faint">{t("postSetup.accessNote")}</p>
      </Panel>

      {/* 凭据与授权 */}
      <Panel className="px-5 py-4">
        <h3 className="text-base font-bold text-ink">{t("postSetup.credTitle")}</h3>
        {overview.credentials.length === 0 ? (
          <p className="mt-2 text-sm text-ink-muted">{t("postSetup.noCredentials")}</p>
        ) : (
          <ul className="mt-2 space-y-1 text-sm">
            {overview.credentials.map((cred) => (
              <li key={`${cred.service}-${cred.field}`} className="flex flex-wrap items-center gap-2 border-b border-edge pb-1 last:border-b-0">
                <Badge tone="neutral">
                  {cred.kind === "database_account"
                    ? t("postSetup.credDatabaseAccount")
                    : cred.kind === "client_credential"
                      ? t("postSetup.credClientCredential")
                      : t("postSetup.credSecretField")}
                </Badge>
                <span className="font-mono text-xs text-ink">{cred.field}</span>
                {cred.assigned_services && cred.assigned_services.length > 0 ? (
                  <span className="text-xs text-ink-muted">{t("postSetup.credConsumers", { list: cred.assigned_services.join("、") })}</span>
                ) : null}
              </li>
            ))}
          </ul>
        )}
        <p className="mt-2 text-xs text-ink-faint">{t("postSetup.credNote")}</p>
      </Panel>

      {/* 运行与恢复 */}
      <Panel className="px-5 py-4">
        <h3 className="text-base font-bold text-ink">{t("postSetup.runsTitle")}</h3>
        {overview.runs.length === 0 ? (
          <p className="mt-2 text-sm text-ink-muted">{t("postSetup.noRuns")}</p>
        ) : (
          <ul className="mt-2 space-y-1 text-sm">
            {overview.runs.map((run) => (
              <li key={run.operation_id} className="flex flex-wrap items-center gap-2 border-b border-edge pb-1 last:border-b-0">
                <span className="font-mono text-xs text-ink">{run.operation_id}</span>
                <Badge tone={run.interrupted ? "warn" : "ok"}>{run.interrupted ? t("postSetup.interrupted") : run.status}</Badge>
                {run.failed_steps && run.failed_steps.length > 0 ? (
                  <span className="text-xs text-warn">{t("postSetup.failedSteps", { list: run.failed_steps.join("、") })}</span>
                ) : null}
                {run.rollback_points && run.rollback_points.length > 0 ? (
                  <span className="text-xs text-ink-muted">{t("postSetup.rollbackPointsCount", { n: run.rollback_points.length })}</span>
                ) : null}
                <span className="ml-auto text-xs text-ink-faint tabular-nums">{formatTime(run.updated_at)}</span>
              </li>
            ))}
          </ul>
        )}
        <p className="mt-2 text-xs text-ink-faint">
          {t("postSetup.runsNote")}
        </p>
      </Panel>

      {overview.note ? <p className="text-xs text-ink-faint">{messageText(overview.note)}</p> : null}
    </div>
  );
}
