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
import { Badge, Banner, Button, EmptyState, Inset, Panel } from "@ha/ui";
import { TriangleAlert } from "lucide-react";
import { hostingOwnerLabel, sdkCapabilityLabel, sdkCapabilityTone } from "./ServiceSelectionList";
import type { ImportInventory, ImportSourceKind } from "../api";

export type ImportInspectorProps = {
  /** 检视结果；null 表示还没有生成预览。 */
  inventory: ImportInventory | null;
  /** 操作员选择分支（采纳 / 恢复）。 */
  onSelectMode?: (mode: "adopt" | "restore") => void;
};

const SOURCE_KIND_LABEL: Record<ImportSourceKind, string> = {
  server_manifest_path: "服务器端清单路径",
  server_archive_path: "服务器端归档路径",
  uploaded_manifest: "上传的清单",
  uploaded_archive: "上传的归档",
};

const MANIFEST_KIND_LABEL: Record<string, string> = {
  instance: "实例清单（整实例）",
  service: "单服务清单",
};

const SUPERVISOR_LABEL: Record<string, string> = {
  tinyvisor: "Tinyvisor",
  aapanel: "宝塔 / aaPanel",
  manual: "人工管理",
};

/** 四种导入来源的中文名。 */
export function importSourceKindLabel(kind: ImportSourceKind): string {
  return SOURCE_KIND_LABEL[kind] ?? "未知来源";
}

/** 清单种类的中文名。 */
export function manifestKindLabel(kind: string): string {
  return MANIFEST_KIND_LABEL[kind] ?? kind;
}

/** 主管器的中文名。 */
export function supervisorLabel(supervisor: string): string {
  return SUPERVISOR_LABEL[supervisor] ?? supervisor;
}

