// 开荒向导的五个新步骤组件：
//   主管器 / 服务选择 / 网络与托管 / 审查并应用 / 完成回执。
//
// 设计约束（作者要求）：
//   - 全部 props 驱动：草稿（firstRun.*）由父组件 WizardView 持有，组件只
//     读 props、把变更通过回调抛回去；
//   - 组件自身唯一的"副作用"就是发请求：不写 localStorage、不改进程、不
//     生成凭据；请求全部在组件内用 useEffect / useCallback 发出，卸载后
//     不再 setState（请求回来先看 cancelled 标记）；
//   - 不臆造后端没有的能力：缺能力的地方明确写"待实现 / 待上游就绪"，
//     不给假的下载链接、不假装能做凭据轮换或 Caddy 站点激活。
//
// 规格依据：knowledge/0009-armorial-first-run.md
//   §Bare-metal supervisor / §Service selection / §Ports, domains and
//   serving the WebUI / §One settings form / §Completion and acceptance。

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Trans, useTranslation } from "react-i18next";
import { Badge, Banner, Button, Field, Inset, Input, Panel, Select, Spinner } from "@ha/ui";
import { api, ApiError, messageText } from "../api";
import { PreviewPanel, ReceiptView, ServiceSelectionList, LedgerView } from "../firstrun";
import type { LedgerData } from "../api";
import type {
  ApplyResult,
  FieldEdits,
  HostingOwner,
  Listener,
  OperationMode,
  PreviewPlan,
  Receipt,
  SelectionResolveResult,
  ServiceSelection,
} from "../api";

// 校验/冲突信息以「词条 key + 参数」的形式存放，渲染时才取词：
// 这样切换语言后已经显示的报错也会跟着变。
type Issue = { key: string; params?: Record<string, string | number> };

// 审查步骤的错误既可能是本端词条，也可能是后端原文（text 直通，不翻译）。
type Msg = { key?: string; params?: Record<string, string | number>; text?: string };

// ---------------------------------------------------------------------------
// 公共小工具
// ---------------------------------------------------------------------------

function failureMessage(err: unknown): string {
  if (err instanceof ApiError) {
    return err.message;
  }
  return err instanceof Error ? err.message : String(err);
}

// 读出草稿里某个字段路径的编辑值（没有编辑时返回 undefined）。
// 编辑值可能是字符串 / 数字 / 布尔 / null（null = 显式清空）。
function editText(edits: FieldEdits, path: string): string | undefined {
  if (!Object.prototype.hasOwnProperty.call(edits, path)) {
    return undefined;
  }
  const value = edits[path];
  if (value === null || value === undefined) {
    return "";
  }
  return String(value);
}

// ---------------------------------------------------------------------------
// ① 主管器
// ---------------------------------------------------------------------------

export type SupervisorStepProps = {
  /** 当前选择：tinyvisor / aapanel；空串表示还没选。 */
  value: string;
  /** 选择变更（写入草稿 firstRun.supervisor）。 */
  onChoose: (supervisor: string) => void;
  /** 禁用（预览 / 应用进行中）。 */
  disabled?: boolean;
};

// 选项名称、摘要、要点、待实现说明都放在 wizard 命名空间的
// supervisor.<id>.* 下，渲染时即时取词（见 state.ts 里同样的理由）。
const SUPERVISOR_OPTIONS: { id: string; pending: boolean }[] = [
  { id: "tinyvisor", pending: false },
  { id: "aapanel", pending: true },
];

export function SupervisorStep({ value, onChoose, disabled = false }: SupervisorStepProps) {
  const { t } = useTranslation("wizard");
  const nameOf = (id: string) => (id === "aapanel" ? t("supervisor.aapanel.name") : t("supervisor.tinyvisor.name"));
  return (
    <div className="space-y-4">
      <Banner tone="info">{t("supervisor.banner")}</Banner>

      <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
        {SUPERVISOR_OPTIONS.map((option) => {
          const selected = value === option.id;
          const points = t(`supervisor.${option.id}.points`, { returnObjects: true }) as unknown as string[];
          return (
            <Panel
              key={option.id}
              className={`cursor-pointer p-6 transition-colors ${
                disabled ? "border-edge opacity-40" : selected ? "border-accent" : "hover:bg-raised"
              }`}
              onClick={() => {
                if (!disabled) onChoose(option.id);
              }}
              onKeyDown={(event) => {
                if (!disabled && (event.key === "Enter" || event.key === " ")) {
                  event.preventDefault();
                  onChoose(option.id);
                }
              }}
              role="radio"
              aria-checked={selected}
              aria-disabled={disabled}
              tabIndex={disabled ? -1 : 0}
            >
              <div className="mb-2 flex flex-wrap items-center gap-3">
                <span
                  className={`inline-block h-4 w-4 rounded-full border ${
                    selected ? "border-accent bg-accent" : "border-edge-strong"
                  }`}
                />
                <span className="text-lg font-bold text-ink">{t(`supervisor.${option.id}.name`)}</span>
                {selected ? <Badge tone="accent">{t("supervisor.selectedBadge")}</Badge> : null}
                {option.pending ? <Badge tone="warn">{t("supervisor.pendingBadge")}</Badge> : null}
              </div>
              <p className="mb-3 text-base leading-relaxed text-ink-muted">{t(`supervisor.${option.id}.summary`)}</p>
              <Inset className="px-4 py-3">
                <ul className="list-disc space-y-1 pl-5 text-sm text-ink-muted">
                  {points.map((point) => (
                    <li key={point}>{point}</li>
                  ))}
                </ul>
              </Inset>
              {option.pending ? (
                <p className="mt-3 rounded-md border border-warn/40 bg-warn/10 px-3 py-2 text-sm text-warn">
                  {t(`supervisor.${option.id}.pending`)}
                </p>
              ) : null}
            </Panel>
          );
        })}
      </div>

      {value ? (
        <p className="text-sm text-ink-muted">
          <Trans
            ns="wizard"
            i18nKey="supervisor.selectedLine"
            values={{ name: nameOf(value) }}
            components={{ strong: <span className="font-semibold text-ink" /> }}
          />
        </p>
      ) : (
        <p className="text-sm text-ink-faint">{t("supervisor.noneSelected")}</p>
      )}
    </div>
  );
}

