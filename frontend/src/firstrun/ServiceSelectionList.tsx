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
import { useTranslation } from "react-i18next";
import { Badge, Inset, Panel, type BadgeTone } from "@ha/ui";
import { Globe, KeyRound, Lock, Server, TriangleAlert } from "lucide-react";
import i18n from "../i18n";
import { messageText } from "../api";
import type { HostingOwner, Listener, SDKCapability, ServiceSelection } from "../api";

export type ServiceSelectionListProps = {
  /** 服务集合（依赖闭包 + 可选依赖）。 */
  selections: ServiceSelection[];
  /** 勾选变化回调；不传则只读展示。 */
  onToggle?: (project: string, checked: boolean) => void;
};

// 托管归属 / SDK 能力 → firstrun 命名空间内的文案 key。
const HOSTING_OWNER_KEY: Record<HostingOwner, string> = {
  none: "services.hostNone",
  caddy: "services.hostCaddy",
  external: "services.hostExternal",
  panel: "services.hostPanel",
};

const SDK_CAPABILITY_KEY: Record<SDKCapability, string> = {
  unknown: "services.capUnknown",
  declared: "services.capDeclared",
  sdk_free: "services.capSdkFree",
};

const SDK_CAPABILITY_TONE: Record<SDKCapability, BadgeTone> = {
  unknown: "danger",
  declared: "info",
  sdk_free: "ok",
};

/** 托管归属的显示名。 */
export function hostingOwnerLabel(owner: HostingOwner): string {
  const key = HOSTING_OWNER_KEY[owner];
  return key ? i18n.t(`firstrun:${key}`) : i18n.t("firstrun:services.hostUnknown");
}

/** SDK 能力事实的显示名。 */
export function sdkCapabilityLabel(capability: SDKCapability): string {
  const key = SDK_CAPABILITY_KEY[capability];
  return key ? i18n.t(`firstrun:${key}`) : i18n.t("firstrun:services.capUnknown");
}

/** SDK 能力事实对应的徽标配色。 */
export function sdkCapabilityTone(capability: SDKCapability): BadgeTone {
  return SDK_CAPABILITY_TONE[capability] ?? "danger";
}

function listenerSummary(listener: Listener): string {
  const parts = [i18n.t("firstrun:listener.port", { port: listener.port })];
  if (listener.bind) {
    parts.push(i18n.t("firstrun:listener.bind", { bind: listener.bind }));
  }
  if (listener.public_hostname) {
    parts.push(i18n.t("firstrun:listener.publicHostname", { host: listener.public_hostname }));
  }
  return parts.join(" · ");
}

export function ServiceSelectionList({ selections, onToggle }: ServiceSelectionListProps) {
  const { t } = useTranslation("firstrun");
  const lockedCount = useMemo(() => selections.filter((item) => item.locked).length, [selections]);
  const unknownSdkCount = useMemo(
    () => selections.filter((item) => item.sdk_capability === "unknown").length,
    [selections],
  );

  if (selections.length === 0) {
    return (
      <Panel className="px-5 py-6 text-sm text-ink-muted">
        {t("services.empty")}
      </Panel>
    );
  }

  return (
    <div className="space-y-4">
      <p className="text-sm text-ink-muted">
        {t("services.countLine", {
          n: selections.length,
          locked: lockedCount > 0 ? t("services.lockedPart", { n: lockedCount }) : "",
          unknown: unknownSdkCount > 0 ? t("services.unknownPart", { n: unknownSdkCount }) : "",
        })}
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
                    aria-label={t("services.selectAria", { project: item.project })}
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
                    {item.required ? <Badge tone="info">{t("services.requiredBadge")}</Badge> : null}
                    {item.locked ? <Badge tone="gold">{t("services.lockedBadge")}</Badge> : null}
                    {item.external ? <Badge tone="warn">{t("services.externalBadge")}</Badge> : null}
                  </div>
                  {item.digest ? (
                    <div className="mt-1 break-all font-mono text-xs text-ink-faint">{t("services.digestLine", { digest: item.digest })}</div>
                  ) : null}
                </div>
              </div>

              <div className="flex flex-col items-end gap-1">
                <Badge tone={sdkCapabilityTone(item.sdk_capability)}>
                  {sdkCapabilityLabel(item.sdk_capability)}
                </Badge>
                {item.sdk ? (
                  <span className="break-all font-mono text-xs text-ink-muted">{t("services.sdkLine", { sdk: item.sdk })}</span>
                ) : null}
              </div>
            </div>

            {item.locked ? (
              <div className="mt-3 flex items-start gap-2 rounded-md border border-gold/30 bg-gold/5 px-3 py-2 text-sm text-ink-muted">
                <Lock size={16} strokeWidth={1.75} className="mt-0.5 shrink-0 text-gold" aria-hidden />
                <span>
                  <span className="font-semibold text-ink">{t("services.lockWhy")}</span>
                  {messageText(item.lock_reason) || t("services.lockWhyDefault")}
                </span>
              </div>
            ) : null}

            {capabilityUnknown ? (
              <div className="mt-3 flex items-start gap-2 rounded-md border border-danger/40 bg-danger/10 px-3 py-2 text-sm text-danger">
                <TriangleAlert size={16} strokeWidth={1.75} className="mt-0.5 shrink-0" aria-hidden />
                <span>
                  {t("services.capUnknownDetail")}
                </span>
              </div>
            ) : null}

            {item.external ? (
              <div className="mt-3 flex items-start gap-2 text-sm text-ink-muted">
                <KeyRound size={16} strokeWidth={1.75} className="mt-0.5 shrink-0 text-warn" aria-hidden />
                <span>
                  <span className="font-semibold text-ink">{t("services.supplyLabel")}</span>
                  {item.external_requirement || t("services.supplyDefault")}
                </span>
              </div>
            ) : null}

            {item.depends_on && item.depends_on.length > 0 ? (
              <div className="mt-3 flex flex-wrap items-center gap-2 text-sm">
                <span className="text-ink-faint">{t("services.dependsLabel")}</span>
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
                  {t("services.listenersTitle")}
                </div>
                <div className="space-y-2">
                  {item.listeners.map((listener) => (
                    <div
                      key={`${item.project}-${listener.name}`}
                      className="flex flex-wrap items-center gap-2 rounded-md border border-edge bg-base px-3 py-2 text-sm"
                    >
                      <span className="font-mono font-semibold text-ink">{listener.name}</span>
                      <span className="font-mono text-ink-muted">{listenerSummary(listener)}</span>
                      {listener.static ? <Badge tone="info">{t("services.staticBadge")}</Badge> : null}
                      <span className="flex items-center gap-1 text-ink-faint">
                        <Globe size={14} strokeWidth={1.75} aria-hidden />
                        {hostingOwnerLabel(listener.hosting_owner)}
                      </span>
                      {listener.document_root ? (
                        <span className="break-all font-mono text-xs text-ink-faint">
                          {t("listener.docRoot", { path: listener.document_root })}
                        </span>
                      ) : null}
                    </div>
                  ))}
                </div>
              </div>
            ) : null}

            {item.data_dirs && item.data_dirs.length > 0 ? (
              <div className="mt-3 text-sm">
                <span className="text-ink-faint">{t("services.dataDirsLabel")}</span>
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
