import { useCallback, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { Badge, Banner, Button, Inset, Panel, Spinner, type BadgeTone } from "@ha/ui";
import { api, ApiError, detailText, processManagerLabel, processManagers } from "../api";
import type { DeployPath } from "./state";

// 第 2 步：环境与依赖自检。聚合现有只读端点（healthz / bootstrap status /
// manifests / validate / infra / status），把 503 与探测失败翻译成带
// 可执行下一步的检查项——失败必须指路，不只报错。

type CheckStatus = "ok" | "warn" | "fail";

// 检查项的文案以「词条 + 参数」形式持有：语言切换后重渲染即得新译文，
// 不必重新跑一轮探测请求。text 用于后端原文（错误消息、模式枚举等）。
type Text = { key?: string; params?: Record<string, string | number>; text?: string };

type CheckItem = {
  name: Text;
  status: CheckStatus;
  detail: Text;
  nextAction?: Text;
};

function statusTone(status: CheckStatus): BadgeTone {
  return status === "ok" ? "ok" : status === "warn" ? "warn" : "danger";
}

export default function SelfCheckStep({
  path,
  onResult,
}: {
  path: DeployPath | null;
  onResult: (passed: boolean) => void;
}) {
  const { t } = useTranslation("wizard");
  const [items, setItems] = useState<CheckItem[] | null>(null);
  const [running, setRunning] = useState(false);

  const say = (value: Text | undefined) =>
    value === undefined ? "" : value.key ? t(value.key, value.params ?? {}) : value.text ?? "";

  // 常见上游失败 → 人话下一步。匹配不到时回落到通用指引（不吞细节）。
  function nextActionKey(message: string): string {
    if (message.includes("orchestration disabled")) {
      return "selfCheck.nextOrchestrationDisabled";
    }
    if (message.includes("无法连接") || message.includes("unreachable") || message.includes("connection refused")) {
      return "selfCheck.nextUnreachable";
    }
    return "selfCheck.nextGeneric";
  }

  const runChecks = useCallback(async () => {
    setRunning(true);
    const found: CheckItem[] = [];

    // 1. Cupbearer 可达。
    try {
      await api.cupbearerHealthz();
      found.push({ name: { key: "selfCheck.cupbearerReachable" }, status: "ok", detail: { text: "healthz 200" } });
    } catch (err) {
      const message = err instanceof Error ? err.message : String(err);
      found.push({
        name: { key: "selfCheck.cupbearerReachable" },
        status: "fail",
        detail: { text: message },
        nextAction: { key: nextActionKey(message) },
      });
      setItems(found);
      setRunning(false);
      onResult(false);
      return;
    }

    // 2. 部署凭据（变更端点 fail-closed 的前提）。
    let stateExists = false;
    try {
      const status = await api.bootstrapStatus();
      stateExists = status.state_exists;
      found.push(
        status.deploy_token_configured
          ? {
              name: { key: "selfCheck.deployToken" },
              status: "ok",
              detail: { key: "selfCheck.deployTokenConfigured" },
            }
          : {
              name: { key: "selfCheck.deployToken" },
              status: "fail",
              detail: { key: "selfCheck.deployTokenMissing" },
              nextAction: { key: "selfCheck.deployTokenFix" },
            }
      );
      const mv = status.webui;
      const supervised = mv.mode === "managed" || mv.mode === "reused";
      found.push({
        name: { key: "selfCheck.webuiSupervision" },
        status: supervised ? "ok" : "warn",
        detail: supervised
          ? mv.address
            ? { key: "selfCheck.webuiModeAddress", params: { mode: mv.mode, address: mv.address } }
            : { text: mv.mode }
          : mv.detail
            ? {
                key: "selfCheck.webuiModeDetail",
                params: { mode: mv.mode, detail: detailText(mv.detail, mv.detail_code, mv.detail_params) },
              }
            : { text: mv.mode },
        nextAction: mv.mode === "unavailable" ? { key: "selfCheck.webuiFix" } : undefined,
      });
    } catch (err) {
      found.push({
        name: { key: "selfCheck.bootstrapStatus" },
        status: "fail",
        detail: { text: err instanceof Error ? err.message : String(err) },
        nextAction: { key: "selfCheck.bootstrapStatusFix" },
      });
    }

    // 3. 编排是否启用 + 清单装载 + 校验。
    let orchestrationOn = false;
    try {
      const manifests = await api.orchestrationManifests();
      orchestrationOn = true;
      found.push({
        name: { key: "selfCheck.orchestrationEnabled" },
        status: "ok",
        detail: { key: "selfCheck.orchestrationOk", params: { n: manifests.count } },
      });
      if (manifests.count === 0) {
        found.push({
          name: { key: "selfCheck.manifestsPresent" },
          status: "fail",
          detail: { key: "selfCheck.manifestsMissing" },
          nextAction: { key: "selfCheck.manifestsMissingFix" },
        });
      } else {
        found.push({
          name: { key: "selfCheck.manifestsPresent" },
          status: "ok",
          detail: { key: "selfCheck.manifestsLoaded", params: { n: manifests.count } },
        });
      }
      if (manifests.errors.length > 0) {
        found.push({
          name: { key: "selfCheck.manifestLoadErrors" },
          status: "warn",
          detail: { text: manifests.errors.join("；") },
          nextAction: { key: "selfCheck.manifestLoadErrorsFix" },
        });
      }
      const validation = await api.orchestrationValidation();
      found.push(
        validation.ok
          ? {
              name: { key: "selfCheck.manifestValidation" },
              status: validation.warnings.length > 0 ? "warn" : "ok",
              detail:
                validation.warnings.length > 0
                  ? { key: "selfCheck.validationPassedWarnings", params: { n: validation.warnings.length } }
                  : { key: "selfCheck.validationPassed" },
            }
          : {
              name: { key: "selfCheck.manifestValidation" },
              status: "fail",
              detail:
                validation.errors.length > 3
                  ? {
                      key: "selfCheck.validationErrorsTruncated",
                      params: { n: validation.errors.length, errors: validation.errors.slice(0, 3).join("；") },
                    }
                  : {
                      key: "selfCheck.validationErrors",
                      params: { n: validation.errors.length, errors: validation.errors.join("；") },
                    },
              nextAction: { key: "selfCheck.validationFailedFix" },
            }
      );
    } catch (err) {
      const message = err instanceof Error ? err.message : String(err);
      found.push({
        name: { key: "selfCheck.orchestrationEnabled" },
        status: "fail",
        detail: { text: message },
        nextAction: { key: nextActionKey(message) },
      });
    }

    // 4. 记录当前使用的守护进程状态。
    if (orchestrationOn) {
      try {
        const status = await api.orchestrationStatus();
        for (const { manager, reachable } of processManagers(status)) {
          found.push({
            name: { key: "selfCheck.daemon", params: { name: processManagerLabel(manager) } },
            status: reachable ? "ok" : "warn",
            detail: reachable
              ? { key: "selfCheck.daemonReachable" }
              : { key: "selfCheck.daemonUnreachable" },
          });
        }
      } catch (err) {
        found.push({
          name: { key: "selfCheck.projectStatusProbe" },
          status: "warn",
          detail: { text: err instanceof Error ? err.message : String(err) },
        });
      }
    }

    // 5. 基础设施（MySQL/Redis）：缺失不阻断本步——第 3 步可一键拉起。
    try {
      const infra = await api.bootstrapInfra();
      for (const inst of [infra.mysql, infra.redis]) {
        const label = inst.kind === "mysql" ? "MySQL" : "Redis";
        found.push(
          inst.mode === "absent"
            ? {
                name: { key: "selfCheck.infraName", params: { label } },
                status: stateExists ? "warn" : "warn",
                detail: { key: "selfCheck.infraAbsent" },
                nextAction: { key: "selfCheck.infraAbsentFix" },
              }
            : {
                name: { key: "selfCheck.infraName", params: { label } },
                status: inst.healthy ? "ok" : "warn",
                detail: {
                  key: inst.healthy ? "selfCheck.infraHealthy" : "selfCheck.infraUnconfirmed",
                  params: {
                    mode: t(inst.mode === "container" ? "selfCheck.infraModeContainer" : "selfCheck.infraModeReused"),
                  },
                },
              }
        );
      }
    } catch (err) {
      found.push({
        name: { key: "selfCheck.infraProbe" },
        status: "warn",
        detail: { text: err instanceof Error ? err.message : String(err) },
      });
    }

    setItems(found);
    setRunning(false);
    onResult(!found.some((item) => item.status === "fail"));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [path, onResult]);

  useEffect(() => {
    void runChecks();
  }, [runChecks]);

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between gap-3">
        <p className="text-sm text-ink-muted">
          {t("selfCheck.intro", {
            path: t(path === "container" ? "deployPath.container" : "deployPath.baremetal"),
          })}
        </p>
        <Button variant="outline" size="sm" onClick={() => void runChecks()} disabled={running}>
          {running ? <Spinner size={14} /> : null}
          {t("selfCheck.rerun")}
        </Button>
      </div>
      {running && !items ? <Spinner size={20} /> : null}
      {items ? (
        <Panel>
          <div className="space-y-3">
            {items.map((item, index) => (
              <div key={index} className="flex items-start gap-3">
                <Badge tone={statusTone(item.status)}>{t(`selfCheck.status.${item.status}`)}</Badge>
                <div className="min-w-0 flex-1">
                  <div className="font-semibold text-ink">{say(item.name)}</div>
                  <div className="break-words text-sm text-ink-muted">{say(item.detail)}</div>
                  {item.nextAction ? (
                    <Inset className="mt-2 px-4 py-2 text-sm text-ink">
                      <span className="font-semibold text-warn">{t("selfCheck.nextLabel")}</span>
                      {say(item.nextAction)}
                    </Inset>
                  ) : null}
                </div>
              </div>
            ))}
          </div>
        </Panel>
      ) : null}
      {items && items.some((item) => item.status === "fail") ? (
        <Banner tone="warn">{t("selfCheck.failBanner")}</Banner>
      ) : null}
    </div>
  );
}