// ---------------------------------------------------------------------------
// ② 服务选择
// ---------------------------------------------------------------------------

export type ServicesStepProps = {
  /** 服务器侧根实例清单路径（草稿 firstRun.root_manifest_path）。 */
  rootManifestPath: string;
  /** 服务器侧导入根目录（草稿 firstRun.source_root）。 */
  sourceRoot: string;
  /** 已勾选的服务项目 ID 集合（草稿 firstRun.selected_projects）。 */
  selectedProjects: string[];
  /** 勾选变化：写回草稿。 */
  onSelectedProjectsChange: (projects: string[]) => void;
  /** 解析结果上报（网络步要用同一份集合渲染监听器）。 */
  onResolved?: (result: SelectionResolveResult | null) => void;
  /** 禁用。 */
  disabled?: boolean;
};

export function ServicesStep({
  rootManifestPath,
  sourceRoot,
  selectedProjects,
  onSelectedProjectsChange,
  onResolved,
  disabled = false,
}: ServicesStepProps) {
  const { t } = useTranslation("wizard");
  const [result, setResult] = useState<SelectionResolveResult | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  // 回调用 ref 兜住：父组件每次渲染都会新建回调，直接放进依赖会让
  // "解析 → 上报 → 父组件 setState → 再解析"变成死循环。
  const onResolvedRef = useRef(onResolved);
  const onSelectedRef = useRef(onSelectedProjectsChange);
  useEffect(() => {
    onResolvedRef.current = onResolved;
    onSelectedRef.current = onSelectedProjectsChange;
  });

  const selectedKey = selectedProjects.join(",");
  const requestKey = `${rootManifestPath}|${sourceRoot}|${selectedKey}`;

  useEffect(() => {
    let cancelled = false;
    setBusy(true);
    api
      .selectionResolve({
        root_manifest_path: rootManifestPath,
        source_root: sourceRoot,
        selected_projects: selectedProjects,
      })
      .then((resolved) => {
        if (cancelled) return;
        setResult(resolved);
        setError(null);
        onResolvedRef.current?.(resolved);
      })
      .catch((err) => {
        if (cancelled) return;
        setResult(null);
        setError(failureMessage(err));
        onResolvedRef.current?.(null);
      })
      .finally(() => {
        if (!cancelled) setBusy(false);
      });
    return () => {
      cancelled = true;
    };
    // requestKey 是上面三个输入的稳定串（避免数组引用变化触发重复解析）。
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [requestKey]);

  // 勾选变化的实际写入（用 ref 拿到最新的 selectedProjects）。
  const selectedRef = useRef(selectedProjects);
  useEffect(() => {
    selectedRef.current = selectedProjects;
  });

  function setSelectedProjectsSafe(project: string, checked: boolean) {
    const current = selectedRef.current;
    const next = checked
      ? current.includes(project)
        ? current
        : [...current, project]
      : current.filter((item) => item !== project);
    onSelectedRef.current(next);
  }

  const handleToggle = useCallback(
    (project: string, checked: boolean) => {
      const item = result?.selections.find((selection) => selection.project === project);
      if (!item) return;
      if (item.locked) return; // 锁定项不可取消
      if (item.required && !checked) return; // 依赖闭包必需项不可取消
      setSelectedProjectsSafe(project, checked);
    },
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [result],
  );

  const blockers = result?.blockers ?? [];
  const selections = result?.selections ?? [];
  const unknownSdk = selections.filter((selection) => selection.sdk_capability === "unknown");

  return (
    <div className="space-y-4">
      <Banner tone="info">{t("services.banner")}</Banner>

      {!rootManifestPath.trim() && !sourceRoot.trim() ? (
        <Banner tone="warn">{t("services.noSourceBanner")}</Banner>
      ) : null}

      {error ? <Banner tone="danger">{t("services.resolveFailed", { error })}</Banner> : null}

      {blockers.length > 0 ? (
        <div className="rounded-lg border border-danger/40 bg-danger/10 px-5 py-4">
          <div className="flex flex-wrap items-center gap-2">
            <h3 className="text-base font-bold text-danger">{t("services.blockersTitle", { n: blockers.length })}</h3>
            <Badge tone="danger">{t("services.blockersBadge")}</Badge>
          </div>
          <ul className="mt-2 space-y-1">
            {blockers.map((blocker, index) => (
              <li key={`${blocker.code ?? "blocker"}-${index}`} className="break-words text-sm text-danger">
                {messageText(blocker)}
              </li>
            ))}
          </ul>
        </div>
      ) : null}

      {busy && !result ? <Spinner size={20} /> : null}

      {result ? (
        <>
          <div className="flex flex-wrap items-center justify-between gap-3">
            <p className="text-sm text-ink-muted">
              {t("services.resolved", {
                n: selections.length,
                selected: selectedProjects.length,
                unknown: unknownSdk.length > 0 ? t("services.unknownSdkNote", { n: unknownSdk.length }) : "",
              })}
            </p>
          </div>

          <ServiceSelectionList selections={selections} onToggle={handleToggle} />

          <Panel className="px-5 py-5">
            <h3 className="text-base font-bold text-ink">{t("services.selectedTitle", { n: selectedProjects.length })}</h3>
            <p className="mt-2 text-sm text-ink-muted">{t("services.selectedNote")}</p>
            {selectedProjects.length === 0 ? (
              <p className="mt-3 text-sm text-ink-faint">{t("services.noneSelected")}</p>
            ) : (
              <div className="mt-3 flex flex-wrap gap-2">
                {selectedProjects.map((project) => (
                  <span key={project} className="inline-flex items-center gap-2 rounded-md border border-edge bg-base px-2.5 py-1 text-sm">
                    <span className="font-mono text-ink">{project}</span>
                    <Button
                      size="sm"
                      variant="ghost"
                      disabled={disabled}
                      onClick={() => {
                        const current = selectedRef.current;
                        onSelectedRef.current(current.filter((item) => item !== project));
                      }}
                    >
                      {t("services.remove")}
                    </Button>
                  </span>
                ))}
              </div>
            )}
          </Panel>
        </>
      ) : null}
    </div>
  );
}

// ---------------------------------------------------------------------------
// ③ 网络与托管
// ---------------------------------------------------------------------------

export type NetworkStepProps = {
  /** 已解析的服务集合（含命名监听器）；来自服务选择步骤。 */
  selections: ServiceSelection[];
  /** 操作员显式编辑（键为字段完整 path）。 */
  edits: FieldEdits;
  /** 托管归属（键为 project 或 project/listener 名）。 */
  hosting: Record<string, HostingOwner>;
  /** 编辑变更（字段完整 path → 新值）。 */
  onEditChange: (path: string, value: string) => void;
  /** 托管归属变更。 */
  onHostingChange: (key: string, owner: HostingOwner) => void;
  /** 校验结果上报：无冲突时为 true。 */
  onValidityChange?: (valid: boolean) => void;
  /** 禁用。 */
  disabled?: boolean;
};

type NetworkRow = {
  /** 行标识：project/listener 或 project。 */
  key: string;
  project: string;
  listener?: Listener;
  /** 端口编辑路径（project.ports.<name>）。 */
  portPath?: string;
  /** 公开主机名编辑路径（project.public_url，按服务登记）。 */
  hostnamePath?: string;
  /** 托管归属键（project/listener 或 project）。 */
  hostingKey: string;
  /** 生效端口文本。 */
  portText: string;
  /** 生效主机名文本。 */
  hostnameText: string;
  /** 生效端口（无法解析时为 null）。 */
  port: number | null;
  /** 生效托管归属。 */
  owner: HostingOwner;
};

// 托管归属选项的标签放在 network.hosting.<value> 下，渲染时取词。
const HOSTING_OWNERS: HostingOwner[] = ["none", "caddy", "external", "panel"];

// 行的人类可读标识：有命名监听器时带上监听器名。
function rowLabel(row: NetworkRow): string {
  return row.listener ? `${row.project}/${row.listener.name}` : row.project;
}

export function NetworkStep({
  selections,
  edits,
  hosting,
  onEditChange,
  onHostingChange,
  onValidityChange,
  disabled = false,
}: NetworkStepProps) {
  const { t } = useTranslation("wizard");
  // i18next 的类型不接受 undefined 的 options，这里统一兜成空对象。
  const say = (issue: Issue) => t(issue.key, issue.params ?? {});

  const rows = useMemo<NetworkRow[]>(() => {
    const out: NetworkRow[] = [];
    for (const selection of selections) {
      const listeners = selection.listeners ?? [];
      if (listeners.length === 0) {
        out.push({
          key: selection.project,
          project: selection.project,
          hostingKey: selection.project,
          portText: "",
          hostnameText: "",
          port: null,
          owner: hosting[selection.project] ?? "none",
        });
        continue;
      }
      for (const listener of listeners) {
        const portPath = `${selection.project}.ports.${listener.name}`;
        const hostnamePath = `${selection.project}.public_url`;
        const portOverride = editText(edits, portPath);
        const hostnameOverride = editText(edits, hostnamePath);
        const portText = portOverride !== undefined ? portOverride : String(listener.port);
        const hostnameText = hostnameOverride !== undefined ? hostnameOverride : (listener.public_hostname ?? "");
        const parsedPort = Number(portText);
        out.push({
          key: `${selection.project}/${listener.name}`,
          project: selection.project,
          listener,
          portPath,
          hostnamePath,
          hostingKey: `${selection.project}/${listener.name}`,
          portText,
          hostnameText,
          port: Number.isInteger(parsedPort) ? parsedPort : null,
          owner: hosting[`${selection.project}/${listener.name}`] ?? listener.hosting_owner,
        });
      }
    }
    return out;
  }, [selections, edits, hosting]);

  // 冲突检测：端口全局唯一；公开主机名不能跨服务重复。
  // （后端在应用前还会再校验一次，这里是"当场"提示。）
  const conflicts = useMemo(() => {
    const map = new Map<string, Issue>();
    const byPort = new Map<number, NetworkRow>();
    for (const row of rows) {
      if (row.port === null) continue;
      const previous = byPort.get(row.port);
      if (previous) {
        map.set(previous.key, { key: "network.portDup", params: { port: row.port, other: rowLabel(row) } });
        map.set(row.key, { key: "network.portDup", params: { port: row.port, other: rowLabel(previous) } });
      } else {
        byPort.set(row.port, row);
      }
    }
    const byHost = new Map<string, NetworkRow>();
    for (const row of rows) {
      const host = row.hostnameText.trim().toLowerCase();
      if (!host) continue;
      const previous = byHost.get(host);
      if (previous && previous.project !== row.project) {
        map.set(previous.key, { key: "network.hostDup", params: { host: row.hostnameText, other: row.project } });
        map.set(row.key, { key: "network.hostDup", params: { host: row.hostnameText, other: previous.project } });
      } else if (!previous) {
        byHost.set(host, row);
      }
    }
    return map;
  }, [rows]);

  const valid = rows.length > 0 && conflicts.size === 0;

  const onValidityRef = useRef(onValidityChange);
  useEffect(() => {
    onValidityRef.current = onValidityChange;
  });
  useEffect(() => {
    onValidityRef.current?.(valid);
  }, [valid]);

  function validatePort(rowKey: string, text: string): Issue | null {
    if (!/^\d+$/.test(text.trim())) {
      return { key: "network.portNotInteger" };
    }
    const port = Number(text.trim());
    if (port < 1 || port > 65535) {
      return { key: "network.portOutOfRange" };
    }
    const clash = rows.find((row) => row.key !== rowKey && row.port === port);
    if (clash) {
      return { key: "network.portClash", params: { port, other: rowLabel(clash) } };
    }
    return null;
  }

  function validateHostname(row: NetworkRow, text: string): Issue | null {
    const host = text.trim().toLowerCase();
    if (!host) return null; // 清空可选域名是一个明确的操作
    const clash = rows.find(
      (other) =>
        other.key !== row.key &&
        other.project !== row.project &&
        other.hostnameText.trim().toLowerCase() === host,
    );
    if (clash) {
      return { key: "network.hostClash", params: { host: text.trim(), other: clash.project } };
    }
    return null;
  }

  if (selections.length === 0) {
    return (
      <Panel className="px-5 py-6 text-sm text-ink-muted">{t("network.noSelections")}</Panel>
    );
  }

  return (
    <div className="space-y-4">
      <Banner tone="info">{t("network.banner")}</Banner>

      {conflicts.size > 0 ? (
        <Banner tone="danger">
          <div className="font-semibold">{t("network.conflictTitle", { n: conflicts.size })}</div>
          <ul className="mt-2 space-y-1">
            {[...conflicts.entries()].map(([key, message]) => (
              <li key={key} className="break-words text-sm">
                {say(message)}
              </li>
            ))}
          </ul>
          <div className="mt-2 text-sm">{t("network.recheckNote")}</div>
        </Banner>
      ) : null}

      <div className="space-y-3">
        {rows.map((row) => (
          <NetworkRowEditor
            key={row.key}
            row={row}
            conflict={conflicts.get(row.key)}
            disabled={disabled}
            onEditChange={onEditChange}
            onHostingChange={onHostingChange}
            validatePort={(text) => validatePort(row.key, text)}
            validateHostname={(text) => validateHostname(row, text)}
          />
        ))}
      </div>

      <p className="text-sm text-ink-faint">{t("network.footerNote")}</p>
    </div>
  );
}

type NetworkRowEditorProps = {
  row: NetworkRow;
  conflict?: Issue;
  disabled: boolean;
  onEditChange: (path: string, value: string) => void;
  onHostingChange: (key: string, owner: HostingOwner) => void;
  validatePort: (text: string) => Issue | null;
  validateHostname: (text: string) => Issue | null;
};

function NetworkRowEditor({
  row,
  conflict,
  disabled,
  onEditChange,
  onHostingChange,
  validatePort,
  validateHostname,
}: NetworkRowEditorProps) {
  const { t } = useTranslation("wizard");
  const say = (issue: Issue) => t(issue.key, issue.params ?? {});

  const [pendingPort, setPendingPort] = useState<string | null>(null);
  const [pendingHost, setPendingHost] = useState<string | null>(null);
  const [portError, setPortError] = useState<Issue | null>(null);
  const [hostError, setHostError] = useState<Issue | null>(null);

  const portId = `net-port-${row.key}`;
  const hostId = `net-host-${row.key}`;

  const portValue = pendingPort ?? row.portText;
  const hostValue = pendingHost ?? row.hostnameText;

  // 草稿在别处被改动时，丢弃本地待提交文本，回到生效值。
  useEffect(() => {
    setPendingPort((cur) => (cur !== null && cur !== row.portText ? null : cur));
  }, [row.portText]);
  useEffect(() => {
    setPendingHost((cur) => (cur !== null && cur !== row.hostnameText ? null : cur));
  }, [row.hostnameText]);

  function commitPort(text: string) {
    const problem = validatePort(text);
    if (problem) {
      setPortError(problem);
      setPendingPort(text);
      return;
    }
    setPortError(null);
    setPendingPort(null);
    if (row.portPath) {
      onEditChange(row.portPath, text.trim());
    }
  }

  function commitHostname(text: string) {
    const problem = validateHostname(text);
    if (problem) {
      setHostError(problem);
      setPendingHost(text);
      return;
    }
    setHostError(null);
    setPendingHost(null);
    if (row.hostnamePath) {
      onEditChange(row.hostnamePath, text.trim());
    }
  }

  return (
    <Inset className="px-5 py-4">
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-mono text-base font-bold text-ink">{row.project}</span>
        {row.listener ? (
          <>
            <span className="font-mono text-sm text-ink-muted">/ {row.listener.name}</span>
            {row.listener.static ? <Badge tone="info">{t("network.staticBadge")}</Badge> : null}
          </>
        ) : (
          <Badge tone="neutral">{t("network.noListenerBadge")}</Badge>
        )}
        <span className="text-sm text-ink-faint">
          {t("network.bind", {
            bind: row.listener?.bind || t("network.bindUnset"),
          })}
        </span>
      </div>

      <div className="mt-3 grid gap-3 md:grid-cols-3">
        <Field label={t("network.portLabel")}>
          <Input
            id={portId}
            value={portValue}
            inputMode="numeric"
            disabled={disabled || !row.portPath}
            placeholder={t("network.portPlaceholder")}
            onChange={(event) => {
              const text = event.target.value.replace(/[^\d]/g, "");
              setPendingPort(text);
              commitPort(text);
            }}
          />
        </Field>

        <Field label={t("network.hostLabel")}>
          <Input
            id={hostId}
            value={hostValue}
            disabled={disabled || !row.hostnamePath}
            placeholder={t("network.hostPlaceholder")}
            onChange={(event) => {
              const text = event.target.value;
              setPendingHost(text);
              commitHostname(text);
            }}
          />
        </Field>

        <Field label={t("network.hostingLabel")}>
          <Select
            value={row.owner}
            disabled={disabled}
            ariaLabel={t("network.hostingAria", { key: row.key })}
            options={HOSTING_OWNERS.map((owner) => ({
              value: owner,
              label: t(`network.hosting.${owner}`, { defaultValue: owner }),
            }))}
            onValueChange={(value) => onHostingChange(row.hostingKey, value as HostingOwner)}
          />
        </Field>
      </div>

      <p className="mt-2 break-all font-mono text-xs text-ink-faint">
        {t("network.fieldPaths", {
          portPath: row.portPath ?? t("network.noPortField"),
          hostPath: row.hostnamePath ?? t("network.noHostField"),
          hostingKey: row.hostingKey,
        })}
      </p>

      {row.listener?.document_root ? (
        <p className="mt-1 break-all font-mono text-xs text-ink-faint">{t("network.documentRoot", { path: row.listener.document_root })}</p>
      ) : null}

      {portError ? <p className="mt-2 text-sm text-danger">{say(portError)}</p> : null}
      {hostError ? <p className="mt-2 text-sm text-danger">{say(hostError)}</p> : null}
      {conflict && !portError && !hostError ? (
        <p className="mt-2 text-sm text-danger">{say(conflict)}</p>
      ) : null}
    </Inset>
  );
}

// ---------------------------------------------------------------------------
// ④ 审查并应用
// ---------------------------------------------------------------------------

export type ReviewStepProps = {
  /** 开荒分支：baremetal / adopt / restore。 */
  mode: string;
  /** 服务器侧根实例清单路径。 */
  rootManifestPath: string;
  /** 服务器侧导入根目录。 */
  sourceRoot: string;
  /** 已勾选的服务项目 ID 集合。 */
  selectedProjects: string[];
  /** 操作员显式编辑。 */
  edits: FieldEdits;
  /** 主管器选择（写进操作草稿）。 */
  supervisor?: string;
  /** 已有操作 ID（空 = 还没有创建开荒操作）。 */
  operationId: string;
  /** 预览结果上报（修订号由父组件写进草稿）。 */
  onPreview?: (plan: PreviewPlan | null) => void;
  /** 新建的操作 ID 上报。 */
  onOperation?: (operationId: string) => void;
  /** 应用结果上报。 */
  onApplied?: (result: ApplyResult) => void;
  /** 禁用。 */
  disabled?: boolean;
};

export function ReviewStep({
  mode,
  rootManifestPath,
  sourceRoot,
  selectedProjects,
  edits,
  supervisor,
  operationId,
  onPreview,
  onOperation,
  onApplied,
  disabled = false,
}: ReviewStepProps) {
  const { t } = useTranslation("wizard");
  const [plan, setPlan] = useState<PreviewPlan | null>(null);
  const [busy, setBusy] = useState(false);
  const [applying, setApplying] = useState(false);
  const [error, setError] = useState<Msg | null>(null);
  const [stale, setStale] = useState(false);
  const [applied, setApplied] = useState<ApplyResult | null>(null);

  const onPreviewRef = useRef(onPreview);
  const onOperationRef = useRef(onOperation);
  const onAppliedRef = useRef(onApplied);
  useEffect(() => {
    onPreviewRef.current = onPreview;
    onOperationRef.current = onOperation;
    onAppliedRef.current = onApplied;
  });

  const input = useMemo(
    () => ({
      mode,
      root_manifest_path: rootManifestPath,
      source_root: sourceRoot,
      selected_projects: selectedProjects,
      edits,
    }),
    [mode, rootManifestPath, sourceRoot, selectedProjects, edits],
  );

  const inputKey = JSON.stringify(input);

  // 预览：输入变化即重新预览（改动早期选择会让旧预览失效）。
  // 预览本身只是数据：不写盘、不启动服务、不生成凭据。
  useEffect(() => {
    let cancelled = false;
    const timer = window.setTimeout(() => {
      setBusy(true);
      api
        .settingsPreview(input)
        .then((next) => {
          if (cancelled) return;
          setPlan(next);
          setError(null);
          setStale(false);
          setApplied(null);
          onPreviewRef.current?.(next);
        })
        .catch((err) => {
          if (cancelled) return;
          setPlan(null);
          setError({ text: failureMessage(err) });
          onPreviewRef.current?.(null);
        })
        .finally(() => {
          if (!cancelled) setBusy(false);
        });
    }, 250);
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [inputKey]);

  const operationRef = useRef(operationId);
  useEffect(() => {
    operationRef.current = operationId;
  });

  // 卸载标记：手动「重新预览」的请求回来后不再 setState。
  const mountedRef = useRef(true);
  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  // 应用前确保有一次开荒操作记录：刷新后按同一个操作 ID 续跑，
  // 双击提交不会产生第二条记录（后端按草稿续跑同一条）。
  async function ensureOperation(): Promise<string> {
    if (operationRef.current) {
      return operationRef.current;
    }
    const kind = mode === "adopt" || mode === "restore" ? "import" : "baremetal";
    const operation = await api.createOperation({
      kind,
      mode: kind === "import" ? (mode as OperationMode) : undefined,
      draft: {
        mode,
        root_manifest_path: rootManifestPath,
        source_root: sourceRoot,
        selected_projects: selectedProjects,
        supervisor: supervisor ?? "",
      },
    });
    operationRef.current = operation.id;
    onOperationRef.current?.(operation.id);
    return operation.id;
  }

  async function apply() {
    if (!plan) return;
    setApplying(true);
    setError(null);
    try {
      await ensureOperation();
      const result = await api.settingsApply({ ...input, preview_revision: plan.revision });
      setApplied(result);
      setStale(false);
      onAppliedRef.current?.(result);
    } catch (err) {
      if (err instanceof ApiError && err.failure.status === 409 && err.failure.code === "stale_preview") {
        // 预览修订号对不上：输入或源配置变了，必须重新预览。
        setStale(true);
        setPlan(null);
        setApplied(null);
        setError({ key: "review.staleError" });
        onPreviewRef.current?.(null);
      } else if (err instanceof ApiError && err.failure.status === 409) {
        // 同样是 409，但后端给的是 settings_blocked：应用时重新校验又发现了
        // 阻断项。这不是预览失效，预览仍然有效，必须先解决阻断项。
        setStale(false);
        setError({ key: "review.applyBlocked", params: { error: failureMessage(err) } });
      } else {
        setError({ text: failureMessage(err) });
      }
    } finally {
      setApplying(false);
    }
  }

  const blockers = plan?.blockers ?? [];
  const zeroChange = plan !== null && plan.changes.length === 0;

  return (
    <div className="space-y-4">
      <Banner tone="info">{t("review.banner")}</Banner>

      {!rootManifestPath.trim() && !sourceRoot.trim() ? (
        <Banner tone="warn">{t("review.noSourceBanner")}</Banner>
      ) : null}

      {error ? <Banner tone="danger">{error.key ? t(error.key, error.params ?? {}) : error.text}</Banner> : null}
      {stale ? <Banner tone="warn">{t("review.staleBanner")}</Banner> : null}

      {zeroChange ? <Banner tone="info">{t("review.zeroChangeBanner")}</Banner> : null}

      {busy && !plan ? <Spinner size={20} /> : null}

      {plan ? <PreviewPanel plan={plan} /> : null}

      {applied ? (
        <Panel className="px-5 py-5">
          <h3 className="text-base font-bold text-ink">{t("review.appliedTitle")}</h3>
          <div className="mt-3 flex flex-wrap items-center gap-2">
            <Badge tone={applied.applied ? "ok" : "info"}>
              {applied.applied ? t("review.appliedBadge") : t("review.zeroChangeBadge")}
            </Badge>
            {applied.inventory_only ? <Badge tone="info">inventory_only</Badge> : null}
            {applied.operation_id ? (
              <span className="break-all font-mono text-sm text-ink-muted">{t("review.operationId", { id: applied.operation_id })}</span>
            ) : null}
          </div>
          {applied.written_files && applied.written_files.length > 0 ? (
            <ul className="mt-3 space-y-1 text-sm text-ink-muted">
              {applied.written_files.map((file) => (
                <li key={file} className="break-all font-mono">
                  {file}
                </li>
              ))}
            </ul>
          ) : null}
          {applied.pending_actions && applied.pending_actions.length > 0 ? (
            <div className="mt-3 text-sm text-warn">
              <div className="font-semibold">{t("review.pendingTitle", { n: applied.pending_actions.length })}</div>
              <ul className="mt-1 list-disc space-y-1 pl-5">
                {applied.pending_actions.map((action, index) => {
                  const text = messageText(action);
                  return (
                    <li key={`${action.code ?? "action"}-${index}`}>{text}</li>
                  );
                })}
              </ul>
            </div>
          ) : null}
        </Panel>
      ) : null}

      <div className="flex flex-wrap items-center gap-3">
        <Button
          variant="primary"
          disabled={disabled || applying || !plan || blockers.length > 0}
          onClick={() => void apply()}
        >
          {applying ? t("review.applying") : t("review.apply")}
        </Button>
        <Button variant="outline" disabled={busy || applying} onClick={() => {
          setBusy(true);
          setError(null);
          api
            .settingsPreview(input)
            .then((next) => {
              if (!mountedRef.current) return;
              setPlan(next);
              setStale(false);
              setApplied(null);
              onPreviewRef.current?.(next);
            })
            .catch((err) => {
              if (!mountedRef.current) return;
              setPlan(null);
              setError({ text: failureMessage(err) });
              onPreviewRef.current?.(null);
            })
            .finally(() => {
              if (mountedRef.current) setBusy(false);
            });
        }}>
          {t("review.repreview")}
        </Button>
      </div>

      {blockers.length > 0 ? (
        <p className="text-sm text-danger">{t("review.blockerHint", { n: blockers.length })}</p>
      ) : null}
    </div>
  );
}

// ---------------------------------------------------------------------------
// ⑤ 完成回执
// ---------------------------------------------------------------------------

export type ReceiptStepProps = {
  /** 开荒操作 ID（草稿 firstRun.operation_id）。 */
  operationId: string;
  /** 次要入口：开荒后设置。 */
  onOpenPostSetup?: () => void;
  /** 回执到达 / 缺席的上报（用于「下一步」的门槛）。 */
  onReceipt?: (receipt: Receipt | null) => void;
  /** 补齐部署草稿派生成功后的上报（草稿操作 ID 交回向导/工作台）。 */
  onCompleteDraft?: (draftOperationId: string) => void;
};

type DraftInfo = { id: string; n: number; added: string; stillMissing: string };

export function ReceiptStep({ operationId, onOpenPostSetup, onReceipt, onCompleteDraft }: ReceiptStepProps) {
  const { t } = useTranslation("wizard");
  const [receipt, setReceipt] = useState<Receipt | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [draftBusy, setDraftBusy] = useState(false);
  const [draftInfo, setDraftInfo] = useState<DraftInfo | null>(null);
  const [draftError, setDraftError] = useState<string | null>(null);
  const [ledger, setLedger] = useState<LedgerData | null>(null);
  const [ledgerBusy, setLedgerBusy] = useState(false);
  const [ledgerError, setLedgerError] = useState<string | null>(null);
  const [retryingStep, setRetryingStep] = useState<string | null>(null);

  // 执行账本落服务端：换一个浏览器打开同一次运行看到同样的检查点。
  useEffect(() => {
    if (!operationId) {
      setLedger(null);
      setLedgerError(null);
      return;
    }
    let cancelled = false;
    setLedgerBusy(true);
    api
      .getOperationLedger(operationId)
      .then((next) => {
        if (cancelled) return;
        setLedger(next);
        setLedgerError(null);
      })
      .catch((err) => {
        if (cancelled) return;
        setLedger(null);
        setLedgerError(failureMessage(err));
      })
      .finally(() => {
        if (!cancelled) setLedgerBusy(false);
      });
    return () => {
      cancelled = true;
    };
  }, [operationId]);

  function retryStep(stepName: string) {
    if (!operationId) return;
    setRetryingStep(stepName);
    setLedgerError(null);
    api
      .retryLedgerStep(operationId, stepName)
      .then((next) => setLedger(next))
      .catch((err) => setLedgerError(failureMessage(err)))
      .finally(() => setRetryingStep(null));
  }

  const onReceiptRef = useRef(onReceipt);
  useEffect(() => {
    onReceiptRef.current = onReceipt;
  });

  useEffect(() => {
    if (!operationId) {
      setReceipt(null);
      setError(null);
      onReceiptRef.current?.(null);
      return;
    }
    let cancelled = false;
    setBusy(true);
    api
      .getOperationReceipt(operationId)
      .then((next) => {
        if (cancelled) return;
        setReceipt(next);
        setError(null);
        onReceiptRef.current?.(next);
      })
      .catch((err) => {
        if (cancelled) return;
        setReceipt(null);
        setError(failureMessage(err));
        onReceiptRef.current?.(null);
      })
      .finally(() => {
        if (!cancelled) setBusy(false);
      });
    return () => {
      cancelled = true;
    };
  }, [operationId]);

  if (!operationId) {
    return (
      <Panel className="px-5 py-6 text-sm text-ink-muted">{t("receipt.noOperation")}</Panel>
    );
  }

  return (
    <div className="space-y-4">
      <p className="text-sm text-ink-muted">
        <Trans
          ns="wizard"
          i18nKey="receipt.intro"
          values={{ id: operationId }}
          components={{ code: <span className="font-mono text-ink" /> }}
        />
      </p>

      {busy && !receipt ? <Spinner size={20} /> : null}

      {receipt ? (
        <ReceiptView
          receipt={receipt}
          onVerification={(result) => {
            setReceipt({
              ...receipt,
              homepage_verified: result.homepage_verified,
              homepage_checked_at: result.homepage_checked_at,
              homepage_verified_at: result.homepage_verified_at,
              homepage_verify_note: result.homepage_verify_note,
            });
          }}
        />
      ) : (
        <Banner tone="warn">
          <div className="font-semibold">{t("receipt.noReceiptTitle")}</div>
          <div className="mt-1">{error ? t("receipt.backendReply", { error }) : t("receipt.noReceiptNote")}</div>
        </Banner>
      )}

      {receipt && (receipt.missing_components ?? []).length > 0 ? (
        <div className="flex flex-wrap items-center gap-3">
          <Button
            variant="primary"
            disabled={draftBusy}
            onClick={() => {
              setDraftBusy(true);
              setDraftError(null);
              api
                .createCompleteDraft(receipt.operation_id, (receipt.missing_components ?? []).map((gap) => gap.project))
                .then((draft) => {
                  setDraftInfo({
                    id: draft.operation.id,
                    n: draft.projects.length,
                    added: draft.added.join("、") || t("receipt.noneAdded"),
                    stillMissing: draft.still_missing.join("、"),
                  });
                  onCompleteDraft?.(draft.operation.id);
                })
                .catch((err: unknown) => setDraftError(failureMessage(err)))
                .finally(() => setDraftBusy(false));
            }}
          >
            {draftBusy ? t("receipt.deriving") : t("receipt.completeDraft")}
          </Button>
          <span className="text-sm text-ink-faint">{t("receipt.completeDraftHint")}</span>
        </div>
      ) : null}
      {draftInfo ? (
        <p className="text-sm text-ink-muted">
          {t("receipt.draftCreated", { id: draftInfo.id, n: draftInfo.n, added: draftInfo.added })}
          {draftInfo.stillMissing ? t("receipt.draftStillMissing", { missing: draftInfo.stillMissing }) : ""}
        </p>
      ) : null}
      {draftError ? <p className="text-sm text-warn">{t("receipt.draftFailed", { error: draftError })}</p> : null}

      <LedgerView ledger={ledger} busy={ledgerBusy} error={ledgerError} onRetry={retryStep} retrying={retryingStep} />

      <div className="flex flex-wrap items-center gap-3">
        <Button variant="outline" onClick={() => onOpenPostSetup?.()}>
          {t("receipt.postSetup")}
        </Button>
        <span className="text-sm text-ink-faint">{t("receipt.postSetupHint")}</span>
      </div>
    </div>
  );
}
