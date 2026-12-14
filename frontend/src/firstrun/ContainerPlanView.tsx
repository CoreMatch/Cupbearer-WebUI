// 容器编排开荒五屏：容器环境 / 服务与镜像 / 网络与存储 / 确认容器编排 /
// 运行与交付。
//
// 规格 knowledge/0009-armorial-first-run.md §Container setup screens：
//   - 容器环境：目标主机、Docker 连通、Compose 可用、项目名预填与占用识别；
//     「重新检测」重跑探针；运行时缺失给出失败的前置条件，草稿保持不变；
//   - 服务与镜像：入选原因、架构、父级发布元数据解析出的镜像引用；缺镜像
//     或 Compose 服务映射即阻断该行并指回版本 / 父级选择；基础静态 WebUI
//     在 SDK Handler 缺席时仍有产物与托管去处；
//   - 网络与存储：容器监听与主机绑定 / 发布端口分开呈现；同伴访问走内部
//     服务地址；持久挂载标出属主服务、容器路径与既有 / 新建主机目录或命名卷；
//   - 确认容器编排：服务集合、镜像、端口发布、卷、外部 MySQL/Redis 连接；
//     打开预览不做任何 pull 或 start；「应用编排」仅在探测到上游容器触发端点
//     可用时启用，点击需二次确认，上游按清单已发布引用整栈触发（口径见 apply_note）；
//   - 运行与交付：逐项检查点走执行账本（LedgerView），失败的 pull 重试
//     复用已验证镜像并保留既有卷。
//
// 本组件是纯展示：探针与计划由调用方经 api.postContainerEnvironment /
// api.postContainerPlan 取得后传入；「应用编排」的实际触发也由调用方代理
// （本组件只管确认交互与结果展示）。

import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Badge, Banner, Button, Panel, Spinner, type BadgeTone } from "@ha/ui";
import { RotateCcw } from "lucide-react";
import { messageText } from "../api";
import type { ContainerEnvironment, ContainerPlan, Run } from "../api";

export type ContainerPlanViewProps = {
  plan: ContainerPlan | null;
  /** 计划尚未成形时的独立环境探针结果（① 屏仍可展示）。 */
  environment?: ContainerEnvironment | null;
  busy?: boolean;
  error?: string | null;
  /** 重新检测：重跑容器环境探针。 */
  onRecheck?: () => void;
  /** 应用编排：确认后由调用方代理触发上游容器编排（整栈，见 apply_note 口径）。 */
  onApply?: () => void;
  /** 触发或轮询进行中。 */
  applying?: boolean;
  /** 触发后的运行快照（复用编排运行的展示口径）。 */
  applyRun?: Run | null;
  /** 触发或轮询失败的可读文案。 */
  applyError?: string | null;
};

// 上游容器触发结果的语气映射（与向导执行步同口径）。
function outcomeTone(outcome: string): BadgeTone {
  switch (outcome) {
    case "triggered":
    case "deployed":
    case "up-to-date":
      return "ok";
    case "failed":
      return "danger";
    case "dry-run":
      return "info";
    case "skipped":
    case "foreign":
      return "warn";
    default:
      return "neutral";
  }
}

