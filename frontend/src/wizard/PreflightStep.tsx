import { useCallback, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { Badge, Banner, Button, Inset, Panel, Spinner } from "@ha/ui";
import { api, detailText, type CheckResult, type PreflightReport } from "../api";

// 第 5 步：预检。Cupbearer 的一次性前置检查（分级 blocker/warning）；
// 每个阻断项附"怎么办"，失败不只丢错误码。

export default function PreflightStep({ onResult }: { onResult: (passed: boolean) => void }) {
  const { t } = useTranslation("wizard");
  const [report, setReport] = useState<PreflightReport | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [running, setRunning] = useState(false);

  // 阻断项名 → 可执行的下一步。未命中的回落到通用指引（detail 本身带
  // 具体路径/端口，不吞细节）。
  function hintFor(blocker: CheckResult): string {
    const detail = detailText(blocker.detail, blocker.detail_code, blocker.detail_params);
    switch (blocker.name) {
      case "tinyvisor":
        return t("preflight.hintTinyvisor");
      case "install-root":
      case "version-dir":
      case "current-link":
      case "workdir":
        return t("preflight.hintPath", { detail });
      case "env-file":
        return t("preflight.hintEnvFile");
      case "port":
        return t("preflight.hintPort");
      case "disk-space":
        return t("preflight.hintDisk");
      case "artifact":
        return t("preflight.hintArtifact");
      case "smoke-secrets":
        return t("preflight.hintSmokeSecrets");
      case "dependency":
        return t("preflight.hintDependency");
      default:
        return t("preflight.hintDefault");
    }
  }

  const runPreflight = useCallback(async () => {
    setRunning(true);
    setError(null);
    try {
      const rep = await api.orchestrationPreflight();
      setReport(rep);
      onResult(rep.blockers.length === 0);
    } catch (err) {
      setReport(null);
      const message = err instanceof Error ? err.message : String(err);
      setError(message);
      onResult(false);
    } finally {
      setRunning(false);
    }
  }, [onResult]);

  useEffect(() => {
    void runPreflight();
  }, [runPreflight]);

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between gap-3">
        <p className="text-sm text-ink-muted">{t("preflight.intro")}</p>
        <Button variant="outline" size="sm" onClick={() => void runPreflight()} disabled={running}>
          {running ? <Spinner size={14} /> : null}
          {t("preflight.rerun")}
        </Button>
      </div>

      {error ? (
        <Banner tone="danger">
          <div>
            <div className="font-semibold">{t("preflight.unavailable")}</div>
            <div className="mt-1">{error}</div>
            <div className="mt-1 text-sm">{t("preflight.unavailableHint")}</div>
          </div>
        </Banner>
      ) : null}

      {running && !report ? <Spinner size={20} /> : null}

      {report ? (
        <>
          {report.blockers.length === 0 ? (
            <Banner tone="ok">
              {report.warnings.length > 0
                ? t("preflight.cleanWithWarnings", { n: report.warnings.length })
                : t("preflight.clean")}
            </Banner>
          ) : (
            <Banner tone="danger">{t("preflight.blockedBanner", { n: report.blockers.length })}</Banner>
          )}

          {report.blockers.length > 0 ? (
            <Panel className="p-5">
              <h3 className="mb-3 text-base font-bold text-danger">{t("preflight.blockersTitle", { n: report.blockers.length })}</h3>
              <div className="space-y-3">
                {report.blockers.map((blocker, index) => (
                  <Inset key={index} className="px-4 py-3">
                    <div className="flex flex-wrap items-center gap-2">
                      <Badge tone="danger">blocker</Badge>
                      <span className="font-mono font-semibold text-ink">
                        {blocker.project ? `${blocker.project} · ` : ""}
                        {blocker.name}
                      </span>
                    </div>
                    <div className="mt-1 break-words font-mono text-sm text-danger">{detailText(blocker.detail, blocker.detail_code, blocker.detail_params)}</div>
                    <div className="mt-2 text-sm text-ink">
                      <span className="font-semibold text-warn">{t("preflight.whatToDo")}</span>
                      {hintFor(blocker)}
                    </div>
                  </Inset>
                ))}
              </div>
            </Panel>
          ) : null}

          {report.warnings.length > 0 ? (
            <Panel className="p-5">
              <h3 className="mb-3 text-base font-bold text-warn">{t("preflight.warningsTitle", { n: report.warnings.length })}</h3>
              <div className="space-y-2">
                {report.warnings.map((warning, index) => (
                  <div key={index} className="flex items-start gap-2 text-sm">
                    <Badge tone="warn">warning</Badge>
                    <span className="font-mono text-ink">
                      {warning.project ? `${warning.project} · ` : ""}
                      {warning.name}
                    </span>
                    <span className="break-words font-mono text-ink-muted">{detailText(warning.detail, warning.detail_code, warning.detail_params)}</span>
                  </div>
                ))}
              </div>
            </Panel>
          ) : null}

          {report.blockers.length === 0 && report.warnings.length === 0 ? (
            <Panel className="p-5 text-sm text-ink-muted">
              {t("preflight.allPassed", { at: report.checked_at })}
            </Panel>
          ) : null}
        </>
      ) : null}
    </div>
  );
}
