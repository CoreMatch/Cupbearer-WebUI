import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Trans, useTranslation } from "react-i18next";
import { Badge, Banner, Button, Inset, Panel, Spinner, type BadgeTone } from "@ha/ui";
import { api, ApiError, isDeployable, type DeployManifests, type DeployStatusReport, type Run, type UpstreamErrorData } from "../api";
import DeployVersionPicker from "../DeployVersionPicker";
import type { DeployPath } from "./state";

// 第 6 步：执行。裸金属 = 勾选项目触发部署运行（建议先演练）；
// 容器 = 一键触发整栈。运行快照经轮询推进到终态；失败给出分项与
// 可执行建议，不只丢错误码。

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
    case "plugin":
      return "warn";
    default:
      return "neutral";
  }
}

export default function ExecuteStep({
  path,
  onResult,
}: {
  path: DeployPath | null;
  onResult: (ok: boolean) => void;
}) {
  const { t } = useTranslation("wizard");
  const [manifests, setManifests] = useState<DeployManifests | null>(null);
  const [selection, setSelection] = useState<string[]>([]);
  const [targetVersions, setTargetVersions] = useState<Record<string, string>>({});
  const [status, setStatus] = useState<DeployStatusReport | null>(null);
  const [dryRun, setDryRun] = useState(true);
  const [autoRollback, setAutoRollback] = useState(true);
  const [run, setRun] = useState<Run | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<{ message: string; data?: UpstreamErrorData; upstream?: number } | null>(null);
  const pollRef = useRef<number | null>(null);

  // 失败分项与上游日志原样渲染，这里只翻译"下一步怎么做"的指引。
  function failureGuidance(data: UpstreamErrorData | undefined, message: string): string {
    if (data?.preflight && data.preflight.blockers.length > 0) {
      return t("execute.guidancePreflight");
    }
    if (data?.errors && data.errors.length > 0) {
      return t("execute.guidanceValidation");
    }
    if (message.includes("run already in progress")) {
      return t("execute.guidanceInProgress");
    }
    return t("execute.guidanceDefault");
  }

  useEffect(() => {
    api
      .orchestrationManifests()
      .then(setManifests)
      .catch(() => setManifests(null));
    api.orchestrationStatus().then(setStatus).catch(() => setStatus(null));
    return () => {
      if (pollRef.current) window.clearInterval(pollRef.current);
    };
  }, []);

  const deployable = useMemo(
    () => (manifests?.projects ?? []).filter((entry) => isDeployable(entry)),
    [manifests]
  );

  const pollRun = useCallback(
    (id: string) => {
      if (pollRef.current) window.clearInterval(pollRef.current);
      pollRef.current = window.setInterval(async () => {
        try {
          const r = await api.orchestrationRun(id);
          setRun(r);
          if (r.state !== "running" && pollRef.current) {
            window.clearInterval(pollRef.current);
            pollRef.current = null;
            const results = Object.values(r.results ?? {});
            const succeeded = results.some(({ outcome }) => ["deployed", "up-to-date", "triggered"].includes(outcome));
            onResult(r.state === "done" && !r.options.dry_run && succeeded && !results.some(({ outcome }) => outcome === "failed"));
          }
        } catch (err) {
          if (pollRef.current) window.clearInterval(pollRef.current);
          pollRef.current = null;
          setError({ message: err instanceof Error ? err.message : String(err) });
        }
      }, 2000);
    },
    [onResult]
  );

  async function trigger() {
    setBusy(true);
    setError(null);
    setRun(null);
    onResult(false);
    try {
      const started =
        path === "container"
          ? await api.triggerContainerDeploy()
          : await api.triggerDeploy({
              projects: selection.length > 0 ? selection : undefined,
              target_versions: Object.fromEntries(
                selection.filter((project) => targetVersions[project]).map((project) => [project, targetVersions[project]])
              ),
              dry_run: dryRun || undefined,
              auto_rollback_on_fail: autoRollback,
            });
      setRun(started);
      pollRun(started.id);
    } catch (err) {
      if (err instanceof ApiError) {
        setError({ message: err.message, data: err.failure.data, upstream: err.failure.upstream_status });
      } else {
        setError({ message: err instanceof Error ? err.message : String(err) });
      }
      onResult(false);
    } finally {
      setBusy(false);
    }
  }

  const running = run?.state === "running";
  const orderedResults = useMemo(() => {
    if (!run) return [];
    const seen = new Set<string>();
    const ordered: [string, Run["results"][string]][] = [];
    for (const name of run.order ?? []) {
      const result = run.results?.[name];
      if (result) {
        ordered.push([name, result]);
        seen.add(name);
      }
    }
    for (const [name, result] of Object.entries(run.results ?? {})) {
      if (!seen.has(name)) ordered.push([name, result]);
    }
    return ordered;
  }, [run]);

  return (
    <div className="space-y-5">
      {path === "container" ? (
        <Banner tone="info">
          <Trans ns="wizard" i18nKey="execute.containerBanner" components={{ code: <code /> }} />
        </Banner>
      ) : (
        <section>
          <h3 className="mb-2 text-base font-semibold text-ink">{t("execute.scopeTitle")}</h3>
          {deployable.length === 0 ? (
            <div className="text-sm text-ink-muted">
              {t("execute.noProjects")}
            </div>
          ) : (
            <div className="space-y-2">
              {deployable.map((entry) => {
                const checked = selection.includes(entry.project);
                return (
                  <div
                    key={entry.project}
                    className="flex flex-wrap items-center justify-between gap-3 rounded-md border border-edge px-4 py-3 hover:bg-raised"
                  >
                    <label className="flex items-center gap-3">
                      <input
                        type="checkbox"
                        checked={checked}
                        disabled={busy || running}
                        onChange={() =>
                          setSelection((cur) =>
                            checked ? cur.filter((p) => p !== entry.project) : [...cur, entry.project]
                          )
                        }
                        className="h-4 w-4 accent-[var(--ha-accent)]"
                      />
                      <span className="font-mono text-ink">{entry.project}</span>
                      <span className="text-sm text-ink-faint">{entry.display_name}</span>
                    </label>
                    <DeployVersionPicker
                      entry={entry}
                      active={status?.projects.find((project) => project.project === entry.project)?.active_version}
                      value={checked ? (targetVersions[entry.project] ?? "") : ""}
                      disabled={!checked || busy || running}
                      onChange={(version) => setTargetVersions((current) => ({ ...current, [entry.project]: version }))}
                    />
                  </div>
                );
              })}
            </div>
          )}
          <div className="mt-3 flex flex-wrap gap-8">
            <label className="flex cursor-pointer items-center gap-3">
              <input
                type="checkbox"
                checked={dryRun}
                disabled={busy || running}
                onChange={(e) => setDryRun(e.target.checked)}
                className="h-4 w-4 accent-[var(--ha-accent)]"
              />
              <span>
                {t("execute.dryRun")}
                <span className="block text-sm text-ink-faint">{t("execute.dryRunHint")}</span>
              </span>
            </label>
            <label className="flex cursor-pointer items-center gap-3">
              <input
                type="checkbox"
                checked={autoRollback}
                disabled={busy || running}
                onChange={(e) => setAutoRollback(e.target.checked)}
                className="h-4 w-4 accent-[var(--ha-accent)]"
              />
              <span>
                {t("execute.autoRollback")}
                <span className="block text-sm text-ink-faint">{t("execute.autoRollbackHint")}</span>
              </span>
            </label>
          </div>
        </section>
      )}

      <section>
        <Button variant="primary" onClick={() => void trigger()} disabled={busy || running || (path !== "container" && deployable.length === 0)}>
          {busy || running ? <Spinner size={16} /> : null}
          {running
            ? t("execute.buttonRunning")
            : path === "container"
              ? t("execute.triggerContainer")
              : dryRun
                ? t("execute.startDryRun")
                : t("execute.startDeploy")}
        </Button>
      </section>

      {error ? (
        <Banner tone="danger">
          <div>
            <div className="font-semibold">
              {error.upstream
                ? t("execute.rejectedWithUpstream", { status: error.upstream })
                : t("execute.rejected")}
            </div>
            <div className="mt-1">{error.message}</div>
            {error.data?.errors && error.data.errors.length > 0 ? (
              <ul className="mt-2 list-disc space-y-1 pl-5 font-mono text-sm">
                {error.data.errors.map((line, index) => (
                  <li key={index}>{line}</li>
                ))}
              </ul>
            ) : null}
            {error.data?.preflight ? (
              <ul className="mt-2 list-disc space-y-1 pl-5 font-mono text-sm">
                {error.data.preflight.blockers.map((blocker, index) => (
                  <li key={index}>
                    {blocker.project ? `${blocker.project} · ` : ""}
                    {blocker.name}：{blocker.detail}
                  </li>
                ))}
              </ul>
            ) : null}
            <div className="mt-2 text-sm">{failureGuidance(error.data, error.message)}</div>
          </div>
        </Banner>
      ) : null}

      {run ? (
        <Panel className="p-5">
          <div className="mb-3 flex flex-wrap items-center gap-3">
            <span className="font-mono text-ink">{run.id}</span>
            {run.state === "running" ? (
              <Badge tone="accent">
                <Spinner size={12} /> {t("execute.badgeRunning")}
              </Badge>
            ) : run.state === "done" ? (
              <Badge tone="ok">{t("execute.badgeDone")}</Badge>
            ) : (
              <Badge tone="danger">{t("execute.badgeFailed")}</Badge>
            )}
            {run.options.dry_run ? <Badge tone="info">dry-run</Badge> : null}
          </div>
          {run.notes && run.notes.length > 0 ? (
            <Inset className="mb-3 px-4 py-3 text-sm text-warn">
              {run.notes.map((note, index) => (
                <div key={index}>{note}</div>
              ))}
            </Inset>
          ) : null}
          <div className="space-y-3">
            {orderedResults.map(([name, result]) => (
              <Inset key={name} className="px-4 py-3">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-mono font-semibold text-ink">{name}</span>
                  <Badge tone={outcomeTone(result.outcome)}>
                    {t(`execute.outcome.${result.outcome}`, { defaultValue: result.outcome })}
                  </Badge>
                  {result.active_version ? (
                    <span className="font-mono text-sm text-ink-faint">
                      {result.declared_version} → {result.active_version}
                    </span>
                  ) : null}
                </div>
                {result.detail ? <div className="mt-1 font-mono text-sm text-ink-muted">{result.detail}</div> : null}
                {result.steps && result.steps.length > 0 ? (
                  <div className="mt-2 space-y-1">
                    {result.steps.map((step, index) => (
                      <div key={index} className="flex items-start gap-2 text-sm">
                        <span className={step.ok ? "text-ok" : "text-danger"}>{step.ok ? "✓" : "✗"}</span>
                        <span className="font-mono text-ink-muted">{step.name}</span>
                        {step.detail ? (
                          <span className="break-all font-mono text-ink-faint">— {step.detail}</span>
                        ) : null}
                      </div>
                    ))}
                  </div>
                ) : null}
              </Inset>
            ))}
            {orderedResults.length === 0 && running ? (
              <div className="text-sm text-ink-faint">{t("execute.noResultsYet")}</div>
            ) : null}
          </div>
        </Panel>
      ) : null}
    </div>
  );
}
