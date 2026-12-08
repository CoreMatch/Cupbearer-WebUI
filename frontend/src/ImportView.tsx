// 开荒导入视图：四种显式来源 → 检视（预览）→ 采纳或恢复。
//
// 规格依据 knowledge/0009-armorial-first-run.md §Import, adoption and restore：
//   "Support four explicit inputs: server-side manifest path, uploaded manifest,
//   server-side archive path, uploaded archive. … Both transports feed one
//   inspector and return the same inventory for identical content."
//
// 边界（作者要求）：
//   - 预览期不得触发任何写操作：这里只做"上传到私有暂存区"与"检视"，
//     不安装软件、不启动服务、不写数据库、不生成凭据；
//   - 采纳 / 恢复的选择只写进浏览器侧草稿（firstRun.*），真正的写入发生在
//     向导的「审查并应用」步骤；
//   - 不臆造后端没有的能力：服务器端来源必须落在配置的导入根内（由后端
//     校验），上传的清单无法访问操作员电脑上的相邻文件。

import { useCallback, useMemo, useState } from "react";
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
} from "@ha/ui";
import { api, ApiError, type ImportInventory, type ImportSource, type ImportSourceKind, type OperationMode } from "./api";
import { ImportInspector } from "./firstrun";
import DiscoverySection from "./wizard/DiscoverySection";
import { loadWizardState, saveWizardState, type FirstRunDraft } from "./wizard/state";

export type ImportViewProps = {
  /** 旧版目录发现导入成功后通知上层（沿用既有回调语义）。 */
  onImported?: (count: number) => Promise<void>;
  /** 采纳 / 恢复之后：继续进入开荒向导（服务选择 → 网络与托管 → 审查并应用）。 */
  onContinueToWizard?: () => void;
};

type SourceOption = {
  kind: ImportSourceKind;
  /** firstrun 命名空间内的名称 / 摘要文案 key。 */
  nameKey: string;
  summaryKey: string;
  transport: "server" | "upload";
};

const SOURCES: SourceOption[] = [
  {
    kind: "server_manifest_path",
    nameKey: "importView.srcServerManifestName",
    summaryKey: "importView.srcServerManifestDesc",
    transport: "server",
  },
  {
    kind: "uploaded_manifest",
    nameKey: "importView.srcUploadedManifestName",
    summaryKey: "importView.srcUploadedManifestDesc",
    transport: "upload",
  },
  {
    kind: "server_archive_path",
    nameKey: "importView.srcServerArchiveName",
    summaryKey: "importView.srcServerArchiveDesc",
    transport: "server",
  },
  {
    kind: "uploaded_archive",
    nameKey: "importView.srcUploadedArchiveName",
    summaryKey: "importView.srcUploadedArchiveDesc",
    transport: "upload",
  },
];

function failureMessage(err: unknown): string {
  if (err instanceof ApiError) {
    return err.message;
  }
  return err instanceof Error ? err.message : String(err);
}

// 后端拒绝一次检视时，会把清单（连同拒绝原因）放在 data 段里返回。
// 这里做一次结构收窄，不使用 any。
function readInventory(value: unknown): ImportInventory | null {
  if (typeof value !== "object" || value === null) {
    return null;
  }
  if (!("source_kind" in value) || !("services" in value)) {
    return null;
  }
  return value as unknown as ImportInventory;
}

// 服务器端路径的上一级目录：作为导入根的默认值（可由操作员改）。
function parentDirectory(path: string): string {
  const trimmed = path.trim().replace(/\/+$/, "");
  const index = trimmed.lastIndexOf("/");
  if (index <= 0) {
    return "";
  }
  return trimmed.slice(0, index);
}

// 把草稿写回浏览器侧持久化状态（沿用向导的草稿存储，不引入新机制）。
// 选好分支后把向导的当前步骤挪到「服务选择」：导入分支的下一步本来就是
// 解析服务集合（规格 §Entry and navigation：服务选择必须排在任何会改动
// 的步骤之前）。
function persistFirstRunDraft(patch: Partial<FirstRunDraft>): void {
  const state = loadWizardState();
  saveWizardState({
    ...state,
    step: "services",
    firstRun: { ...state.firstRun, ...patch },
  });
}

