import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import DeployVersionPicker from "./DeployVersionPicker";
import DiscoverySection from "./wizard/DiscoverySection";
import {
  Badge,
  Banner,
  Button,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Dialog,
  ErrorState,
  Field,
  Inset,
  Input,
  Panel,
  Spinner,
  Table,
  Td,
  Th,
  type BadgeTone,
} from "@ha/ui";
import {
  api,
  ApiError,
  isDeployable,
  managerLabel,
  processManagerLabel,
  processManagers,
  type ApiFailure,
  type DeployManifestEntry,
  type DeployManifests,
  type DeployProjectStatus,
  type DeployStatusReport,
  type DeployValidation,
  type PreflightReport,
  type ReleaseChannel,
  type Run,
  type RunProjectResult,
  type RunSummary,
} from "./api";

// 编排操作区：项目状态总览、Manifest 校验结果、单次运行逐项进度、
// 部署与回滚入口。所有数据经本进程代理（/api/orchestration/*），
// 部署凭据由服务端持有，浏览器不接触。

const GO_ZERO_TIME = "0001-01-01T00:00:00Z";
const CUPBEARER_PROJECT = "ha-cupbearer";

function formatTime(value?: string): string {
  if (!value || value === GO_ZERO_TIME) {
    return "—";
  }
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) {
    return value;
  }
  return date.toLocaleString("zh-CN", { hour12: false });
}

function outcomeTone(outcome: string): BadgeTone {
  switch (outcome) {
    case "deployed":
    case "rolled-back":
    case "up-to-date":
    case "reachable":
      return "ok";
    case "failed":
      return "danger";
    case "dry-run":
      return "info";
    case "foreign":
    case "skipped":
      return "warn";
    case "plugin":
    default:
      return "neutral";
  }
}

const OUTCOME_LABELS: Record<string, string> = {
  pending: "等待中",
  "up-to-date": "已是最新",
  deployed: "已部署",
  triggered: "容器栈已启动",
  "rolled-back": "已回滚",
  reachable: "依赖可达",
  failed: "失败",
  skipped: "跳过",
  foreign: "非管辖(只读)",
  plugin: "插件(只登记)",
  "dry-run": "演练",
};

function outcomeLabel(outcome: string): string {
  return OUTCOME_LABELS[outcome] ?? outcome;
}

function runStateBadge(state: string) {
  if (state === "running") {
    return (
      <Badge tone="accent">
        <Spinner size={12} /> 运行中
      </Badge>
    );
  }
  if (state === "done") {
    return <Badge tone="ok">完成</Badge>;
  }
  if (state === "failed") {
    return <Badge tone="danger">失败</Badge>;
  }
  return <Badge tone="neutral">{state}</Badge>;
}

function managerBadge(entry: { manager: string; kind?: string; foreign?: boolean }) {
  if (entry.foreign) {
    return <Badge tone="warn">非本系统管辖 · {managerLabel(entry.manager, entry.kind)}</Badge>;
  }
  if (entry.kind === "external" || entry.manager === "") {
    return <Badge tone="neutral">外部依赖</Badge>;
  }
  return <Badge tone="accent">{managerLabel(entry.manager, entry.kind)}</Badge>;
}

function failureMessage(err: unknown): string {
  if (err instanceof ApiError) {
    return err.message;
  }
  return err instanceof Error ? err.message : String(err);
}

// ReleaseChannelPanel：全局发布通道常驻值（契约 1.11.0）。一次修改即
// 作用于全部走 Grail 取件的裸金属项目（不存在按项目钦点通道）；修改只更新
// 常驻值、下次部署生效——不触发自动重部、绝不回写任何项目的
// deploy-manifest.yaml。Docker/容器路径不使用 Grail 渠道（产物为镜像
// 引用），容器链路的通道仅限 Release。
const CHANNEL_LABELS: Record<string, string> = {
  default: "默认（各项目清单声明）",
  release: "Release",
  candidate: "Candidate",
  ci: "CI",
};

