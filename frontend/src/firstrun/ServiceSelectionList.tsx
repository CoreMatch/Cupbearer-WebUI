// 服务集合清单：让操作员在动手前看清「到底会装什么、为什么被锁上、
// 每个服务需要哪些端口与外部依赖」。
//
// 规格 knowledge/0009-armorial-first-run.md §Service selection 与
// §Ports, domains and serving the WebUI：
//   - Armorial Core 与 Armorial WebUI 在新部署与整实例恢复中被勾选并锁定；
//   - 必须说明每个锁定条目为何被加入、哪些选择依赖它；
//   - SDK 能力是清单声明的事实，浏览器端绝不从名称推断；能力未知必须在
//     应用前解决；
//   - 外部依赖（MySQL / Redis 等）要单独列出连接或供应要求；
//   - 命名监听器要给出端口、绑定地址、公开主机名与托管归属。
//
// 本组件是纯展示：不发请求、不读本地存储。勾选变化只通过 onToggle 抛给
// 调用方。

import { useMemo } from "react";
import { Badge, Inset, Panel, type BadgeTone } from "@ha/ui";
import { Globe, KeyRound, Lock, Server, TriangleAlert } from "lucide-react";
import type { HostingOwner, Listener, SDKCapability, ServiceSelection } from "../api";

export type ServiceSelectionListProps = {
  /** 服务集合（依赖闭包 + 可选依赖）。 */
  selections: ServiceSelection[];
  /** 勾选变化回调；不传则只读展示。 */
  onToggle?: (project: string, checked: boolean) => void;
};

const HOSTING_OWNER_LABEL: Record<HostingOwner, string> = {
  none: "未托管",
  caddy: "CB 托管 Caddy",
  external: "外部托管",
  panel: "宝塔面板托管",
};

const SDK_CAPABILITY_LABEL: Record<SDKCapability, string> = {
  unknown: "能力未知",
  declared: "已声明 SDK",
  sdk_free: "已验证无 SDK",
};

const SDK_CAPABILITY_TONE: Record<SDKCapability, BadgeTone> = {
  unknown: "danger",
  declared: "info",
  sdk_free: "ok",
};

/** 托管归属的中文名。 */
export function hostingOwnerLabel(owner: HostingOwner): string {
  return HOSTING_OWNER_LABEL[owner] ?? "未知托管方";
}

/** SDK 能力事实的中文名。 */
export function sdkCapabilityLabel(capability: SDKCapability): string {
  return SDK_CAPABILITY_LABEL[capability] ?? "能力未知";
}

/** SDK 能力事实对应的徽标配色。 */
export function sdkCapabilityTone(capability: SDKCapability): BadgeTone {
  return SDK_CAPABILITY_TONE[capability] ?? "danger";
}

function listenerSummary(listener: Listener): string {
  const parts = [`端口 ${listener.port}`];
  if (listener.bind) {
    parts.push(`绑定 ${listener.bind}`);
  }
  if (listener.public_hostname) {
    parts.push(`公开主机名 ${listener.public_hostname}`);
  }
  return parts.join(" · ");
}