export function ContainerPlanView({
  plan,
  environment = null,
  busy = false,
  error = null,
  onRecheck,
  onApply,
  applying = false,
  applyRun = null,
  applyError = null,
}: ContainerPlanViewProps) {
  const { t } = useTranslation("firstrun");
  // 触发是写操作：先在本组件内确认，确认后才回调调用方。
  const [confirming, setConfirming] = useState(false);
  const env = plan?.environment ?? environment;
  return (
    <div className="space-y-4">
      {/* ① 容器环境 */}
      <Panel className="px-5 py-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h3 className="text-base font-bold text-ink">{t("container.envTitle")}</h3>
          {onRecheck ? (
            <Button variant="outline" size="sm" disabled={busy} onClick={onRecheck}>
              <RotateCcw size={14} aria-hidden />
              {busy ? t("container.rechecking") : t("container.recheck")}
            </Button>
          ) : null}
        </div>
        {error ? (
          <Banner tone="warn">
            <span>{t("container.envError", { error })}</span>
          </Banner>
        ) : null}
        {!env ? (
          <p className="mt-2 text-sm text-ink-muted">{t("container.envEmpty")}</p>
        ) : (
          <div className="mt-2 space-y-2 text-sm">
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-ink-muted">{t("container.targetHost")}</span>
              <span className="font-mono text-xs text-ink">{env.host}</span>
              {env.docker_ok ? <Badge tone="ok">{t("container.dockerOk")}</Badge> : <Badge tone="warn">{t("container.dockerUnreachable")}</Badge>}
              {env.compose_ok ? <Badge tone="ok">{t("container.composeOk")}</Badge> : <Badge tone="warn">{t("container.composeUnavailable")}</Badge>}
            </div>
            {!env.docker_ok && env.docker_detail ? <p className="text-xs text-warn">{t("container.dockerFailDetail", { detail: messageText(env.docker_detail) })}</p> : null}
            {env.docker_ok && !env.compose_ok && env.compose_detail ? <p className="text-xs text-warn">{messageText(env.compose_detail)}</p> : null}
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-ink-muted">{t("container.projectName")}</span>
              <span className="font-mono text-xs text-ink">{env.project_name}</span>
              {!env.project_name_valid ? <Badge tone="danger">{t("container.invalidProjectName")}</Badge> : null}
              {env.collides ? <Badge tone="warn">{t("container.projectExists")}</Badge> : <Badge tone="neutral">{t("container.freshProject")}</Badge>}
            </div>
            {env.collides ? (
              <p className="text-xs text-ink-muted">
                {t("container.collideDetail", {
                  containers: (env.existing_containers ?? []).join("、") || t("shared.noneList"),
                  volumes: (env.existing_volumes ?? []).join("、") || t("shared.noneList"),
                })}
              </p>
            ) : null}
          </div>
        )}
      </Panel>

      {plan ? (
        <>
          {/* ② 服务与镜像 */}
          <Panel className="px-5 py-4">
            <h3 className="text-base font-bold text-ink">{t("container.servicesTitle")}</h3>
            <ul className="mt-2 space-y-2 text-sm">
              {plan.services.map((row) => (
                <li key={row.project} className="border-b border-edge pb-2 last:border-b-0 last:pb-0">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="font-mono text-xs text-ink">{row.project}</span>
                    <span className="text-xs text-ink-muted">{row.version || t("shared.versionUnrecorded")}</span>
                    <Badge tone="neutral">{messageText(row.reason)}</Badge>
                    {row.architecture ? <Badge tone="info">{row.architecture}</Badge> : null}
                    {row.base_webui ? <Badge tone="accent">{t("container.baseWebui")}</Badge> : null}
                    {row.blocked ? <Badge tone="warn">{t("container.blocked")}</Badge> : <Badge tone="ok">{t("container.imageReady")}</Badge>}
                  </div>
                  <div className="mt-1 text-xs text-ink-muted">
                    {row.image ? (
                      <>
                        {t("container.imageLabel")} <span className="font-mono">{row.image}</span>
                        {row.digest ? <span className="font-mono"> · {t("container.imageDigest", { digest: row.digest })}</span> : null}
                      </>
                    ) : (
                      row.block_reason ? messageText(row.block_reason) : t("container.imagePending")
                    )}
                    {row.hosting_destination ? <span className="ml-2">{t("container.hostingDest")} <span className="font-mono">{row.hosting_destination}</span></span> : null}
                  </div>
                </li>
              ))}
            </ul>
          </Panel>

          {/* ③ 网络与存储 */}
          <Panel className="px-5 py-4">
            <h3 className="text-base font-bold text-ink">{t("container.netTitle")}</h3>
            {plan.listeners.length === 0 ? (
              <p className="mt-2 text-sm text-ink-muted">{t("container.noListeners")}</p>
            ) : (
              <table className="mt-2 w-full text-xs">
                <thead>
                  <tr className="text-left text-ink-faint">
                    <th className="py-1 font-semibold">{t("container.thService")}</th>
                    <th className="py-1 font-semibold">{t("container.thContainerListen")}</th>
                    <th className="py-1 font-semibold">{t("container.thHostBind")}</th>
                    <th className="py-1 font-semibold">{t("container.thPublishedPort")}</th>
                    <th className="py-1 font-semibold">{t("container.thInternalAddress")}</th>
                  </tr>
                </thead>
                <tbody>
                  {plan.listeners.map((l) => (
                    <tr key={`${l.project}/${l.name}`} className="border-t border-edge">
                      <td className="py-1 font-mono text-ink">{l.project}:{l.name}</td>
                      <td className="py-1 tabular-nums">{l.container_port || "—"}</td>
                      <td className="py-1 font-mono">{l.host_bind}</td>
                      <td className="py-1 tabular-nums">{l.published_port || "—"}</td>
                      <td className="py-1 font-mono text-ink-muted">{l.internal_address}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
            <div className="mt-3">
              <div className="text-xs font-semibold uppercase tracking-wide text-ink-faint">{t("container.mountsTitle")}</div>
              {plan.mounts.length === 0 ? (
                <p className="mt-1 text-sm text-ink-muted">{t("container.noMounts")}</p>
              ) : (
                <ul className="mt-1 space-y-1 text-xs">
                  {plan.mounts.map((m, index) => (
                    <li key={`${m.project}-${m.container_path}-${index}`} className="flex flex-wrap items-center gap-2">
                      <span className="font-mono text-ink">{m.project}</span>
                      <span className="font-mono text-ink-muted">{m.container_path}</span>
                      <span className="text-ink-faint">←</span>
                      <span className="font-mono text-ink-muted">{m.named_volume || m.host_path || t("container.unresolvedMount")}</span>
                      {m.existing ? <Badge tone="ok">{t("container.reuseExisting")}</Badge> : <Badge tone="neutral">{t("container.createFresh")}</Badge>}
                    </li>
                  ))}
                </ul>
              )}
            </div>
          </Panel>

          {/* ④ 确认容器编排 */}
          <Panel className="px-5 py-4">
            <div className="flex flex-wrap items-center gap-2">
              <h3 className="text-base font-bold text-ink">{t("container.confirmTitle")}</h3>
              <Badge tone="neutral">{t("container.revisionBadge", { revision: plan.revision.slice(0, 14) })}</Badge>
            </div>
            <p className="mt-1 text-xs text-ink-faint">{t("container.previewNote")}</p>
            {plan.external.length > 0 ? (
              <ul className="mt-2 space-y-1 text-xs">
                {plan.external.map((e) => (
                  <li key={e.project} className="flex flex-wrap items-center gap-2">
                    <Badge tone="info">{t("container.externalDep")}</Badge>
                    <span className="font-mono text-ink">{e.project}</span>
                    <span className="text-ink-muted">{e.requirement || t("container.externalReqDefault")}</span>
                  </li>
                ))}
              </ul>
            ) : null}
            {plan.blockers.length > 0 ? (
              <ul className="mt-2 space-y-1 text-xs text-warn">
                {plan.blockers.map((b, index) => (
                  <li key={`${b.code ?? "blocker"}-${index}`}>{t("container.blockerLine", { item: messageText(b) })}</li>
                ))}
              </ul>
            ) : (
              <p className="mt-2 text-xs text-ink-muted">{t("container.noBlockers")}</p>
            )}
            <div className="mt-3 flex flex-wrap items-center gap-2">
              {plan.apply_enabled && onApply ? (
                confirming ? (
                  <div className="flex flex-wrap items-center gap-2 rounded-md border border-edge bg-surface-2 px-3 py-2">
                    <span className="text-xs text-ink">{t("container.applyConfirmBody")}</span>
                    <Button
                      variant="primary"
                      size="sm"
                      disabled={applying}
                      onClick={() => {
                        setConfirming(false);
                        onApply();
                      }}
                    >
                      {applying ? <Spinner size={14} aria-hidden /> : null}
                      {applying ? t("container.applying") : t("container.applyConfirmOk")}
                    </Button>
                    <Button variant="outline" size="sm" disabled={applying} onClick={() => setConfirming(false)}>
                      {t("container.applyConfirmCancel")}
                    </Button>
                  </div>
                ) : (
                  <Button variant="primary" disabled={applying} onClick={() => setConfirming(true)}>
                    {t("container.applyButton")}
                  </Button>
                )
              ) : (
                <Button variant="outline" disabled>
                  {t("container.applyButtonPending")}
                </Button>
              )}
              {plan.apply_note ? <span className="text-xs text-ink-faint">{messageText(plan.apply_note)}</span> : null}
            </div>
            {applyError ? (
              <Banner tone="danger">
                <span>{applyError}</span>
              </Banner>
            ) : null}
            {applyRun ? (
              <div className="mt-2 space-y-2 rounded-md border border-edge bg-surface-2 px-3 py-2">
                <div className="flex flex-wrap items-center gap-2 text-xs">
                  <Badge tone={applyRun.state === "done" ? "ok" : applyRun.state === "failed" ? "danger" : "info"}>
                    {t(`container.applyState.${applyRun.state}`, { defaultValue: applyRun.state })}
                  </Badge>
                  <span className="text-ink-faint">{t("container.applyRunId", { id: applyRun.id })}</span>
                  <span className="text-ink-faint">{t("container.applyWholeStack")}</span>
                </div>
                {(applyRun.note_messages ?? []).length > 0 ? (
                  <ul className="space-y-1 text-xs text-ink-muted">
                    {(applyRun.note_messages ?? []).map((note, index) => (
                      <li key={`${note.code ?? "note"}-${index}`}>{messageText(note)}</li>
                    ))}
                  </ul>
                ) : null}
                {Object.keys(applyRun.results ?? {}).length > 0 ? (
                  <ul className="space-y-1 text-xs">
                    {Object.entries(applyRun.results ?? {}).map(([key, result]) => (
                      <li key={key} className="flex flex-wrap items-center gap-2">
                        <Badge tone={outcomeTone(result.outcome)}>
                          {t(`container.outcome.${result.outcome}`, { defaultValue: result.outcome })}
                        </Badge>
                        <span className="font-mono text-ink">{result.project || key}</span>
                        {result.detail_code || result.detail ? (
                          <span className="text-ink-muted">
                            {messageText({ code: result.detail_code, params: result.detail_params, text: result.detail })}
                          </span>
                        ) : null}
                      </li>
                    ))}
                  </ul>
                ) : null}
              </div>
            ) : null}
          </Panel>

          {/* ⑤ 运行与交付 */}
          <Panel className="px-5 py-4">
            <h3 className="text-base font-bold text-ink">{t("container.runTitle")}</h3>
            <p className="mt-1 text-sm text-ink-muted">
              {plan.run_steps_note ? messageText(plan.run_steps_note) : t("container.runStepsDefault")}
            </p>
          </Panel>
        </>
      ) : null}
    </div>
  );
}