function ReleaseChannelPanel({ canOperate }: { canOperate: boolean }) {
  const [current, setCurrent] = useState<string | null>(null);
  const [available, setAvailable] = useState<string[]>([]);
  const [choice, setChoice] = useState<string | null>(null);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [saveError, setSaveError] = useState<string | null>(null);
  const [savedNotice, setSavedNotice] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const load = useCallback(async () => {
    setLoadError(null);
    try {
      const view = await api.releaseChannelGet();
      setCurrent(view.channel);
      setAvailable(view.available.length > 0 ? view.available : ["default", "release", "candidate", "ci"]);
      setChoice(view.channel);
    } catch (err) {
      setLoadError(failureMessage(err));
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  async function save() {
    if (!choice || !canOperate) {
      return;
    }
    setBusy(true);
    setSaveError(null);
    setSavedNotice(null);
    try {
      const view = await api.releaseChannelSet(choice as ReleaseChannel);
      setCurrent(view.channel);
      setSavedNotice(`已保存为全局通道「${CHANNEL_LABELS[view.channel] ?? view.channel}」：将在下次部署生效（不触发自动重部，不回写项目清单）。`);
    } catch (err) {
      setSaveError(failureMessage(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Panel className="px-8 py-6">
      <h2 className="mb-1 text-xl font-bold text-ink">全局发布通道（Grail）</h2>
      <p className="mb-4 text-sm text-ink-muted">
        当前常驻值：<span className="font-semibold text-ink">{current ? CHANNEL_LABELS[current] ?? current : "—"}</span>
        　·　一次修改即对全部 Grail 取件项目同时生效；Docker/容器路径不走 Grail 渠道，通道仅限 Release。
      </p>
      {loadError ? <SectionError message={loadError} onRetry={() => void load()} /> : null}
      {!loadError ? (
        <div className="space-y-4">
          <div className="flex flex-wrap gap-2">
            {available.map((channel) => (
              <Button
                key={channel}
                size="sm"
                variant={choice === channel ? "primary" : "outline"}
                onClick={() => {
                  setChoice(channel);
                  setSavedNotice(null);
                }}
              >
                {CHANNEL_LABELS[channel] ?? channel}
              </Button>
            ))}
          </div>
          <div className="flex flex-wrap items-center gap-4">
            <Button variant="primary" onClick={() => void save()} disabled={!canOperate || busy || !choice || choice === current}>
              {busy ? "保存中…" : "保存通道（全部项目）"}
            </Button>
            {savedNotice ? <span className="text-sm text-ok">{savedNotice}</span> : null}
          </div>
          {saveError ? <p className="text-sm text-danger">保存失败：{saveError}</p> : null}
        </div>
      ) : null}
    </Panel>
  );
}

// ErrorPayload 渲染后端失败响应里的分项内容：校验分项错误（字符串列表）、
// 前置检查报告（阻断项/警告项）、manager 闸门拒绝清单。
function ErrorPayload({ failure }: { failure: ApiFailure }) {
  const data = failure.data;
  const hasErrors = data?.errors && data.errors.length > 0;
  const hasPreflight = Boolean(data?.preflight);
  const hasRejections = data?.rejections && data.rejections.length > 0;
  if (!hasErrors && !hasPreflight && !hasRejections) {
    return null;
  }

  return (
    <div className="mt-3 space-y-3">
      {hasErrors ? (
        <Inset className="px-5 py-4">
          <div className="mb-2 text-sm font-semibold uppercase tracking-wide text-ink-faint">
            校验分项错误
          </div>
          <ul className="list-disc space-y-1 pl-5 text-sm text-danger">
            {data!.errors!.map((line, index) => (
              <li key={index} className="font-mono">
                {line}
              </li>
            ))}
          </ul>
        </Inset>
      ) : null}
      {hasRejections ? (
        <Inset className="px-5 py-4">
          <div className="mb-2 text-sm font-semibold uppercase tracking-wide text-ink-faint">
            被拒绝的项目
          </div>
          <ul className="space-y-1 text-sm">
            {data!.rejections!.map((rejection) => (
              <li key={rejection.project}>
                <span className="font-mono text-ink">{rejection.project}</span>
                <span className="text-warn"> — {rejection.reason}</span>
              </li>
            ))}
          </ul>
        </Inset>
      ) : null}
      {hasPreflight ? <PreflightDetails report={data!.preflight!} /> : null}
    </div>
  );
}

function CheckRows({ title, rows, tone }: { title: string; rows: PreflightReport["results"]; tone: "danger" | "warn" }) {
  if (rows.length === 0) {
    return null;
  }
  const toneClass = tone === "danger" ? "text-danger" : "text-warn";
  return (
    <div>
      <div className={`mb-2 text-sm font-semibold uppercase tracking-wide ${toneClass}`}>{title}</div>
      <ul className="space-y-1.5">
        {rows.map((row, index) => (
          <li key={index} className="text-sm leading-relaxed">
            <span className="font-mono text-ink">{row.project ? `${row.project} · ` : ""}{row.name}</span>
            <span className={`block font-mono text-sm ${toneClass}`}>{row.detail}</span>
          </li>
        ))}
      </ul>
    </div>
  );
}

function PreflightDetails({ report }: { report: PreflightReport }) {
  return (
    <Inset className="space-y-3 px-5 py-4">
      <div className="text-sm font-semibold uppercase tracking-wide text-ink-faint">
        前置检查报告（{report.mode === "rollback" ? "回滚" : "部署"} · {formatTime(report.checked_at)}
        {report.scope && report.scope.length > 0 ? ` · 范围: ${report.scope.join(", ")}` : " · 全量"}）
      </div>
      <CheckRows title={`阻断项（${report.blockers.length}）`} rows={report.blockers} tone="danger" />
      <CheckRows title={`警告项（${report.warnings.length}）`} rows={report.warnings} tone="warn" />
      {report.blockers.length === 0 && report.warnings.length === 0 ? (
        <div className="text-sm text-ink-faint">所有检查项均通过。</div>
      ) : null}
    </Inset>
  );
}

function SectionError({ message, onRetry }: { message: string; onRetry: () => void }) {
  return <ErrorState message={message} onRetry={onRetry} retryLabel="重试" />;
}

const WORKBENCH_TABS = [
  ["services", "服务"],
  ["runs", "运行记录"],
  ["diagnostics", "诊断"],
  ["settings", "设置"],
] as const;

type WorkbenchTab = typeof WORKBENCH_TABS[number][0];

function runTypeLabel(type: string) {
  if (type === "rollback") return "回滚";
  if (type === "container-trigger") return "容器栈部署";
  return "部署";
}

export default function OrchestrationView({ canOperate, headerActions }: {
  canOperate: boolean;
  headerActions: HTMLElement | null;
}) {
  const [tab, setTab] = useState<WorkbenchTab>("services");
  const [importOpen, setImportOpen] = useState(false);
  const [manifests, setManifests] = useState<DeployManifests | null>(null);
  const [manifestsError, setManifestsError] = useState<string | null>(null);
  const [validation, setValidation] = useState<DeployValidation | null>(null);
  const [validationError, setValidationError] = useState<string | null>(null);
  const [status, setStatus] = useState<DeployStatusReport | null>(null);
  const [statusError, setStatusError] = useState<string | null>(null);
  const [runs, setRuns] = useState<RunSummary[]>([]);
  const [runsError, setRunsError] = useState<string | null>(null);
  const [runsLoading, setRunsLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);

  const [selectedRunId, setSelectedRunId] = useState<string | null>(null);
  const [runDetail, setRunDetail] = useState<Run | null>(null);
  const [runDetailError, setRunDetailError] = useState<string | null>(null);
  const runDetailRequest = useRef(0);

  const [deployMode, setDeployMode] = useState<"baremetal" | "container" | null>(null);
  const [upgradeProject, setUpgradeProject] = useState<string | null>(null);
  const [deployScope, setDeployScope] = useState<"selected" | "all" | null>(null);
  const [deployChannel, setDeployChannel] = useState<string | null>(null);
  const [deploySelection, setDeploySelection] = useState<string[]>([]);
  const [targetVersions, setTargetVersions] = useState<Record<string, string>>({});
  const [deployDryRun, setDeployDryRun] = useState(false);
  const [deployAutoRollback, setDeployAutoRollback] = useState(true);

  const [rollbackProject, setRollbackProject] = useState<string | null>(null);
  const [rollbackTo, setRollbackTo] = useState("");
  const [rollbackCascade, setRollbackCascade] = useState(false);

  const [triggerBusy, setTriggerBusy] = useState(false);
  const [triggerFailure, setTriggerFailure] = useState<ApiFailure | null>(null);

  const loadManifests = useCallback(async () => {
    setManifestsError(null);
    try {
      setManifests(await api.orchestrationManifests());
    } catch (err) {
      setManifests(null);
      setManifestsError(failureMessage(err));
    }
  }, []);

  const loadValidation = useCallback(async () => {
    setValidationError(null);
    try {
      setValidation(await api.orchestrationValidation());
    } catch (err) {
      setValidation(null);
      setValidationError(failureMessage(err));
    }
  }, []);

  const loadStatus = useCallback(async () => {
    setStatusError(null);
    try {
      setStatus(await api.orchestrationStatus());
    } catch (err) {
      setStatus(null);
      setStatusError(failureMessage(err));
    }
  }, []);

  const loadRuns = useCallback(async () => {
    setRunsError(null);
    setRunsLoading(true);
    try {
      const list = await api.orchestrationRuns();
      setRuns(list.runs ?? []);
    } catch (err) {
      setRuns([]);
      setRunsError(failureMessage(err));
    } finally {
      setRunsLoading(false);
    }
  }, []);

  const loadRunDetail = useCallback(async (id: string) => {
    const request = ++runDetailRequest.current;
    setRunDetailError(null);
    try {
      const run = await api.orchestrationRun(id);
      if (request !== runDetailRequest.current) return null;
      setRunDetail(run);
      return run;
    } catch (err) {
      if (request !== runDetailRequest.current) return null;
      setRunDetail(null);
      setRunDetailError(failureMessage(err));
      return null;
    }
  }, []);

  const refreshServices = useCallback(async () => {
    setRefreshing(true);
    await Promise.all([loadManifests(), loadValidation(), loadStatus()]);
    setRefreshing(false);
  }, [loadManifests, loadValidation, loadStatus]);

  useEffect(() => {
    if (tab === "services") void refreshServices();
  }, [tab, refreshServices]);

  useEffect(() => {
    if (tab === "runs") void loadRuns();
  }, [tab, loadRuns]);

  useEffect(() => {
    if (deployMode !== "baremetal") return;
    let current = true;
    api.releaseChannelGet()
      .then(({ channel }) => { if (current) setDeployChannel(CHANNEL_LABELS[channel] ?? channel); })
      .catch(() => { if (current) setDeployChannel("暂无法读取"); });
    return () => { current = false; };
  }, [deployMode]);

  // 运行中的被选中运行：每 2 秒轮询逐项进度，直到终态。
  useEffect(() => {
    if (!selectedRunId || !runDetail || runDetail.state !== "running") {
      return;
    }
    const timer = window.setInterval(() => {
      void (async () => {
        const run = await loadRunDetail(selectedRunId);
        if (run && run.state !== "running") {
          await loadRuns();
          await loadStatus();
        }
      })();
    }, 2000);
    return () => window.clearInterval(timer);
  }, [selectedRunId, runDetail, loadRunDetail, loadRuns, loadStatus]);

  const deployableProjects = useMemo(() => {
    const entries = manifests?.projects ?? [];
    return entries.filter(isDeployable);
  }, [manifests]);

  const managers = status ? processManagers(status) : [];
  const unreachableManagers = managers.filter((manager) => !manager.reachable);
  const hasContainerServices = status?.projects?.some((project) => project.manager === "container") ?? false;

  const statusByProject = useMemo(() => {
    const map = new Map<string, DeployProjectStatus>();
    for (const project of status?.projects ?? []) {
      if (project.project) {
        map.set(project.project, project);
      }
    }
    return map;
  }, [status]);

  const manifestByProject = useMemo(() => {
    const map = new Map<string, DeployManifestEntry>();
    for (const entry of manifests?.projects ?? []) {
      map.set(entry.project, entry);
    }
    return map;
  }, [manifests]);

  function toggleDeployProject(name: string) {
    setDeploySelection((current) =>
      current.includes(name) ? current.filter((item) => item !== name) : [...current, name]
    );
  }

  function openDeployDialog(mode: "baremetal" | "container", project?: string) {
    setTriggerFailure(null);
    setUpgradeProject(project ?? null);
    setDeploySelection(project ? [project] : []);
    setTargetVersions({});
    setDeployDryRun(false);
    setDeployAutoRollback(project !== CUPBEARER_PROJECT);
    setDeployScope(project ? "selected" : null);
    setDeployChannel(null);
    setDeployMode(mode);
  }

  function openRollbackDialog(project: string) {
    setTriggerFailure(null);
    setRollbackProject(project);
    setRollbackTo("");
    setRollbackCascade(false);
  }

  function showRun(run: Run) {
    runDetailRequest.current += 1;
    setRunDetailError(null);
    setRunDetail(run);
    setSelectedRunId(run.id);
    if (tab === "runs") void loadRuns();
    setTab("runs");
    if (run.state !== "running") void loadStatus();
  }

  const selectedDeployProjects = deployableProjects.filter((entry) => deploySelection.includes(entry.project));
  const upgradeEntry = selectedDeployProjects.find((entry) => entry.project === upgradeProject);
  const selfUpdate = upgradeProject === CUPBEARER_PROJECT;
  const deployProjects = deployScope === "all" ? deployableProjects : deployScope === "selected" ? selectedDeployProjects : [];
  const deployCount = deployProjects.length;
  const usesGrail = deployProjects.some((entry) => entry.artifact_source === "grail");

  async function submitDeploy() {
    if (triggerBusy || !canOperate || !deployMode || (deployMode === "baremetal" && deployCount === 0)) return;
    setTriggerBusy(true);
    setTriggerFailure(null);
    try {
      const run = deployMode === "container"
        ? await api.triggerContainerDeploy()
        : await api.triggerDeploy({
            projects: deployProjects.map(({ project }) => project),
            target_versions: deployScope === "selected" ? Object.fromEntries(
              selectedDeployProjects.filter(({ project }) => targetVersions[project]).map(({ project }) => [project, targetVersions[project]])
            ) : undefined,
            dry_run: deployDryRun || undefined,
            auto_rollback_on_fail: deployAutoRollback,
          });
      setDeployMode(null);
      showRun(run);
    } catch (err) {
      if (err instanceof ApiError) {
        setTriggerFailure(err.failure);
      } else {
        setTriggerFailure({ status: 0, message: failureMessage(err) });
      }
    } finally {
      setTriggerBusy(false);
    }
  }

  async function submitRollback() {
    if (triggerBusy || !canOperate || !rollbackProject) {
      return;
    }
    setTriggerBusy(true);
    setTriggerFailure(null);
    try {
      const run = await api.triggerRollback({
        project: rollbackProject,
        to: rollbackTo.trim(),
        cascade: rollbackCascade,
      });
      setRollbackProject(null);
      showRun(run);
    } catch (err) {
      if (err instanceof ApiError) {
        setTriggerFailure(err.failure);
      } else {
        setTriggerFailure({ status: 0, message: failureMessage(err) });
      }
    } finally {
      setTriggerBusy(false);
    }
  }

  const orderedResults: [string, RunProjectResult][] = useMemo(() => {
    if (!runDetail) {
      return [];
    }
    const seen = new Set<string>();
    const ordered: [string, RunProjectResult][] = [];
    for (const name of runDetail.order ?? []) {
      const result = runDetail.results?.[name];
      if (result) {
        ordered.push([name, result]);
        seen.add(name);
      }
    }
    for (const [name, result] of Object.entries(runDetail.results ?? {})) {
      if (!seen.has(name)) {
        ordered.push([name, result]);
      }
    }
    return ordered;
  }, [runDetail]);

  return (
    <div className="space-y-6">
      {canOperate && headerActions ? createPortal(
        <Button size="sm" variant="outline" aria-haspopup="dialog" onClick={() => openDeployDialog("baremetal", CUPBEARER_PROJECT)}>
          更新 Cupbearer
        </Button>,
        headerActions,
      ) : null}
      {/* 触发失败的分项原因（校验失败 / 前置检查阻断 / manager 闸门拒绝） */}
      {triggerFailure && !deployMode && !rollbackProject ? (
        <Banner tone="danger">
          <div>
            <div className="font-semibold">
              操作被拒绝{triggerFailure.upstream_status ? `（Cupbearer HTTP ${triggerFailure.upstream_status}）` : ""}
            </div>
            <div className="mt-1">{triggerFailure.message}</div>
            <ErrorPayload failure={triggerFailure} />
          </div>
          <Button variant="ghost" size="sm" onClick={() => setTriggerFailure(null)}>
            关闭
          </Button>
        </Banner>
      ) : null}

      <nav className="flex flex-wrap gap-2 border-b border-edge pb-3" aria-label="工作台">
        {WORKBENCH_TABS.map(([key, label]) => (
          <Button key={key} size="sm" variant={tab === key ? "primary" : "ghost"}
            aria-current={tab === key ? "page" : undefined} onClick={() => setTab(key)}>
            {label}
          </Button>
        ))}
      </nav>

      {tab === "settings" ? (
        <>
          <ReleaseChannelPanel canOperate={canOperate} />
          {canOperate && !hasContainerServices ? (
            <Button variant="outline" onClick={() => openDeployDialog("container")}>部署容器栈</Button>
          ) : null}
        </>
      ) : null}
      {tab === "diagnostics" ? (
        <Panel className="px-8 py-6">
          <div className="mb-4 flex items-center justify-between gap-3">
            <h2 className="text-xl font-bold text-ink">编排诊断</h2>
            <Button size="sm" variant="ghost" disabled={refreshing} onClick={() => void refreshServices()}>刷新</Button>
          </div>
          {managers.length > 0 ? (
            <ul className="mb-4 flex flex-wrap gap-3">
              {managers.map(({ manager, reachable }) => (
                <li key={manager}><Badge tone={reachable ? "ok" : "danger"}>{processManagerLabel(manager)} {reachable ? "可达" : "不可达"}</Badge></li>
              ))}
            </ul>
          ) : null}
          <h3 className="mb-3 font-semibold text-ink">清单校验</h3>
          {validationError ? (
            <SectionError message={validationError} onRetry={() => void loadValidation()} />
          ) : !validation ? (
            <Spinner />
          ) : (
            <div className="space-y-3">
              {validation.ok ? (
                <Banner tone="ok">聚合校验通过，全部清单可被编排器接受。</Banner>
              ) : (
                <Banner tone="danger">
                  聚合校验存在 {validation.errors.length} 项错误，Cupbearer 会拒绝启动任何部署/回滚运行。
                </Banner>
              )}
              {validation.errors.length > 0 ? (
                <Inset className="px-5 py-4">
                  <div className="mb-2 text-sm font-semibold uppercase tracking-wide text-danger">
                    分项错误（{validation.errors.length}）
                  </div>
                  <ul className="list-disc space-y-1 pl-5 font-mono text-sm text-danger">
                    {validation.errors.map((line, index) => (
                      <li key={index}>{line}</li>
                    ))}
                  </ul>
                </Inset>
              ) : null}
              {validation.warnings.length > 0 ? (
                <Inset className="px-5 py-4">
                  <div className="mb-2 text-sm font-semibold uppercase tracking-wide text-warn">
                    警告（{validation.warnings.length}）
                  </div>
                  <ul className="list-disc space-y-1 pl-5 font-mono text-sm text-warn">
                    {validation.warnings.map((line, index) => (
                      <li key={index}>{line}</li>
                    ))}
                  </ul>
                </Inset>
              ) : null}
            </div>
          )}

          {/* 清单装载错误 */}
          <div className="mt-6">
            {manifestsError ? (
              <SectionError message={manifestsError} onRetry={() => void loadManifests()} />
            ) : !manifests ? (
              <Spinner />
            ) : manifests.errors.length > 0 ? (
              <Banner tone="warn" className="mb-3">
                <div>
                  <div className="font-semibold">清单装载错误（{manifests.errors.length}）</div>
                  <ul className="mt-1 list-disc space-y-1 pl-5 font-mono text-sm">
                    {manifests.errors.map((line, index) => (
                      <li key={index}>{line}</li>
                    ))}
                  </ul>
                </div>
              </Banner>
            ) : null}
          </div>
        </Panel>
      ) : null}

      {tab === "services" ? (
        <Panel className="space-y-4 px-6 py-5">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <h2 className="text-xl font-bold text-ink">服务状态</h2>
            <div className="flex flex-wrap gap-2">
              <Button size="sm" variant="ghost" disabled={refreshing} onClick={() => void refreshServices()}>刷新</Button>
              {canOperate ? <Button size="sm" variant="outline" onClick={() => setImportOpen(true)}>导入服务</Button> : null}
              {canOperate && hasContainerServices ? (
                <Button size="sm" variant="outline" onClick={() => openDeployDialog("container")}>部署容器栈</Button>
              ) : null}
              {canOperate && deployableProjects.length > 0 ? (
                <Button size="sm" variant="primary" onClick={() => openDeployDialog("baremetal")}>发起部署</Button>
              ) : null}
            </div>
          </div>

          {validationError || manifestsError || validation?.ok === false || unreachableManagers.length > 0 ? (
            <Banner tone="danger">
              <div>
                {[
                  validation?.ok === false && `清单校验有 ${validation.errors.length} 项错误`,
                  unreachableManagers.length > 0 && `守护进程不可达（${unreachableManagers.map(({ manager }) => processManagerLabel(manager)).join("、")}）`,
                  (validationError || manifestsError) && "无法读取清单或校验结果",
                ].filter(Boolean).join(" · ")}
              </div>
              <Button size="sm" variant="ghost" onClick={() => setTab("diagnostics")}>查看诊断</Button>
            </Banner>
          ) : null}
          {statusError ? <SectionError message={statusError} onRetry={() => void loadStatus()} /> : !status ? <Spinner /> : (
            <>
              {statusByProject.size === 0 ? <p className="py-6 text-center text-ink-muted">暂无服务。</p> : (
                <Table>
                  <thead><tr><Th>服务</Th><Th>健康</Th><Th>当前版本</Th><Th>操作</Th></tr></thead>
                  <tbody>
                    {[...statusByProject.values()].sort((a, b) => Number(b.healthy === false) - Number(a.healthy === false)).map((project) => {
                      const declared = manifestByProject.get(project.project);
                      const canUpgrade = canOperate && declared?.can_deploy === true;
                      const canRollback = canOperate && declared?.can_rollback === true;
                      const versionDiffers = project.declared_version && project.declared_version !== project.active_version;
                      return (
                        <tr key={project.project}>
                          <Td>
                            <details>
                              <summary className="cursor-pointer font-semibold text-ink">{declared?.display_name || project.project}</summary>
                              <div className="mt-2 max-w-80 space-y-1 break-words text-sm text-ink-muted">
                                <div className="font-mono">{project.project}{project.group ? ` · ${project.group}` : ""}</div>
                                <div>{managerBadge(project)} {project.tinyvisor_state}</div>
                                {declared?.manager && declared.manager !== project.manager ? (
                                  <div>清单声明 {managerLabel(declared.manager, declared.kind)}</div>
                                ) : null}
                                {declared?.source_path ? <div className="font-mono">{declared.source_path}</div> : null}
                                {project.detail ? <div>{project.detail}</div> : null}
                              </div>
                            </details>
                          </Td>
                          <Td>
                            {project.healthy === undefined ? <span className="text-ink-faint">未报告</span> : project.healthy
                              ? <Badge tone="ok">健康</Badge> : <Badge tone="danger">异常</Badge>}
                          </Td>
                          <Td>
                            <div className="font-mono">{project.active_version || "—"}</div>
                            {versionDiffers ? <div className="text-xs text-ink-muted">声明 {project.declared_version}</div> : null}
                          </Td>
                          <Td>{canUpgrade || canRollback ? (
                            <div className="flex flex-wrap gap-2">
                              {canUpgrade ? (
                                <Button variant="outline" size="sm" onClick={() => openDeployDialog("baremetal", project.project)}>
                                  版本与升级
                                </Button>
                              ) : null}
                              {canRollback ? (
                                <Button variant="outline" size="sm" onClick={() => openRollbackDialog(project.project)}>回滚</Button>
                              ) : null}
                            </div>
                          ) : <span className="text-sm text-ink-faint">只读</span>}</Td>
                        </tr>
                      );
                    })}
                  </tbody>
                </Table>
              )}
              <div className="text-xs text-ink-faint">更新于 {formatTime(status.generated_at)}</div>
            </>
          )}
        </Panel>
      ) : null}

      <Dialog open={importOpen} onClose={() => setImportOpen(false)} title="导入已有服务" wide>
        {importOpen ? <DiscoverySection onImported={refreshServices} /> : null}
      </Dialog>

      {tab === "runs" ? (
        <Panel className="px-8 py-6">
          <div className="mb-4 flex items-center justify-between gap-4">
            <h2 className="text-xl font-bold text-ink">运行记录</h2>
            <Button variant="ghost" size="sm" onClick={() => void loadRuns()}>
              刷新列表
            </Button>
          </div>
          {runsError ? (
            <SectionError message={runsError} onRetry={() => void loadRuns()} />
          ) : runsLoading && runs.length === 0 ? (
            <Spinner />
          ) : runs.length === 0 ? (
            <div className="py-8 text-center text-ink-faint">尚无运行记录。</div>
          ) : (
            <div className="space-y-2">
              {runs.map((summary) => (
                <button
                  key={summary.id}
                  type="button"
                  onClick={() => {
                    setSelectedRunId(summary.id);
                    setRunDetail(null);
                    setRunDetailError(null);
                    void loadRunDetail(summary.id);
                  }}
                  className={`flex w-full flex-wrap items-center justify-between gap-3 rounded-md border px-5 py-4 text-left transition-colors
                    ${selectedRunId === summary.id ? "border-accent bg-raised" : "border-edge bg-base hover:bg-raised"}`}
                >
                  <div className="flex items-center gap-3">
                    {runStateBadge(summary.state)}
                    <Badge tone={summary.type === "rollback" ? "gold" : "neutral"}>
                      {runTypeLabel(summary.type)}
                    </Badge>
                    <span className="font-mono text-sm text-ink">{summary.id}</span>
                  </div>
                  <div className="flex items-center gap-4 text-sm text-ink-faint">
                    <span>
                      {Object.entries(summary.outcomes ?? {})
                        .map(([outcome, count]) => `${outcomeLabel(outcome)}×${count}`)
                        .join(" · ") || "—"}
                    </span>
                    <span>{formatTime(summary.started_at)}</span>
                  </div>
                </button>
              ))}
            </div>
          )}

        </Panel>
      ) : null}

      <Dialog open={selectedRunId !== null} onClose={() => {
        runDetailRequest.current += 1;
        setSelectedRunId(null);
      }} title="运行详情" wide>
        {selectedRunId ? (
          <div>
            {runDetailError ? (
              <SectionError message={runDetailError} onRetry={() => void loadRunDetail(selectedRunId)} />
            ) : !runDetail ? (
              <Spinner />
            ) : (
              <div className="space-y-4">
                <div className="flex flex-wrap items-center gap-3">
                  <span className="font-mono text-ink">{runDetail.id}</span>
                  {runStateBadge(runDetail.state)}
                  <Badge tone={runDetail.type === "rollback" ? "gold" : "neutral"}>
                    {runTypeLabel(runDetail.type)}
                  </Badge>
                  {runDetail.options.dry_run ? <Badge tone="info">dry-run</Badge> : null}
                  <span className="text-sm text-ink-faint">
                    {formatTime(runDetail.started_at)}
                    {runDetail.finished_at ? ` → ${formatTime(runDetail.finished_at)}` : ""}
                  </span>
                </div>

                {runDetail.notes && runDetail.notes.length > 0 ? (
                  <Banner tone="warn">
                    <div>
                      <div className="font-semibold">本次运行的异常事件</div>
                      <ul className="mt-1 list-disc space-y-1 pl-5 text-sm">
                        {runDetail.notes.map((note, index) => (
                          <li key={index}>{note}</li>
                        ))}
                      </ul>
                    </div>
                  </Banner>
                ) : null}

                {runDetail.preflight ? (
                  <Collapsible>
                    <CollapsibleTrigger className="flex items-center gap-2 text-sm font-semibold uppercase tracking-wide text-ink-faint hover:text-ink">
                      开局前置检查报告（通过放行）
                    </CollapsibleTrigger>
                    <CollapsibleContent className="mt-2">
                      <PreflightDetails report={runDetail.preflight} />
                    </CollapsibleContent>
                  </Collapsible>
                ) : null}

                <div className="space-y-3">
                  {orderedResults.map(([name, result]) => (
                    <Inset key={name} className="px-5 py-4">
                      <div className="flex flex-wrap items-center justify-between gap-3">
                        <div className="flex items-center gap-3">
                          <span className="font-mono font-semibold text-ink">{name}</span>
                          <Badge tone={outcomeTone(result.outcome)}>{outcomeLabel(result.outcome)}</Badge>
                          {result.active_version ? (
                            <span className="font-mono text-sm text-ink-faint">
                              {result.declared_version} → {result.active_version}
                            </span>
                          ) : (
                            <span className="font-mono text-sm text-ink-faint">声明 {result.declared_version}</span>
                          )}
                        </div>
                        <span className="text-sm text-ink-faint">
                          {formatTime(result.started_at)}
                          {result.finished_at && result.finished_at !== GO_ZERO_TIME
                            ? ` → ${formatTime(result.finished_at)}`
                            : ""}
                        </span>
                      </div>
                      {result.detail ? (
                        <div className="mt-2 font-mono text-sm text-ink-muted">{result.detail}</div>
                      ) : null}
                      {result.steps && result.steps.length > 0 ? (
                        <div className="mt-3 space-y-1.5">
                          {result.steps.map((step, index) => (
                            <div key={index} className="flex items-start gap-2 text-sm">
                              <span className={step.ok ? "text-ok" : "text-danger"}>{step.ok ? "✓" : "✗"}</span>
                              <span className="font-mono text-ink-muted">{step.name}</span>
                              {step.detail ? (
                                <span className="break-all font-mono text-ink-faint">— {step.detail}</span>
                              ) : null}
                            </div>
                          ))}
                        </div>
                      ) : null}
                    </Inset>
                  ))}
                  {orderedResults.length === 0 ? (
                    <div className="py-4 text-center text-sm text-ink-faint">
                      {runDetail.state === "running" ? "运行刚启动，尚无逐项结果。" : "本次运行没有逐项结果。"}
                    </div>
                  ) : null}
                </div>
              </div>
            )}
          </div>
        ) : null}
      </Dialog>

      {/* 部署对话框 */}
      <Dialog
        open={deployMode !== null}
        onClose={() => { if (!triggerBusy) setDeployMode(null); }}
        title={selfUpdate ? "更新 Cupbearer" : upgradeProject ? `版本与升级 · ${upgradeEntry?.display_name || upgradeProject}` : deployMode === "container" ? "部署容器栈" : "发起部署"}
        wide
        footer={
          <>
            <Button variant="ghost" disabled={triggerBusy} onClick={() => setDeployMode(null)}>
              取消
            </Button>
            {selfUpdate && !upgradeEntry ? null : <Button variant="primary" onClick={() => void submitDeploy()} disabled={triggerBusy || (deployMode === "baremetal" && deployCount === 0)}>
              {triggerBusy ? <Spinner size={16} /> : null}
              {deployMode === "container" ? "启动容器栈" : upgradeProject ? (deployDryRun ? "演练升级" : selfUpdate ? "确认更新" : "确认升级") : deployCount ? `${deployDryRun ? "演练" : "部署"} ${deployCount} 个项目` : "请选择部署范围"}
            </Button>}
          </>
        }
      >
        {triggerFailure ? <Banner tone="danger"><div>{triggerFailure.message}<ErrorPayload failure={triggerFailure} /></div></Banner> : null}
        {deployMode === "container" ? (
          <p className="text-sm text-ink-muted">Cupbearer 将按 Compose 模板启动整套容器服务。</p>
        ) : selfUpdate && !upgradeEntry ? (
          manifestsError ? <SectionError message={manifestsError} onRetry={() => void loadManifests()} />
            : !manifests ? <Spinner />
            : <Banner tone="warn">{manifestByProject.has(CUPBEARER_PROJECT)
              ? "当前实例未纳管 Cupbearer 的部署，无法从工作台更新。"
              : "当前实例未加载 Cupbearer 的部署清单，无法从工作台更新。"}</Banner>
        ) : (
          <div className="space-y-5">
            {selfUpdate ? <Banner tone="warn">确认更新后，Cupbearer 会重启，工作台可能短暂断开。重启后请到「服务」确认当前版本和健康状态。如需回滚，须手动执行。</Banner> : null}
            {!upgradeProject ? <fieldset className="space-y-2">
              <legend className="font-semibold text-ink">部署范围</legend>
              <label className="flex gap-2">
                <input type="radio" name="deploy-scope" checked={deployScope === "selected"} onChange={() => setDeployScope("selected")} disabled={triggerBusy} />
                选择项目
              </label>
              <label className="flex gap-2">
                <input type="radio" name="deploy-scope" checked={deployScope === "all"} onChange={() => setDeployScope("all")} disabled={triggerBusy} />
                全部可部署项目（{deployableProjects.length} 个）
              </label>
            </fieldset> : null}
            {usesGrail ? <div className="text-sm text-ink-muted">Grail 发布通道 {deployChannel ?? "读取中…"}</div> : null}
            {upgradeEntry ? (
              <div className="space-y-2">
                {upgradeEntry.artifact_source === "local_path" ? (
                  <div className="text-sm text-ink-muted">产物来源为本地文件。可选版本由项目清单登记。</div>
                ) : null}
                <DeployVersionPicker
                  entry={upgradeEntry}
                  active={statusByProject.get(upgradeEntry.project)?.active_version}
                  value={targetVersions[upgradeEntry.project] ?? ""}
                  disabled={triggerBusy}
                  onChange={(version) => setTargetVersions({ [upgradeEntry.project]: version })}
                />
              </div>
            ) : !upgradeProject && deployScope === "selected" ? (
              <div>
                <div className="space-y-2">
                  {deployableProjects.map((entry) => {
                    const checked = deploySelection.includes(entry.project);
                    return (
                      <div
                        key={entry.project}
                        className="flex flex-wrap items-center justify-between gap-3 rounded-md border border-edge px-4 py-3"
                      >
                        <label className="flex items-center gap-3">
                          <input
                            type="checkbox"
                            checked={checked}
                            disabled={triggerBusy}
                            onChange={() => toggleDeployProject(entry.project)}
                            className="h-4 w-4 accent-[var(--ha-accent)]"
                          />
                          <span className="font-mono text-ink">{entry.project}</span>
                          <span className="text-sm text-ink-faint">{entry.display_name}</span>
                        </label>
                        <DeployVersionPicker
                            entry={entry}
                            active={statusByProject.get(entry.project)?.active_version}
                            value={checked ? (targetVersions[entry.project] ?? "") : ""}
                            disabled={!checked || triggerBusy}
                            onChange={(version) => setTargetVersions((current) => ({ ...current, [entry.project]: version }))}
                        />
                      </div>
                    );
                  })}
                </div>
              </div>
            ) : null}

            <div className="flex flex-wrap gap-8">
              <label className="flex cursor-pointer items-center gap-3">
                <input
                  type="checkbox"
                  checked={deployDryRun}
                  disabled={triggerBusy}
                  onChange={(event) => setDeployDryRun(event.target.checked)}
                  className="h-4 w-4 accent-[var(--ha-accent)]"
                />
                <span>
                  演练模式（dry-run）
                  <span className="block text-sm text-ink-faint">只输出执行计划，不落盘不重启</span>
                </span>
              </label>
              {!selfUpdate ? <label className="flex cursor-pointer items-center gap-3">
                <input
                  type="checkbox"
                  checked={deployAutoRollback}
                  disabled={triggerBusy}
                  onChange={(event) => setDeployAutoRollback(event.target.checked)}
                  className="h-4 w-4 accent-[var(--ha-accent)]"
                />
                <span>
                  健康判定失败时自动回滚
                  <span className="block text-sm text-ink-faint">默认开启；关闭后失败只记录不回退</span>
                </span>
              </label> : null}
            </div>
          </div>
        )}
      </Dialog>

      {/* 回滚对话框 */}
      <Dialog
        open={rollbackProject !== null}
        onClose={() => setRollbackProject(null)}
        title={`回滚 ${rollbackProject ?? ""}`}
        footer={
          <>
            <Button variant="ghost" onClick={() => setRollbackProject(null)}>
              取消
            </Button>
            <Button variant="primary" onClick={() => void submitRollback()} disabled={triggerBusy || !rollbackProject}>
              {triggerBusy ? <Spinner size={16} /> : null}
              开始回滚
            </Button>
          </>
        }
      >
        <div className="space-y-5">
          {triggerFailure ? <Banner tone="danger"><div>{triggerFailure.message}<ErrorPayload failure={triggerFailure} /></div></Banner> : null}
          <Field label="目标版本（留空 = 自动选上一个非活跃版本）">
            <Input
              value={rollbackTo}
              onChange={(event) => setRollbackTo(event.target.value)}
              placeholder={statusByProject.get(rollbackProject ?? "")?.active_version ? "自动选择上一版本" : "例如 1.8.0"}
              disabled={triggerBusy}
            />
          </Field>
          <label className="flex cursor-pointer items-center gap-3">
            <input
              type="checkbox"
              checked={rollbackCascade}
              disabled={triggerBusy}
              onChange={(event) => setRollbackCascade(event.target.checked)}
              className="h-4 w-4 accent-[var(--ha-accent)]"
            />
            <span>
              级联回滚依赖本项目的项目
              <span className="block text-sm text-ink-faint">
                按依赖拓扑把依赖方一并切回兼容版本（上游语义由 Cupbearer 解释）
              </span>
            </span>
          </label>
          <Banner tone="warn">
            回滚会把 {rollbackProject} 的活跃版本软链切换到目标版本并重启进程，属于变更操作。
          </Banner>
        </div>
      </Dialog>
    </div>
  );
}
