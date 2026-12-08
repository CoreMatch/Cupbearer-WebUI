import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { Badge, Banner, Button, Dialog, Field, Input, Spinner } from "@ha/ui";
import { api, type ArtifactStateAction, type DistributionArtifact, type DistributionCatalog } from "./api";

const ACTION_LABEL_KEYS: Record<ArtifactStateAction, string> = {
  yank: "artifactActions.yank",
  unyank: "artifactActions.unyank",
  deprecate: "artifactActions.deprecate",
  "cancel-deprecate": "artifactActions.cancelDeprecate",
};

const ACTION_DETAIL_KEYS: Record<ArtifactStateAction, string> = {
  yank: "artifactActions.yankDetail",
  unyank: "artifactActions.unyankDetail",
  deprecate: "artifactActions.deprecateDetail",
  "cancel-deprecate": "artifactActions.cancelDeprecateDetail",
};

function formatTime(value: string) {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
}

export default function DistributionArtifacts({ canManage }: { canManage: boolean }) {
  const { t } = useTranslation("orchestration");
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
      setFeedback(t("artifacts.feedback", { version: target.version, action: t(ACTION_LABEL_KEYS[target.action]) }));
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
        <Field label={t("artifacts.projectLabel")}>
          <select className="rounded border border-edge bg-base px-3 py-2" value={project}
            disabled={!catalog?.projects.length || Boolean(target)}
            onChange={(event) => { setLoading(true); setProject(event.target.value); setCursor(""); setFeedback(""); }}>
            {catalog?.projects.map((name) => <option key={name}>{name}</option>)}
          </select>
        </Field>
        <Field label={t("artifacts.channelLabel")}>
          <select className="rounded border border-edge bg-base px-3 py-2" value={channel}
            disabled={!project || Boolean(target)}
            onChange={(event) => { setLoading(true); setChannel(event.target.value); setCursor(""); setFeedback(""); }}>
            <option value="release">Release</option>
            <option value="candidate">Candidate</option>
            <option value="ci">CI</option>
          </select>
        </Field>
        <Button size="sm" variant="outline" onClick={() => setReload((value) => value + 1)} disabled={loading}>{t("artifacts.refresh")}</Button>
      </div>
      {feedback ? <div role="status" className="text-sm text-ink-muted">{feedback}</div> : null}
      {loading ? <Spinner /> : error ? <Banner tone="danger">{error}</Banner> : !catalog?.versions.length ? (
        <p className="text-sm text-ink-muted">{project ? t("artifacts.emptyChannel") : t("artifacts.emptyNode")}</p>
      ) : (
        <ul className="space-y-3">
          {catalog.versions.map((artifact) => (
            <li key={artifact.version} className="space-y-3 rounded border border-edge p-3">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div className="flex flex-wrap items-center gap-2">
                  <strong className="font-mono">{artifact.version}</strong>
                  {artifact.state.yanked ? <Badge tone="warn">{t("artifacts.yanked")}</Badge> : null}
                  {artifact.state.grace ? <Badge tone="warn">{t("artifacts.grace")}</Badge> : null}
                  {!artifact.state.yanked && !artifact.state.grace ? <Badge tone="ok">{t("artifacts.available")}</Badge> : null}
                  <span className="text-sm text-ink-muted">{formatTime(artifact.published_at)}</span>
                </div>
                {canManage ? <div className="flex flex-wrap gap-2">
                  <Button size="sm" variant="outline" onClick={() => openAction(artifact, artifact.state.yanked ? "unyank" : "yank")}>
                    {t(ACTION_LABEL_KEYS[artifact.state.yanked ? "unyank" : "yank"])}
                  </Button>
                  <Button size="sm" variant="outline" onClick={() => openAction(artifact, artifact.state.grace ? "cancel-deprecate" : "deprecate")}>
                    {t(ACTION_LABEL_KEYS[artifact.state.grace ? "cancel-deprecate" : "deprecate"])}
                  </Button>
                </div> : null}
              </div>
              {artifact.state.remove_at ? <p className="text-sm text-ink-muted">{t("artifacts.removeAt", { time: formatTime(artifact.state.remove_at) })}</p> : null}
              <ul className="space-y-2 text-sm">
                {artifact.resources.map((file) => (
                  <li key={file.platform} className="break-all">
                    <div>{file.name} · {file.platform} · {file.size.toLocaleString()} B · {file.stored_locally ? t("artifacts.hasCopy") : t("artifacts.noCopy")}</div>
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
          {cursor ? <Button size="sm" variant="outline" onClick={() => { setLoading(true); setCursor(""); }}>{t("artifacts.firstPage")}</Button> : null}
          {catalog?.next_cursor ? <Button size="sm" variant="outline" onClick={() => { setLoading(true); setCursor(catalog.next_cursor); }}>{t("artifacts.nextPage")}</Button> : null}
        </div>
      ) : null}
      <Dialog
        open={Boolean(target)}
        onClose={closeAction}
        title={target ? t(ACTION_LABEL_KEYS[target.action]) : ""}
        footer={<>
          <Button variant="ghost" onClick={closeAction} disabled={saving}>{t("common:cancel")}</Button>
          <Button variant="primary" onClick={() => void submitAction()} disabled={saving || !adminToken.trim()}>{t("actions.confirm")}</Button>
        </>}
      >
        {target ? <div className="space-y-3">
          <p className="break-all font-mono">{project} / {channel} / {target.version}</p>
          <p>{t(ACTION_DETAIL_KEYS[target.action])}</p>
          <Field label={t("artifacts.tokenLabel")}>
            <Input type="password" autoComplete="off" value={adminToken} disabled={saving}
              onChange={(event) => setAdminToken(event.target.value)} />
          </Field>
          {actionError ? <Banner tone="danger">{actionError}</Banner> : null}
        </div> : null}
      </Dialog>
    </div>
  );
}
