// 容器编排开荒的取数包装：项目名输入 + 环境探针 + 计划草稿 + 应用编排触发，
// 渲染交给 ContainerPlanView（五屏本体）。
//
// 计划端点是纯读（无 pull、无 start），所以在项目名或选择集合变化后自动
// 重取；运行时缺失时计划照常返回失败的前置条件，草稿保持不变。
// 「应用编排」复用既有代理 POST /api/orchestration/container-trigger（同一会话
// 门禁 + 部署凭据，不扩权限面）；上游按清单整栈触发，运行快照轮询到终态。

import { useCallback, useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Panel } from "@ha/ui";
import {
  api,
  ApiError,
  describeApiError,
  pairedMessages,
  type ContainerEnvironment,
  type ContainerPlan,
  type Run,
  type SettingsInput,
} from "../api";
import { ContainerPlanView } from "./ContainerPlanView";

export type ContainerSetupFlowProps = {
  /** 与审阅/执行共用的开荒草稿（mode / 根清单 / 导入根 / 选择集合）。 */
  settings: SettingsInput;
};

const DEFAULT_PROJECT = "armorial";

// 运行快照轮询间隔（与向导执行步同口径）。
const RUN_POLL_MS = 2000;

export function ContainerSetupFlow({ settings }: ContainerSetupFlowProps) {
  const { t } = useTranslation("firstrun");
  const [projectName, setProjectName] = useState(DEFAULT_PROJECT);
  const [env, setEnv] = useState<ContainerEnvironment | null>(null);
  const [plan, setPlan] = useState<ContainerPlan | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [applying, setApplying] = useState(false);
  const [applyRun, setApplyRun] = useState<Run | null>(null);
  const [applyError, setApplyError] = useState<string | null>(null);
  const pollRef = useRef<number | null>(null);

  // 草稿每敲一次键都是新对象；取数只跟序列化后的内容走，避免请求风暴。
  const settingsRef = useRef(settings);
  settingsRef.current = settings;
  const settingsKey = JSON.stringify(settings);
  const mode = settings.mode?.trim() || "baremetal";
  const rootManifestPath = settings.root_manifest_path?.trim() ?? "";

  const probeEnv = useCallback(async () => {
    try {
      setEnv(await api.postContainerEnvironment(projectName));
      return true;
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      return false;
    }
  }, [projectName]);

  const loadPlan = useCallback(async () => {
    setBusy(true);
    setError(null);
    try {
      const next = await api.postContainerPlan({ ...settingsRef.current, mode, project_name: projectName });
      setPlan(next);
      setEnv(next.environment ?? null);
    } catch (err) {
      // 计划失败不清空既有草稿：环境探针结果继续展示（规格：草稿保持不变）。
      setError(err instanceof Error ? err.message : String(err));
      if (!(await probeEnv())) return;
    } finally {
      setBusy(false);
    }
  }, [mode, projectName, probeEnv]);

  // 挂载即探测环境；草稿给出根清单后同步取计划。
  useEffect(() => {
    void probeEnv();
  }, [probeEnv]);
  useEffect(() => {
    if (rootManifestPath) void loadPlan();
  }, [rootManifestPath, settingsKey, loadPlan]);

  // 卸载即停轮询；计划修订变化后丢弃上一次触发结果，避免把旧运行读成新计划的结果。
  useEffect(
    () => () => {
      if (pollRef.current) window.clearInterval(pollRef.current);
      pollRef.current = null;
    },
    []
  );
  useEffect(() => {
    setApplyRun(null);
    setApplyError(null);
  }, [plan?.revision]);

  function pollRun(id: string) {
    if (pollRef.current) window.clearInterval(pollRef.current);
    pollRef.current = window.setInterval(async () => {
      try {
        const snapshot = await api.orchestrationRun(id);
        setApplyRun(snapshot);
        if (snapshot.state !== "running" && pollRef.current) {
          window.clearInterval(pollRef.current);
          pollRef.current = null;
        }
      } catch (err) {
        if (pollRef.current) window.clearInterval(pollRef.current);
        pollRef.current = null;
        setApplyError(describeApiError(err));
      }
    }, RUN_POLL_MS);
  }

  // 触发整栈容器编排：失败时把上游分项一并带出，不只丢错误码。
  async function applyPlan() {
    setApplying(true);
    setApplyError(null);
    setApplyRun(null);
    try {
      const started = await api.triggerContainerDeploy();
      setApplyRun(started);
      pollRun(started.id);
    } catch (err) {
      const parts = err instanceof ApiError ? pairedMessages(err.failure.data?.errors, err.failure.data?.error_messages) : [];
      const base = describeApiError(err) || t("container.applyFailed");
      setApplyError(parts.length > 0 ? `${base}（${parts.join("；")}）` : base);
    } finally {
      setApplying(false);
    }
  }

  return (
    <div className="space-y-4">
      <Panel className="px-5 py-3">
        <label className="flex flex-wrap items-center gap-2 text-sm">
          <span className="text-ink-muted">{t("setupFlow.projectLabel")}</span>
          <input
            value={projectName}
            onChange={(event) => setProjectName(event.target.value)}
            spellCheck={false}
            className="w-48 rounded border border-edge bg-base px-2 py-1 font-mono text-xs text-ink"
            placeholder={DEFAULT_PROJECT}
          />
          <span className="text-xs text-ink-faint">{t("setupFlow.nameHint")}</span>
        </label>
      </Panel>
      <ContainerPlanView
        plan={plan}
        environment={env}
        busy={busy}
        error={error}
        onRecheck={() => void loadPlan()}
        onApply={plan?.apply_enabled ? () => void applyPlan() : undefined}
        applying={applying}
        applyRun={applyRun}
        applyError={applyError}
      />
    </div>
  );
}
