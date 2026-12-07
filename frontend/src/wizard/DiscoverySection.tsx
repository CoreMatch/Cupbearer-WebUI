import { useCallback, useEffect, useMemo, useState } from "react";
import { Badge, Banner, Button, Field, Inset, Input, Panel, Spinner, type BadgeTone } from "@ha/ui";
import {
  api,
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

export default function DiscoverySection({ onImported }: { onImported: (count: number) => Promise<void> }) {
  const [preview, setPreview] = useState<DiscoveryPreview | null>(null);
  const [drafts, setDrafts] = useState<Record<string, Draft>>({});
  const [selected, setSelected] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const load = useCallback(async () => {
    setBusy(true);
    setError(null);
    try {
      const next = await api.orchestrationDiscovery();
      setPreview(next);
      setDrafts(Object.fromEntries(next.report.roots.flatMap((root) => root.candidates.map((candidate) => [candidate.directory, draftFor(candidate)]))));
      setSelected((current) => current.filter((directory) => next.report.roots.some((root) => root.candidates.some((candidate) => candidate.directory === directory))));
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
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
      setError("请补全所选项目的项目名、显示名、端口与健康路径后再导入。");
      return;
    }
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const result = await api.orchestrationDiscoveryImport({ root, items });
      setNotice(`已导入 ${result.imported.length} 个项目，清单保存在 Cupbearer 状态目录；未改动服务目录或进程。`);
      setSelected([]);
      await Promise.all([load(), onImported(result.imported.length)]);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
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
      setNotice(`已按现有配置登记 ${candidate.display_name}。`);
      await Promise.all([load(), onImported(result.imported.length)]);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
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
      const skipped = result.skipped.length ? `；跳过 ${result.skipped.length} 个不安全或无效清单：${result.skipped.map((item) => `${item.project || item.directory}（${item.reason}）`).join("；")}` : "";
      setNotice(`已从 deploy-manifest.yaml 批量导入 ${result.imported.length} 个只读项目${skipped}。原服务目录与进程均未改动。`);
      await Promise.all([load(), onImported(result.imported.length)]);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h3 className="text-lg font-semibold text-ink">发现已部署目录</h3>
          <p className="text-sm text-ink-faint">扫描深度由部署根目录 deploy-manifest.yaml 的 discovery.depth 声明（默认 1）；不读取 .env，不接管进程。</p>
        </div>
        <Button variant="outline" size="sm" disabled={busy} onClick={() => void load()}>重新扫描</Button>
      </div>
      {preview?.warnings.length ? <Banner tone="warn">{preview.warnings.join("；")}</Banner> : null}
      {error ? <Banner tone="danger">{error}</Banner> : null}
      {notice ? <Banner tone="ok">{notice}</Banner> : null}
      {busy && !preview ? <Spinner size={20} /> : null}
      {preview && candidates.length === 0 ? (
        <Banner tone="warn">未发现候选目录。请确认 Cupbearer 配置 orchestration.deployment_roots 并重启服务。</Banner>
      ) : null}
      {preview?.report.roots.flatMap((root) => root.errors.map((message) => `${root.root}: ${message}`)).map((message) => <Banner tone="danger" key={message}>{message}</Banner>)}
      {preview?.report.roots.filter((root) => root.truncated).map((root) => <Banner tone="warn" key={root.root}>{root.root}: 目录数量达到扫描上限，结果已截断；请缩小部署根范围后重试。</Banner>)}
      {preview?.report.roots.map((root) => {
        const manifests = root.candidates.filter((candidate) => candidate.existing_manifest && !candidate.imported);
        const importable = manifests.filter((candidate) => candidate.importable).length;
        if (!manifests.length) return null;
        return (
          <Inset key={root.root} className="flex flex-wrap items-center justify-between gap-3 px-3 py-2">
            <div className="text-xs text-ink-muted">
              <div className="break-all font-mono">{root.root}</div>
              <div>发现深度 {root.discovery_depth} 层，识别到 {manifests.length} 份 deploy-manifest.yaml；仅导入有效的 manual/aapanel 只读清单。</div>
            </div>
            <Button size="sm" disabled={busy || importable === 0} onClick={() => void importManifests(root.root)}>一键导入可用 Manifest（{importable}/{manifests.length}）</Button>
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
                  <Badge tone={candidate.importable ? "ok" : "warn"}>{candidate.imported ? "已导入" : candidate.importable ? manifestCandidate ? "清单批量导入" : "可导入" : "需核对"}</Badge>
                </div>
                <div className="truncate font-mono text-xs text-ink-faint">{candidate.directory}</div>
              </div>
            </div>
            {manifestCandidate && candidate.settings && !candidate.imported ? (
              <Inset className="flex flex-wrap items-center justify-between gap-3 p-3">
                <div className="text-sm">
                  <p>当前配置 · {candidate.settings.config}</p>
                  <p>HTTP 端口 {candidate.settings.port}{candidate.settings.public_origin && ` · ${candidate.settings.public_origin}`}</p>
                </div>
                <Button disabled={busy || !candidate.importable} onClick={() => void adoptCurrent(root, candidate)}>
                  使用现有配置接管
                </Button>
              </Inset>
            ) : null}
            {manifestCandidate && candidate.settings_error && <p className="text-sm text-warn">{candidate.settings_error}</p>}
            {blocked ? <div className="text-sm text-warn">{candidate.blockers.join("；")}</div> : null}
            {!candidate.port ? <div className="text-sm text-warn">未探测到健康端点，可核对后手动填写。</div> : null}
            <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
              <Field label="项目名"><Input value={draft?.project ?? ""} disabled={busy || blocked || manifestCandidate} onChange={(event) => update(candidate.directory, { project: event.target.value })} /></Field>
              <Field label="显示名"><Input value={draft?.displayName ?? ""} disabled={busy || blocked || manifestCandidate} onChange={(event) => update(candidate.directory, { displayName: event.target.value })} /></Field>
              <Field label="只读管理归属">
                <select className="h-9 rounded border border-line bg-surface px-2 text-sm" value={draft?.manager ?? "manual"} disabled={busy || blocked || manifestCandidate} onChange={(event) => update(candidate.directory, { manager: event.target.value })}>
                  <option value="manual">manual（人工管理）</option>
                  <option value="aapanel">aapanel（面板管理）</option>
                </select>
              </Field>
              {!candidate.port ? <>
                <Field label="HTTP 端口"><Input value={draft?.port ?? ""} inputMode="numeric" disabled={busy || blocked || manifestCandidate} onChange={(event) => update(candidate.directory, { port: event.target.value.replace(/[^\d]/g, "") })} /></Field>
                <Field label="健康路径"><Input value={draft?.healthPath ?? "/healthz"} disabled={busy || blocked || manifestCandidate} onChange={(event) => update(candidate.directory, { healthPath: event.target.value })} /></Field>
                <Field label="期望状态码"><Input value={draft?.healthStatus ?? "200"} inputMode="numeric" disabled={busy || blocked || manifestCandidate} onChange={(event) => update(candidate.directory, { healthStatus: event.target.value.replace(/[^\d]/g, "") })} /></Field>
              </> : null}
            </div>
            {candidate.evidence.length ? <Inset className="px-3 py-2 text-xs text-ink-muted"><ul className="list-disc space-y-1 pl-4">{candidate.evidence.map((line, index) => <li key={index} className="break-all">{line}</li>)}</ul></Inset> : null}
          </Panel>
        );
      })}
      <Button disabled={busy || selected.length === 0} onClick={() => void importSelected()}>确认导入所选（{selected.length}）</Button>
    </section>
  );
}
