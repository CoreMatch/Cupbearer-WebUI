import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { useTranslation } from "react-i18next";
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
  messageText,
  pairedMessages,
  detailText,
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
import i18n from "./i18n";

// 编排操作区：项目状态总览、Manifest 校验结果、单次运行逐项进度、
// 部署与回滚入口。所有数据经本进程代理（/api/orchestration/*），
// 部署凭据由服务端持有，浏览器不接触。

const GO_ZERO_TIME = "0001-01-01T00:00:00Z";
const CUPBEARER_PROJECT = "ha-cupbearer";
const EM_DASH = "—";

function formatTime(value?: string): string {
  if (!value || value === GO_ZERO_TIME) {
    return EM_DASH;
  }
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) {
    return value;
  }
  return date.toLocaleString(i18n.language, { hour12: false });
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

function outcomeLabel(outcome: string): string {
  return i18n.t(`outcomes.${outcome}`, { ns: "orchestration", defaultValue: outcome });
}

function runStateBadge(state: string) {
  if (state === "running") {
    return (
      <Badge tone="accent">
        <Spinner size={12} /> {i18n.t("badges.running", { ns: "orchestration" })}
      </Badge>
    );
  }
  if (state === "done") {
    return <Badge tone="ok">{i18n.t("badges.done", { ns: "orchestration" })}</Badge>;
  }
  if (state === "failed") {
    return <Badge tone="danger">{i18n.t("badges.failed", { ns: "orchestration" })}</Badge>;
  }
  return <Badge tone="neutral">{state}</Badge>;
}

function managerBadge(entry: { manager: string; kind?: string; foreign?: boolean }) {
  if (entry.foreign) {
    return (
      <Badge tone="warn">
        {i18n.t("badges.foreignManager", { ns: "orchestration", label: managerLabel(entry.manager, entry.kind) })}
      </Badge>
    );
  }
  if (entry.kind === "external" || entry.manager === "") {
    return <Badge tone="neutral">{i18n.t("badges.externalDep", { ns: "orchestration" })}</Badge>;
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
function channelLabel(channel: string): string {
  return i18n.t(`channel.${channel}`, { ns: "orchestration", defaultValue: channel });
}

function ReleaseChannelPanel({ canOperate }: { canOperate: boolean }) {
  const { t } = useTranslation("orchestration");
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
      setSavedNotice(t("channel.saved", { label: channelLabel(view.channel) }));
    } catch (err) {
      setSaveError(failureMessage(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Panel className="px-8 py-6">
      <h2 className="mb-1 text-xl font-bold text-ink">{t("channel.title")}</h2>
      <p className="mb-4 text-sm text-ink-muted">
        {t("channel.currentValue")}<span className="font-semibold text-ink">{current ? channelLabel(current) : EM_DASH}</span>
        　·　{t("channel.hint")}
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
                {channelLabel(channel)}
              </Button>
            ))}
          </div>
          <div className="flex flex-wrap items-center gap-4">
            <Button variant="primary" onClick={() => void save()} disabled={!canOperate || busy || !choice || choice === current}>
              {busy ? t("channel.saving") : t("channel.save")}
            </Button>
            {savedNotice ? <span className="text-sm text-ok">{savedNotice}</span> : null}
          </div>
          {saveError ? <p className="text-sm text-danger">{t("channel.saveFailed", { message: saveError })}</p> : null}
        </div>
      ) : null}
    </Panel>
  );
}

