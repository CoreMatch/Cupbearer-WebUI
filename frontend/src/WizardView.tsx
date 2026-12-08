import { useCallback, useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { Badge, Banner, Button, Collapsible, CollapsibleContent, CollapsibleTrigger } from "@ha/ui";
import { api, type PostSetupOverview, type PostSetupPendingItem, type PreviewPlan, type Receipt, type SelectionResolveResult } from "./api";
import { ContainerSetupFlow, PostSetupPanel } from "./firstrun";
import PathStep from "./wizard/PathStep";
import ChannelStep from "./wizard/ChannelStep";
import SelfCheckStep from "./wizard/SelfCheckStep";
import BootstrapStep from "./wizard/BootstrapStep";
import SourceStep from "./wizard/SourceStep";
import PreflightStep from "./wizard/PreflightStep";
import ExecuteStep from "./wizard/ExecuteStep";
import HealthStep from "./wizard/HealthStep";
import {
  NetworkStep,
  ReceiptStep,
  ReviewStep,
  ServicesStep,
  SupervisorStep,
} from "./wizard/FirstRunSteps";
import {
  stepMeta,
  STEP_ORDER,
  clearWizardState,
  defaultWizardState,
  loadWizardState,
  saveWizardState,
  type FirstRunDraft,
  type ReleaseChannel,
  type StepId,
  type WizardState,
} from "./wizard/state";

// 首次使用向导：一条主线把空白环境带到"服务跑起来"。
//   选部署路径 → 环境自检 → 密钥与初始化（复用 Cupbearer bootstrap 的
//   幂等能力）→ 产物来源 → 预检 → 执行 → 健康确认。
// 每步可回退、可跳过（留痕）、能看到"为什么需要这一步"；步骤与人填的
// 输入持久化在 localStorage，刷新/重开断点续跑（后端运行记录的续跑由
// 服务端负责，见 knowledge/0008 与 Cupbearer knowledge/0016）。

export default function WizardView({ onComplete }: { onComplete: () => void }) {
  const { t } = useTranslation("wizard");
  const [state, setState] = useState<WizardState>(() => loadWizardState());
  const [resumed] = useState(() => {
    const loaded = loadWizardState();
    return loaded.step !== "path" || loaded.path !== null || loaded.skipped.length > 0;
  });
  const [selfCheckPassed, setSelfCheckPassed] = useState<boolean | null>(null);
  const [channelSaved, setChannelSaved] = useState<boolean | null>(null);
  const [bootstrapDone, setBootstrapDone] = useState<boolean | null>(null);
  const [preflightPassed, setPreflightPassed] = useState<boolean | null>(null);
  const [executeOk, setExecuteOk] = useState<boolean | null>(null);
  // 开荒新步骤的门槛状态（由步骤组件上报）。
  const [servicesResolved, setServicesResolved] = useState<boolean | null>(null);
  const [networkValid, setNetworkValid] = useState<boolean | null>(null);
  const [previewPlan, setPreviewPlan] = useState<PreviewPlan | null>(null);
  const [reviewBlocked, setReviewBlocked] = useState(false);
  const [receiptReady, setReceiptReady] = useState<boolean | null>(null);
  const [postSetupOpen, setPostSetupOpen] = useState(false);
  // 服务集合（服务选择步解析出来的，网络步要复用同一份监听器清单）。
  const [selectionResult, setSelectionResult] = useState<SelectionResolveResult | null>(null);
  // 开荒后设置总览（只读，打开入口时才拉取）。
  const [postSetupOverview, setPostSetupOverview] = useState<PostSetupOverview | null>(null);
  const [postSetupLoading, setPostSetupLoading] = useState(false);
  const [postSetupError, setPostSetupError] = useState<string | null>(null);
  const [remedyBusy, setRemedyBusy] = useState<string | null>(null);

  // 草稿里的设置输入：审阅/执行/容器/开荒后设置共用同一份。
  const draftSettings = useMemo(
    () => ({
      mode: state.firstRun.mode || "baremetal",
      root_manifest_path: state.firstRun.root_manifest_path,
      source_root: state.firstRun.source_root,
      selected_projects: state.firstRun.selected_projects,
      edits: state.firstRun.edits,
    }),
    [state.firstRun],
  );

  const loadPostSetup = useCallback(() => {
    setPostSetupLoading(true);
    setPostSetupError(null);
    api
      .postSetupOverview(draftSettings)
      .then(setPostSetupOverview)
      .catch((err: unknown) => setPostSetupError(err instanceof Error ? err.message : String(err)))
      .finally(() => setPostSetupLoading(false));
  }, [draftSettings]);

  useEffect(() => {
    if (postSetupOpen) loadPostSetup();
  }, [postSetupOpen, loadPostSetup]);

  // 待处理事项的补救交接：能就地做的（补齐草稿、验证首页）做完即刷新总览；
  // 需要回到对应步骤做的（续跑、编辑设置）只负责导航，不伪造执行。
  function handleRemedy(item: PostSetupPendingItem) {
    const opId = item.operation_id ?? "";
    const key = `${item.kind}-${item.title.code ?? item.title.text ?? ""}`;
    switch (item.remedy) {
      case "complete_draft":
        if (!opId) return;
        setRemedyBusy(key);
        api
          .createCompleteDraft(opId)
          .then(loadPostSetup)
          .catch((err: unknown) => setPostSetupError(err instanceof Error ? err.message : String(err)))
          .finally(() => setRemedyBusy(null));
        break;
      case "verify_homepage":
        if (!opId) return;
        setRemedyBusy(key);
        api
          .verifyOperationHomepage(opId)
          .then(loadPostSetup)
          .catch((err: unknown) => setPostSetupError(err instanceof Error ? err.message : String(err)))
          .finally(() => setRemedyBusy(null));
        break;
      case "ledger_retry":
        setPostSetupOpen(false);
        goTo("receipt");
        break;
      case "edit_settings":
        setPostSetupOpen(false);
        goTo("review");
        break;
    }
  }

  // 持久化：步骤与输入变化即落 localStorage（续跑依据）。
  useEffect(() => {
    saveWizardState(state);
  }, [state]);

  // 重开时若后端已初始化完成，bootstrap 步直接记为已达成。
  useEffect(() => {
    api
      .bootstrapStatus()
      .then((status) => setBootstrapDone(status.state_exists))
      .catch(() => setBootstrapDone(null));
  }, []);

  const stepIndex = STEP_ORDER.indexOf(state.step);

  const patch = useCallback((partial: Partial<WizardState>) => {
    setState((cur) => ({ ...cur, ...partial }));
  }, []);

  // 开荒草稿的增量更新（草稿由向导持有，步骤组件只通过回调改它）。
  const patchFirstRun = useCallback(
    (partial: Partial<FirstRunDraft> | ((cur: FirstRunDraft) => Partial<FirstRunDraft>)) => {
      setState((cur) => ({
        ...cur,
        firstRun: {
          ...cur.firstRun,
          ...(typeof partial === "function" ? partial(cur.firstRun) : partial),
        },
      }));
    },
    [],
  );

  function goTo(step: StepId) {
    patch({ step });
  }

  function next() {
    if (stepIndex < STEP_ORDER.length - 1) {
      goTo(STEP_ORDER[stepIndex + 1]);
    }
  }

  function prev() {
    if (stepIndex > 0) {
      goTo(STEP_ORDER[stepIndex - 1]);
    }
  }

  function skip() {
    if (!state.skipped.includes(state.step)) {
      patch({ skipped: [...state.skipped, state.step] });
    }
    next();
  }

  function restart() {
    clearWizardState();
    setState(defaultWizardState());
    setSelfCheckPassed(null);
    setChannelSaved(null);
    setBootstrapDone(null);
    setPreflightPassed(null);
    setExecuteOk(null);
    setServicesResolved(null);
    setNetworkValid(null);
    setPreviewPlan(null);
    setReviewBlocked(false);
    setReceiptReady(null);
    setPostSetupOpen(false);
    setPostSetupOverview(null);
    setPostSetupError(null);
    setSelectionResult(null);
  }

  // 每步的"下一步"门槛：未达成时只能跳过（跳过留痕，问题会在后面再现）。
  const gatePassed = useMemo(() => {
    switch (state.step) {
      case "path":
        return state.path !== null;
      case "channel":
        return channelSaved === true;
      case "selfcheck":
        return selfCheckPassed === true;
      case "supervisor":
        // 主管器必须选定（它决定后面的服务按什么注册进程）。
        return state.firstRun.supervisor !== "";
      case "services":
        // 服务集合必须已由后端解析出来（依赖闭包 / 锁定项 / SDK 事实）。
        return servicesResolved === true;
      case "bootstrap":
        return bootstrapDone === true;
      case "network":
        // 端口 / 主机名没有冲突才算通过（后端应用前还会再校验一次）。
        return networkValid === true;
      case "source":
        return true; // 信息核对步：不强制
      case "preflight":
        return preflightPassed === true;
      case "review":
        // 必须有预览、且没有未解决的阻断项。
        return previewPlan !== null && !reviewBlocked;
      case "execute":
        return executeOk === true;
      case "health":
        return true;
      case "receipt":
        // 只有拿到分支特定的完成回执，这一步才算走完。
        return receiptReady === true;
      default:
        return false;
    }
  }, [
    state.step,
    state.path,
    state.releaseChannel,
    state.firstRun.supervisor,
    channelSaved,
    selfCheckPassed,
    servicesResolved,
    bootstrapDone,
    networkValid,
    preflightPassed,
    previewPlan,
    reviewBlocked,
    executeOk,
    receiptReady,
  ]);

  function stepMark(id: StepId): "done" | "current" | "skipped" | "todo" {
    const idx = STEP_ORDER.indexOf(id);
    if (id === state.step) return "current";
    if (state.skipped.includes(id)) return "skipped";
    if (idx < stepIndex) return "done";
    return "todo";
  }

  const meta = stepMeta(state.step);
  const stepTitle = (id: StepId) => stepMeta(id).title;

  return (
    <div className="space-y-6">
      {resumed ? (
        <Banner tone="info">
          <div>
            {t("shell.resumed", { title: meta.title })}
          </div>
          <Button variant="ghost" size="sm" onClick={restart}>
            {t("shell.restart")}
          </Button>
        </Banner>
      ) : null}

      {/* 步骤条 */}
      <nav className="flex flex-wrap gap-2">
        {STEP_ORDER.map((id, index) => {
          const mark = stepMark(id);
          const tone =
            mark === "current"
              ? "border-accent bg-panel text-ink"
              : mark === "done"
                ? "border-ok/40 text-ok"
                : mark === "skipped"
                  ? "border-warn/40 text-warn"
                  : "border-edge text-ink-faint";
          return (
            <button
              key={id}
              type="button"
              onClick={() => goTo(id)}
              className={`rounded-md border px-4 py-2 text-sm font-semibold transition-colors ${tone}`}
            >
              {index + 1}. {stepTitle(id)}
              {mark === "skipped" ? t("shell.skippedTag") : ""}
              {mark === "done" ? " ✓" : ""}
            </button>
          );
        })}
      </nav>

      {/* 当前步骤 */}
      <section className="rounded-lg border border-edge bg-panel p-8">
        <div className="mb-4">
          <h2 className="text-2xl font-bold text-ink">
            {stepIndex + 1}. {meta.title}
          </h2>
          <Collapsible className="mt-2">
            <CollapsibleTrigger className="text-sm text-ink-faint hover:text-ink">
              {t("shell.whyStep")}
            </CollapsibleTrigger>
            <CollapsibleContent>
              <p className="mt-2 max-w-3xl text-sm leading-relaxed text-ink-muted">{meta.why}</p>
            </CollapsibleContent>
          </Collapsible>
        </div>

        {state.step === "path" ? (
          <PathStep path={state.path} onChoose={(path) => patch({ path })} />
        ) : null}
        {state.step === "channel" ? (
          <ChannelStep
            path={state.path}
            channel={state.releaseChannel}
            onChoose={(releaseChannel: ReleaseChannel) => patch({ releaseChannel })}
            onSaved={setChannelSaved}
          />
        ) : null}
        {state.step === "selfcheck" ? (
          <SelfCheckStep path={state.path} onResult={setSelfCheckPassed} />
        ) : null}
        {state.step === "supervisor" ? (
          <SupervisorStep
            value={state.firstRun.supervisor}
            onChoose={(supervisor) => patchFirstRun({ supervisor })}
          />
        ) : null}
        {state.step === "services" ? (
          <ServicesStep
            rootManifestPath={state.firstRun.root_manifest_path}
            sourceRoot={state.firstRun.source_root}
            selectedProjects={state.firstRun.selected_projects}
            onSelectedProjectsChange={(selected_projects) => patchFirstRun({ selected_projects })}
            onResolved={(result) => {
              setSelectionResult(result);
              setServicesResolved(result ? result.selections.length > 0 : null);
            }}
          />
        ) : null}
        {state.step === "bootstrap" ? (
          <BootstrapStep
            path={state.path}
            inputs={state.bootstrapInputs}
            onInputsChange={(bootstrapInputs) => patch({ bootstrapInputs })}
            onDone={setBootstrapDone}
          />
        ) : null}
        {state.step === "network" ? (
          <NetworkStep
            selections={selectionResult?.selections ?? []}
            edits={state.firstRun.edits}
            hosting={state.firstRun.hosting}
            onEditChange={(path, value) =>
              patchFirstRun((cur) => ({ edits: { ...cur.edits, [path]: value } }))
            }
            onHostingChange={(key, owner) =>
              patchFirstRun((cur) => ({ hosting: { ...cur.hosting, [key]: owner } }))
            }
            onValidityChange={setNetworkValid}
          />
        ) : null}
        {state.step === "source" ? <SourceStep path={state.path} /> : null}
        {state.step === "preflight" ? <PreflightStep onResult={setPreflightPassed} /> : null}
        {state.step === "review" ? (
          <ReviewStep
            mode={state.firstRun.mode || "baremetal"}
            rootManifestPath={state.firstRun.root_manifest_path}
            sourceRoot={state.firstRun.source_root}
            selectedProjects={state.firstRun.selected_projects}
            edits={state.firstRun.edits}
            supervisor={state.firstRun.supervisor}
            operationId={state.firstRun.operation_id}
            onPreview={(plan) => {
              setPreviewPlan(plan);
              setReviewBlocked(plan ? plan.blockers.length > 0 : false);
              patchFirstRun({ preview_revision: plan?.revision ?? "" });
            }}
            onOperation={(operation_id) => patchFirstRun({ operation_id })}
          />
        ) : null}
        {state.step === "execute" ? <ExecuteStep path={state.path} onResult={setExecuteOk} /> : null}
        {state.step === "execute" && state.path === "container" ? (
          <ContainerSetupFlow settings={draftSettings} />
        ) : null}
        {state.step === "health" ? <HealthStep path={state.path} /> : null}
        {state.step === "receipt" ? (
          <ReceiptStep
            operationId={state.firstRun.operation_id}
            onOpenPostSetup={() => setPostSetupOpen(true)}
            onReceipt={(receipt: Receipt | null) => setReceiptReady(receipt !== null)}
          />
        ) : null}
        {postSetupOpen ? (
          <div className="space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h3 className="text-base font-bold text-ink">{t("postSetup.title")}</h3>
              <Button variant="ghost" size="sm" onClick={() => setPostSetupOpen(false)}>
                {t("postSetup.back")}
              </Button>
            </div>
            {postSetupLoading ? <Banner tone="info">{t("postSetup.loading")}</Banner> : null}
            {postSetupError ? (
              <Banner tone="warn">
                <span>{t("postSetup.loadFailed", { error: postSetupError })}</span>
              </Banner>
            ) : null}
            {postSetupOverview && !postSetupLoading ? (
              <PostSetupPanel overview={postSetupOverview} onRemedy={handleRemedy} busyRemedy={remedyBusy} />
            ) : null}
          </div>
        ) : null}
      </section>

      {/* 导航 */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <Button variant="ghost" onClick={prev} disabled={stepIndex === 0}>
          {t("shell.prev")}
        </Button>
        <div className="flex items-center gap-3">
          {state.step !== "path" && state.step !== "health" ? (
            <Button variant="ghost" onClick={skip}>
              {t("shell.skip")}
            </Button>
          ) : null}
          {state.step === "health" ? (
            <Button variant="primary" onClick={onComplete} disabled={!executeOk}>
              {t("shell.enterServices")}
            </Button>
          ) : state.step === "receipt" ? (
            // 回执步是最后一步：这里没有"下一步"，主按钮即完成开荒；
            // 没有分支特定回执时不允许完成（门槛与提示沿用既有机制）。
            <Button variant="primary" onClick={onComplete} disabled={!gatePassed && !state.skipped.includes(state.step)}>
              {t("shell.finish")}
            </Button>
          ) : (
            <Button variant="primary" onClick={next} disabled={!gatePassed && !state.skipped.includes(state.step)}>
              {t("shell.next")}
            </Button>
          )}
        </div>
      </div>
      {!gatePassed && state.step !== "health" ? (
        <p className="text-right text-sm text-ink-faint">
          {t("shell.gateHint")}
        </p>
      ) : null}

      {state.skipped.length > 0 ? (
        <div className="text-sm text-ink-faint">
          {t("shell.skippedLabel")}
          {state.skipped.map((id) => (
            <Badge key={id} tone="warn" className="ml-2">
              {stepTitle(id)}
            </Badge>
          ))}
        </div>
      ) : null}


    </div>
  );
}
