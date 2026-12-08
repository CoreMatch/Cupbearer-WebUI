import { useCallback, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { Badge, Banner, Button, Panel, Spinner, Table, Td, Th } from "@ha/ui";
import { api, isDeployable, managerLabel, processManagerLabel, processManagers, type DeployManifests, type DeployStatusReport } from "../api";
import type { DeployPath } from "./state";

// 第 7 步：确认纳管项目的活跃版本与健康状态。

export default function HealthStep({ path }: { path: DeployPath | null }) {
  const { t } = useTranslation("wizard");
  const [manifests, setManifests] = useState<DeployManifests | null>(null);
  const [status, setStatus] = useState<DeployStatusReport | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);

  const load = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const [report, entries] = await Promise.all([api.orchestrationStatus(), api.orchestrationManifests()]);
      setStatus(report);
      setManifests(entries);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  if (loading && !status) {
    return <Spinner size={20} />;
  }

  if (error) {
    return (
      <Banner tone="danger">
        <div>
          <div className="font-semibold">{t("health.loadFailed")}</div>
          <div className="mt-1">{error}</div>
        </div>
        <Button variant="outline" size="sm" onClick={() => void load()}>
          {t("shared.retry")}
        </Button>
      </Banner>
    );
  }

  if (!status) {
    return null;
  }

  const managedEntries = new Map(manifests?.projects.filter(isDeployable).map((entry) => [entry.project, entry]));
  const managed = status.projects.filter((project) => managedEntries.has(project.project));
  const healthyCount = managed.filter((project) => project.healthy === true).length;
  const knownVersion = (project: DeployStatusReport["projects"][number]) => {
    const version = project.active_version;
    return Boolean(version && (
      version === project.declared_version ||
      managedEntries.get(project.project)?.available_versions?.includes(version)
    ));
  };
  const versionAligned = managed.filter(knownVersion).length;
  const allGood = managed.length > 0 && healthyCount === managed.length && versionAligned === managed.length;

  return (
    <div className="space-y-4">
      {managed.length === 0 ? (
        <Banner tone="warn">
          {path === "container" ? t("health.noManagedContainer") : t("health.noManagedBaremetal")}
        </Banner>
      ) : allGood ? (
        <Banner tone="ok">{t("health.allGood", { n: managed.length })}</Banner>
      ) : (
        <Banner tone="danger">
          {t("health.notAllReady", {
            healthy: healthyCount,
            total: managed.length,
            aligned: versionAligned,
          })}
        </Banner>
      )}

      {processManagers(status).filter(({ reachable }) => !reachable).map(({ manager }) => (
        <Banner key={manager} tone="warn">{t("health.daemonUnreachable", { name: processManagerLabel(manager) })}</Banner>
      ))}

      <Panel>
        <Table>
          <thead>
            <tr>
              <Th>{t("health.colProject")}</Th>
              <Th>{t("health.colManager")}</Th>
              <Th>{t("health.colDeclared")}</Th>
              <Th>{t("health.colActive")}</Th>
              <Th>{t("health.colProcess")}</Th>
              <Th>{t("health.colHealth")}</Th>
            </tr>
          </thead>
          <tbody>
            {status.projects.map((project, index) => (
              <tr key={project.project || index}>
                <Td>
                  <div className="font-semibold text-ink">{project.project || t("health.validationRow")}</div>
                  {project.detail ? (
                    <div className="mt-1 max-w-80 font-mono text-sm text-ink-faint">{project.detail}</div>
                  ) : null}
                </Td>
                <Td>
                  <Badge tone={project.foreign ? "warn" : managedEntries.has(project.project) ? "accent" : "neutral"}>
                    {managerLabel(project.manager, project.kind)}
                  </Badge>
                </Td>
                <Td className="font-mono">{project.declared_version || "—"}</Td>
                <Td className="font-mono">
                  {project.active_version || "—"}
                  {project.active_version && managedEntries.has(project.project) && !knownVersion(project) ? (
                    <Badge className="ml-2" tone="danger">
                      {t("health.misaligned")}
                    </Badge>
                  ) : null}
                </Td>
                <Td>{project.tinyvisor_state ? <Badge tone="info">{project.tinyvisor_state}</Badge> : "—"}</Td>
                <Td>
                  {project.healthy === undefined ? (
                    "—"
                  ) : project.healthy ? (
                    <Badge tone="ok">{t("health.healthy")}</Badge>
                  ) : (
                    <Badge tone="danger">{t("health.unhealthy")}</Badge>
                  )}
                </Td>
              </tr>
            ))}
          </tbody>
        </Table>
      </Panel>

      <div className="flex items-center gap-3">
        <Button variant="outline" size="sm" onClick={() => void load()}>
          {t("health.refresh")}
        </Button>
        <span className="text-sm text-ink-faint">{t("health.smokeNote")}</span>
      </div>
    </div>
  );
}
