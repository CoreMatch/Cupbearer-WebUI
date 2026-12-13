import { useCallback, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router-dom";
import { Badge, Banner, Button, Field, Input, Spinner } from "@ha/ui";
import {
  ApiError,
  applyDelivery,
  approveDelivery,
  getDelivery,
  listDeliveries,
  messageText,
  type DeployDeliveryDetail,
  type DeployDeliverySummary,
  type DeployExecutionRecord,
} from "./api";

// 交付连贯流（契约 1.2.0 `/api/orchestration/deliveries*`）：
// 总览 → 计划预览 → 批准（绑定操作员看到的 plan_digest）→ 应用 → 执行记录。
// 批准/应用都是上游写操作，全部经本进程代理，浏览器不接触部署凭据。

function formatTime(value?: string) {
  if (!value) return "—";
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
}

function stateTone(state: string) {
  if (state === "applied" || state === "approved") return "ok" as const;
  if (state === "failed" || state === "blocked") return "danger" as const;
  return "warn" as const;
}

export default function DeliveriesView() {
  const { t } = useTranslation("delivery");
  const [rows, setRows] = useState<DeployDeliverySummary[]>([]);
  const [stateFilter, setStateFilter] = useState("");
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [reload, setReload] = useState(0);
  const [detail, setDetail] = useState<DeployDeliveryDetail>();
  const [detailLoading, setDetailLoading] = useState(false);
  const [execution, setExecution] = useState<DeployExecutionRecord>();
  const [comment, setComment] = useState("");
  const [busy, setBusy] = useState(false);
  const [actionError, setActionError] = useState("");

  useEffect(() => {
    const controller = new AbortController();
    const query = new URLSearchParams();
    if (stateFilter) query.set("state", stateFilter);
    setLoading(true);
    setError("");
    listDeliveries(query, controller.signal)
      .then((page) => { if (!controller.signal.aborted) setRows(page.deliveries); })
      .catch((cause: Error) => { if (!controller.signal.aborted) setError(cause.message); })
      .finally(() => { if (!controller.signal.aborted) setLoading(false); });
    return () => controller.abort();
  }, [stateFilter, reload]);

  const open = useCallback(async (id: string) => {
    setDetailLoading(true);
    setActionError("");
    setExecution(undefined);
    try {
      setDetail(await getDelivery(id));
    } catch (cause) {
      setActionError(cause instanceof Error ? cause.message : String(cause));
    } finally {
      setDetailLoading(false);
    }
  }, []);

  async function approve() {
    if (!detail) return;
    setBusy(true);
    setActionError("");
    try {
      // plan_digest 必须来自刚渲染的这份计划；上游发现计划已变会 409。
      await approveDelivery(detail.delivery_id, {
        plan_digest: String((detail.plan as { digest?: string } | undefined)?.digest ?? detail.approval?.plan_digest ?? ""),
        comment: comment.trim() || undefined,
      });
      setComment("");
      await open(detail.delivery_id);
      setReload((value) => value + 1);
    } catch (cause) {
      setActionError(cause instanceof ApiError ? `${cause.message}（${cause.failure.code ?? "upstream_rejected"}）` : errorText(cause));
      await open(detail.delivery_id);
    } finally {
      setBusy(false);
    }
  }

  async function apply() {
    if (!detail) return;
    setBusy(true);
    setActionError("");
    try {
      const result = await applyDelivery(detail.delivery_id);
      setExecution(result.execution);
      await open(detail.delivery_id);
      setReload((value) => value + 1);
    } catch (cause) {
      setActionError(cause instanceof ApiError ? `${cause.message}（${cause.failure.code ?? "upstream_rejected"}）` : errorText(cause));
    } finally {
      setBusy(false);
    }
  }

  function errorText(cause: unknown) {
    return cause instanceof Error ? cause.message : String(cause);
  }

  const planDigest = String((detail?.plan as { digest?: string } | undefined)?.digest ?? "");

  return (
    <section className="space-y-4 rounded-lg border border-edge bg-panel p-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-xl font-bold text-ink">{t("deliveries.title")}</h2>
          <p className="text-sm text-ink-muted">{t("deliveries.intro")}</p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Input className="w-40" value={stateFilter} placeholder={t("deliveries.stateHint")}
            onChange={(event) => setStateFilter(event.target.value.trim())} />
          <Button size="sm" variant="outline" onClick={() => setReload((value) => value + 1)} disabled={loading}>{t("refresh")}</Button>
        </div>
      </div>
      {error ? <Banner tone="danger">{error}</Banner> : null}
      {loading ? <Spinner /> : !rows.length ? (
        <p className="text-sm text-ink-muted">{t("deliveries.empty")}</p>
      ) : (
        <ul className="space-y-2">
          {rows.map((row) => (
            <li key={row.delivery_id} className="flex flex-wrap items-center justify-between gap-3 rounded border border-edge p-3">
              <div className="flex flex-wrap items-center gap-3">
                <button type="button" className="font-mono text-sm text-ink underline-offset-2 hover:underline" onClick={() => void open(row.delivery_id)}>
                  {row.delivery_id}
                </button>
                <Badge tone={stateTone(row.state)}>{t(`states.${row.state}`, { defaultValue: row.state })}</Badge>
                <span className="text-sm text-ink-muted">{row.environment ?? "—"} · #{row.seq ?? "—"} · {formatTime(row.discovered_at ?? row.issued_at)}</span>
                {row.policy_decision ? <span className="text-sm text-ink-muted">{t("deliveries.policy")}: {row.policy_decision}{row.matched_rule ? ` (${row.matched_rule})` : ""}</span> : null}
              </div>
              {row.pending_reason ? <span className="text-sm text-warn">{messageText({ code: row.pending_reason_code, text: row.pending_reason })}</span> : null}
            </li>
          ))}
        </ul>
      )}

      {detailLoading ? <Spinner /> : detail ? (
        <div className="space-y-4 border-t border-edge pt-4">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <h3 className="font-semibold text-ink">
              {t("deliveries.detailTitle")} · <span className="font-mono text-sm">{detail.delivery_id}</span>
            </h3>
            <Button size="sm" variant="ghost" onClick={() => setDetail(undefined)}>{t("deliveries.close")}</Button>
          </div>
          <div className="text-sm text-ink-muted">
            {t("deliveries.state")}: <Badge tone={stateTone(detail.state)}>{t(`states.${detail.state}`, { defaultValue: detail.state })}</Badge>
            {detail.services?.length ? <span className="ml-3">{t("deliveries.services")}: {detail.services.join(", ")}</span> : null}
          </div>
          {detail.artifacts?.length ? (
            <ul className="space-y-1 text-sm">
              {detail.artifacts.map((artifact, index) => (
                <li key={index} className="break-all font-mono text-xs">
                  {[artifact.project, artifact.channel, artifact.version, artifact.digest].filter(Boolean).join(" · ")}
                </li>
              ))}
            </ul>
          ) : null}
          <p className="break-all font-mono text-xs text-ink-muted">{t("deliveries.planDigest")}: {planDigest || "—"}</p>
          {detail.approval?.approved ? (
            <p className="text-sm">{t("deliveries.approvedBy", { by: detail.approval.approved_by ?? "—", at: formatTime(detail.approval.approved_at) })}</p>
          ) : (
            <div className="space-y-2 rounded border border-edge p-3">
              <Field label={t("deliveries.comment")}>
                <Input value={comment} disabled={busy} placeholder={t("deliveries.commentHint")} onChange={(event) => setComment(event.target.value)} />
              </Field>
              <Button variant="primary" size="sm" disabled={busy || !planDigest} onClick={() => void approve()}>{t("deliveries.approve")}</Button>
              {!planDigest ? <p className="text-sm text-ink-muted">{t("deliveries.noPlan")}</p> : null}
            </div>
          )}
          {detail.approval?.approved ? (
            <Button variant="primary" size="sm" disabled={busy || detail.state === "applied"} onClick={() => void apply()}>{t("deliveries.apply")}</Button>
          ) : null}
          {actionError ? <Banner tone="danger">{actionError}</Banner> : null}
          {execution ? (
            <div className="space-y-2 rounded border border-edge bg-base p-3 text-sm">
              <h4 className="font-semibold text-ink">{t("deliveries.executionTitle")} · <span className="font-mono text-xs">{execution.id}</span></h4>
              <p>{t("deliveries.executionState")}: <Badge tone={stateTone(execution.state)}>{execution.state}</Badge> · {formatTime(execution.started_at)}</p>
              {execution.steps?.length ? (
                <ul className="list-disc pl-5 text-xs">
                  {execution.steps.map((step, index) => <li key={index}>{step.name ?? step.state ?? `#${index}`}{step.detail ? ` — ${step.detail}` : ""}</li>)}
                </ul>
              ) : null}
              {execution.snapshot_ids?.length ? (
                <p className="text-xs">
                  {t("deliveries.snapshots")}:{" "}
                  {execution.snapshot_ids.map((id) => (
                    <span key={id} className="mr-2">
                      <Link to={`/orchestration/snapshots?snapshot=${encodeURIComponent(id)}`} className="font-mono underline-offset-2 hover:underline">
                        {id}
                      </Link>
                    </span>
                  ))}
                </p>
              ) : null}
            </div>
          ) : null}
          {detail.executions?.length ? (
            <details className="text-sm">
              <summary className="cursor-pointer text-ink-muted">{t("deliveries.pastExecutions", { count: detail.executions.length })}</summary>
              <ul className="mt-2 list-disc pl-5 text-xs">
                {detail.executions.map((item) => (
                  <li key={item.id}>{item.id} · {item.state} · {formatTime(item.started_at)}</li>
                ))}
              </ul>
            </details>
          ) : null}
        </div>
      ) : null}
    </section>
  );
}
