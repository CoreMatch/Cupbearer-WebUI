import { useCallback, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { useSearchParams } from "react-router-dom";
import { Badge, Banner, Button, Dialog, Field, Input, Spinner, Table, Td, Th } from "@ha/ui";
import {
  ApiError,
  applyMirrorPolicy,
  getMirrorNodeDetail,
  getMirrorPolicy,
  listMirrorNodes,
  listMirrorSyncRuns,
  messageText,
  mirrorOverview,
  previewMirrorPolicy,
  registerMirrorNode,
  revokeMirrorNode,
  triggerMirrorSync,
  type MirrorNodeDetail,
  type MirrorNodeHandoff,
  type MirrorNodeSummary,
  type MirrorOverview,
  type MirrorPolicyPatch,
  type MirrorPolicyPreview,
  type MirrorPolicyView,
  type MirrorSyncRun,
} from "./api";
import DistributionArtifacts from "./DistributionArtifacts";

// 镜像专区（契约 cupbearer-webui 1.2.0 `/api/mirror/*`）：全部读取都走本进程
// 代理，前端从不直连 Cupbearer 管理端口；原站发布维护复用 DistributionArtifacts，
// 目录浏览与产物清单在同一页（发布维护本来就是按 project/channel 浏览目录）。

type Tab = "overview" | "sync" | "policy" | "nodes" | "artifacts";

const TABS: Tab[] = ["overview", "sync", "policy", "nodes", "artifacts"];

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

function errorCause(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

function errorCode(err: unknown): string {
  return err instanceof ApiError ? String(err.failure.code ?? "") : "";
}

function TabBar({ tab, onChange }: { tab: Tab; onChange: (next: Tab) => void }) {
  const { t } = useTranslation("mirror");
  return (
    <div className="flex flex-wrap gap-2 text-sm" role="tablist">
      {TABS.map((item) => (
        <button
          key={item}
          type="button"
          role="tab"
          aria-selected={tab === item}
          onClick={() => onChange(item)}
          className={`rounded-md border px-3 py-1.5 ${
            tab === item ? "border-edge bg-panel text-ink" : "border-transparent text-ink-muted hover:text-ink"
          }`}
        >
          {t(`tabs.${item}`)}
        </button>
      ))}
    </div>
  );
}

// --- 总览 -------------------------------------------------------------------

function Overview({ overview }: { overview: MirrorOverview }) {
  const { t } = useTranslation("mirror");
  const caps = overview.capabilities ?? {};
  return (
    <div className="space-y-4">
      <dl className="flex flex-wrap gap-x-8 gap-y-3">
        <div>
          <dt className="text-sm text-ink-muted">{t("overview.role")}</dt>
          <dd>{overview.node_role === "origin" ? t("overview.roleOrigin") : t("overview.roleMirror")}</dd>
        </div>
        <div>
          <dt className="text-sm text-ink-muted">{t("overview.managedBy")}</dt>
          <dd>
            {overview.managed_by === "external"
              ? t("overview.managedExternal", { source: overview.config_source || "—" })
              : t("overview.managedInternal")}
          </dd>
        </div>
        <div>
          <dt className="text-sm text-ink-muted">{t("overview.upstream")}</dt>
          <dd className="font-mono text-sm">{overview.upstream_base_url || "—"}</dd>
        </div>
        <div>
          <dt className="text-sm text-ink-muted">{t("overview.exposure")}</dt>
          <dd>{overview.exposure?.mode || t("overview.exposureNone")}</dd>
        </div>
        <div>
          <dt className="text-sm text-ink-muted">{t("overview.storage")}</dt>
          <dd>
            {formatBytes(overview.storage?.used_bytes)} / {formatBytes(overview.storage?.budget_bytes)}
            {overview.storage?.low_space ? <span className="ml-2 text-warn">{t("overview.lowSpace")}</span> : null}
          </dd>
        </div>
        <div>
          <dt className="text-sm text-ink-muted">{t("overview.freshness")}</dt>
          <dd>
            <Badge tone={overview.freshness?.state === "current" ? "ok" : "warn"}>
              {t(`freshness.${overview.freshness?.state ?? "unknown"}`, { defaultValue: overview.freshness?.state ?? "unknown" })}
            </Badge>
            {overview.freshness?.last_success_at ? (
              <span className="ml-2 text-sm text-ink-muted">{formatTime(overview.freshness.last_success_at)}</span>
            ) : null}
          </dd>
        </div>
        <div>
          <dt className="text-sm text-ink-muted">{t("overview.lastRun")}</dt>
          <dd className="text-sm">
            {overview.last_run?.run_id ? (
              <>
                <span className="font-mono">{overview.last_run.run_id}</span>
                <span className="ml-2">{overview.last_run.state}</span>
              </>
            ) : (
              t("overview.noRun")
            )}
          </dd>
        </div>
      </dl>
      {overview.freshness?.detail ? (
        <p className="text-sm text-ink-muted">
          {overview.freshness.detail_code
            ? t(`freshnessDetail.${overview.freshness.detail_code}`, {
                defaultValue: overview.freshness.detail,
                ...(overview.freshness.detail_params ?? {}),
              })
            : overview.freshness.detail}
        </p>
      ) : null}
      <div className="flex flex-wrap gap-2 text-sm">
        {(
          [
            ["sync_trigger", "capSync"],
            ["policy_edit", "capPolicy"],
            ["node_registry", "capNodes"],
            ["origin_release_maintenance", "capOrigin"],
          ] as const
        ).map(([key, label]) => (
          <Badge key={key} tone={caps[key] ? "ok" : "neutral"}>
            {t(`capabilities.${label}`)}
          </Badge>
        ))}
      </div>
      {overview.issues?.length ? (
        <Banner tone="warn">
          <ul className="list-disc space-y-1 pl-5">
            {overview.issues.map((issue, index) => (
              <li key={index}>{messageText(issue)}</li>
            ))}
          </ul>
        </Banner>
      ) : null}
    </div>
  );
}

// --- 同步历史 / 触发 --------------------------------------------------------

function SyncPanel({ canTrigger }: { canTrigger: boolean }) {
  const { t } = useTranslation("mirror");
  const [runs, setRuns] = useState<MirrorSyncRun[]>([]);
  const [activeRun, setActiveRun] = useState("");
  const [cursor, setCursor] = useState("");
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [reload, setReload] = useState(0);
  const [projects, setProjects] = useState("");
  const [channels, setChannels] = useState("");
  const [retryFailed, setRetryFailed] = useState(false);
  const [forceFull, setForceFull] = useState(false);
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState("");
  const [triggerError, setTriggerError] = useState("");

  useEffect(() => {
    const controller = new AbortController();
    const query = new URLSearchParams({ limit: "50" });
    if (cursor) query.set("cursor", cursor);
    setLoading(true);
    setError("");
    listMirrorSyncRuns(query, controller.signal)
      .then((page) => {
        if (controller.signal.aborted) return;
        setRuns(page.runs);
        setActiveRun(page.active_run_id ?? "");
      })
      .catch((cause: Error) => {
        if (!controller.signal.aborted) setError(cause.message);
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => controller.abort();
  }, [cursor, reload]);

  async function trigger(body: { retry_failed?: boolean; force_full?: boolean }) {
    setBusy(true);
    setTriggerError("");
    setNotice("");
    try {
      const list = (value: string) => value.split(/[,\s]+/).map((item) => item.trim()).filter(Boolean);
      const result = await triggerMirrorSync({
        projects: list(projects).length ? list(projects) : undefined,
        channels: list(channels).length ? list(channels) : undefined,
        retry_failed: body.retry_failed,
        force_full: body.force_full,
        reason: reason.trim() || undefined,
      });
      setNotice(result.already_active
        ? t("sync.alreadyActive", { run: result.run?.run_id ?? activeRun })
        : t("sync.started", { run: result.run?.run_id ?? "—" }));
      setReload((value) => value + 1);
    } catch (cause) {
      setTriggerError(errorCause(cause));
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="space-y-4">
      {canTrigger ? (
        <section className="space-y-3 rounded-lg border border-edge bg-panel p-4">
          <h3 className="font-semibold text-ink">{t("sync.triggerTitle")}</h3>
          <div className="grid gap-3 sm:grid-cols-2">
            <Field label={t("sync.projects")}>
              <Input value={projects} disabled={busy} placeholder={t("sync.projectsHint")}
                onChange={(event) => setProjects(event.target.value)} />
            </Field>
            <Field label={t("sync.channels")}>
              <Input value={channels} disabled={busy} placeholder="release, candidate, ci"
                onChange={(event) => setChannels(event.target.value)} />
            </Field>
            <Field label={t("sync.reason")}>
              <Input value={reason} disabled={busy} onChange={(event) => setReason(event.target.value)} />
            </Field>
            <div className="flex flex-wrap items-center gap-4">
              <label className="flex items-center gap-2 text-sm">
                <input type="checkbox" checked={retryFailed} disabled={busy} onChange={(event) => setRetryFailed(event.target.checked)} />
                {t("sync.retryFailed")}
              </label>
              <label className="flex items-center gap-2 text-sm">
                <input type="checkbox" checked={forceFull} disabled={busy} onChange={(event) => setForceFull(event.target.checked)} />
                {t("sync.forceFull")}
              </label>
            </div>
          </div>
          <div className="flex flex-wrap gap-2">
            <Button variant="primary" size="sm" disabled={busy} onClick={() => void trigger({})}>{t("sync.start")}</Button>
            <Button variant="outline" size="sm" disabled={busy} onClick={() => void trigger({ retry_failed: true })}>{t("sync.retry")}</Button>
            <Button variant="ghost" size="sm" disabled={busy} onClick={() => void trigger({ force_full: true })}>{t("sync.fullReconcile")}</Button>
          </div>
          {notice ? <div role="status" className="text-sm text-ink-muted">{notice}</div> : null}
          {triggerError ? <Banner tone="danger">{triggerError}</Banner> : null}
        </section>
      ) : null}
      {activeRun ? <Banner tone="warn">{t("sync.inFlight", { run: activeRun })}</Banner> : null}
      <div className="flex flex-wrap items-center gap-2">
        <Button size="sm" variant="outline" onClick={() => setReload((value) => value + 1)} disabled={loading}>{t("sync.refresh")}</Button>
        {cursor ? <Button size="sm" variant="ghost" onClick={() => setCursor("")}>{t("sync.firstPage")}</Button> : null}
      </div>
      {loading ? <Spinner /> : error ? <Banner tone="danger">{error}</Banner> : !runs.length ? (
        <p className="text-sm text-ink-muted">{t("sync.empty")}</p>
      ) : (
        <Table>
          <thead>
            <tr>
              <Th>{t("sync.colRun")}</Th>
              <Th>{t("sync.colState")}</Th>
              <Th>{t("sync.colTrigger")}</Th>
              <Th>{t("sync.colStarted")}</Th>
              <Th>{t("sync.colProgress")}</Th>
              <Th>{t("sync.colDetail")}</Th>
              <Th>{t("sync.colActions")}</Th>
            </tr>
          </thead>
          <tbody>
            {runs.map((item) => (
              <tr key={item.run_id}>
                <Td className="font-mono text-xs">{item.run_id}</Td>
                <Td>
                  <Badge tone={item.state === "succeeded" ? "ok" : item.state === "failed" ? "danger" : "warn"}>{item.state}</Badge>
                </Td>
                <Td className="text-sm">{item.trigger ?? "—"}</Td>
                <Td className="text-sm">{formatTime(item.started_at)}</Td>
                <Td className="text-sm">
                  {item.progress ? `${item.progress.items_done ?? 0}/${item.progress.items_total ?? 0} · ${formatBytes(item.progress.bytes_pulled)}` : "—"}
                </Td>
                <Td className="text-sm">
                  {item.detail_code ? t(`runDetail.${item.detail_code}`, { defaultValue: item.detail ?? item.detail_code, ...(item.detail_params ?? {}) }) : item.detail ?? "—"}
                  {item.failures?.length ? (
                    <ul className="mt-1 list-disc pl-4 text-xs text-ink-muted">
                      {item.failures.slice(0, 5).map((failure, index) => (
                        <li key={index}>{[failure.project, failure.channel, failure.version, failure.reason].filter(Boolean).join(" · ")}</li>
                      ))}
                    </ul>
                  ) : null}
                </Td>
                <Td>
                  {canTrigger && (item.state === "failed" || item.state === "partial") ? (
                    <Button size="sm" variant="outline" disabled={busy} onClick={() => void trigger({ retry_failed: true })}>
                      {t("sync.retry")}
                    </Button>
                  ) : null}
                </Td>
              </tr>
            ))}
          </tbody>
        </Table>
      )}
    </div>
  );
}

// --- 策略：preview → apply --------------------------------------------------

function PolicyPanel({ readOnly, readOnlyReason }: { readOnly: boolean; readOnlyReason: string }) {
  const { t } = useTranslation("mirror");
  const [policy, setPolicy] = useState<MirrorPolicyView>();
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [enabled, setEnabled] = useState(false);
  const [intervalSeconds, setIntervalSeconds] = useState("3600");
  const [siteEnabled, setSiteEnabled] = useState(false);
  const [exposure, setExposure] = useState("none");
  const [subscriptions, setSubscriptions] = useState("");
  const [preview, setPreview] = useState<MirrorPolicyPreview>();
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);
  const [conflict, setConflict] = useState("");
  const [applied, setApplied] = useState("");

  const load = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const view = await getMirrorPolicy();
      setPolicy(view);
      setEnabled(view.sync?.enabled ?? false);
      setIntervalSeconds(String(view.sync?.interval_seconds ?? 3600));
      setSiteEnabled(view.website?.enabled ?? false);
      setExposure(view.website?.exposure ?? "none");
      setSubscriptions((view.subscriptions ?? []).map((item) => item.project).join("\n"));
    } catch (cause) {
      setError(errorCause(cause));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  function buildPatch(): MirrorPolicyPatch {
    const patch: MirrorPolicyPatch = {
      sync: { enabled, interval_seconds: Number.parseInt(intervalSeconds, 10) || undefined },
      website: { enabled: siteEnabled, exposure },
    };
    const projects = subscriptions.split(/[\n,]+/).map((line) => line.trim()).filter(Boolean);
    if (policy?.subscriptions?.length) {
      // 订阅集按现有条目重建，只替换项目名单，通道定义原样保留。
      patch.subscriptions = projects.map((project) => ({
        project,
        channels: policy.subscriptions?.find((item) => item.project === project)?.channels ?? [],
      }));
    }
    return patch;
  }

  async function doPreview() {
    setBusy(true);
    setError("");
    setConflict("");
    setApplied("");
    try {
      setPreview(await previewMirrorPolicy(buildPatch()));
    } catch (cause) {
      setPreview(undefined);
      setError(errorCause(cause));
    } finally {
      setBusy(false);
    }
  }

  async function doApply() {
    if (!preview) return;
    setBusy(true);
    setError("");
    setConflict("");
    try {
      const result = await applyMirrorPolicy({ patch: buildPatch(), preview_digest: preview.digest, reason: reason.trim() || undefined });
      setApplied(t("policy.applied", {
        at: formatTime(result.applied_at),
        run: result.sync_run?.run_id ?? t("policy.noAutoRun"),
      }));
      setPreview(undefined);
      await load();
    } catch (cause) {
      const code = errorCode(cause);
      if (code === "mirror_policy_digest_mismatch" || code === "mirror_policy_preview_stale") {
        // 策略在预览之后被改动：旧预览不可再应用，界面保留改动、要求重新预览。
        setPreview(undefined);
        setConflict(t(`policy.stale.${code}`, {
          current: cause instanceof ApiError ? String((cause.failure.data?.current_preview_digest ?? "")) : "",
        }));
      } else {
        setError(errorCause(cause));
      }
      void load();
    } finally {
      setBusy(false);
    }
  }

  if (loading) return <Spinner />;
  if (error && !policy) return (
    <Banner tone="danger">
      <div>{error}</div>
      <Button size="sm" variant="outline" onClick={() => void load()}>{t("sync.refresh")}</Button>
    </Banner>
  );

  return (
    <div className="space-y-4">
      {readOnly ? <Banner tone="warn">{readOnlyReason || t("policy.external")}</Banner> : null}
      <p className="text-sm text-ink-muted">
        {t("policy.digest")} <span className="font-mono">{policy?.digest ?? "—"}</span>
        {policy?.config_source ? <> · {policy.config_source}</> : null}
      </p>
      <div className="grid gap-3 sm:grid-cols-2">
        <label className="flex items-center gap-2 text-sm">
          <input type="checkbox" checked={enabled} disabled={readOnly || busy} onChange={(event) => { setEnabled(event.target.checked); setPreview(undefined); }} />
          {t("policy.syncEnabled")}
        </label>
        <Field label={t("policy.interval")}>
          <Input type="number" min={60} value={intervalSeconds} disabled={readOnly || busy}
            onChange={(event) => { setIntervalSeconds(event.target.value); setPreview(undefined); }} />
        </Field>
        <label className="flex items-center gap-2 text-sm">
          <input type="checkbox" checked={siteEnabled} disabled={readOnly || busy} onChange={(event) => { setSiteEnabled(event.target.checked); setPreview(undefined); }} />
          {t("policy.siteEnabled")}
        </label>
        <Field label={t("policy.exposure")}>
          <select className="rounded border border-edge bg-base px-3 py-2" value={exposure} disabled={readOnly || !siteEnabled || busy}
            onChange={(event) => { setExposure(event.target.value); setPreview(undefined); }}>
            <option value="none">none</option>
            <option value="public">public</option>
            <option value="private">private</option>
          </select>
        </Field>
      </div>
      <Field label={t("policy.subscriptions")}>
        <textarea className="min-h-28 w-full rounded border border-edge bg-base px-3 py-2 font-mono text-sm" value={subscriptions}
          disabled={readOnly || busy} onChange={(event) => { setSubscriptions(event.target.value); setPreview(undefined); }} />
      </Field>
      {preview ? (
        <section className="space-y-2 rounded-lg border border-edge bg-panel p-4">
          <h3 className="font-semibold text-ink">{t("policy.previewTitle")}</h3>
          <ul className="list-disc pl-5 text-sm">
            {(preview.changed_fields ?? []).map((field) => (
              <li key={field.field} className="font-mono">{field.field}</li>
            ))}
          </ul>
          {preview.storage_impact ? (
            <p className="text-sm text-ink-muted">
              {t("policy.storageImpact", {
                extra: formatBytes(preview.storage_impact.extra_bytes),
                reclaim: formatBytes(preview.storage_impact.reclaimable_bytes),
                projected: formatBytes(preview.storage_impact.projected_used_bytes),
              })}
              {preview.storage_impact.within_budget === false ? <span className="ml-2 text-warn">{t("policy.overBudget")}</span> : null}
            </p>
          ) : null}
          {preview.removes_local_content ? <Banner tone="warn">{t("policy.removesContent")}</Banner> : null}
          {preview.blockers?.length ? (
            <Banner tone="danger">
              <ul className="list-disc pl-5">{preview.blockers.map((blocker, index) => <li key={index}>{messageText(blocker)}</li>)}</ul>
            </Banner>
          ) : null}
          <p className="text-sm text-ink-muted">{t("policy.previewDigest")} <span className="font-mono">{preview.digest}</span></p>
          <Field label={t("policy.reason")}>
            <Input value={reason} disabled={busy} onChange={(event) => setReason(event.target.value)} />
          </Field>
          <div className="flex flex-wrap gap-2">
            <Button variant="primary" size="sm" disabled={busy || !preview.can_apply} onClick={() => void doApply()}>{t("policy.apply")}</Button>
            <Button variant="ghost" size="sm" disabled={busy} onClick={() => setPreview(undefined)}>{t("policy.discard")}</Button>
          </div>
        </section>
      ) : (
        <div className="flex flex-wrap gap-2">
          <Button variant="primary" size="sm" disabled={readOnly || busy} onClick={() => void doPreview()}>{t("policy.preview")}</Button>
          <Button variant="ghost" size="sm" disabled={busy} onClick={() => void load()}>{t("sync.refresh")}</Button>
        </div>
      )}
      {conflict ? <Banner tone="warn">{conflict}</Banner> : null}
      {applied ? <div role="status" className="text-sm text-ink-muted">{applied}</div> : null}
      {error && policy ? <Banner tone="danger">{error}</Banner> : null}
    </div>
  );
}

// --- 下游节点 ---------------------------------------------------------------

function NodesPanel({ canRegister }: { canRegister: boolean }) {
  const { t } = useTranslation("mirror");
  const [nodes, setNodes] = useState<MirrorNodeSummary[]>([]);
  const [accepts, setAccepts] = useState(true);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [reload, setReload] = useState(0);
  const [nodeId, setNodeId] = useState("");
  const [channels, setChannels] = useState("");
  const [busy, setBusy] = useState(false);
  const [handoff, setHandoff] = useState<MirrorNodeHandoff>();
  const [detail, setDetail] = useState<MirrorNodeDetail>();
  const [confirmRevoke, setConfirmRevoke] = useState("");
  const [feedback, setFeedback] = useState("");

  useEffect(() => {
    const controller = new AbortController();
    setLoading(true);
    setError("");
    listMirrorNodes(controller.signal)
      .then((page) => {
        if (controller.signal.aborted) return;
        setNodes(page.nodes);
        setAccepts(page.accepts_downstreams ?? true);
      })
      .catch((cause: Error) => {
        if (!controller.signal.aborted) setError(cause.message);
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => controller.abort();
  }, [reload]);

  async function register() {
    setBusy(true);
    setError("");
    try {
      const list = channels.split(/[,\s]+/).map((item) => item.trim()).filter(Boolean);
      // 私钥仅此一次可见：关闭对话框后无法再取回，界面必须说明这一点。
      setHandoff(await registerMirrorNode({ node_id: nodeId.trim(), channels: list.length ? list : undefined }));
      setNodeId("");
      setChannels("");
      setReload((value) => value + 1);
    } catch (cause) {
      setError(errorCause(cause));
    } finally {
      setBusy(false);
    }
  }

  async function revoke(node: string) {
    setBusy(true);
    setError("");
    try {
      const result = await revokeMirrorNode(node);
      setFeedback(t("nodes.revoked", {
        node: result.node_id ?? node,
        affected: result.affected_nodes ?? 0,
        effect: result.effect ?? "—",
      }));
      setConfirmRevoke("");
      setDetail(undefined);
      setReload((value) => value + 1);
    } catch (cause) {
      setError(errorCause(cause));
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="space-y-4">
      {!accepts ? <Banner tone="warn">{t("nodes.notAccepting")}</Banner> : null}
      {canRegister ? (
        <section className="space-y-3 rounded-lg border border-edge bg-panel p-4">
          <h3 className="font-semibold text-ink">{t("nodes.registerTitle")}</h3>
          <div className="grid gap-3 sm:grid-cols-2">
            <Field label={t("nodes.nodeId")}>
              <Input value={nodeId} disabled={busy} placeholder="edge-a" onChange={(event) => setNodeId(event.target.value)} />
            </Field>
            <Field label={t("nodes.channels")}>
              <Input value={channels} disabled={busy} placeholder="release, candidate" onChange={(event) => setChannels(event.target.value)} />
            </Field>
          </div>
          <p className="text-sm text-ink-muted">{t("nodes.registerHint")}</p>
          <Button variant="primary" size="sm" disabled={busy || !nodeId.trim()} onClick={() => void register()}>{t("nodes.register")}</Button>
        </section>
      ) : null}
      <Button size="sm" variant="outline" onClick={() => setReload((value) => value + 1)} disabled={loading}>{t("sync.refresh")}</Button>
      {error ? <Banner tone="danger">{error}</Banner> : null}
      {feedback ? <div role="status" className="text-sm text-ink-muted">{feedback}</div> : null}
      {loading ? <Spinner /> : !nodes.length ? (
        <p className="text-sm text-ink-muted">{t("nodes.empty")}</p>
      ) : (
        <Table>
          <thead>
            <tr>
              <Th>{t("nodes.colId")}</Th>
              <Th>{t("nodes.colChannels")}</Th>
              <Th>{t("nodes.colCreated")}</Th>
              <Th>{t("nodes.colLastPull")}</Th>
              <Th>{t("nodes.colFingerprint")}</Th>
              <Th>{t("nodes.colActions")}</Th>
            </tr>
          </thead>
          <tbody>
            {nodes.map((node) => (
              <tr key={node.node_id}>
                <Td className="font-mono text-xs">{node.node_id}{node.revoked ? <Badge tone="danger">revoked</Badge> : null}</Td>
                <Td className="text-sm">{(node.channels ?? []).join(", ") || "—"}</Td>
                <Td className="text-sm">{formatTime(node.created)}</Td>
                <Td className="text-sm">{formatTime(node.last_pull_at)} {node.last_pull_outcome ? `· ${node.last_pull_outcome}` : ""}</Td>
                <Td className="font-mono text-xs">{node.public_key_fingerprint ?? "—"}</Td>
                <Td>
                  <div className="flex flex-wrap gap-2">
                    <Button size="sm" variant="ghost" onClick={() => void getMirrorNodeDetail(node.node_id).then(setDetail).catch((cause: Error) => setError(cause.message))}>
                      {t("nodes.detail")}
                    </Button>
                    {!node.revoked ? <Button size="sm" variant="outline" disabled={busy} onClick={() => setConfirmRevoke(node.node_id)}>{t("nodes.revoke")}</Button> : null}
                  </div>
                </Td>
              </tr>
            ))}
          </tbody>
        </Table>
      )}
      {detail ? (
        <section className="space-y-2 rounded-lg border border-edge bg-panel p-4 text-sm">
          <h3 className="font-semibold text-ink">{t("nodes.detailTitle")} · <span className="font-mono">{detail.node_id}</span></h3>
          <p>{t("nodes.addressHint")}: {detail.address_hint || "—"}</p>
          {detail.public_key ? <p className="break-all font-mono text-xs">{detail.public_key}</p> : null}
          {detail.revocation_preview ? (
            <ul className="list-disc pl-5">
              <li>{t("nodes.losesChannels")}: {(detail.revocation_preview.loses_channels ?? []).join(", ") || "—"}</li>
              <li>{t("nodes.heldContent")}: {detail.revocation_preview.held_content_action ?? "—"}</li>
              <li>{t("nodes.nextPull")}: {detail.revocation_preview.next_pull_effect ?? "—"}</li>
            </ul>
          ) : null}
        </section>
      ) : null}
      <Dialog open={Boolean(confirmRevoke)} onClose={() => { if (!busy) setConfirmRevoke(""); }} title={t("nodes.revokeTitle")}
        footer={<>
          <Button variant="ghost" onClick={() => setConfirmRevoke("")} disabled={busy}>{t("common:cancel")}</Button>
          <Button variant="primary" onClick={() => void revoke(confirmRevoke)} disabled={busy}>{t("nodes.revoke")}</Button>
        </>}>
        <p>{t("nodes.revokeConfirm", { node: confirmRevoke })}</p>
      </Dialog>
      <Dialog open={Boolean(handoff)} onClose={() => setHandoff(undefined)} title={t("nodes.handoffTitle")}
        footer={<Button variant="primary" onClick={() => setHandoff(undefined)}>{t("nodes.saved")}</Button>}>
        {handoff ? (
          <div className="space-y-3">
            <Banner tone="warn">{t("nodes.shownOnce")}</Banner>
            <p className="break-all font-mono text-xs">{t("nodes.privateKey")}: {handoff.node_private_key}</p>
            <p className="break-all font-mono text-xs">{t("nodes.publicKey")}: {handoff.node_public_key}</p>
            {handoff.setup_guide_url ? <p className="text-sm">{t("nodes.guide")}: <span className="font-mono text-xs">{handoff.setup_guide_url}</span></p> : null}
          </div>
        ) : null}
      </Dialog>
    </div>
  );
}

// --- 容器 -------------------------------------------------------------------

export default function MirrorZone() {
  const { t } = useTranslation("mirror");
  const [params, setParams] = useSearchParams();
  const tab = (TABS.includes(params.get("tab") as Tab) ? (params.get("tab") as Tab) : "overview");
  const [overview, setOverview] = useState<MirrorOverview>();
  const [error, setError] = useState("");
  const [reload, setReload] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    setError("");
    mirrorOverview(controller.signal)
      .then((result) => { if (!controller.signal.aborted) setOverview(result); })
      .catch((cause: Error) => { if (!controller.signal.aborted) setError(cause.message); });
    return () => controller.abort();
  }, [reload]);

  return (
    <section className="space-y-4 rounded-lg border border-edge bg-panel p-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-xl font-bold text-ink">{t("title")}</h2>
          <p className="text-sm text-ink-muted">{t("intro")}</p>
        </div>
        <Button size="sm" variant="outline" onClick={() => setReload((value) => value + 1)}>{t("refresh")}</Button>
      </div>
      {error ? <Banner tone="danger">{error}</Banner> : null}
      <TabBar tab={tab} onChange={(next) => setParams(next === "overview" ? {} : { tab: next })} />
      {!overview && !error ? <Spinner /> : null}
      {tab === "overview" && overview ? <Overview overview={overview} /> : null}
      {tab === "sync" ? <SyncPanel canTrigger={Boolean(overview?.capabilities?.sync_trigger)} /> : null}
      {tab === "policy" ? (
        <PolicyPanel readOnly={!overview?.capabilities?.policy_edit}
          readOnlyReason={overview?.issues?.length ? messageText(overview.issues[0]) : t("policy.external")} />
      ) : null}
      {tab === "nodes" ? <NodesPanel canRegister={Boolean(overview?.capabilities?.node_registry)} /> : null}
      {tab === "artifacts" ? (
        <DistributionArtifacts canManage={Boolean(overview?.capabilities?.origin_release_maintenance)} />
      ) : null}
    </section>
  );
}
