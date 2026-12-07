// 审查面板：应用之前，把「会变成什么样」一次讲清。
//
// 规格 knowledge/0009-armorial-first-run.md §One settings form：
//   预览呈现生效值与其来源、将要变更的文件、受影响的消费方以及需要
//   reload / 重启的组件；非密字段给出旧值与新值；密字段的变更只呈现
//   一次轮换与受影响的身份。
//
// 本组件是纯展示：不发请求、不读本地存储、不触发任何副作用。

import { useMemo } from "react";
import { Badge, Banner, Inset, Panel } from "@ha/ui";
import { FieldSourceBadge } from "./FieldSourceBadge";
import { ServiceSelectionList } from "./ServiceSelectionList";
import type { PlanFileChange, PreviewPlan } from "../api";

export type PreviewPanelProps = {
  /** 预览结果（含预览修订号）。 */
  plan: PreviewPlan;
};

/** 凭据字段在预览里的固定掩码——预览期永不出现明文。 */
const SECRET_MASK = "••••••••";

export function PreviewPanel({ plan }: PreviewPanelProps) {
  const fields = plan.fields ?? [];
  const changes = plan.changes ?? [];
  const consumers = plan.consumers ?? [];
  const reloads = plan.reloads ?? [];
  const blockers = plan.blockers ?? [];

  // 按文件分组：一个配置文件下的多处改动放在一起看。
  const changesByPath = useMemo(() => {
    const map = new Map<string, PlanFileChange[]>();
    for (const change of changes) {
      const bucket = map.get(change.path);
      if (bucket) {
        bucket.push(change);
      } else {
        map.set(change.path, [change]);
      }
    }
    return [...map.entries()];
  }, [changes]);

  // 轮换字段（密字段变更时用来打「轮换」标记）。
  const rotatingFields = useMemo(
    () => changes.filter((change) => change.rotation).map((change) => change.field),
    [changes],
  );

  function isRotating(path: string): boolean {
    return rotatingFields.some(
      (candidate) => candidate === path || candidate.endsWith(`.${path}`) || path.endsWith(`.${candidate}`),
    );
  }

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-sm text-ink-muted">
          预览修订号 <span className="font-mono text-ink">{plan.revision || "（未提供）"}</span>
          ；源配置或输入变化后该修订号失效，应用前会重新校验。
        </p>
      </div>

      {/* ① 逐字段生效值与来源 */}
      <Panel className="px-5 py-5">
        <h3 className="text-base font-bold text-ink">① 生效值与来源</h3>
        {fields.length === 0 ? (
          <p className="mt-3 text-sm text-ink-muted">没有字段级解析结果。</p>
        ) : (
          <div className="mt-3 space-y-2">
            {fields.map((field) => (
              <div
                key={field.path}
                className="flex flex-wrap items-start justify-between gap-3 rounded-md border border-edge bg-base px-3 py-2"
              >
                <div className="min-w-0">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="text-sm font-semibold text-ink">{field.label}</span>
                    <span className="break-all font-mono text-xs text-ink-faint">{field.path}</span>
                  </div>
                  <div className="mt-1 break-all font-mono text-sm text-ink">
                    {field.secret ? SECRET_MASK : field.value || "（未设置）"}
                  </div>
                  {!field.secret && field.old_value !== undefined ? (
                    <div className="mt-1 break-all font-mono text-xs text-ink-faint">
                      变更前：{field.old_value || "（空）"}
                    </div>
                  ) : null}
                </div>
                <div className="flex flex-wrap items-center gap-2">
                  {field.secret ? <Badge tone="gold">密</Badge> : null}
                  {field.secret && isRotating(field.path) ? <Badge tone="warn">轮换</Badge> : null}
                  <FieldSourceBadge source={field.source} origin={field.origin} />
                </div>
              </div>
            ))}
          </div>
        )}
      </Panel>

      {/* ② 将要写入的文件变更 */}
      <Panel className="px-5 py-5">
        <h3 className="text-base font-bold text-ink">② 将要写入的文件变更</h3>
        {changesByPath.length === 0 ? (
          <p className="mt-3 text-sm text-ink-muted">
            没有文件变更：这是一次零变更计划，只会写入 Cupbearer 自己的清单，不动运行中的进程。
          </p>
        ) : (
          <div className="mt-3 space-y-3">
            {changesByPath.map(([path, fileChanges]) => (
              <Inset key={path} className="px-4 py-3">
                <div className="break-all font-mono text-sm text-ink">{path}</div>
                <div className="mt-2 space-y-2">
                  {fileChanges.map((change, index) => (
                    <div key={`${change.field}-${index}`} className="flex flex-wrap items-center gap-2 text-sm">
                      <span className="break-all font-mono text-ink-muted">{change.field}</span>
                      {change.secret ? (
                        <>
                          <Badge tone="gold">{change.rotation ? "凭据轮换" : "凭据变更"}</Badge>
                          {change.affected_clients && change.affected_clients.length > 0 ? (
                            <span className="text-ink-muted">
                              受影响身份：{change.affected_clients.join("、")}
                            </span>
                          ) : (
                            <span className="text-ink-faint">未列出受影响身份</span>
                          )}
                        </>
                      ) : (
                        <>
                          <span className="break-all font-mono text-ink-faint line-through">
                            {change.old_value ?? "（空）"}
                          </span>
                          <span className="text-ink-faint">→</span>
                          <span className="break-all font-mono text-ink">{change.new_value ?? "（空）"}</span>
                        </>
                      )}
                    </div>
                  ))}
                </div>
              </Inset>
            ))}
          </div>
        )}
      </Panel>

      {/* ③ 受影响消费方与需要 reload / 重启的组件 */}
      <Panel className="px-5 py-5">
        <h3 className="text-base font-bold text-ink">③ 受影响消费方与重载</h3>
        <div className="mt-3 grid gap-4 md:grid-cols-2">
          <div>
            <div className="text-sm font-semibold uppercase tracking-wide text-ink-faint">受影响消费方</div>
            {consumers.length === 0 ? (
              <p className="mt-1 text-sm text-ink-muted">无。</p>
            ) : (
              <ul className="mt-1 space-y-1">
                {consumers.map((consumer) => (
                  <li key={consumer} className="break-all font-mono text-sm text-ink">
                    {consumer}
                  </li>
                ))}
              </ul>
            )}
          </div>
          <div>
            <div className="text-sm font-semibold uppercase tracking-wide text-ink-faint">
              需要 reload / 重启的组件
            </div>
            {reloads.length === 0 ? (
              <p className="mt-1 text-sm text-ink-muted">无。</p>
            ) : (
              <ul className="mt-1 space-y-1">
                {reloads.map((reload) => (
                  <li key={reload} className="break-all font-mono text-sm text-ink">
                    {reload}
                  </li>
                ))}
              </ul>
            )}
          </div>
        </div>
      </Panel>

      {/* ④ 阻断项 */}
      {blockers.length > 0 ? (
        <div className="rounded-lg border border-danger/40 bg-danger/10 px-5 py-5">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <h3 className="text-base font-bold text-danger">④ 阻断项（{blockers.length}）</h3>
            <Badge tone="danger">本次预览不可应用</Badge>
          </div>
          <ul className="mt-3 space-y-2">
            {blockers.map((blocker, index) => (
              <li key={`${blocker}-${index}`} className="break-words text-sm text-danger">
                {blocker}
              </li>
            ))}
          </ul>
        </div>
      ) : (
        <Banner tone="ok">④ 阻断项：无阻断项，可以进入应用。</Banner>
      )}

      {/* 附：本次生效的服务集合快照（计划里带 selections 时展示） */}
      {plan.selections && plan.selections.length > 0 ? (
        <section className="space-y-3">
          <h3 className="text-base font-bold text-ink">本次生效的服务集合</h3>
          <ServiceSelectionList selections={plan.selections} />
        </section>
      ) : null}
    </div>
  );
}

export default PreviewPanel;
