// 导入检视：把「这份输入到底是什么」讲清楚，再让操作员选采纳还是恢复。
//
// 规格 knowledge/0009-armorial-first-run.md §Import, adoption and restore：
//   支持四种显式输入（服务器端清单路径 / 上传清单 / 服务器端归档 / 上传
//   归档）；两种传输喂同一个检视器，相同内容返回同一份清单。预览要列出
//   服务与版本、备份项及其目标、包含或缺失的产物、所需凭据与不受支持的
//   声明；缺失备份与歧义或损坏的输入要指出受影响的具体条目。
//
// 预览期没有任何钩子、服务启动、数据库写入或凭据生成：本组件只渲染，
// 唯一的交互是向调用方抛出一个「采纳 / 恢复」的选择。

import { useMemo } from "react";
import { useTranslation } from "react-i18next";
import { Badge, Banner, Button, EmptyState, Inset, Panel } from "@ha/ui";
import { TriangleAlert } from "lucide-react";
import i18n from "../i18n";
import { hostingOwnerLabel, sdkCapabilityLabel, sdkCapabilityTone } from "./ServiceSelectionList";
import type { ImportInventory, ImportSourceKind } from "../api";

export type ImportInspectorProps = {
  /** 检视结果；null 表示还没有生成预览。 */
  inventory: ImportInventory | null;
  /** 操作员选择分支（采纳 / 恢复）。 */
  onSelectMode?: (mode: "adopt" | "restore") => void;
};

// 来源 / 清单种类 / 主管器 → firstrun 命名空间内的文案 key。
const SOURCE_KIND_KEY: Record<ImportSourceKind, string> = {
  server_manifest_path: "inspector.sourceServerManifest",
  server_archive_path: "inspector.sourceServerArchive",
  uploaded_manifest: "inspector.sourceUploadedManifest",
  uploaded_archive: "inspector.sourceUploadedArchive",
};

const MANIFEST_KIND_KEY: Record<string, string> = {
  instance: "inspector.kindInstance",
  service: "inspector.kindService",
};

const SUPERVISOR_KEY: Record<string, string> = {
  tinyvisor: "inspector.supervisorTinyvisor",
  aapanel: "inspector.supervisorAapanel",
  manual: "inspector.supervisorManual",
};

/** 四种导入来源的显示名。 */
export function importSourceKindLabel(kind: ImportSourceKind): string {
  const key = SOURCE_KIND_KEY[kind];
  return key ? i18n.t(`firstrun:${key}`) : i18n.t("firstrun:inspector.sourceUnknown");
}

/** 清单种类的显示名。 */
export function manifestKindLabel(kind: string): string {
  const key = MANIFEST_KIND_KEY[kind];
  return key ? i18n.t(`firstrun:${key}`) : kind;
}

/** 主管器的显示名。 */
export function supervisorLabel(supervisor: string): string {
  const key = SUPERVISOR_KEY[supervisor];
  return key ? i18n.t(`firstrun:${key}`) : supervisor;
}

