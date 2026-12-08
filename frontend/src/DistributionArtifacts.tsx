import { useEffect, useState } from "react";
import { Badge, Banner, Button, Dialog, Field, Input, Spinner } from "@ha/ui";
import { api, type ArtifactStateAction, type DistributionArtifact, type DistributionCatalog } from "./api";

const actionLabels: Record<ArtifactStateAction, string> = {
  yank: "撤回版本",
  unyank: "取消撤回",
  deprecate: "安排下线",
  "cancel-deprecate": "取消下线",
};

const actionDetails: Record<ArtifactStateAction, string> = {
  yank: "撤回后，自动选版会跳过这个版本。已部署的服务继续运行。",
  unyank: "取消撤回后，版本将按当前宽限期状态参与自动选版。",
  deprecate: "版本立即退出自动选版。经过 7 天宽限期后，原站会清理该版本。",
  "cancel-deprecate": "取消计划下线。若版本仍处于撤回状态，自动选版会继续跳过它。",
};

function formatTime(value: string) {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
}

export default function DistributionArtifacts({ canManage }: { canManage: boolean }) {
  const [catalog, setCatalog] = useState<DistributionCatalog>();
  const [project, setProject] = useState("");
  const [channel, setChannel] = useState("release");
  const [cursor, setCursor] = useState("");
  const [reload, setReload] = useState(0);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [target, setTarget] = useState<{ version: string; action: ArtifactStateAction }>();
  const [adminToken, setAdminToken] = useState("");
  const [saving, setSaving] = useState(false);
  const [actionError, setActionError] = useState("");
  const [feedback, setFeedback] = useState("");

  useEffect(() => {
    const controller = new AbortController();
    const query = new URLSearchParams();
    if (project) {
      query.set("project", project);
      query.set("channel", channel);
      if (cursor) query.set("cursor", cursor);
    }
    setLoading(true);
    setError("");
    api.distributionArtifacts(query, controller.signal)
      .then((result) => {
        if (controller.signal.aborted) return;
        setCatalog(result);
        if (!project && result.projects.length > 0) setProject(result.projects[0]);
      })
      .catch((cause: Error) => {
        if (!controller.signal.aborted) setError(cause.message);
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => controller.abort();
  }, [project, channel, cursor, reload]);

  function openAction(artifact: DistributionArtifact, action: ArtifactStateAction) {
    setAdminToken("");
    setActionError("");
    setFeedback("");
    setTarget({ version: artifact.version, action });
  }

  function closeAction() {
    if (!saving) {
      setAdminToken("");
      setTarget(undefined);
    }
  }

  async function submitAction() {
    if (!target || saving || !adminToken.trim()) return;
    setSaving(true);
    setActionError("");
    try {
      await api.changeArtifactState(project, channel, target.version, target.action, adminToken.trim());
      setFeedback(`${target.version} · ${actionLabels[target.action]}成功`);
      setTarget(undefined);
      setReload((value) => value + 1);
    } catch (cause) {
      setActionError(cause instanceof Error ? cause.message : String(cause));
    } finally {
      setAdminToken("");
      setSaving(false);
    }
  }

  return (
    <div className="space-y-4 border-t border-edge pt-4">
      <div className="flex flex-wrap items-end gap-4">
        <Field label="项目">
          <select className="rounded border border-edge bg-base px-3 py-2" value={project}
            disabled={!catalog?.projects.length || Boolean(target)}
            onChange={(event) => { setLoading(true); setProject(event.target.value); setCursor(""); setFeedback(""); }}>
            {catalog?.projects.map((name) => <option key={name}>{name}</option>)}
          </select>
        </Field>
        <Field label="发布通道">
          <select className="rounded border border-edge bg-base px-3 py-2" value={channel}
            disabled={!project || Boolean(target)}
            onChange={(event) => { setLoading(true); setChannel(event.target.value); setCursor(""); setFeedback(""); }}>
            <option value="release">Release</option>
            <option value="candidate">Candidate</option>
            <option value="ci">CI</option>
          </select>
        </Field>
        <Button size="sm" variant="outline" onClick={() => setReload((value) => value + 1)} disabled={loading}>刷新产物</Button>
      </div>
      {feedback ? <div role="status" className="text-sm text-ink-muted">{feedback}</div> : null}
      {loading ? <Spinner /> : error ? <Banner tone="danger">{error}</Banner> : !catalog?.versions.length ? (
        <p className="text-sm text-ink-muted">{project ? "此通道暂无已发布产物。" : "此节点暂无项目。"}</p>
      ) : (
        <ul className="space-y-3">
          {catalog.versions.map((artifact) => (
            <li key={artifact.version} className="space-y-3 rounded border border-edge p-3">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div className="flex flex-wrap items-center gap-2">
                  <strong className="font-mono">{artifact.version}</strong>
                  {artifact.state.yanked ? <Badge tone="warn">已撤回</Badge> : null}
                  {artifact.state.grace ? <Badge tone="warn">待下线</Badge> : null}
                  {!artifact.state.yanked && !artifact.state.grace ? <Badge tone="ok">可选用</Badge> : null}
                  <span className="text-sm text-ink-muted">{formatTime(artifact.published_at)}</span>
                </div>
                {canManage ? <div className="flex flex-wrap gap-2">
                  <Button size="sm" variant="outline" onClick={() => openAction(artifact, artifact.state.yanked ? "unyank" : "yank")}>
                    {actionLabels[artifact.state.yanked ? "unyank" : "yank"]}
                  </Button>
                  <Button size="sm" variant="outline" onClick={() => openAction(artifact, artifact.state.grace ? "cancel-deprecate" : "deprecate")}>
                    {actionLabels[artifact.state.grace ? "cancel-deprecate" : "deprecate"]}
                  </Button>
                </div> : null}
              </div>
              {artifact.state.remove_at ? <p className="text-sm text-ink-muted">计划下线时间 {formatTime(artifact.state.remove_at)}</p> : null}
              <ul className="space-y-2 text-sm">
                {artifact.resources.map((file) => (
                  <li key={file.platform} className="break-all">
                    <div>{file.name} · {file.platform} · {file.size.toLocaleString()} B · {file.stored_locally ? "本节点有副本" : "本节点暂无副本"}</div>
                    <div className="font-mono text-ink-muted">{file.digest}</div>
                    <div className="font-mono text-ink-muted">{file.url}</div>
                  </li>
                ))}
              </ul>
            </li>
          ))}
        </ul>
      )}
      {!loading && !error && (cursor || catalog?.next_cursor) ? (
        <div className="flex flex-wrap gap-2">
          {cursor ? <Button size="sm" variant="outline" onClick={() => { setLoading(true); setCursor(""); }}>返回第一页</Button> : null}
          {catalog?.next_cursor ? <Button size="sm" variant="outline" onClick={() => { setLoading(true); setCursor(catalog.next_cursor); }}>下一页</Button> : null}
        </div>
      ) : null}
      <Dialog
        open={Boolean(target)}
        onClose={closeAction}
        title={target ? actionLabels[target.action] : ""}
        footer={<>
          <Button variant="ghost" onClick={closeAction} disabled={saving}>取消</Button>
          <Button variant="primary" onClick={() => void submitAction()} disabled={saving || !adminToken.trim()}>确认</Button>
        </>}
      >
        {target ? <div className="space-y-3">
          <p className="break-all font-mono">{project} / {channel} / {target.version}</p>
          <p>{actionDetails[target.action]}</p>
          <Field label="原站分发管理令牌">
            <Input type="password" autoComplete="off" value={adminToken} disabled={saving}
              onChange={(event) => setAdminToken(event.target.value)} />
          </Field>
          {actionError ? <Banner tone="danger">{actionError}</Banner> : null}
        </div> : null}
      </Dialog>
    </div>
  );
}