export function ImportInspector({ inventory, onSelectMode }: ImportInspectorProps) {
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
          title="尚未生成导入预览"
          hint="选择一种导入来源后，这里会列出清单内容、服务与版本、备份项及其目标数据库、缺失项与拒绝原因。预览阶段不会安装软件、启动服务、写入数据库或生成凭据。"
        />
      </Panel>
    );
  }

  return (
    <div className="space-y-5">
      {blocked ? (
        <Banner tone="danger">
          <div className="font-semibold">导入被拒绝：{errors.length} 条原因</div>
          <ul className="mt-2 space-y-1">
            {errors.map((error, index) => (
              <li key={`${error}-${index}`} className="break-words text-sm">
                {error}
              </li>
            ))}
          </ul>
          <div className="mt-2 text-sm">修正输入后重新检视；被拒绝的预览不能进入采纳或恢复。</div>
        </Banner>
      ) : (
        <Banner tone="ok">检视通过：内容完整，可以选择采纳或恢复。</Banner>
      )}

      {/* 摘要 */}
      <Panel className="px-5 py-5">
        <h3 className="text-base font-bold text-ink">来源摘要</h3>
        <dl className="mt-3 grid gap-3 md:grid-cols-2">
          <div>
            <dt className="text-sm font-semibold uppercase tracking-wide text-ink-faint">来源类型</dt>
            <dd className="mt-1 text-sm text-ink">{importSourceKindLabel(inventory.source_kind)}</dd>
          </div>
          <div>
            <dt className="text-sm font-semibold uppercase tracking-wide text-ink-faint">清单种类</dt>
            <dd className="mt-1 text-sm text-ink">{manifestKindLabel(inventory.kind)}</dd>
          </div>
          <div>
            <dt className="text-sm font-semibold uppercase tracking-wide text-ink-faint">清单版本</dt>
            <dd className="mt-1 text-sm text-ink">{inventory.manifest_version}</dd>
          </div>
          <div>
            <dt className="text-sm font-semibold uppercase tracking-wide text-ink-faint">主管器</dt>
            <dd className="mt-1 text-sm text-ink">
              {inventory.supervisor ? supervisorLabel(inventory.supervisor) : "清单未声明"}
            </dd>
          </div>
          <div className="md:col-span-2">
            <dt className="text-sm font-semibold uppercase tracking-wide text-ink-faint">内容摘要</dt>
            <dd className="mt-1 break-all font-mono text-xs text-ink-muted">{inventory.digest}</dd>
          </div>
        </dl>
      </Panel>

      {/* 服务清单 */}
      <Panel className="px-5 py-5">
        <h3 className="text-base font-bold text-ink">服务清单（{services.length}）</h3>
        {services.length === 0 ? (
          <p className="mt-3 text-sm text-ink-muted">清单里没有服务条目。</p>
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
                    <dt className="text-ink-faint">源路径</dt>
                    <dd className="break-all font-mono text-ink-muted">{service.path}</dd>
                  </div>
                  {service.manifest_path ? (
                    <div>
                      <dt className="text-ink-faint">开发者清单</dt>
                      <dd className="break-all font-mono text-ink-muted">{service.manifest_path}</dd>
                    </div>
                  ) : null}
                  {service.config_path ? (
                    <div>
                      <dt className="text-ink-faint">服务配置</dt>
                      <dd className="break-all font-mono text-ink-muted">{service.config_path}</dd>
                    </div>
                  ) : null}
                  {service.install_dir ? (
                    <div>
                      <dt className="text-ink-faint">部署目标目录</dt>
                      <dd className="break-all font-mono text-ink-muted">{service.install_dir}</dd>
                    </div>
                  ) : null}
                  {service.public_url ? (
                    <div>
                      <dt className="text-ink-faint">公开地址</dt>
                      <dd className="break-all font-mono text-ink-muted">{service.public_url}</dd>
                    </div>
                  ) : null}
                  {service.sdk ? (
                    <div>
                      <dt className="text-ink-faint">SDK 身份</dt>
                      <dd className="break-all font-mono text-ink-muted">{service.sdk}</dd>
                    </div>
                  ) : null}
                  {service.depends_on && service.depends_on.length > 0 ? (
                    <div>
                      <dt className="text-ink-faint">依赖</dt>
                      <dd className="font-mono text-ink-muted">{service.depends_on.join("、")}</dd>
                    </div>
                  ) : null}
                  {service.data_dirs && service.data_dirs.length > 0 ? (
                    <div>
                      <dt className="text-ink-faint">声明的持久目录</dt>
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
                          端口 {listener.port}
                          {listener.bind ? ` · 绑定 ${listener.bind}` : ""}
                          {listener.public_hostname ? ` · ${listener.public_hostname}` : ""}
                        </span>
                        <span className="text-ink-faint">{hostingOwnerLabel(listener.hosting_owner)}</span>
                        {listener.document_root ? (
                          <span className="break-all font-mono text-xs text-ink-faint">
                            文档根 {listener.document_root}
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
        <h3 className="text-base font-bold text-ink">备份项（{backups.length}）</h3>
        {backups.length === 0 ? (
          <p className="mt-3 text-sm text-ink-muted">清单未声明备份项。</p>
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
                  目标数据库：
                  <span className="font-mono text-ink">
                    {backup.database || "（清单未声明，不会从文件名推断）"}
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
          <h3 className="text-base font-bold text-ink">缺失项（{missing.length}）</h3>
          {missing.length === 0 ? (
            <p className="mt-3 text-sm text-ink-muted">无。</p>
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
          <h3 className="text-base font-bold text-ink">不受支持的声明（{unsupported.length}）</h3>
          {unsupported.length === 0 ? (
            <p className="mt-3 text-sm text-ink-muted">无。</p>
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
          <h3 className="text-base font-bold text-ink">所需凭据（{credentialList.length}）</h3>
          {credentialList.length === 0 ? (
            <p className="mt-3 text-sm text-ink-muted">无。</p>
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
        <h3 className="text-base font-bold text-ink">下一步</h3>
        <p className="mt-2 text-sm text-ink-muted">
          采纳只登记既有安装并应用已审阅的设置；恢复还会带回业务数据、MySQL
          备份与声明的持久目录。两者打开的是同一张预填设置表。
        </p>
        {blocked ? (
          <p className="mt-2 text-sm text-danger">存在拒绝原因，先修正输入再选择分支。</p>
        ) : null}
        <div className="mt-4 flex flex-wrap gap-3">
          <Button
            variant="primary"
            disabled={blocked || !onSelectMode}
            onClick={() => onSelectMode?.("adopt")}
          >
            采纳既有安装
          </Button>
          <Button variant="outline" disabled={blocked || !onSelectMode} onClick={() => onSelectMode?.("restore")}>
            恢复既有部署
          </Button>
        </div>
      </Panel>
    </div>
  );
}

export default ImportInspector;
