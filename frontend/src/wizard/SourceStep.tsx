import { useCallback, useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import {
  Badge,
  Banner,
  Button,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Field,
  Inset,
  Input,
  Panel,
  Spinner,
  Table,
  Td,
  Th,
  type BadgeTone,
} from "@ha/ui";
import { api, managerLabel, pairedMessages, type DeployManifests, type DeployValidation } from "../api";
import type { DeployPath } from "./state";
import DiscoverySection from "./DiscoverySection";

// 第 4 步：产物来源。展示每个项目声明的来源并解释四种来源的前置条件；
// 识别"清单缺位/校验失败"并给出可继续的路径（schema 位置 + 就地生成骨架）。
// 清单是声明式文件、属于各项目仓库——面板不代写仓库文件，骨架供复制落位。

type SourceGuideEntry = { sourceKey: string; sourceCode?: string };

const SOURCE_GUIDE: SourceGuideEntry[] = [
  { sourceKey: "localPath", sourceCode: "local_path" },
  { sourceKey: "ciRelease", sourceCode: "ci_release" },
  { sourceKey: "grail", sourceCode: "grail" },
  { sourceKey: "containerImage" },
];

function sourceTone(source: string): BadgeTone {
  if (!source) return "warn";
  if (source === "local_path" || source === "grail") return "ok";
  if (source === "ci_release") return "info";
  return "neutral";
}

// 依据现有清单的 source_path 推断扫描根（<root>/<repo>/deploy-manifest.yaml
// 的两级父目录），仅用于提示骨架文件该落在哪。
function inferScanRoots(manifests: DeployManifests | null): string[] {
  const roots = new Set<string>();
  for (const entry of manifests?.projects ?? []) {
    if (!entry.source_path) continue;
    const parts = entry.source_path.split("/").filter(Boolean);
    if (parts.length >= 3) {
      roots.add("/" + parts.slice(0, parts.length - 2).join("/"));
    }
  }
  return Array.from(roots).slice(0, 4);
}

function skeletonManifest(input: {
  project: string;
  port: string;
  installRoot: string;
  binary: string;
  localPath: string;
}): string {
  const port = input.port.trim() || "8080";
  const installRoot = input.installRoot.trim() || `/www/wwwroot/${input.project || "service"}`;
  const binary = input.binary.trim() || input.project || "service";
  const localPath =
    input.localPath.trim() || `/path/to/${binary}-linux-amd64`;
  return `# deploy-manifest v1 —— 向导生成的骨架：逐项核对后再使用。
# schema：HA-Cupbearer internal/manifest（knowledge/0002）；
# 参考任一现有项目仓库的 deploy-manifest.yaml。
manifest_version: 1
kind: service
project: ${input.project || "my-service"}
display_name: ${input.project || "My Service"}
# group 合法值：infra | core | satellite | build | ops | game | edge | web
group: edge
service_version: "0.1.0"

facts:
  ports:
    - name: http
      port: ${port}
      exposure: loopback
  health:
    http:
      port_name: http
      path: /healthz
      expect_status: 200
      timeout_seconds: 5
      interval_seconds: 30
      retries: 3
  depends_on: []
  migration:
    mode: none
  data_dirs:
    - ./data
  config:
    - path: config.yaml
      template_version: "1"

baremetal:
  process:
    manager: tinyvisor
  install:
    root: ${installRoot}
    binary_name: ${binary}
  artifact:
    source: local_path
    local_path: ${localPath}

container:
  enabled: false
`;
}

export default function SourceStep({ path }: { path: DeployPath | null }) {
  const { t } = useTranslation("wizard");
  const [manifests, setManifests] = useState<DeployManifests | null>(null);
  const [validation, setValidation] = useState<DeployValidation | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);

  const [skProject, setSkProject] = useState("");
  const [skPort, setSkPort] = useState("");
  const [skRoot, setSkRoot] = useState("");
  const [skBinary, setSkBinary] = useState("");
  const [skLocalPath, setSkLocalPath] = useState("");

  const load = useCallback(async () => {
    setError(null);
    try {
      const [ms, vd] = await Promise.all([api.orchestrationManifests(), api.orchestrationValidation()]);
      setManifests(ms);
      setValidation(vd);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const scanRoots = useMemo(() => inferScanRoots(manifests), [manifests]);
  const skeleton = useMemo(
    () =>
      skeletonManifest({ project: skProject, port: skPort, installRoot: skRoot, binary: skBinary, localPath: skLocalPath }),
    [skProject, skPort, skRoot, skBinary, skLocalPath]
  );

  async function copySkeleton() {
    try {
      await navigator.clipboard.writeText(skeleton);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 2000);
    } catch {
      setCopied(false);
    }
  }

  if (error) {
    return (
      <Banner tone="danger">
        <div>
          <div className="font-semibold">{t("sourceStep.readFailed")}</div>
          <div className="mt-1">{error}</div>
          <div className="mt-1 text-sm">{t("sourceStep.readFailedHint")}</div>
        </div>
        <Button variant="outline" size="sm" onClick={() => void load()}>
          {t("retry", { ns: "common" })}
        </Button>
      </Banner>
    );
  }

  if (!manifests) {
    return <Spinner size={20} />;
  }

  const missingManifest = manifests.count === 0;
  const invalid = validation !== null && !validation.ok;

  return (
    <div className="space-y-6">
      <DiscoverySection onImported={load} />

      {(missingManifest || invalid) && (
        <Banner tone={missingManifest ? "danger" : "warn"}>
          <div>
            <div className="font-semibold">
              {missingManifest ? t("sourceStep.noManifests") : t("sourceStep.manifestInvalid")}
            </div>
            <div className="mt-1">
              {t("sourceStep.manifestExplain")}
              {scanRoots.length > 0 ? (
                <code className="ml-1">{scanRoots.join("、")}</code>
              ) : (
                <span className="ml-1">{t("sourceStep.noScanRoots")}</span>
              )}
            </div>
          </div>
        </Banner>
      )}

      <section>
        <h3 className="mb-2 text-lg font-semibold text-ink">{t("sourceStep.declaredTitle")}</h3>
        {manifests.projects.length > 0 ? (
          <Panel>
            <Table>
              <thead>
                <tr>
                  <Th>{t("sourceStep.colProject")}</Th>
                  <Th>{t("sourceStep.colManager")}</Th>
                  <Th>{t("sourceStep.colSource")}</Th>
                  <Th>{t("sourceStep.colManifest")}</Th>
                </tr>
              </thead>
              <tbody>
                {manifests.projects.map((entry) => (
                  <tr key={entry.project}>
                    <Td>
                      <div className="font-semibold text-ink">{entry.display_name || entry.project}</div>
                      <div className="font-mono text-sm text-ink-faint">{entry.project}</div>
                    </Td>
                    <Td>
                      <Badge tone={entry.can_deploy ? "accent" : entry.kind === "service" ? "warn" : "neutral"}>
                        {managerLabel(entry.manager, entry.kind)}
                      </Badge>
                    </Td>
                    <Td>
                      {entry.kind === "external" ? (
                        <span className="text-sm text-ink-faint">{t("sourceStep.kindExternal")}</span>
                      ) : entry.kind === "plugin" ? (
                        <span className="text-sm text-ink-faint">{t("sourceStep.kindPlugin")}</span>
                      ) : entry.artifact_source ? (
                        <Badge tone={sourceTone(entry.artifact_source)}>{entry.artifact_source}</Badge>
                      ) : (
                        <Badge tone="warn">{t("sourceStep.undeclared")}</Badge>
                      )}
                    </Td>
                    <Td className="max-w-80 truncate font-mono text-sm text-ink-faint">{entry.source_path}</Td>
                  </tr>
                ))}
              </tbody>
            </Table>
          </Panel>
        ) : (
          <div className="text-sm text-ink-muted">{t("sourceStep.emptyList")}</div>
        )}
      </section>

      <section>
        <h3 className="mb-2 text-lg font-semibold text-ink">{t("sourceStep.guideTitle")}</h3>
        <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
          {SOURCE_GUIDE.map((guide) => (
            <Inset key={guide.sourceKey} className="px-4 py-3">
              <div className="font-semibold text-ink">
                {guide.sourceCode ?? t(`sourceStep.guide.${guide.sourceKey}.source`)}
              </div>
              <div className="text-sm text-ink-muted">{t(`sourceStep.guide.${guide.sourceKey}.when`)}</div>
              <div className="mt-1 text-sm text-ink-faint">{t(`sourceStep.guide.${guide.sourceKey}.prereq`)}</div>
            </Inset>
          ))}
        </div>
        {path === "container" ? (
          <p className="mt-2 text-sm text-ink-faint">{t("sourceStep.containerPathHint")}</p>
        ) : null}
      </section>

      {validation && validation.errors.length > 0 ? (
        <section>
          <h3 className="mb-2 text-lg font-semibold text-ink">{t("sourceStep.validationErrors", { n: validation.errors.length })}</h3>
          <Inset className="px-5 py-4">
            <ul className="list-disc space-y-1 pl-5 font-mono text-sm text-danger">
              {pairedMessages(validation.errors, validation.error_messages).map((line, index) => (
                <li key={index}>{line}</li>
              ))}
            </ul>
          </Inset>
        </section>
      ) : null}

      {validation && validation.warnings.length > 0 ? (
        <section>
          <h3 className="mb-2 text-lg font-semibold text-ink">{t("sourceStep.validationWarnings", { n: validation.warnings.length })}</h3>
          <Inset className="px-5 py-4">
            <ul className="list-disc space-y-1 pl-5 font-mono text-sm text-warn">
              {pairedMessages(validation.warnings, validation.warning_messages).map((line, index) => (
                <li key={index}>{line}</li>
              ))}
            </ul>
          </Inset>
        </section>
      ) : null}

      <section>
        <Collapsible>
          <CollapsibleTrigger className="text-base font-semibold text-ink hover:text-accent">
            {t("sourceStep.skeletonTitle")}
          </CollapsibleTrigger>
          <CollapsibleContent>
            <div className="mt-3 space-y-4">
              <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
                <Field label={t("sourceStep.fieldProject")}>
                  <Input value={skProject} onChange={(e) => setSkProject(e.target.value)} placeholder="my-service" />
                </Field>
                <Field label={t("sourceStep.fieldPort")}>
                  <Input value={skPort} onChange={(e) => setSkPort(e.target.value.replace(/[^\d]/g, ""))} placeholder="8080" />
                </Field>
                <Field label={t("sourceStep.fieldInstallRoot")}>
                  <Input value={skRoot} onChange={(e) => setSkRoot(e.target.value)} placeholder="/www/wwwroot/my-service" />
                </Field>
                <Field label={t("sourceStep.fieldBinary")}>
                  <Input value={skBinary} onChange={(e) => setSkBinary(e.target.value)} placeholder="my-service" />
                </Field>
                <Field label={t("sourceStep.fieldLocalPath")}>
                  <Input value={skLocalPath} onChange={(e) => setSkLocalPath(e.target.value)} placeholder="/path/to/my-service-linux-amd64" />
                </Field>
              </div>
              <Panel className="p-4">
                <pre className="max-h-96 overflow-auto whitespace-pre-wrap font-mono text-xs text-ink-muted">{skeleton}</pre>
              </Panel>
              <div className="flex flex-wrap items-center gap-3">
                <Button variant="outline" size="sm" onClick={() => void copySkeleton()}>
                  {copied ? t("sourceStep.copied") : t("sourceStep.copy")}
                </Button>
                <span className="text-sm text-ink-faint">
                  {t("sourceStep.placeHint", { roots: scanRoots.length > 0 ? t("sourceStep.placeScanRoots", { list: scanRoots.join("、") }) : "" })}
                </span>
              </div>
            </div>
          </CollapsibleContent>
        </Collapsible>
      </section>
    </div>
  );
}
