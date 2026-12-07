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
//     打开预览不做任何 pull 或 start；
//   - 运行与交付：逐项检查点走执行账本（LedgerView），失败的 pull 重试
//     复用已验证镜像并保留既有卷。
//
// 本组件是纯展示：探针与计划由调用方经 api.postContainerEnvironment /
// api.postContainerPlan 取得后传入。

import { Badge, Banner, Button, Panel } from "@ha/ui";
import { RotateCcw } from "lucide-react";
import type { ContainerEnvironment, ContainerPlan } from "../api";

export type ContainerPlanViewProps = {
  plan: ContainerPlan | null;
  /** 计划尚未成形时的独立环境探针结果（① 屏仍可展示）。 */
  environment?: ContainerEnvironment | null;
  busy?: boolean;
  error?: string | null;
  /** 重新检测：重跑容器环境探针。 */
  onRecheck?: () => void;
};

export function ContainerPlanView({ plan, environment = null, busy = false, error = null, onRecheck }: ContainerPlanViewProps) {
  const env = plan?.environment ?? environment;
  return (
    <div className="space-y-4">
      {/* ① 容器环境 */}
      <Panel className="px-5 py-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h3 className="text-base font-bold text-ink">容器环境</h3>
          {onRecheck ? (
            <Button variant="outline" size="sm" disabled={busy} onClick={onRecheck}>
              <RotateCcw size={14} aria-hidden />
              {busy ? "检测中…" : "重新检测"}
            </Button>
          ) : null}
        </div>
        {error ? (
          <Banner tone="warn">
            <span>容器环境读取失败：{error}</span>
          </Banner>
        ) : null}
        {!env ? (
          <p className="mt-2 text-sm text-ink-muted">尚未探测目标主机上的 Docker / Compose 运行时。</p>
        ) : (
          <div className="mt-2 space-y-2 text-sm">
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-ink-muted">目标主机</span>
              <span className="font-mono text-xs text-ink">{env.host}</span>
              {env.docker_ok ? <Badge tone="ok">Docker 已连通</Badge> : <Badge tone="warn">Docker 不可达</Badge>}
              {env.compose_ok ? <Badge tone="ok">Compose 可用</Badge> : <Badge tone="warn">Compose 不可用</Badge>}
            </div>
            {!env.docker_ok && env.docker_detail ? <p className="text-xs text-warn">失败的前置条件：{env.docker_detail}（草稿保持不变，修复后重新检测）</p> : null}
            {env.docker_ok && !env.compose_ok && env.compose_detail ? <p className="text-xs text-warn">{env.compose_detail}</p> : null}
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-ink-muted">项目名</span>
              <span className="font-mono text-xs text-ink">{env.project_name}</span>
              {!env.project_name_valid ? <Badge tone="danger">命名不合规（仅 a-z0-9_-，小写字母数字开头）</Badge> : null}
              {env.collides ? <Badge tone="warn">项目名已存在</Badge> : <Badge tone="neutral">全新项目</Badge>}
            </div>
            {env.collides ? (
              <p className="text-xs text-ink-muted">
                既有容器：{(env.existing_containers ?? []).join("、") || "无"}；既有卷：{(env.existing_volumes ?? []).join("、") || "无"}。
                换一个名字，或走导入流程。
              </p>
            ) : null}
          </div>
        )}
      </Panel>

      {plan ? (
        <>
          {/* ② 服务与镜像 */}
          <Panel className="px-5 py-4">
            <h3 className="text-base font-bold text-ink">服务与镜像</h3>
            <ul className="mt-2 space-y-2 text-sm">
              {plan.services.map((row) => (
                <li key={row.project} className="border-b border-edge pb-2 last:border-b-0 last:pb-0">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="font-mono text-xs text-ink">{row.project}</span>
                    <span className="text-xs text-ink-muted">{row.version || "版本未记录"}</span>
                    <Badge tone="neutral">{row.reason}</Badge>
                    {row.architecture ? <Badge tone="info">{row.architecture}</Badge> : null}
                    {row.base_webui ? <Badge tone="accent">基础静态 WebUI</Badge> : null}
                    {row.blocked ? <Badge tone="warn">阻断</Badge> : <Badge tone="ok">镜像就绪</Badge>}
                  </div>
                  <div className="mt-1 text-xs text-ink-muted">
                    {row.image ? (
                      <>镜像 <span className="font-mono">{row.image}</span>{row.digest ? ` · 摘要 ${row.digest}` : ""}</>
                    ) : (
                      row.block_reason ?? "镜像引用待父级发布元数据"
                    )}
                    {row.hosting_destination ? <span className="ml-2">托管去处 <span className="font-mono">{row.hosting_destination}</span></span> : null}
                  </div>
                </li>
              ))}
            </ul>
          </Panel>

          {/* ③ 网络与存储 */}
          <Panel className="px-5 py-4">
            <h3 className="text-base font-bold text-ink">网络与存储</h3>
            {plan.listeners.length === 0 ? (
              <p className="mt-2 text-sm text-ink-muted">被选服务没有声明命名监听器。</p>
            ) : (
              <table className="mt-2 w-full text-xs">
                <thead>
                  <tr className="text-left text-ink-faint">
                    <th className="py-1 font-semibold">服务</th>
                    <th className="py-1 font-semibold">容器监听</th>
                    <th className="py-1 font-semibold">主机绑定</th>
                    <th className="py-1 font-semibold">发布端口</th>
                    <th className="py-1 font-semibold">内部地址（同伴访问）</th>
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
              <div className="text-xs font-semibold uppercase tracking-wide text-ink-faint">持久挂载</div>
              {plan.mounts.length === 0 ? (
                <p className="mt-1 text-sm text-ink-muted">没有声明持久目录。</p>
              ) : (
                <ul className="mt-1 space-y-1 text-xs">
                  {plan.mounts.map((m, index) => (
                    <li key={`${m.project}-${m.container_path}-${index}`} className="flex flex-wrap items-center gap-2">
                      <span className="font-mono text-ink">{m.project}</span>
                      <span className="font-mono text-ink-muted">{m.container_path}</span>
                      <span className="text-ink-faint">←</span>
                      <span className="font-mono text-ink-muted">{m.named_volume || m.host_path || "（未解析）"}</span>
                      {m.existing ? <Badge tone="ok">复用既有</Badge> : <Badge tone="neutral">新建</Badge>}
                    </li>
                  ))}
                </ul>
              )}
            </div>
          </Panel>

          {/* ④ 确认容器编排 */}
          <Panel className="px-5 py-4">
            <div className="flex flex-wrap items-center gap-2">
              <h3 className="text-base font-bold text-ink">确认容器编排</h3>
              <Badge tone="neutral">修订 {plan.revision.slice(0, 14)}…</Badge>
            </div>
            <p className="mt-1 text-xs text-ink-faint">打开预览不做任何 pull 或 start；应用只会启动审阅过的集合及其必需依赖。</p>
            {plan.external.length > 0 ? (
              <ul className="mt-2 space-y-1 text-xs">
                {plan.external.map((e) => (
                  <li key={e.project} className="flex flex-wrap items-center gap-2">
                    <Badge tone="info">外部依赖</Badge>
                    <span className="font-mono text-ink">{e.project}</span>
                    <span className="text-ink-muted">{e.requirement || "需要可访问的连接信息"}</span>
                  </li>
                ))}
              </ul>
            ) : null}
            {plan.blockers.length > 0 ? (
              <ul className="mt-2 space-y-1 text-xs text-warn">
                {plan.blockers.map((b, index) => (
                  <li key={`${b}-${index}`}>阻断：{b}</li>
                ))}
              </ul>
            ) : (
              <p className="mt-2 text-xs text-ink-muted">没有未解决的阻断项。</p>
            )}
            <div className="mt-3 flex flex-wrap items-center gap-2">
              <Button variant="outline" disabled>
                {plan.apply_enabled ? "应用编排" : "应用编排（待上游就绪）"}
              </Button>
              {plan.apply_note ? <span className="text-xs text-ink-faint">{plan.apply_note}</span> : null}
            </div>
          </Panel>

          {/* ⑤ 运行与交付 */}
          <Panel className="px-5 py-4">
            <h3 className="text-base font-bold text-ink">运行与交付</h3>
            <p className="mt-1 text-sm text-ink-muted">
              {plan.run_steps_note ??
                "pull / create / start / health / SDK 发布 / 首页交接的逐项检查点走执行账本；失败的 pull 重试复用已验证镜像并保留既有卷。"}
            </p>
          </Panel>
        </>
      ) : null}
    </div>
  );
}
