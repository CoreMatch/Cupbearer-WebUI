import { useCallback, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { Badge, Banner, Button, Field, Input, Spinner, Table, Td, Th, type BadgeTone } from "@ha/ui";
import {
  adoptSite,
  approveSite,
  applySite,
  describeApiError,
  getSite,
  listSites,
  messageText,
  retireSite,
  rollbackSite,
  uploadSiteCertificate,
  verifySite,
  ApiError,
  type DeployExecutionRecord,
  type SiteDetail,
  type SiteSummary,
  type SiteVerifyResult,
} from "./api";
import i18n from "./i18n";

// 静态站点专区（契约 cupbearer-webui 1.4.0 `/api/orchestration/sites*`，
// 提案 cupbearer-static-sites §4/§6/§8）：清单 → 详情（diff/审批范围/
// 发布/阻断项/执行记录/TLS 公共元数据）→ 操作员批准 → 应用/回滚/退役 →
// 证书上传与声明探针校验。所有变更经本进程代理，部署/操作员凭据由服务
// 端持有，浏览器不接触；采纳/退役/批准控件按 operator_configured 门控。

const GO_ZERO_TIME = "0001-01-01T00:00:00Z";

function formatTime(value?: string): string {
  if (!value || value === GO_ZERO_TIME) return "—";
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString(i18n.language, { hour12: false });
}

function stateTone(state: string): BadgeTone {
  if (state === "healthy") return "ok";
  if (state === "degraded") return "danger";
  if (state === "retired" || state === "unmanaged") return "neutral";
  return "warn";
}

function ownershipTone(ownership: string): BadgeTone {
  if (ownership === "owned") return "ok";
  if (ownership === "foreign") return "warn";
  return "neutral";
}

function executionTone(state: string): BadgeTone {
  if (state === "done" || state === "succeeded") return "ok";
  if (state === "failed") return "danger";
  return "accent";
}

// 证书到期预警窗口（提案 §6：展示到期告警与更换入口）。
const CERT_EXPIRY_WARN_MS = 30 * 24 * 60 * 60 * 1000;

export default function SitesView() {
  const { t } = useTranslation("sites");
  const [rows, setRows] = useState<SiteSummary[]>([]);
  const [operatorConfigured, setOperatorConfigured] = useState(false);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [reload, setReload] = useState(0);
  const [detail, setDetail] = useState<SiteDetail>();
  const [detailLoading, setDetailLoading] = useState(false);
  const [actionError, setActionError] = useState("");
  const [actionNotice, setActionNotice] = useState("");
  const [busy, setBusy] = useState(false);
  const [execution, setExecution] = useState<DeployExecutionRecord>();
  const [verify, setVerify] = useState<SiteVerifyResult>();
  const [comment, setComment] = useState("");
  // 采纳/退役共用的既有身份声明（panel_id 必填，绝不分配新 ID）。
  const [panelId, setPanelId] = useState("");
  const [expectedRoot, setExpectedRoot] = useState("");
  const [expectedDomains, setExpectedDomains] = useState("");
  // 证书表单：提交后立即清空，私钥不留组件态、不进任何浏览器存储。
  const [certPem, setCertPem] = useState("");
  const [keyPem, setKeyPem] = useState("");
  const [redirectHttps, setRedirectHttps] = useState(false);
  const [rollbackTo, setRollbackTo] = useState("");

  useEffect(() => {
    const controller = new AbortController();
    setLoading(true);
    setError("");
    listSites(controller.signal)
      .then((page) => {
        if (controller.signal.aborted) return;
        setRows(page.sites);
        setOperatorConfigured(page.operator_configured === true);
      })
      .catch((cause: unknown) => {
        if (!controller.signal.aborted) setError(describeApiError(cause));
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => controller.abort();
  }, [reload]);

  const open = useCallback(async (id: string) => {
    setDetailLoading(true);
    try {
      setDetail(await getSite(id));
    } catch (cause) {
      setActionError(describeApiError(cause));
    } finally {
      setDetailLoading(false);
    }
  }, []);

  function actionErrorText(cause: unknown): string {
    if (cause instanceof ApiError) {
      const code = cause.failure.code ?? "upstream_rejected";
      return `${describeApiError(cause)}（${code}）`;
    }
    return cause instanceof Error ? cause.message : String(cause);
  }

  // 采纳/退役：只推导待批准计划（只读比对），绝不直接变更归属。
  async function derivePlan(kind: "adopt" | "retire") {
    if (!detail || busy) return;
    const panel = Number(panelId);
    if (!Number.isInteger(panel) || panel < 1) {
      setActionError(t("identity.panelRequired"));
      return;
    }
    const domains = expectedDomains.split(/[,，\s]+/).map((item) => item.trim()).filter(Boolean);
    setBusy(true);
    setActionError("");
    setActionNotice("");
    try {
      const input = {
        panel_id: panel,
        expected_root: expectedRoot.trim() || undefined,
        expected_domains: domains.length ? domains : undefined,
      };
      if (kind === "adopt") {
        await adoptSite(detail.service_id, input);
      } else {
        await retireSite(detail.service_id, input);
      }
      await open(detail.service_id);
      setActionNotice(t(kind === "adopt" ? "identity.adoptDerived" : "identity.retireDerived"));
      setReload((value) => value + 1);
    } catch (cause) {
      await open(detail.service_id);
      setActionError(actionErrorText(cause));
    } finally {
      setBusy(false);
    }
  }

  async function approve() {
    if (!detail || busy) return;
    setBusy(true);
    setActionError("");
    setActionNotice("");
    try {
      // plan_digest 必须来自刚渲染的这份计划；上游发现计划已变会 409。
      await approveSite(detail.service_id, {
        plan_digest: planDigest,
        comment: comment.trim() || undefined,
      });
      setComment("");
      await open(detail.service_id);
      setReload((value) => value + 1);
    } catch (cause) {
      await open(detail.service_id);
      setActionError(actionErrorText(cause));
    } finally {
      setBusy(false);
    }
  }

  async function apply() {
    if (!detail || busy) return;
    setBusy(true);
    setActionError("");
    setActionNotice("");
    try {
      const result = await applySite(detail.service_id);
      setExecution(result.execution);
      await open(detail.service_id);
      setReload((value) => value + 1);
    } catch (cause) {
      setActionError(actionErrorText(cause));
    } finally {
      setBusy(false);
    }
  }

  async function rollback() {
    if (!detail || busy) return;
    setBusy(true);
    setActionError("");
    setActionNotice("");
    try {
      const result = await rollbackSite(detail.service_id, rollbackTo.trim() || undefined);
      setExecution(result.execution);
      await open(detail.service_id);
      setReload((value) => value + 1);
    } catch (cause) {
      setActionError(actionErrorText(cause));
    } finally {
      setBusy(false);
    }
  }

  async function runVerify() {
    if (!detail || busy) return;
    setBusy(true);
    setActionError("");
    setActionNotice("");
    try {
      setVerify(await verifySite(detail.service_id));
      await open(detail.service_id);
    } catch (cause) {
      setActionError(actionErrorText(cause));
    } finally {
      setBusy(false);
    }
  }

  // 证书安装（提案 §6「Forward once」）：取值后立即清空表单再发请求；
  // 响应丢失/连接中断时结果未知——引导按站点详情的执行记录与公共指纹
  // 确认，绝不自动重放私钥。
  async function submitCertificate() {
    if (!detail || busy) return;
    const cert = certPem;
    const key = keyPem;
    const redirect = redirectHttps;
    setCertPem("");
    setKeyPem("");
    setRedirectHttps(false);
    if (!cert.trim() || !key.trim()) {
      setActionError(t("certificate.pemRequired"));
      return;
    }
    setBusy(true);
    setActionError("");
    setActionNotice("");
    try {
      await uploadSiteCertificate(detail.service_id, {
        cert_pem: cert,
        key_pem: key,
        redirect_https: redirect || undefined,
      });
      await open(detail.service_id);
      setActionNotice(t("certificate.installed"));
      setReload((value) => value + 1);
    } catch (cause) {
      await open(detail.service_id);
      if (cause instanceof ApiError) {
        setActionError(actionErrorText(cause));
        if (cause.failure.code === "cupbearer_unreachable") {
          setActionNotice(t("certificate.lostResponse"));
        }
      } else {
        setActionError(t("certificate.lostResponse"));
      }
    } finally {
      setBusy(false);
    }
  }

  const planDigest = String(detail?.plan?.digest ?? detail?.approval?.plan_digest ?? "");
  const approvalRequired = detail?.approval?.required === true;
  const approved = detail?.approval?.approved === true;
  const tls = detail?.tls;
  const notAfter = tls?.not_after ? new Date(tls.not_after) : undefined;
  const certExpired = notAfter !== undefined && !Number.isNaN(notAfter.getTime()) && notAfter.getTime() < Date.now();
  const certExpiring = notAfter !== undefined && !Number.isNaN(notAfter.getTime())
    && !certExpired && notAfter.getTime() - Date.now() < CERT_EXPIRY_WARN_MS;

  return (
    <section className="space-y-4 rounded-lg border border-edge bg-panel p-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-xl font-bold text-ink">{t("title")}</h2>
          <p className="text-sm text-ink-muted">{t("intro")}</p>
        </div>
        <Button size="sm" variant="outline" onClick={() => setReload((value) => value + 1)} disabled={loading}>
          {t("refresh")}
        </Button>
      </div>

      {!operatorConfigured && !loading ? <Banner tone="warn">{t("operatorMissing")}</Banner> : null}
      {error ? <Banner tone="danger">{error}</Banner> : null}

      {loading ? <Spinner /> : !rows.length ? (
        <p className="text-sm text-ink-muted">{t("empty")}</p>
      ) : (
        <ul className="space-y-2">
          {rows.map((row) => (
            <li key={row.service_id} className="space-y-1 rounded border border-edge p-3">
              <div className="flex flex-wrap items-center gap-3">
                <button
                  type="button"
                  className="font-mono text-sm text-ink underline-offset-2 hover:underline"
                  onClick={() => { setExecution(undefined); setVerify(undefined); setActionError(""); setActionNotice(""); void open(row.service_id); }}
                >
                  {row.service_id}
                </button>
                <Badge tone={stateTone(row.state)}>{t(`states.${row.state}`, { defaultValue: row.state })}</Badge>
                <Badge tone={ownershipTone(row.ownership)}>{t(`ownership.${row.ownership}`, { defaultValue: row.ownership })}</Badge>
                <Badge tone="neutral">{t(`sources.${row.content_source}`, { defaultValue: row.content_source })}</Badge>
                {row.tls?.mode ? <Badge tone={row.tls.mode === "http" ? "neutral" : "info"}>{t(`tlsModes.${row.tls.mode}`, { defaultValue: row.tls.mode })}</Badge> : null}
              </div>
              <div className="flex flex-wrap gap-x-6 gap-y-1 text-sm text-ink-muted">
                <span>{t("list.panel")}: {row.panel_name ?? "—"}{row.panel_id ? ` (#${row.panel_id})` : ""}</span>
                <span>{t("list.domains")}: {[row.primary_domain, ...(row.aliases ?? [])].filter(Boolean).join(", ") || "—"}</span>
                <span className="break-all">{t("list.root")}: {row.install_root ?? "—"}</span>
                {row.active_release ? <span className="break-all font-mono text-xs">{t("list.release")}: {row.active_release}</span> : null}
                <span>{t("list.lastVerified")}: {formatTime(row.last_verified_at)}</span>
              </div>
              {row.pending_reason ? (
                <p className="text-sm text-warn">
                  {messageText({ code: row.pending_reason_code, params: row.pending_reason_params, text: row.pending_reason })}
                </p>
              ) : null}
            </li>
          ))}
        </ul>
      )}

      {detailLoading ? <Spinner /> : detail ? (
        <div className="space-y-4 border-t border-edge pt-4">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <h3 className="font-semibold text-ink">
              {t("detailTitle")} · <span className="font-mono text-sm">{detail.service_id}</span>
            </h3>
            <Button size="sm" variant="ghost" onClick={() => setDetail(undefined)}>{t("close")}</Button>
          </div>

          <div className="flex flex-wrap items-center gap-2 text-sm">
            <Badge tone={stateTone(detail.state)}>{t(`states.${detail.state}`, { defaultValue: detail.state })}</Badge>
            <Badge tone={ownershipTone(detail.ownership)}>{t(`ownership.${detail.ownership}`, { defaultValue: detail.ownership })}</Badge>
            <span className="text-ink-muted">{t("list.panel")}: {detail.panel_name ?? "—"}{detail.panel_id ? ` (#${detail.panel_id})` : ""}</span>
            <span className="text-ink-muted">{t("list.lastVerified")}: {formatTime(detail.last_verified_at)}</span>
          </div>
          {detail.pending_reason ? (
            <Banner tone="warn">{messageText({ code: detail.pending_reason_code, params: detail.pending_reason_params, text: detail.pending_reason })}</Banner>
          ) : null}

          {detail.blockers?.length ? (
            <div className="space-y-2">
              <h4 className="font-semibold text-ink">{t("blockers.title")}</h4>
              <p className="text-sm text-ink-muted">{t("blockers.intro")}</p>
              {detail.blockers.map((blocker, index) => (
                <Banner key={index} tone="danger">
                  {messageText({ code: blocker.code, params: blocker.params, text: blocker.detail })}
                </Banner>
              ))}
            </div>
          ) : null}

          <div className="space-y-2">
            <h4 className="font-semibold text-ink">{t("diff.title")}</h4>
            {detail.diff?.length ? (
              <Table>
                <thead>
                  <tr>
                    <Th>{t("diff.field")}</Th>
                    <Th>{t("diff.observed")}</Th>
                    <Th>{t("diff.desired")}</Th>
                    <Th>{t("diff.action")}</Th>
                  </tr>
                </thead>
                <tbody>
                  {detail.diff.map((entry, index) => (
                    <tr key={index}>
                      <Td className="font-mono text-xs">{entry.field ?? "—"}</Td>
                      <Td className="break-all text-xs">{entry.observed ?? "—"}</Td>
                      <Td className="break-all text-xs">{entry.desired ?? "—"}</Td>
                      <Td className="text-xs">{entry.action ?? "—"}</Td>
                    </tr>
                  ))}
                </tbody>
              </Table>
            ) : (
              <p className="text-sm text-ink-muted">{t("diff.empty")}</p>
            )}
          </div>

          <div className="space-y-2 rounded border border-edge p-3">
            <h4 className="font-semibold text-ink">{t("approval.title")}</h4>
            <p className="break-all font-mono text-xs text-ink-muted">{t("approval.planDigest")}: {planDigest || "—"}</p>
            {approved ? (
              <p className="text-sm">
                <Badge tone="ok">{t("approval.approved")}</Badge>
                {detail.approval?.approved_by ? <span className="ml-2 text-ink-muted">{detail.approval.approved_by} · {formatTime(detail.approval.approved_at)}</span> : null}
              </p>
            ) : approvalRequired ? (
              <div className="space-y-2">
                <Badge tone="warn">{t("approval.required")}</Badge>
                <Field label={t("approval.comment")}>
                  <Input value={comment} disabled={busy} placeholder={t("approval.commentHint")} onChange={(event) => setComment(event.target.value)} />
                </Field>
                <Button variant="primary" size="sm" disabled={busy || !planDigest || !operatorConfigured} onClick={() => void approve()}>
                  {t("approval.approve")}
                </Button>
                {!planDigest ? <p className="text-sm text-ink-muted">{t("approval.noPlan")}</p> : null}
                {!operatorConfigured ? <p className="text-sm text-warn">{t("operatorMissing")}</p> : null}
                <p className="text-sm text-ink-muted">{t("approval.staleHint")}</p>
              </div>
            ) : (
              <p className="text-sm text-ink-muted">{t("approval.noPlan")}</p>
            )}
            <Button variant="primary" size="sm" disabled={busy || (approvalRequired && !approved)} onClick={() => void apply()}>
              {t("approval.apply")}
            </Button>
          </div>

          {detail.releases?.length ? (
            <div className="space-y-2">
              <h4 className="font-semibold text-ink">{t("releases.title")}</h4>
              <ul className="space-y-1 text-sm">
                {detail.releases.map((release, index) => (
                  <li key={index} className="flex flex-wrap items-center gap-2">
                    <span className="break-all font-mono text-xs">{release.digest ?? "—"}</span>
                    {release.active ? <Badge tone="ok">{t("releases.active")}</Badge> : null}
                    <span className="text-xs text-ink-muted">{formatTime(release.verified_at)}{release.size_bytes !== undefined ? ` · ${release.size_bytes} ${t("releases.size")}` : ""}</span>
                  </li>
                ))}
              </ul>
            </div>
          ) : null}

          <div className="space-y-2 rounded border border-edge p-3">
            <h4 className="font-semibold text-ink">{t("rollback.title")}</h4>
            <p className="break-all font-mono text-xs text-ink-muted">
              {t("rollback.candidate")}: {detail.rollback_candidate || t("rollback.none")}
            </p>
            <div className="flex flex-wrap items-end gap-2">
              <Field label={t("rollback.target")}>
                <Input className="w-72 font-mono text-xs" value={rollbackTo} disabled={busy}
                  placeholder={detail.rollback_candidate || t("rollback.targetHint")}
                  onChange={(event) => setRollbackTo(event.target.value)} />
              </Field>
              <Button variant="outline" size="sm" disabled={busy || (!detail.rollback_candidate && !rollbackTo.trim())} onClick={() => void rollback()}>
                {t("rollback.run")}
              </Button>
            </div>
          </div>

          {execution ? (
            <div className="space-y-2 rounded border border-edge bg-base p-3 text-sm">
              <h4 className="font-semibold text-ink">{t("executions.title")} · <span className="font-mono text-xs">{execution.id}</span></h4>
              <p>
                {t("executions.state")}: <Badge tone={executionTone(execution.state)}>{execution.state}</Badge> · {formatTime(execution.started_at)}
              </p>
              {execution.state === "failed" ? <Banner tone="danger">{t("rollback.failedHint")}</Banner> : null}
              {execution.steps?.length ? (
                <ul className="list-disc pl-5 text-xs">
                  {execution.steps.map((step, index) => (
                    <li key={index}>{step.name ?? step.state ?? `#${index}`}{step.detail ? ` — ${step.detail}` : ""}</li>
                  ))}
                </ul>
              ) : null}
            </div>
          ) : null}

          {detail.executions?.length ? (
            <details className="text-sm">
              <summary className="cursor-pointer text-ink-muted">{t("executions.history", { count: detail.executions.length })}</summary>
              <ul className="mt-2 list-disc pl-5 text-xs">
                {detail.executions.map((item) => (
                  <li key={item.id}>{item.id} · {item.state} · {formatTime(item.started_at)}</li>
                ))}
              </ul>
            </details>
          ) : null}

          <div className="space-y-2 rounded border border-edge p-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h4 className="font-semibold text-ink">{t("verify.title")}</h4>
              <Button variant="outline" size="sm" disabled={busy} onClick={() => void runVerify()}>{t("verify.run")}</Button>
            </div>
            {verify ? (
              <div className="space-y-2">
                <p className="text-sm">
                  <Badge tone={verify.pass ? "ok" : "danger"}>{verify.pass ? t("verify.pass") : t("verify.fail")}</Badge>
                  <span className="ml-2 text-ink-muted">{t("verify.checkedAt")}: {formatTime(verify.checked_at)}</span>
                </p>
                {verify.results.length ? (
                  <Table>
                    <thead>
                      <tr>
                        <Th>{t("verify.host")}</Th>
                        <Th>{t("verify.path")}</Th>
                        <Th>{t("verify.expected")}</Th>
                        <Th>{t("verify.actual")}</Th>
                        <Th>{t("verify.content")}</Th>
                        <Th>{t("verify.pass")}</Th>
                      </tr>
                    </thead>
                    <tbody>
                      {verify.results.map((item, index) => (
                        <tr key={index}>
                          <Td className="text-xs">{item.host ?? "—"}</Td>
                          <Td className="font-mono text-xs">{item.path ?? "—"}</Td>
                          <Td className="text-xs">{item.expected_status ?? "—"}</Td>
                          <Td className="text-xs">{item.actual_status ?? "—"}</Td>
                          <Td className="text-xs">{item.content_match === undefined ? "—" : item.content_match ? "✓" : "✗"}</Td>
                          <Td className="text-xs">{item.pass ? "✓" : "✗"}{item.detail ? ` ${item.detail}` : ""}</Td>
                        </tr>
                      ))}
                    </tbody>
                  </Table>
                ) : null}
              </div>
            ) : null}
          </div>

          <div className="space-y-2 rounded border border-edge p-3">
            <h4 className="font-semibold text-ink">{t("tls.title")}</h4>
            {tls?.mode ? (
              <dl className="grid gap-x-8 gap-y-1 text-sm sm:grid-cols-2">
                <div><dt className="inline text-ink-muted">{t("tls.mode")}: </dt><dd className="inline">{t(`tlsModes.${tls.mode}`, { defaultValue: tls.mode })}</dd></div>
                <div><dt className="inline text-ink-muted">{t("tls.certRef")}: </dt><dd className="inline break-all font-mono text-xs">{tls.cert_ref ?? "—"}</dd></div>
                <div className="sm:col-span-2"><dt className="inline text-ink-muted">{t("tls.fingerprint")}: </dt><dd className="inline break-all font-mono text-xs">{tls.fingerprint ?? "—"}</dd></div>
                <div><dt className="inline text-ink-muted">{t("tls.issuer")}: </dt><dd className="inline break-all">{tls.issuer ?? "—"}</dd></div>
                <div><dt className="inline text-ink-muted">{t("tls.subject")}: </dt><dd className="inline break-all">{tls.subject ?? "—"}</dd></div>
                <div><dt className="inline text-ink-muted">{t("tls.names")}: </dt><dd className="inline break-all">{tls.names?.join(", ") ?? "—"}</dd></div>
                <div><dt className="inline text-ink-muted">{t("tls.redirect")}: </dt><dd className="inline">{tls.redirect_https ? "✓" : "✗"}</dd></div>
                <div><dt className="inline text-ink-muted">{t("tls.notBefore")}: </dt><dd className="inline">{formatTime(tls.not_before)}</dd></div>
                <div><dt className="inline text-ink-muted">{t("tls.notAfter")}: </dt><dd className="inline">{formatTime(tls.not_after)}</dd></div>
              </dl>
            ) : (
              <p className="text-sm text-ink-muted">{t("tls.httpOnly")}</p>
            )}
            {certExpired ? <Banner tone="danger">{t("tls.expired")}</Banner> : certExpiring ? <Banner tone="warn">{t("tls.expiring")}</Banner> : null}
          </div>

          <div className="space-y-2 rounded border border-edge p-3">
            <h4 className="font-semibold text-ink">{t("certificate.title")}</h4>
            <p className="text-sm text-ink-muted">{t("certificate.intro")}</p>
            <Field label={t("certificate.certPem")}>
              <textarea
                className="w-full rounded-md border border-edge bg-base p-2 font-mono text-xs text-ink"
                rows={4}
                value={certPem}
                disabled={busy}
                autoComplete="off"
                spellCheck={false}
                onChange={(event) => setCertPem(event.target.value)}
              />
            </Field>
            <Field label={t("certificate.keyPem")}>
              <textarea
                className="w-full rounded-md border border-edge bg-base p-2 font-mono text-xs text-ink"
                rows={4}
                value={keyPem}
                disabled={busy}
                autoComplete="off"
                spellCheck={false}
                onChange={(event) => setKeyPem(event.target.value)}
              />
            </Field>
            <label className="flex items-center gap-2 text-sm text-ink">
              <input type="checkbox" checked={redirectHttps} disabled={busy} onChange={(event) => setRedirectHttps(event.target.checked)} />
              {t("certificate.redirectHttps")}
            </label>
            <Button variant="primary" size="sm" disabled={busy} onClick={() => void submitCertificate()}>
              {t("certificate.submit")}
            </Button>
            <p className="text-sm text-ink-muted">{t("certificate.privacyNote")}</p>
          </div>

          <div className="space-y-2 rounded border border-edge p-3">
            <h4 className="font-semibold text-ink">{t("identity.title")}</h4>
            <p className="text-sm text-ink-muted">{t("identity.intro")}</p>
            <div className="flex flex-wrap gap-3">
              <Field label={t("identity.panelId")}>
                <Input className="w-32" value={panelId} disabled={busy} inputMode="numeric"
                  onChange={(event) => setPanelId(event.target.value.trim())} />
              </Field>
              <Field label={t("identity.expectedRoot")}>
                <Input className="w-64" value={expectedRoot} disabled={busy}
                  onChange={(event) => setExpectedRoot(event.target.value)} />
              </Field>
              <Field label={t("identity.expectedDomains")}>
                <Input className="w-64" value={expectedDomains} disabled={busy}
                  onChange={(event) => setExpectedDomains(event.target.value)} />
              </Field>
            </div>
            <div className="flex flex-wrap gap-2">
              <Button variant="outline" size="sm" disabled={busy || !operatorConfigured} onClick={() => void derivePlan("adopt")}>
                {t("identity.adopt")}
              </Button>
              <Button variant="outline" size="sm" disabled={busy || !operatorConfigured} onClick={() => void derivePlan("retire")}>
                {t("identity.retire")}
              </Button>
            </div>
            {!operatorConfigured ? <p className="text-sm text-warn">{t("operatorMissing")}</p> : null}
          </div>

          {actionNotice ? <Banner tone="warn">{actionNotice}</Banner> : null}
          {actionError ? <Banner tone="danger">{actionError}</Banner> : null}
        </div>
      ) : null}
    </section>
  );
}