// ErrorPayload 渲染后端失败响应里的分项内容：校验分项错误（字符串列表）、
// 前置检查报告（阻断项/警告项）、manager 闸门拒绝清单。
function ErrorPayload({ failure }: { failure: ApiFailure }) {
  const { t } = useTranslation("orchestration");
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
            {t("errorPayload.validationErrors")}
          </div>
          <ul className="list-disc space-y-1 pl-5 text-sm text-danger">
            {pairedMessages(data!.errors, data!.error_messages).map((line, index) => (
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
            {t("errorPayload.rejectedProjects")}
          </div>
          <ul className="space-y-1 text-sm">
            {data!.rejections!.map((rejection) => (
              <li key={rejection.project}>
                <span className="font-mono text-ink">{rejection.project}</span>
                <span className="text-warn"> — {messageText(rejection.reason)}</span>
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
            <span className={`block font-mono text-sm ${toneClass}`}>{detailText(row.detail, row.detail_code, row.detail_params)}</span>
          </li>
        ))}
      </ul>
    </div>
  );
}

function PreflightDetails({ report }: { report: PreflightReport }) {
  const { t } = useTranslation("orchestration");
  const scopeText = report.scope && report.scope.length > 0
    ? t("preflight.scope", { list: report.scope.join(", ") })
    : t("preflight.scopeAll");
  return (
    <Inset className="space-y-3 px-5 py-4">
      <div className="text-sm font-semibold uppercase tracking-wide text-ink-faint">
        {t("preflight.title", {
          mode: report.mode === "rollback" ? t("runTypes.rollback") : t("runTypes.deploy"),
          time: formatTime(report.checked_at),
          scope: scopeText,
        })}
      </div>
      <CheckRows title={t("preflight.blockers", { n: report.blockers.length })} rows={report.blockers} tone="danger" />
      <CheckRows title={t("preflight.warnings", { n: report.warnings.length })} rows={report.warnings} tone="warn" />
      {report.blockers.length === 0 && report.warnings.length === 0 ? (
        <div className="text-sm text-ink-faint">{t("preflight.allPassed")}</div>
      ) : null}
    </Inset>
  );
}

function SectionError({ message, onRetry }: { message: string; onRetry: () => void }) {
  const { t } = useTranslation("orchestration");
  return <ErrorState message={message} onRetry={onRetry} retryLabel={t("common:retry")} />;
}

const WORKBENCH_TABS = ["services", "runs", "diagnostics", "settings"] as const;

type WorkbenchTab = (typeof WORKBENCH_TABS)[number];

function runTypeLabel(type: string) {
  if (type === "rollback") return i18n.t("runTypes.rollback", { ns: "orchestration" });
  if (type === "container-trigger") return i18n.t("runTypes.containerTrigger", { ns: "orchestration" });
  return i18n.t("runTypes.deploy", { ns: "orchestration" });
}

export default function OrchestrationView({ canOperate, headerActions }: {
  canOperate: boolean;
  headerActions: HTMLElement | null;
}) {
  const { t } = useTranslation("orchestration");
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
      .then(({ channel }) => { if (current) setDeployChannel(channelLabel(channel)); })
      .catch(() => { if (current) setDeployChannel(i18n.t("deploy.channelUnavailable", { ns: "orchestration" })); });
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

  const servicesBanner = [
    validation?.ok === false && t("services.bannerValidationErrors", { n: validation.errors.length }),
    unreachableManagers.length > 0 && t("services.bannerDaemonUnreachable", {
      list: unreachableManagers.map(({ manager }) => processManagerLabel(manager)).join(t("services.listSeparator")),
    }),
    (validationError || manifestsError) && t("services.bannerUnreadable"),
  ].filter(Boolean).join(" · ");

  return (
    <div className="space-y-6">
      {canOperate && headerActions ? createPortal(
        <Button size="sm" variant="outline" aria-haspopup="dialog" onClick={() => openDeployDialog("baremetal", CUPBEARER_PROJECT)}>
          {t("header.updateCupbearer")}
        </Button>,
        headerActions,
      ) : null}
      {/* 触发失败的分项原因（校验失败 / 前置检查阻断 / manager 闸门拒绝） */}
      {triggerFailure && !deployMode && !rollbackProject ? (
        <Banner tone="danger">
          <div>
            <div className="font-semibold">
              {t("trigger.rejected")}{triggerFailure.upstream_status ? t("trigger.rejectedStatus", { status: triggerFailure.upstream_status }) : ""}
            </div>
            <div className="mt-1">{triggerFailure.message}</div>
            <ErrorPayload failure={triggerFailure} />
          </div>
          <Button variant="ghost" size="sm" onClick={() => setTriggerFailure(null)}>
            {t("actions.close")}
          </Button>
        </Banner>
      ) : null}

      <nav className="flex flex-wrap gap-2 border-b border-edge pb-3" aria-label={t("tabs.ariaLabel")}>
        {WORKBENCH_TABS.map((key) => (
          <Button key={key} size="sm" variant={tab === key ? "primary" : "ghost"}
            aria-current={tab === key ? "page" : undefined} onClick={() => setTab(key)}>
            {t(`tabs.${key}`)}
          </Button>
        ))}
      </nav>

      {tab === "settings" ? (
        <>
          <ReleaseChannelPanel canOperate={canOperate} />
          {canOperate && !hasContainerServices ? (
            <Button variant="outline" onClick={() => openDeployDialog("container")}>{t("deploy.containerStack")}</Button>
          ) : null}
        </>
      ) : null}
      {tab === "diagnostics" ? (
        <Panel className="px-8 py-6">
          <div className="mb-4 flex items-center justify-between gap-3">
            <h2 className="text-xl font-bold text-ink">{t("diagnostics.title")}</h2>
            <Button size="sm" variant="ghost" disabled={refreshing} onClick={() => void refreshServices()}>{t("diagnostics.refresh")}</Button>
          </div>
          {managers.length > 0 ? (
            <ul className="mb-4 flex flex-wrap gap-3">
              {managers.map(({ manager, reachable }) => (
                <li key={manager}><Badge tone={reachable ? "ok" : "danger"}>{processManagerLabel(manager)} {reachable ? t("diagnostics.reachable") : t("diagnostics.unreachable")}</Badge></li>
              ))}
            </ul>
          ) : null}
          <h3 className="mb-3 font-semibold text-ink">{t("diagnostics.validationTitle")}</h3>
          {validationError ? (
            <SectionError message={validationError} onRetry={() => void loadValidation()} />
          ) : !validation ? (
            <Spinner />
          ) : (
            <div className="space-y-3">
              {validation.ok ? (
                <Banner tone="ok">{t("diagnostics.validationOk")}</Banner>
              ) : (
                <Banner tone="danger">
                  {t("diagnostics.validationFailed", { n: validation.errors.length })}
                </Banner>
              )}
              {validation.errors.length > 0 ? (
                <Inset className="px-5 py-4">
                  <div className="mb-2 text-sm font-semibold uppercase tracking-wide text-danger">
                    {t("diagnostics.errorList", { n: validation.errors.length })}
                  </div>
                  <ul className="list-disc space-y-1 pl-5 font-mono text-sm text-danger">
                    {pairedMessages(validation.errors, validation.error_messages).map((line, index) => (
                      <li key={index}>{line}</li>
                    ))}
                  </ul>
                </Inset>
              ) : null}
              {validation.warnings.length > 0 ? (
                <Inset className="px-5 py-4">
                  <div className="mb-2 text-sm font-semibold uppercase tracking-wide text-warn">
                    {t("diagnostics.warningList", { n: validation.warnings.length })}
                  </div>
                  <ul className="list-disc space-y-1 pl-5 font-mono text-sm text-warn">
                    {pairedMessages(validation.warnings, validation.warning_messages).map((line, index) => (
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
                  <div className="font-semibold">{t("diagnostics.manifestLoadErrors", { n: manifests.errors.length })}</div>
                  <ul className="mt-1 list-disc space-y-1 pl-5 font-mono text-sm">
                    {pairedMessages(manifests.errors, manifests.error_messages).map((line, index) => (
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
            <h2 className="text-xl font-bold text-ink">{t("services.title")}</h2>
            <div className="flex flex-wrap gap-2">
              <Button size="sm" variant="ghost" disabled={refreshing} onClick={() => void refreshServices()}>{t("services.refresh")}</Button>
              {canOperate ? <Button size="sm" variant="outline" onClick={() => setImportOpen(true)}>{t("services.importServices")}</Button> : null}
              {canOperate && hasContainerServices ? (
                <Button size="sm" variant="outline" onClick={() => openDeployDialog("container")}>{t("deploy.containerStack")}</Button>
              ) : null}
              {canOperate && deployableProjects.length > 0 ? (
                <Button size="sm" variant="primary" onClick={() => openDeployDialog("baremetal")}>{t("services.startDeploy")}</Button>
              ) : null}
            </div>
          </div>

          {servicesBanner ? (
            <Banner tone="danger">
              <div>
                {servicesBanner}
              </div>
              <Button size="sm" variant="ghost" onClick={() => setTab("diagnostics")}>{t("services.viewDiagnostics")}</Button>
            </Banner>
          ) : null}
          {statusError ? <SectionError message={statusError} onRetry={() => void loadStatus()} /> : !status ? <Spinner /> : (
            <>
              {statusByProject.size === 0 ? <p className="py-6 text-center text-ink-muted">{t("services.empty")}</p> : (
                <Table>
                  <thead><tr><Th>{t("services.colService")}</Th><Th>{t("services.colHealth")}</Th><Th>{t("services.colCurrentVersion")}</Th><Th>{t("services.colActions")}</Th></tr></thead>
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
                                  <div>{t("services.declaredManager", { label: managerLabel(declared.manager, declared.kind) })}</div>
                                ) : null}
                                {declared?.source_path ? <div className="font-mono">{declared.source_path}</div> : null}
                                {project.detail ? <div>{detailText(project.detail, project.detail_code, project.detail_params)}</div> : null}
                              </div>
                            </details>
                          </Td>
                          <Td>
                            {project.healthy === undefined ? <span className="text-ink-faint">{t("services.healthUnknown")}</span> : project.healthy
                              ? <Badge tone="ok">{t("services.healthOk")}</Badge> : <Badge tone="danger">{t("services.healthBad")}</Badge>}
                          </Td>
                          <Td>
                            <div className="font-mono">{project.active_version || EM_DASH}</div>
                            {versionDiffers ? <div className="text-xs text-ink-muted">{t("services.declaredVersion", { version: project.declared_version })}</div> : null}
                          </Td>
                          <Td>{canUpgrade || canRollback ? (
                            <div className="flex flex-wrap gap-2">
                              {canUpgrade ? (
                                <Button variant="outline" size="sm" onClick={() => openDeployDialog("baremetal", project.project)}>
                                  {t("services.upgrade")}
                                </Button>
                              ) : null}
                              {canRollback ? (
                                <Button variant="outline" size="sm" onClick={() => openRollbackDialog(project.project)}>{t("services.rollback")}</Button>
                              ) : null}
                            </div>
                          ) : <span className="text-sm text-ink-faint">{t("services.readOnly")}</span>}</Td>
                        </tr>
                      );
                    })}
                  </tbody>
                </Table>
              )}
              <div className="text-xs text-ink-faint">{t("services.updatedAt", { time: formatTime(status.generated_at) })}</div>
            </>
          )}
        </Panel>
      ) : null}

      <Dialog open={importOpen} onClose={() => setImportOpen(false)} title={t("services.importDialog")} wide>
        {importOpen ? <DiscoverySection onImported={refreshServices} /> : null}
      </Dialog>

      {tab === "runs" ? (
        <Panel className="px-8 py-6">
          <div className="mb-4 flex items-center justify-between gap-4">
            <h2 className="text-xl font-bold text-ink">{t("runs.title")}</h2>
            <Button variant="ghost" size="sm" onClick={() => void loadRuns()}>
              {t("runs.refresh")}
            </Button>
          </div>
          {runsError ? (
            <SectionError message={runsError} onRetry={() => void loadRuns()} />
          ) : runsLoading && runs.length === 0 ? (
            <Spinner />
          ) : runs.length === 0 ? (
            <div className="py-8 text-center text-ink-faint">{t("runs.empty")}</div>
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
                        .map(([outcome, count]) => t("runs.outcomeCount", { label: outcomeLabel(outcome), count }))
                        .join(" · ") || EM_DASH}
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
      }} title={t("runs.detailTitle")} wide>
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
                      <div className="font-semibold">{t("runs.notesTitle")}</div>
                      <ul className="mt-1 list-disc space-y-1 pl-5 text-sm">
                        {pairedMessages(runDetail.notes, runDetail.note_messages).map((note, index) => (
                          <li key={index}>{note}</li>
                        ))}
                      </ul>
                    </div>
                  </Banner>
                ) : null}

                {runDetail.preflight ? (
                  <Collapsible>
                    <CollapsibleTrigger className="flex items-center gap-2 text-sm font-semibold uppercase tracking-wide text-ink-faint hover:text-ink">
                      {t("runs.preflightTrigger")}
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
                            <span className="font-mono text-sm text-ink-faint">{t("runs.declaredVersion", { version: result.declared_version })}</span>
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
                        <div className="mt-2 font-mono text-sm text-ink-muted">{detailText(result.detail, result.detail_code, result.detail_params)}</div>
                      ) : null}
                      {result.steps && result.steps.length > 0 ? (
                        <div className="mt-3 space-y-1.5">
                          {result.steps.map((step, index) => (
                            <div key={index} className="flex items-start gap-2 text-sm">
                              <span className={step.ok ? "text-ok" : "text-danger"}>{step.ok ? "✓" : "✗"}</span>
                              <span className="font-mono text-ink-muted">{step.name}</span>
                              {step.detail ? (
                                <span className="break-all font-mono text-ink-faint">— {detailText(step.detail, step.detail_code, step.detail_params)}</span>
                              ) : null}
                            </div>
                          ))}
                        </div>
                      ) : null}
                    </Inset>
                  ))}
                  {orderedResults.length === 0 ? (
                    <div className="py-4 text-center text-sm text-ink-faint">
                      {runDetail.state === "running" ? t("runs.noResultsRunning") : t("runs.noResults")}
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
        title={selfUpdate ? t("header.updateCupbearer") : upgradeProject ? t("deploy.titleUpgrade", { name: upgradeEntry?.display_name || upgradeProject }) : deployMode === "container" ? t("deploy.containerStack") : t("deploy.start")}
        wide
        footer={
          <>
            <Button variant="ghost" disabled={triggerBusy} onClick={() => setDeployMode(null)}>
              {t("common:cancel")}
            </Button>
            {selfUpdate && !upgradeEntry ? null : <Button variant="primary" onClick={() => void submitDeploy()} disabled={triggerBusy || (deployMode === "baremetal" && deployCount === 0)}>
              {triggerBusy ? <Spinner size={16} /> : null}
              {deployMode === "container" ? t("deploy.submitContainer") : upgradeProject ? (deployDryRun ? t("deploy.dryUpgrade") : selfUpdate ? t("deploy.confirmSelfUpdate") : t("deploy.confirmUpgrade")) : deployCount ? (deployDryRun ? t("deploy.dryRunCount", { n: deployCount }) : t("deploy.deployCount", { n: deployCount })) : t("deploy.pickScope")}
            </Button>}
          </>
        }
      >
        {triggerFailure ? <Banner tone="danger"><div>{triggerFailure.message}<ErrorPayload failure={triggerFailure} /></div></Banner> : null}
        {deployMode === "container" ? (
          <p className="text-sm text-ink-muted">{t("deploy.containerNote")}</p>
        ) : selfUpdate && !upgradeEntry ? (
          manifestsError ? <SectionError message={manifestsError} onRetry={() => void loadManifests()} />
            : !manifests ? <Spinner />
            : <Banner tone="warn">{manifestByProject.has(CUPBEARER_PROJECT)
              ? t("deploy.notManaged")
              : t("deploy.noManifest")}</Banner>
        ) : (
          <div className="space-y-5">
            {selfUpdate ? <Banner tone="warn">{t("deploy.selfUpdateWarning")}</Banner> : null}
            {!upgradeProject ? <fieldset className="space-y-2">
              <legend className="font-semibold text-ink">{t("deploy.scopeLegend")}</legend>
              <label className="flex gap-2">
                <input type="radio" name="deploy-scope" checked={deployScope === "selected"} onChange={() => setDeployScope("selected")} disabled={triggerBusy} />
                {t("deploy.scopeSelected")}
              </label>
              <label className="flex gap-2">
                <input type="radio" name="deploy-scope" checked={deployScope === "all"} onChange={() => setDeployScope("all")} disabled={triggerBusy} />
                {t("deploy.scopeAll", { n: deployableProjects.length })}
              </label>
            </fieldset> : null}
            {usesGrail ? <div className="text-sm text-ink-muted">{t("deploy.grailChannel", { channel: deployChannel ?? t("deploy.channelLoading") })}</div> : null}
            {upgradeEntry ? (
              <div className="space-y-2">
                {upgradeEntry.artifact_source === "local_path" ? (
                  <div className="text-sm text-ink-muted">{t("deploy.localPathNote")}</div>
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
                  {t("deploy.dryRunLabel")}
                  <span className="block text-sm text-ink-faint">{t("deploy.dryRunHint")}</span>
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
                  {t("deploy.autoRollbackLabel")}
                  <span className="block text-sm text-ink-faint">{t("deploy.autoRollbackHint")}</span>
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
        title={t("rollback.title", { project: rollbackProject ?? "" })}
        footer={
          <>
            <Button variant="ghost" onClick={() => setRollbackProject(null)}>
              {t("common:cancel")}
            </Button>
            <Button variant="primary" onClick={() => void submitRollback()} disabled={triggerBusy || !rollbackProject}>
              {triggerBusy ? <Spinner size={16} /> : null}
              {t("rollback.start")}
            </Button>
          </>
        }
      >
        <div className="space-y-5">
          {triggerFailure ? <Banner tone="danger"><div>{triggerFailure.message}<ErrorPayload failure={triggerFailure} /></div></Banner> : null}
          <Field label={t("rollback.targetLabel")}>
            <Input
              value={rollbackTo}
              onChange={(event) => setRollbackTo(event.target.value)}
              placeholder={statusByProject.get(rollbackProject ?? "")?.active_version ? t("rollback.placeholderAuto") : t("rollback.placeholderExample")}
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
              {t("rollback.cascadeLabel")}
              <span className="block text-sm text-ink-faint">
                {t("rollback.cascadeHint")}
              </span>
            </span>
          </label>
          <Banner tone="warn">
            {t("rollback.warning", { project: rollbackProject ?? "" })}
          </Banner>
        </div>
      </Dialog>
    </div>
  );
}
