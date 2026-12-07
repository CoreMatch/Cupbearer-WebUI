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
  name: string;
  summary: string;
  transport: "server" | "upload";
};

const SOURCES: SourceOption[] = [
  {
    kind: "server_manifest_path",
    name: "服务器端清单路径",
    summary: "Cupbearer 宿主上的实例清单 / 单服务清单路径（必须在配置的导入根内）。",
    transport: "server",
  },
  {
    kind: "uploaded_manifest",
    name: "上传清单",
    summary: "从本机上传一份清单文件到服务端私有暂存区再检视；上传的清单无法访问本机上相邻的文件。",
    transport: "upload",
  },
  {
    kind: "server_archive_path",
    name: "服务器端归档路径",
    summary: "Cupbearer 宿主上的归档（ZIP / TAR）路径（必须在配置的导入根内）。",
    transport: "server",
  },
  {
    kind: "uploaded_archive",
    name: "上传归档",
    summary: "从本机上传归档到服务端私有暂存区再检视：包内的清单、服务目录与备份按相对路径解析。",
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
      setError("请填写服务器端路径。");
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
      setError("请先选择一个文件。");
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
          <h2 className="text-xl font-bold text-ink">开荒导入</h2>
          <p className="mt-1 text-sm text-ink-muted">
            四种显式来源（服务器端 / 上传 × 清单 / 归档）喂同一个检视器：内容相同就得到同一份清单。检视只是预览——不安装软件、不启动服务、不写数据库、不生成凭据。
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
                  <span className="text-base font-bold text-ink">{option.name}</span>
                  {selected ? <Badge tone="accent">已选择</Badge> : null}
                  <Badge tone="neutral">{option.transport === "server" ? "服务器端" : "上传"}</Badge>
                </div>
                <p className="mt-2 text-sm text-ink-muted">{option.summary}</p>
              </Panel>
            );
          })}
        </div>

        <Panel className="px-5 py-5">
          {transport === "server" ? (
            <div className="space-y-4">
              <Field label="服务器端路径（必须在配置的导入根内）">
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
              <Field label="导入根目录（服务器侧，可留空按路径推导）">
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
                {busy ? "检视中…" : "检视"}
              </Button>
            </div>
          ) : (
            <div className="space-y-4">
              <Field label="选择文件（清单或归档）">
                <Input
                  type="file"
                  onChange={(event) => {
                    setFile(event.target.files?.[0] ?? null);
                    resetInspection();
                  }}
                />
              </Field>
              <p className="text-sm text-ink-faint">
                上传只会把内容写进服务端的私有暂存区（预览期唯一的写盘位置）；检视随后在暂存区上进行，不会安装任何东西。
              </p>
              <Button variant="primary" disabled={busy} onClick={() => void uploadAndInspect()}>
                {busy ? "上传并检视中…" : "上传并检视"}
              </Button>
            </div>
          )}

          {error ? <p className="mt-3 text-sm text-danger">检视失败：{error}</p> : null}
          {busy ? <Spinner size={20} /> : null}
        </Panel>
      </section>

      <ImportInspector inventory={inventory} onSelectMode={selectMode} />

      {chosenMode && draftWritten ? (
        <Inset className="px-5 py-4">
          <div className="flex flex-wrap items-center gap-2">
            <Badge tone="accent">
              {chosenMode === "adopt" ? "已选择：采纳既有安装" : "已选择：恢复既有部署"}
            </Badge>
            <span className="text-sm text-ink-muted">分支已写进浏览器侧草稿，接下来在向导里继续。</span>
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
                  : "（无）"}
              </dd>
            </div>
            <div>
              <dt className="text-ink-faint">firstRun.source_root</dt>
              <dd className="break-all font-mono text-ink">{draftWritten.source_root || "（空）"}</dd>
            </div>
            <div>
              <dt className="text-ink-faint">firstRun.root_manifest_path</dt>
              <dd className="break-all font-mono text-ink">{draftWritten.root_manifest_path || "（空）"}</dd>
            </div>
          </dl>
          <div className="mt-3 flex flex-wrap items-center gap-3">
            <Button variant="primary" onClick={() => onContinueToWizard?.()}>
              继续开荒向导
            </Button>
            <span className="text-sm text-ink-faint">
              下一步在向导里完成：服务选择 → 网络与托管 → 审查并应用（应用才会真正写盘）。
            </span>
          </div>
        </Inset>
      ) : null}

      <section className="space-y-3">
        <Collapsible>
          <CollapsibleTrigger className="text-sm text-ink-faint hover:text-ink">
            旧版目录发现（保留的旧入口：扫描已部署目录并登记清单）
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