export function ImportInspector({ inventory, onSelectMode }: ImportInspectorProps) {
  const { t } = useTranslation("firstrun");
  const services = inventory?.services ?? [];
  const backups = inventory?.backups ?? [];
  const missing = inventory?.missing ?? [];
  const unsupported = inventory?.unsupported ?? [];
  const requiredCredentials = inventory?.required_credentials ?? [];
  const errors = inventory?.errors ?? [];

  const blocked = errors.length > 0;

  // 所需凭据去重（后端可能按服务重复声明同一条凭据）。
  const credentialList = useMemo(() => [...new Set(requiredCredentials)], [requiredCredentials]);

  if (!inventory) {
    return (
      <Panel className="px-5 py-5">
        <EmptyState
          icon={<TriangleAlert size={40} strokeWidth={1.5} />}
          title={t("inspector.emptyTitle")}
          hint={t("inspector.emptyHint")}
        />
      </Panel>
    );
  }

  return (
    <div className="space-y-5">
      {blocked ? (
        <Banner tone="danger">
          <div className="font-semibold">{t("inspector.rejectedHeader", { n: errors.length })}</div>
          <ul className="mt-2 space-y-1">
            {errors.map((error, index) => (
              <li key={`${error}-${index}`} className="break-words text-sm">
                {error}
              </li>
            ))}
          </ul>
          <div className="mt-2 text-sm">{t("inspector.rejectedHint")}</div>
        </Banner>
      ) : (
        <Banner tone="ok">{t("inspector.inspectPassed")}</Banner>
      )}

      {/* 摘要 */}
      <Panel className="px-5 py-5">
        <h3 className="text-base font-bold text-ink">{t("inspector.summaryTitle")}</h3>
        <dl className="mt-3 grid gap-3 md:grid-cols-2">
          <div>
            <dt className="text-sm font-semibold uppercase tracking-wide text-ink-faint">{t("inspector.sourceType")}</dt>
            <dd className="mt-1 text-sm text-ink">{importSourceKindLabel(inventory.source_kind)}</dd>
          </div>
          <div>
            <dt className="text-sm font-semibold uppercase tracking-wide text-ink-faint">{t("inspector.manifestKind")}</dt>
            <dd className="mt-1 text-sm text-ink">{manifestKindLabel(inventory.kind)}</dd>
          </div>
          <div>
            <dt className="text-sm font-semibold uppercase tracking-wide text-ink-faint">{t("inspector.manifestVersion")}</dt>
            <dd className="mt-1 text-sm text-ink">{inventory.manifest_version}</dd>
          </div>
          <div>
            <dt className="text-sm font-semibold uppercase tracking-wide text-ink-faint">{t("inspector.supervisor")}</dt>
            <dd className="mt-1 text-sm text-ink">
              {inventory.supervisor ? supervisorLabel(inventory.supervisor) : t("inspector.supervisorUndeclared")}
            </dd>
          </div>
          <div className="md:col-span-2">
            <dt className="text-sm font-semibold uppercase tracking-wide text-ink-faint">{t("inspector.digest")}</dt>
            <dd className="mt-1 break-all font-mono text-xs text-ink-muted">{inventory.digest}</dd>
          </div>
        </dl>
      </Panel>

      {/* 服务清单 */}
      <Panel className="px-5 py-5">
        <h3 className="text-base font-bold text-ink">{t("inspector.servicesTitle", { n: services.length })}</h3>
        {services.length === 0 ? (
          <p className="mt-3 text-sm text-ink-muted">{t("inspector.noServices")}</p>
        ) : (
          <div className="mt-3 space-y-3">
            {services.map((service) => (
              <Inset key={`${service.path}-${service.project}`} className="px-4 py-3">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-mono text-sm font-bold text-ink">{service.project}</span>
                  <Badge tone="neutral">{service.version}</Badge>
                  <Badge tone={sdkCapabilityTone(service.sdk_capability)}>
                    {sdkCapabilityLabel(service.sdk_capability)}
                  </Badge>
                  {service.hosting ? <Badge tone="info">{hostingOwnerLabel(service.hosting)}</Badge> : null}
                </div>
                <dl className="mt-2 grid gap-2 text-sm md:grid-cols-2">
                  <div>
                    <dt className="text-ink-faint">{t("inspector.sourcePath")}</dt>
                    <dd className="break-all font-mono text-ink-muted">{service.path}</dd>
                  </div>
                  {service.manifest_path ? (
                    <div>
                      <dt className="text-ink-faint">{t("inspector.devManifest")}</dt>
                      <dd className="break-all font-mono text-ink-muted">{service.manifest_path}</dd>
                    </div>
                  ) : null}
                  {service.config_path ? (
                    <div>
                      <dt className="text-ink-faint">{t("inspector.serviceConfig")}</dt>
                      <dd className="break-all font-mono text-ink-muted">{service.config_path}</dd>
                    </div>
                  ) : null}
                  {service.install_dir ? (
                    <div>
                      <dt className="text-ink-faint">{t("inspector.installDir")}</dt>
                      <dd className="break-all font-mono text-ink-muted">{service.install_dir}</dd>
                    </div>
                  ) : null}
                  {service.public_url ? (
                    <div>
                      <dt className="text-ink-faint">{t("inspector.publicUrl")}</dt>
                      <dd className="break-all font-mono text-ink-muted">{service.public_url}</dd>
                    </div>
                  ) : null}
                  {service.sdk ? (
                    <div>
                      <dt className="text-ink-faint">{t("inspector.sdkIdentity")}</dt>
                      <dd className="break-all font-mono text-ink-muted">{service.sdk}</dd>
                    </div>
                  ) : null}
                  {service.depends_on && service.depends_on.length > 0 ? (
                    <div>
                      <dt className="text-ink-faint">{t("inspector.depends")}</dt>
                      <dd className="font-mono text-ink-muted">{service.depends_on.join("、")}</dd>
                    </div>
                  ) : null}
                  {service.data_dirs && service.data_dirs.length > 0 ? (
                    <div>
                      <dt className="text-ink-faint">{t("inspector.dataDirs")}</dt>
                      <dd className="break-all font-mono text-ink-muted">{service.data_dirs.join("、")}</dd>
                    </div>
                  ) : null}
                </dl>
                {service.listeners && service.listeners.length > 0 ? (
                  <div className="mt-2 space-y-1 text-sm">
                    {service.listeners.map((listener) => (
                      <div key={`${service.project}-${listener.name}`} className="flex flex-wrap items-center gap-2">
                        <span className="font-mono text-ink">{listener.name}</span>
                        <span className="font-mono text-ink-muted">
                          {t("listener.port", { port: listener.port })}
                          {listener.bind ? ` · ${t("listener.bind", { bind: listener.bind })}` : ""}
                          {listener.public_hostname ? ` · ${listener.public_hostname}` : ""}
                        </span>
                        <span className="text-ink-faint">{hostingOwnerLabel(listener.hosting_owner)}</span>
                        {listener.document_root ? (
                          <span className="break-all font-mono text-xs text-ink-faint">
                            {t("listener.docRoot", { path: listener.document_root })}
                          </span>
                        ) : null}
                      </div>
                    ))}
                  </div>
                ) : null}
              </Inset>
            ))}
          </div>
        )}
      </Panel>

      {/* 备份项 */}
      <Panel className="px-5 py-5">
        <h3 className="text-base font-bold text-ink">{t("inspector.backupsTitle", { n: backups.length })}</h3>
        {backups.length === 0 ? (
          <p className="mt-3 text-sm text-ink-muted">{t("inspector.noBackups")}</p>
        ) : (
          <div className="mt-3 space-y-2">
            {backups.map((backup) => (
              <div
                key={`${backup.service}-${backup.path}`}
                className="flex flex-wrap items-center gap-2 rounded-md border border-edge bg-base px-3 py-2 text-sm"
              >
                <span className="font-mono text-ink">{backup.service}</span>
                <span className="break-all font-mono text-ink-muted">{backup.path}</span>
                <span className="text-ink-faint">
                  {t("inspector.targetDb")}
                  <span className="font-mono text-ink">
                    {backup.database || t("inspector.dbUndeclared")}
                  </span>
                </span>
              </div>
            ))}
          </div>
        )}
      </Panel>

      {/* 缺失 / 不受支持 / 所需凭据 */}
      <div className="grid gap-4 lg:grid-cols-3">
        <Panel className="px-5 py-5">
          <h3 className="text-base font-bold text-ink">{t("inspector.missingTitle", { n: missing.length })}</h3>
          {missing.length === 0 ? (
            <p className="mt-3 text-sm text-ink-muted">{t("shared.noneShort")}</p>
          ) : (
            <ul className="mt-3 space-y-1 text-sm text-warn">
              {missing.map((item, index) => (
                <li key={`${item}-${index}`} className="break-words">
                  {item}
                </li>
              ))}
            </ul>
          )}
        </Panel>

        <Panel className="px-5 py-5">
          <h3 className="text-base font-bold text-ink">{t("inspector.unsupportedTitle", { n: unsupported.length })}</h3>
          {unsupported.length === 0 ? (
            <p className="mt-3 text-sm text-ink-muted">{t("shared.noneShort")}</p>
          ) : (
            <ul className="mt-3 space-y-1 text-sm text-warn">
              {unsupported.map((item, index) => (
                <li key={`${item}-${index}`} className="break-words">
                  {item}
                </li>
              ))}
            </ul>
          )}
        </Panel>

        <Panel className="px-5 py-5">
          <h3 className="text-base font-bold text-ink">{t("inspector.credentialsTitle", { n: credentialList.length })}</h3>
          {credentialList.length === 0 ? (
            <p className="mt-3 text-sm text-ink-muted">{t("shared.noneShort")}</p>
          ) : (
            <ul className="mt-3 space-y-1 text-sm text-ink-muted">
              {credentialList.map((item, index) => (
                <li key={`${item}-${index}`} className="break-words">
                  {item}
                </li>
              ))}
            </ul>
          )}
        </Panel>
      </div>

      {/* 分支选择 */}
      <Panel className="px-5 py-5">
        <h3 className="text-base font-bold text-ink">{t("inspector.nextTitle")}</h3>
        <p className="mt-2 text-sm text-ink-muted">
          {t("inspector.nextHint")}
        </p>
        {blocked ? (
          <p className="mt-2 text-sm text-danger">{t("inspector.blockedHint")}</p>
        ) : null}
        <div className="mt-4 flex flex-wrap gap-3">
          <Button
            variant="primary"
            disabled={blocked || !onSelectMode}
            onClick={() => onSelectMode?.("adopt")}
          >
            {t("inspector.adoptButton")}
          </Button>
          <Button variant="outline" disabled={blocked || !onSelectMode} onClick={() => onSelectMode?.("restore")}>
            {t("inspector.restoreButton")}
          </Button>
        </div>
      </Panel>
    </div>
  );
}

export default ImportInspector;
