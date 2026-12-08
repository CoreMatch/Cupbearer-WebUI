import { useCallback, useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { Badge, Banner, Button, Field, Inset, Input, Panel, Spinner, type BadgeTone } from "@ha/ui";
import {
  api,
  detailText,
  messageText,
  pairedMessages,
  type DiscoveryCandidate,
  type DiscoveryImportItem,
  type DiscoveryPreview,
} from "../api";

type Draft = {
  project: string;
  displayName: string;
  manager: string;
  port: string;
  healthPath: string;
  healthStatus: string;
};

// 提示与错误以「词条 key + 参数」的形式存放，渲染时才取词，切换语言后
// 已经显示的文案也会跟着变；后端原文走 text（不翻译）。
type Msg = { key?: string; params?: Record<string, string | number>; text?: string };

type Notice =
  | { key: "discovery.importedNotice"; n: number }
  | { key: "discovery.adoptedNotice"; name: string }
  | { key: "discovery.manifestImportedNotice"; n: number; skipped: { name: string; reason: string }[] };

function draftFor(candidate: DiscoveryCandidate): Draft {
  return {
    project: candidate.project,
    displayName: candidate.display_name,
    manager: candidate.import_manager || "manual",
    port: candidate.port ? String(candidate.port) : "",
    healthPath: candidate.health_path || "/healthz",
    healthStatus: String(candidate.health_status || 200),
  };
}

function hardBlocked(candidate: DiscoveryCandidate): boolean {
  return candidate.blockers.some((blocker) => !blocker.includes("健康端点"));
}

function confidenceTone(confidence: string): BadgeTone {
  if (confidence === "high") return "ok";
  if (confidence === "medium") return "warn";
  return "neutral";
}

function failureText(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

export default function DiscoverySection({ onImported }: { onImported: (count: number) => Promise<void> }) {
  const { t } = useTranslation("wizard");
  const [preview, setPreview] = useState<DiscoveryPreview | null>(null);
  const [drafts, setDrafts] = useState<Record<string, Draft>>({});
  const [selected, setSelected] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<Msg | null>(null);
  const [notice, setNotice] = useState<Notice | null>(null);

  const load = useCallback(async () => {
    setBusy(true);
    setError(null);
    try {
      const next = await api.orchestrationDiscovery();
      setPreview(next);
      setDrafts(Object.fromEntries(next.report.roots.flatMap((root) => root.candidates.map((candidate) => [candidate.directory, draftFor(candidate)]))));
      setSelected((current) => current.filter((directory) => next.report.roots.some((root) => root.candidates.some((candidate) => candidate.directory === directory))));
    } catch (err) {
      setError({ text: failureText(err) });
    } finally {
      setBusy(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const candidates = useMemo(
    () => preview?.report.roots.flatMap((root) => root.candidates.map((candidate) => ({ candidate, root: root.root }))) ?? [],
    [preview]
  );

  function update(directory: string, patch: Partial<Draft>) {
    setDrafts((current) => ({ ...current, [directory]: { ...current[directory], ...patch } }));
  }

  // i18next 的类型不接受 undefined 的 options，这里统一兜成空对象。
  const say = (message: Msg) =>
    message.key ? t(message.key, message.params ?? {}) : message.text ?? "";

  function noticeText(current: Notice): string {
    if (current.key === "discovery.importedNotice") {
      return t("discovery.importedNotice", { n: current.n });
    }
    if (current.key === "discovery.adoptedNotice") {
      return t("discovery.adoptedNotice", { name: current.name });
    }
    const skipped = current.skipped.length
      ? t("discovery.skippedSuffix", {
          n: current.skipped.length,
          items: current.skipped
            .map((item) => t("discovery.skippedItem", { name: item.name, reason: item.reason }))
            .join("；"),
        })
      : "";
    return t("discovery.manifestImportedNotice", { n: current.n, skipped });
  }

  function validItem(candidate: DiscoveryCandidate): DiscoveryImportItem | null {
    const draft = drafts[candidate.directory];
    if (!draft || hardBlocked(candidate)) return null;
    const port = Number(draft.port);
    const status = Number(draft.healthStatus);
    if (!/^[a-z0-9][a-z0-9-]*$/.test(draft.project) || !draft.displayName.trim()) return null;
    if (!Number.isInteger(port) || port < 1 || port > 65535) return null;
    if (!draft.healthPath.startsWith("/") || !Number.isInteger(status) || status < 100 || status > 599) return null;
    return {
      directory: candidate.directory,
      project: draft.project.trim(),
      display_name: draft.displayName.trim(),
      manager: draft.manager,
      port,
      health_path: draft.healthPath.trim(),
      health_status: status,
    };
  }

  async function importSelected() {
    const items = selected.map((directory) => candidates.find((entry) => entry.candidate.directory === directory)).map((entry) => entry ? validItem(entry.candidate) : null).filter((item): item is DiscoveryImportItem => item !== null);
    const root = candidates.find((entry) => selected.includes(entry.candidate.directory))?.root;
    if (!root || items.length === 0 || items.length !== selected.length) {
      setError({ key: "discovery.fillRequired" });
      return;
    }
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const result = await api.orchestrationDiscoveryImport({ root, items });
      setNotice({ key: "discovery.importedNotice", n: result.imported.length });
      setSelected([]);
      await Promise.all([load(), onImported(result.imported.length)]);
    } catch (err) {
      setError({ text: failureText(err) });
    } finally {
      setBusy(false);
    }
  }

  async function adoptCurrent(root: string, candidate: DiscoveryCandidate) {
    if (!candidate.settings?.revision) return;
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const result = await api.orchestrationDiscoveryImport({
        root, configured_directory: candidate.directory, settings_revision: candidate.settings.revision,
      });
      setNotice({ key: "discovery.adoptedNotice", name: candidate.display_name });
      await Promise.all([load(), onImported(result.imported.length)]);
    } catch (err) {
      setError({ text: failureText(err) });
    } finally {
      setBusy(false);
    }
  }

  async function importManifests(root: string) {
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const result = await api.orchestrationDiscoveryImport({ root, items: [], import_manifests: true });
      setNotice({
        key: "discovery.manifestImportedNotice",
        n: result.imported.length,
        skipped: result.skipped.map((item) => ({
          name: item.project || item.directory,
          // 伴生 reason_code/reason_params 命中字典则本地化，否则回退 reason 原文。
          reason: messageText({ code: item.reason_code, params: item.reason_params, text: item.reason }),
        })),
      });
      await Promise.all([load(), onImported(result.imported.length)]);
    } catch (err) {
      setError({ text: failureText(err) });
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h3 className="text-lg font-semibold text-ink">{t("discovery.title")}</h3>
          <p className="text-sm text-ink-faint">{t("discovery.intro")}</p>
        </div>
        <Button variant="outline" size="sm" disabled={busy} onClick={() => void load()}>{t("discovery.rescan")}</Button>
      </div>
      {preview?.warnings.length ? <Banner tone="warn">{pairedMessages(preview.warnings, preview.report?.warning_messages).join("；")}</Banner> : null}
      {error ? <Banner tone="danger">{say(error)}</Banner> : null}
      {notice ? <Banner tone="ok">{noticeText(notice)}</Banner> : null}
      {busy && !preview ? <Spinner size={20} /> : null}
      {preview && candidates.length === 0 ? (
        <Banner tone="warn">{t("discovery.noCandidates")}</Banner>
      ) : null}
      {preview?.report.roots.flatMap((root) =>
        pairedMessages(root.errors, root.error_messages).map((message, index) => ({ root: root.root, key: `${root.root}:${index}`, message }))
      ).map((entry) => (
        <Banner tone="danger" key={entry.key}>{entry.root}: {entry.message}</Banner>
      ))}
      {preview?.report.roots.filter((root) => root.truncated).map((root) => (
        <Banner tone="warn" key={root.root}>{t("discovery.truncated", { root: root.root })}</Banner>
      ))}
      {preview?.report.roots.map((root) => {
        const manifests = root.candidates.filter((candidate) => candidate.existing_manifest && !candidate.imported);
        const importable = manifests.filter((candidate) => candidate.importable).length;
        if (!manifests.length) return null;
        return (
          <Inset key={root.root} className="flex flex-wrap items-center justify-between gap-3 px-3 py-2">
            <div className="text-xs text-ink-muted">
              <div className="break-all font-mono">{root.root}</div>
              <div>{t("discovery.rootSummary", { depth: root.discovery_depth, n: manifests.length })}</div>
            </div>
            <Button size="sm" disabled={busy || importable === 0} onClick={() => void importManifests(root.root)}>
              {t("discovery.importManifestsBtn", { n: importable, total: manifests.length })}
            </Button>
          </Inset>
        );
      })}
      {candidates.map(({ candidate, root }) => {
        const draft = drafts[candidate.directory];
        const blocked = hardBlocked(candidate);
        const manifestCandidate = candidate.existing_manifest;
        return (
          <Panel key={`${root}:${candidate.directory}`} className="space-y-3 p-4">
            <div className="flex flex-wrap items-start gap-3">
              <input
                type="checkbox"
                className="mt-1"
                checked={selected.includes(candidate.directory)}
                disabled={busy || blocked || manifestCandidate}
                onChange={() => setSelected((current) => current.includes(candidate.directory) ? current.filter((directory) => directory !== candidate.directory) : [...current, candidate.directory])}
              />
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-semibold text-ink">{candidate.display_name}</span>
                  <Badge tone={confidenceTone(candidate.confidence)}>{candidate.confidence}</Badge>
                  <Badge tone={candidate.importable ? "ok" : "warn"}>
                    {candidate.imported
                      ? t("discovery.imported")
                      : candidate.importable
                        ? manifestCandidate
                          ? t("discovery.manifestBatch")
                          : t("discovery.importable")
                        : t("discovery.needsReview")}
                  </Badge>
                </div>
                <div className="truncate font-mono text-xs text-ink-faint">{candidate.directory}</div>
              </div>
            </div>
            {manifestCandidate && candidate.settings && !candidate.imported ? (
              <Inset className="flex flex-wrap items-center justify-between gap-3 p-3">
                <div className="text-sm">
                  <p>{t("discovery.currentConfig", { config: candidate.settings.config })}</p>
                  <p>
                    {candidate.settings.public_origin
                      ? t("discovery.httpPortWithOrigin", { port: candidate.settings.port, origin: candidate.settings.public_origin })
                      : t("discovery.httpPort", { port: candidate.settings.port })}
                  </p>
                </div>
                <Button disabled={busy || !candidate.importable} onClick={() => void adoptCurrent(root, candidate)}>
                  {t("discovery.adoptBtn")}
                </Button>
              </Inset>
            ) : null}
            {manifestCandidate && candidate.settings_error && (
              <p className="text-sm text-warn">{detailText(candidate.settings_error, candidate.settings_code, candidate.settings_params)}</p>
            )}
            {blocked ? <div className="text-sm text-warn">{pairedMessages(candidate.blockers, candidate.blocker_messages).join("；")}</div> : null}
            {!candidate.port ? <div className="text-sm text-warn">{t("discovery.noHealth")}</div> : null}
            <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
              <Field label={t("discovery.projectLabel")}><Input value={draft?.project ?? ""} disabled={busy || blocked || manifestCandidate} onChange={(event) => update(candidate.directory, { project: event.target.value })} /></Field>
              <Field label={t("discovery.displayNameLabel")}><Input value={draft?.displayName ?? ""} disabled={busy || blocked || manifestCandidate} onChange={(event) => update(candidate.directory, { displayName: event.target.value })} /></Field>
              <Field label={t("discovery.managerFieldLabel")}>
                <select className="h-9 rounded border border-line bg-surface px-2 text-sm" value={draft?.manager ?? "manual"} disabled={busy || blocked || manifestCandidate} onChange={(event) => update(candidate.directory, { manager: event.target.value })}>
                  <option value="manual">{t("discovery.managerManual")}</option>
                  <option value="aapanel">{t("discovery.managerAapanel")}</option>
                </select>
              </Field>
              {!candidate.port ? <>
                <Field label={t("discovery.httpPortLabel")}><Input value={draft?.port ?? ""} inputMode="numeric" disabled={busy || blocked || manifestCandidate} onChange={(event) => update(candidate.directory, { port: event.target.value.replace(/[^\d]/g, "") })} /></Field>
                <Field label={t("discovery.healthPathLabel")}><Input value={draft?.healthPath ?? "/healthz"} disabled={busy || blocked || manifestCandidate} onChange={(event) => update(candidate.directory, { healthPath: event.target.value })} /></Field>
                <Field label={t("discovery.expectedStatusLabel")}><Input value={draft?.healthStatus ?? "200"} inputMode="numeric" disabled={busy || blocked || manifestCandidate} onChange={(event) => update(candidate.directory, { healthStatus: event.target.value.replace(/[^\d]/g, "") })} /></Field>
              </> : null}
            </div>
            {candidate.evidence.length ? <Inset className="px-3 py-2 text-xs text-ink-muted"><ul className="list-disc space-y-1 pl-4">{candidate.evidence.map((line, index) => <li key={index} className="break-all">{line}</li>)}</ul></Inset> : null}
          </Panel>
        );
      })}
      <Button disabled={busy || selected.length === 0} onClick={() => void importSelected()}>
        {t("discovery.importBtn", { n: selected.length })}
      </Button>
    </section>
  );
}
