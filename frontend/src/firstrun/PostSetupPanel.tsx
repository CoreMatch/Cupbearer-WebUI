// 开荒后设置面板：实例范围的五个板块总览。
//
// 规格 knowledge/0009-armorial-first-run.md §Post-setup settings：
//   待处理事项（空则隐藏）/ 服务与依赖 / 访问与托管 / 凭据与授权 / 运行与恢复。
//   打开页面只发生读取；每行待处理事项指向精确补救或原始运行。
//
// 本组件是纯展示：数据由调用方经 api.postSetupOverview 取回后传入；
// 补救动作通过回调交回（补齐部署草稿 / 重新验证首页 / 续跑失败步骤 / 编辑）。

import { Badge, Banner, Button, Panel } from "@ha/ui";
import { hostingOwnerLabel, sdkCapabilityLabel, sdkCapabilityTone } from "./ServiceSelectionList";
import type { PostSetupOverview, PostSetupPendingItem } from "../api";

export type PostSetupPanelProps = {
  overview: PostSetupOverview;
  /** 补救动作的交接口（向导/工作台接线）。 */
  onRemedy?: (item: PostSetupPendingItem) => void;
  /** 忙碌标记（按操作 ID）。 */
  busyRemedy?: string | null;
};

const REMEDY_LABEL: Record<PostSetupPendingItem["remedy"], string> = {
  complete_draft: "补齐部署",
  verify_homepage: "重新验证首页",
  ledger_retry: "续跑失败步骤",
  edit_settings: "编辑设置",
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
  return (
    <div className="space-y-4">
      {/* 待处理事项：为空即隐藏（规格原文）。 */}
      {overview.pending_items.length > 0 ? (
        <Panel className="px-5 py-4">
          <h3 className="text-base font-bold text-ink">待处理事项</h3>
          <ul className="mt-2 space-y-2">
            {overview.pending_items.map((item, index) => (
              <li key={`${item.kind}-${item.operation_id ?? ""}-${index}`} className="flex flex-wrap items-start gap-2 border-b border-edge pb-2 last:border-b-0 last:pb-0">
                <Badge tone={ITEM_TONE[item.kind] ?? "neutral"}>{REMEDY_LABEL[item.remedy] ?? "处理"}</Badge>
                <span className="text-sm text-ink">{item.title}</span>
                {item.detail ? <span className="w-full text-xs text-ink-muted">{item.detail}</span> : null}
                {item.operation_id ? <span className="font-mono text-xs text-ink-faint">{item.operation_id}</span> : null}
                {onRemedy ? (
                  <Button variant="outline" size="sm" className="ml-auto" disabled={Boolean(busyRemedy)} onClick={() => onRemedy(item)}>
                    {busyRemedy === item.operation_id ? "处理中…" : REMEDY_LABEL[item.remedy] ?? "处理"}
                  </Button>
                ) : null}
              </li>
            ))}
          </ul>
        </Panel>
      ) : (
        <Banner tone="info">
          <span>本实例没有待处理事项：无组件缺口、无待验证交接、无中断运行。</span>
        </Banner>
      )}

      {/* 服务与依赖 */}
      <Panel className="px-5 py-4">
        <h3 className="text-base font-bold text-ink">服务与依赖</h3>
        {overview.services.length === 0 ? (
          <p className="mt-2 text-sm text-ink-muted">实例范围内没有已登记的服务。</p>
        ) : (
          <ul className="mt-2 space-y-1 text-sm">
            {overview.services.map((svc) => (
              <li key={svc.project} className="flex flex-wrap items-center gap-2 border-b border-edge pb-1 last:border-b-0">
                <span className="font-mono text-xs text-ink">{svc.project}</span>
                <span className="text-xs text-ink-muted">{svc.version || "版本未记录"}</span>
                <Badge tone={sdkCapabilityTone(svc.sdk_capability)}>{sdkCapabilityLabel(svc.sdk_capability)}</Badge>
                {svc.locked ? <Badge tone="accent">锁定</Badge> : null}
                {svc.missing_dependencies && svc.missing_dependencies.length > 0 ? (
                  <Badge tone="warn">缺依赖 {svc.missing_dependencies.join("、")}</Badge>
                ) : null}
                <span className="ml-auto text-xs text-ink-faint">
                  主管器：{svc.manager || "未采集"} · 健康：{svc.health || "未采集"}
                </span>
              </li>
            ))}
          </ul>
        )}
        <p className="mt-2 text-xs text-ink-faint">补齐部署从待处理事项进入；成功后的依赖解析刷新由下一次总览读取给出。</p>
      </Panel>

      {/* 访问与托管 */}
      <Panel className="px-5 py-4">
        <h3 className="text-base font-bold text-ink">访问与托管</h3>
        {overview.sites.length === 0 ? (
          <p className="mt-2 text-sm text-ink-muted">没有已解析的公开地址。</p>
        ) : (
          <ul className="mt-2 space-y-1 text-sm">
            {overview.sites.map((site) => (
              <li key={site.project} className="flex flex-wrap items-center gap-2 border-b border-edge pb-1 last:border-b-0">
                <span className="font-mono text-xs text-ink">{site.project}</span>
                <span className="break-all font-mono text-xs text-ink-muted">{site.public_url || "（无公开地址）"}</span>
                <Badge tone="neutral">{hostingOwnerLabel(site.hosting)}</Badge>
                {site.homepage_verified ? <Badge tone="ok">首页已验证</Badge> : <Badge tone="warn">首页未验证</Badge>}
                <span className="ml-auto text-xs text-ink-faint tabular-nums">最近检查 {formatTime(site.last_checked_at)}</span>
              </li>
            ))}
          </ul>
        )}
        <p className="mt-2 text-xs text-ink-faint">「编辑」复用开荒时的设置编辑器；外部站点的复制根目录与重新验证独立于编辑可用。</p>
      </Panel>

      {/* 凭据与授权 */}
      <Panel className="px-5 py-4">
        <h3 className="text-base font-bold text-ink">凭据与授权</h3>
        {overview.credentials.length === 0 ? (
          <p className="mt-2 text-sm text-ink-muted">本次计划没有涉及凭据字段（密字段永不明文呈现）。</p>
        ) : (
          <ul className="mt-2 space-y-1 text-sm">
            {overview.credentials.map((cred) => (
              <li key={`${cred.service}-${cred.field}`} className="flex flex-wrap items-center gap-2 border-b border-edge pb-1 last:border-b-0">
                <Badge tone="neutral">{cred.kind === "database_account" ? "数据库账号" : cred.kind === "client_credential" ? "客户端凭据" : "密字段"}</Badge>
                <span className="font-mono text-xs text-ink">{cred.field}</span>
                {cred.assigned_services && cred.assigned_services.length > 0 ? (
                  <span className="text-xs text-ink-muted">消费方：{cred.assigned_services.join("、")}</span>
                ) : null}
              </li>
            ))}
          </ul>
        )}
        <p className="mt-2 text-xs text-ink-faint">「轮换」打开发行方 / 消费方预览（发行方实现归 Core 侧，未就绪前保持只读）。</p>
      </Panel>

      {/* 运行与恢复 */}
      <Panel className="px-5 py-4">
        <h3 className="text-base font-bold text-ink">运行与恢复</h3>
        {overview.runs.length === 0 ? (
          <p className="mt-2 text-sm text-ink-muted">本实例范围内还没有开荒运行记录。</p>
        ) : (
          <ul className="mt-2 space-y-1 text-sm">
            {overview.runs.map((run) => (
              <li key={run.operation_id} className="flex flex-wrap items-center gap-2 border-b border-edge pb-1 last:border-b-0">
                <span className="font-mono text-xs text-ink">{run.operation_id}</span>
                <Badge tone={run.interrupted ? "warn" : "ok"}>{run.interrupted ? "中断" : run.status}</Badge>
                {run.failed_steps && run.failed_steps.length > 0 ? (
                  <span className="text-xs text-warn">失败步骤：{run.failed_steps.join("、")}</span>
                ) : null}
                {run.rollback_points && run.rollback_points.length > 0 ? (
                  <span className="text-xs text-ink-muted">回滚点 {run.rollback_points.length} 个</span>
                ) : null}
                <span className="ml-auto text-xs text-ink-faint tabular-nums">{formatTime(run.updated_at)}</span>
              </li>
            ))}
          </ul>
        )}
        <p className="mt-2 text-xs text-ink-faint">
          中断的运行从最后一个检查点续跑；选择回滚点先预览目标数据库 / 目录 / 服务，再走独立的恢复确认。
        </p>
      </Panel>

      {overview.note ? <p className="text-xs text-ink-faint">{overview.note}</p> : null}
    </div>
  );
}