export default function ImportView({ onImported, onContinueToWizard }: ImportViewProps) {
  const { t } = useTranslation("firstrun");
  const [kind, setKind] = useState<ImportSourceKind>("server_manifest_path");
  const [serverPath, setServerPath] = useState("");
  const [sourceRoot, setSourceRoot] = useState("");
  const [sourceRootTouched, setSourceRootTouched] = useState(false);
  const [file, setFile] = useState<File | null>(null);
  const [uploadId, setUploadId] = useState<string | null>(null);
  const [inventory, setInventory] = useState<ImportInventory | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [chosenMode, setChosenMode] = useState<OperationMode | null>(null);
  const [draftWritten, setDraftWritten] = useState<Partial<FirstRunDraft> | null>(null);

  const transport = useMemo(
    () => SOURCES.find((option) => option.kind === kind)?.transport ?? "server",
    [kind],
  );

  const effectiveSourceRoot = sourceRootTouched ? sourceRoot.trim() : parentDirectory(serverPath);

  const resetInspection = useCallback(() => {
    setInventory(null);
    setChosenMode(null);
    setDraftWritten(null);
    setUploadId(null);
    setError(null);
  }, []);

  function chooseKind(next: ImportSourceKind) {
    setKind(next);
    resetInspection();
  }

  async function inspectServerSource() {
    const path = serverPath.trim();
    if (!path) {
      setError(t("importView.needPath"));
      return;
    }
    setBusy(true);
    setError(null);
    setChosenMode(null);
    setDraftWritten(null);
    try {
      const next = await api.importInspect({ kind, path });
      setInventory(next);
    } catch (err) {
      const rejected = err instanceof ApiError ? readInventory(err.failure.data) : null;
      setInventory(rejected);
      setError(failureMessage(err));
    } finally {
      setBusy(false);
    }
  }

  async function uploadAndInspect() {
    if (!file) {
      setError(t("importView.needFile"));
      return;
    }
    setBusy(true);
    setError(null);
    setChosenMode(null);
    setDraftWritten(null);
    try {
      const upload = await api.importUpload(file);
      setUploadId(upload.upload_id);
      const next = await api.importInspect({ kind, upload_id: upload.upload_id });
      setInventory(next);
    } catch (err) {
      const rejected = err instanceof ApiError ? readInventory(err.failure.data) : null;
      setInventory(rejected);
      setError(failureMessage(err));
    } finally {
      setBusy(false);
    }
  }

  function selectMode(mode: OperationMode) {
    const source: ImportSource =
      transport === "server"
        ? { kind, path: serverPath.trim() }
        : { kind, upload_id: uploadId ?? "" };
    const patch: Partial<FirstRunDraft> = {
      mode,
      import_source: source,
      source_root: effectiveSourceRoot,
      // 服务器端清单路径即根实例清单；归档与上传的清单在包内，
      // 浏览器端不猜它在包内的路径。
      root_manifest_path: kind === "server_manifest_path" ? serverPath.trim() : "",
    };
    persistFirstRunDraft(patch);
    setChosenMode(mode);
    setDraftWritten(patch);
  }

  return (
    <div className="space-y-5">
      <section className="space-y-3">
        <div>
          <h2 className="text-xl font-bold text-ink">{t("importView.title")}</h2>
          <p className="mt-1 text-sm text-ink-muted">
            {t("importView.intro")}
          </p>
        </div>

        <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
          {SOURCES.map((option) => {
            const selected = kind === option.kind;
            return (
              <Panel
                key={option.kind}
                className={`cursor-pointer p-5 transition-colors ${selected ? "border-accent" : "hover:bg-raised"}`}
                onClick={() => chooseKind(option.kind)}
                onKeyDown={(event) => {
                  if (event.key === "Enter" || event.key === " ") {
                    event.preventDefault();
                    chooseKind(option.kind);
                  }
                }}
                role="radio"
                aria-checked={selected}
                tabIndex={0}
              >
                <div className="flex flex-wrap items-center gap-3">
                  <span
                    className={`inline-block h-4 w-4 rounded-full border ${
                      selected ? "border-accent bg-accent" : "border-edge-strong"
                    }`}
                  />
                  <span className="text-base font-bold text-ink">{t(option.nameKey)}</span>
                  {selected ? <Badge tone="accent">{t("importView.selectedBadge")}</Badge> : null}
                  <Badge tone="neutral">{option.transport === "server" ? t("importView.serverTransport") : t("importView.uploadTransport")}</Badge>
                </div>
                <p className="mt-2 text-sm text-ink-muted">{t(option.summaryKey)}</p>
              </Panel>
            );
          })}
        </div>

        <Panel className="px-5 py-5">
          {transport === "server" ? (
            <div className="space-y-4">
              <Field label={t("importView.serverPathLabel")}>
                <Input
                  value={serverPath}
                  placeholder={kind === "server_manifest_path" ? "/srv/armorial/instance-manifest.yaml" : "/srv/armorial/armorial.zip"}
                  onChange={(event) => {
                    setServerPath(event.target.value);
                    setSourceRootTouched(false);
                    resetInspection();
                  }}
                />
              </Field>
              <Field label={t("importView.sourceRootLabel")}>
                <Input
                  value={effectiveSourceRoot}
                  placeholder="/srv/armorial"
                  onChange={(event) => {
                    setSourceRoot(event.target.value);
                    setSourceRootTouched(true);
                    resetInspection();
                  }}
                />
              </Field>
              <Button variant="primary" disabled={busy} onClick={() => void inspectServerSource()}>
                {busy ? t("importView.inspecting") : t("importView.inspect")}
              </Button>
            </div>
          ) : (
            <div className="space-y-4">
              <Field label={t("importView.fileLabel")}>
                <Input
                  type="file"
                  onChange={(event) => {
                    setFile(event.target.files?.[0] ?? null);
                    resetInspection();
                  }}
                />
              </Field>
              <p className="text-sm text-ink-faint">
                {t("importView.uploadNote")}
              </p>
              <Button variant="primary" disabled={busy} onClick={() => void uploadAndInspect()}>
                {busy ? t("importView.uploadAndInspecting") : t("importView.uploadAndInspect")}
              </Button>
            </div>
          )}

          {error ? <p className="mt-3 text-sm text-danger">{t("importView.inspectFailed", { error })}</p> : null}
          {busy ? <Spinner size={20} /> : null}
        </Panel>
      </section>

      <ImportInspector inventory={inventory} onSelectMode={selectMode} />

      {chosenMode && draftWritten ? (
        <Inset className="px-5 py-4">
          <div className="flex flex-wrap items-center gap-2">
            <Badge tone="accent">
              {chosenMode === "adopt" ? t("importView.chosenAdopt") : t("importView.chosenRestore")}
            </Badge>
            <span className="text-sm text-ink-muted">{t("importView.draftWritten")}</span>
          </div>
          <dl className="mt-3 grid gap-2 text-sm md:grid-cols-2">
            <div>
              <dt className="text-ink-faint">firstRun.mode</dt>
              <dd className="font-mono text-ink">{draftWritten.mode}</dd>
            </div>
            <div>
              <dt className="text-ink-faint">firstRun.import_source</dt>
              <dd className="break-all font-mono text-ink">
                {draftWritten.import_source
                  ? `${draftWritten.import_source.kind}${
                      draftWritten.import_source.path
                        ? ` · ${draftWritten.import_source.path}`
                        : ""
                    }${
                      draftWritten.import_source.upload_id
                        ? ` · ${draftWritten.import_source.upload_id}`
                        : ""
                    }`
                  : t("shared.noneValue")}
              </dd>
            </div>
            <div>
              <dt className="text-ink-faint">firstRun.source_root</dt>
              <dd className="break-all font-mono text-ink">{draftWritten.source_root || t("shared.emptyValue")}</dd>
            </div>
            <div>
              <dt className="text-ink-faint">firstRun.root_manifest_path</dt>
              <dd className="break-all font-mono text-ink">{draftWritten.root_manifest_path || t("shared.emptyValue")}</dd>
            </div>
          </dl>
          <div className="mt-3 flex flex-wrap items-center gap-3">
            <Button variant="primary" onClick={() => onContinueToWizard?.()}>
              {t("importView.continueWizard")}
            </Button>
            <span className="text-sm text-ink-faint">
              {t("importView.nextSteps")}
            </span>
          </div>
        </Inset>
      ) : null}

      <section className="space-y-3">
        <Collapsible>
          <CollapsibleTrigger className="text-sm text-ink-faint hover:text-ink">
            {t("importView.legacyTrigger")}
          </CollapsibleTrigger>
          <CollapsibleContent>
            <div className="mt-3">
              <DiscoverySection onImported={onImported ?? (async () => undefined)} />
            </div>
          </CollapsibleContent>
        </Collapsible>
      </section>
    </div>
  );
}