export function ServiceSelectionList({ selections, onToggle }: ServiceSelectionListProps) {
  const lockedCount = useMemo(() => selections.filter((item) => item.locked).length, [selections]);
  const unknownSdkCount = useMemo(
    () => selections.filter((item) => item.sdk_capability === "unknown").length,
    [selections],
  );

  if (selections.length === 0) {
    return (
      <Panel className="px-5 py-6 text-sm text-ink-muted">
        还没有选择任何服务。至少需要一个服务；可选依赖也需要操作员明确勾选。
      </Panel>
    );
  }

  return (
    <div className="space-y-4">
      <p className="text-sm text-ink-muted">
        共 {selections.length} 个服务
        {lockedCount > 0 ? `，其中 ${lockedCount} 个已锁定` : ""}
        {unknownSdkCount > 0 ? `；${unknownSdkCount} 个服务的 SDK 能力未知，应用前必须解决` : ""}。
      </p>

      {selections.map((item) => {
        const capabilityUnknown = item.sdk_capability === "unknown";

        return (
          <Inset key={item.project} className="px-5 py-4">
            <div className="flex flex-wrap items-start justify-between gap-3">
              <div className="flex min-w-0 items-start gap-3">
                {onToggle ? (
                  <input
                    type="checkbox"
                    aria-label={`选择服务 ${item.project}`}
                    className="mt-1 h-4 w-4 accent-accent disabled:opacity-40"
                    checked={item.required || item.locked}
                    disabled={item.locked}
                    onChange={(event) => onToggle(item.project, event.target.checked)}
                  />
                ) : null}
                <div className="min-w-0">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="font-mono text-base font-bold text-ink">{item.project}</span>
                    <Badge tone="neutral">{item.version}</Badge>
                    {item.required ? <Badge tone="info">依赖闭包必需</Badge> : null}
                    {item.locked ? <Badge tone="gold">已锁定</Badge> : null}
                    {item.external ? <Badge tone="warn">外部依赖</Badge> : null}
                  </div>
                  {item.digest ? (
                    <div className="mt-1 break-all font-mono text-xs text-ink-faint">摘要 {item.digest}</div>
                  ) : null}
                </div>
              </div>

              <div className="flex flex-col items-end gap-1">
                <Badge tone={sdkCapabilityTone(item.sdk_capability)}>
                  {sdkCapabilityLabel(item.sdk_capability)}
                </Badge>
                {item.sdk ? (
                  <span className="break-all font-mono text-xs text-ink-muted">SDK {item.sdk}</span>
                ) : null}
              </div>
            </div>

            {item.locked ? (
              <div className="mt-3 flex items-start gap-2 rounded-md border border-gold/30 bg-gold/5 px-3 py-2 text-sm text-ink-muted">
                <Lock size={16} strokeWidth={1.75} className="mt-0.5 shrink-0 text-gold" aria-hidden />
                <span>
                  <span className="font-semibold text-ink">为何被锁定：</span>
                  {item.lock_reason || "该条目按规格固定选中，不可取消。"}
                </span>
              </div>
            ) : null}

            {capabilityUnknown ? (
              <div className="mt-3 flex items-start gap-2 rounded-md border border-danger/40 bg-danger/10 px-3 py-2 text-sm text-danger">
                <TriangleAlert size={16} strokeWidth={1.75} className="mt-0.5 shrink-0" aria-hidden />
                <span>
                  能力未知，应用前必须解决：清单未声明 WebUI SDK 能力（可能是 legacy 条目）。
                  浏览器端不会按名称或兜底列表推断，请让服务生产方随版本声明。
                </span>
              </div>
            ) : null}

            {item.external ? (
              <div className="mt-3 flex items-start gap-2 text-sm text-ink-muted">
                <KeyRound size={16} strokeWidth={1.75} className="mt-0.5 shrink-0 text-warn" aria-hidden />
                <span>
                  <span className="font-semibold text-ink">供应要求：</span>
                  {item.external_requirement || "未声明；请自行确认连接方式与凭据。"}
                </span>
              </div>
            ) : null}

            {item.depends_on && item.depends_on.length > 0 ? (
              <div className="mt-3 flex flex-wrap items-center gap-2 text-sm">
                <span className="text-ink-faint">依赖：</span>
                {item.depends_on.map((dependency) => (
                  <Badge key={dependency} tone="neutral">
                    {dependency}
                  </Badge>
                ))}
              </div>
            ) : null}

            {item.listeners && item.listeners.length > 0 ? (
              <div className="mt-4">
                <div className="mb-2 flex items-center gap-2 text-sm font-semibold uppercase tracking-wide text-ink-faint">
                  <Server size={16} strokeWidth={1.75} aria-hidden />
                  命名监听器
                </div>
                <div className="space-y-2">
                  {item.listeners.map((listener) => (
                    <div
                      key={`${item.project}-${listener.name}`}
                      className="flex flex-wrap items-center gap-2 rounded-md border border-edge bg-base px-3 py-2 text-sm"
                    >
                      <span className="font-mono font-semibold text-ink">{listener.name}</span>
                      <span className="font-mono text-ink-muted">{listenerSummary(listener)}</span>
                      {listener.static ? <Badge tone="info">静态站点</Badge> : null}
                      <span className="flex items-center gap-1 text-ink-faint">
                        <Globe size={14} strokeWidth={1.75} aria-hidden />
                        {hostingOwnerLabel(listener.hosting_owner)}
                      </span>
                      {listener.document_root ? (
                        <span className="break-all font-mono text-xs text-ink-faint">
                          文档根 {listener.document_root}
                        </span>
                      ) : null}
                    </div>
                  ))}
                </div>
              </div>
            ) : null}

            {item.data_dirs && item.data_dirs.length > 0 ? (
              <div className="mt-3 text-sm">
                <span className="text-ink-faint">声明的持久目录：</span>
                <span className="break-all font-mono text-ink-muted">{item.data_dirs.join("、")}</span>
              </div>
            ) : null}
          </Inset>
        );
      })}
    </div>
  );
}

export default ServiceSelectionList;
