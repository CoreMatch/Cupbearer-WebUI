import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { useSearchParams } from "react-router-dom";
import { Badge, Banner, Button, Dialog, Input, Spinner } from "@ha/ui";
import {
  deleteSnapshot,
  getSnapshot,
  listSnapshots,
  messageText,
  snapshotDownloadUrl,
  type DeploymentSnapshotSummary,
} from "./api";

// 快照台账（契约 1.2.0 `/api/orchestration/snapshots*`）：列表 + 详情 + 下载
// （后端流式转发）+ 删除。可用性、下载/删除是否可用一律读后端标记，
// 前端不自行推断（过期与已删只在文案上区分）。

function formatTime(value?: string) {
  if (!value) return "—";
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
}

function formatBytes(value?: number) {
  if (typeof value !== "number" || !Number.isFinite(value)) return "—";
  if (value < 1024) return `${value} B`;
  const units = ["KiB", "MiB", "GiB", "TiB"];
  let size = value / 1024;
  let index = 0;
  while (size >= 1024 && index < units.length - 1) {
    size /= 1024;
    index += 1;
  }
  return `${size.toFixed(1)} ${units[index]}`;
}

export default function SnapshotsView() {
  const { t } = useTranslation("delivery");
  const [params, setParams] = useSearchParams();
  const projectFilter = params.get("project") ?? "";
  const stateFilter = params.get("state") ?? "";
  const runFilter = params.get("run") ?? "";
  const [rows, setRows] = useState<DeploymentSnapshotSummary[]>([]);
  const [cursor, setCursor] = useState("");
  const [nextCursor, setNextCursor] = useState("");
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [reload, setReload] = useState(0);
  const [detail, setDetail] = useState<DeploymentSnapshotSummary>();
  const [confirm, setConfirm] = useState<DeploymentSnapshotSummary>();
  const [busy, setBusy] = useState(false);
  const [feedback, setFeedback] = useState("");

  useEffect(() => {
    const controller = new AbortController();
    const query = new URLSearchParams();
    if (projectFilter) query.set("project", projectFilter);
    if (stateFilter) query.set("availability", stateFilter);
    if (runFilter) query.set("run", runFilter);
    if (cursor) query.set("cursor", cursor);
    setLoading(true);
    setError("");
    listSnapshots(query, controller.signal)
      .then((page) => {
        if (controller.signal.aborted) return;
        // cursor 为空表示第一页；翻页累积，筛一变就回到第一页。
        setRows((prev) => (cursor ? [...prev, ...page.snapshots] : page.snapshots));
        setNextCursor(page.next_cursor ?? "");
      })
      .catch((cause: Error) => { if (!controller.signal.aborted) setError(cause.message); })
      .finally(() => { if (!controller.signal.aborted) setLoading(false); });
    return () => controller.abort();
  }, [projectFilter, stateFilter, runFilter, cursor, reload]);

  // 从交付执行记录贴过来的 snapshot 参数：定位到该快照后清掉查询串。
  useEffect(() => {
    const target = params.get("snapshot");
    if (!target) return;
    const project = params.get("snapshot_project") ?? rowProject(target) ?? "";
    void (async () => {
      try {
        setDetail(await getSnapshot(project, target));
      } catch (cause) {
        setError(cause instanceof Error ? cause.message : String(cause));
      } finally {
        const next = new URLSearchParams(params);
        next.delete("snapshot");
        next.delete("snapshot_project");
        setParams(next, { replace: true });
      }
    })();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [params]);

  function rowProject(id: string) {
    return rows.find((item) => item.snapshot_id === id)?.project;
  }

  function setParam(key: string, value: string) {
    const next = new URLSearchParams(params);
    if (value) next.set(key, value);
    else next.delete(key);
    setCursor("");
    setParams(next, { replace: true });
  }

  async function remove(target: DeploymentSnapshotSummary) {
    setBusy(true);
    setError("");
    try {
      const result = await deleteSnapshot(target.project, target.snapshot_id);
      setFeedback(t("snapshots.deleted", { id: result.snapshot_id ?? target.snapshot_id, at: formatTime(result.deleted_at) }));
      setConfirm(undefined);
      setDetail(undefined);
      setReload((value) => value + 1);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : String(cause));
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="space-y-4 rounded-lg border border-edge bg-panel p-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-xl font-bold text-ink">{t("snapshots.title")}</h2>
          <p className="text-sm text-ink-muted">{t("snapshots.intro")}</p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Input className="w-36" defaultValue={projectFilter} placeholder={t("snapshots.projectHint")}
            onChange={(event) => setParam("project", event.target.value.trim())} />
          <select className="rounded border border-edge bg-base px-3 py-2 text-sm" value={stateFilter} onChange={(event) => setParam("state", event.target.value)}>
            <option value="">{t("snapshots.anyAvailability")}</option>
            <option value="available">available</option>
            <option value="expired">expired</option>
            <option value="deleted">deleted</option>
            <option value="missing">missing</option>
          </select>
          <Button size="sm" variant="outline" onClick={() => setReload((value) => value + 1)} disabled={loading}>{t("refresh")}</Button>
        </div>
      </div>
      {runFilter ? <Banner tone="info">{t("snapshots.filteredByRun", { run: runFilter })} <button type="button" className="underline" onClick={() => setParam("run", "")}>{t("snapshots.clearRun")}</button></Banner> : null}
      {error ? <Banner tone="danger">{error}</Banner> : null}
      {feedback ? <div role="status" className="text-sm text-ink-muted">{feedback}</div> : null}
      {loading ? <Spinner /> : !rows.length ? <p className="text-sm text-ink-muted">{t("snapshots.empty")}</p> : (
        <ul className="space-y-2">
          {rows.map((row) => (
            <li key={row.snapshot_id} className="space-y-2 rounded border border-edge p-3">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div className="flex flex-wrap items-center gap-3">
                  <button type="button" className="font-mono text-sm text-ink underline-offset-2 hover:underline"
                    onClick={() => void getSnapshot(row.project, row.snapshot_id).then(setDetail).catch((cause: Error) => setError(cause.message))}>
                    {row.snapshot_id}
                  </button>
                  <span className="text-sm">{row.project}</span>
                  <Badge tone={row.availability === "available" ? "ok" : "neutral"}>{row.availability}</Badge>
                  <span className="text-sm text-ink-muted">{formatTime(row.created_at)} · {formatBytes(row.physical_usage ?? row.logical_size)}</span>
                </div>
                <div className="flex flex-wrap gap-2">
                  {row.download_available ? (
                    <a href={snapshotDownloadUrl(row.project, row.snapshot_id)}
                      className="inline-flex items-center rounded-md border border-edge px-3 py-1 text-sm hover:bg-base">
                      {t("snapshots.download")}
                    </a>
                  ) : null}
                  {row.delete_available ? (
                    <Button size="sm" variant="outline" disabled={busy} onClick={() => setConfirm(row)}>{t("snapshots.delete")}</Button>
                  ) : row.action_blocked_reason ? <span className="text-xs text-warn">{messageText({ code: row.action_blocked_reason_code, text: row.action_blocked_reason })}</span> : null}
                </div>
              </div>
              {row.unavailable_reason ? <p className="text-sm text-ink-muted">{messageText({ code: row.unavailable_reason_code, text: row.unavailable_reason })}</p> : null}
            </li>
          ))}
        </ul>
      )}
      {!loading && nextCursor ? <Button size="sm" variant="ghost" onClick={() => setCursor(nextCursor)}>{t("snapshots.more")}</Button> : null}
      {detail ? (
        <div className="space-y-2 border-t border-edge pt-4 text-sm">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <h3 className="font-semibold text-ink">{t("snapshots.detailTitle")} · <span className="font-mono text-xs">{detail.snapshot_id}</span></h3>
            <Button size="sm" variant="ghost" onClick={() => setDetail(undefined)}>{t("snapshots.close")}</Button>
          </div>
          <p>{t("snapshots.project")}: {detail.project} · {t("snapshots.target")}: {detail.target ?? "—"} · {t("snapshots.sourceRun")}: {detail.source_run ?? "—"}</p>
          <p>{t("snapshots.baseline")}: {detail.baseline_version ?? "—"} · <span className="font-mono text-xs">{detail.baseline_digest ?? "—"}</span></p>
          <p>{t("snapshots.size")}: {formatBytes(detail.logical_size)} / {formatBytes(detail.physical_usage)} · {t("snapshots.expiresAt")}: {formatTime(detail.expires_at)}</p>
          {detail.protected_paths?.length ? (
            <ul className="list-disc pl-5 font-mono text-xs">{detail.protected_paths.map((path) => <li key={path}>{path}</li>)}</ul>
          ) : null}
        </div>
      ) : null}
      <Dialog open={Boolean(confirm)} onClose={() => { if (!busy) setConfirm(undefined); }} title={t("snapshots.deleteTitle")}
        footer={<>
          <Button variant="ghost" onClick={() => setConfirm(undefined)} disabled={busy}>{t("common:cancel")}</Button>
          {confirm ? <Button variant="primary" disabled={busy} onClick={() => void remove(confirm)}>{t("snapshots.delete")}</Button> : null}
        </>}>
        {confirm ? <p>{t("snapshots.deleteConfirm", { id: confirm.snapshot_id, project: confirm.project })}</p> : null}
      </Dialog>
    </section>
  );
}
