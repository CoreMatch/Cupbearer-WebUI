// 完成回执：把「这次开荒到底得到了什么」交给操作员。
//
// 规格 knowledge/0009-armorial-first-run.md §Completion and acceptance：
//   回执记录操作、确切选中的版本、数据校验、适用时的 SDK 构建修订号、
//   公开地址与托管归属；外部托管下要区分"文件就绪待交接"与"主页已验证"；
//   给操作员的是配置好的 Armorial 主页，绝不是 CB 登录页，也不是 SDK
//   Handler 控制端点；次要入口是「开荒后设置」。
//
// 本组件是纯展示：不发请求、不读本地存储、不触发任何副作用。

import { useMemo, useState } from "react";
import { Badge, Banner, Button, Inset, Panel } from "@ha/ui";
import { CircleCheck, Copy, ExternalLink, TriangleAlert } from "lucide-react";
import { hostingOwnerLabel } from "./ServiceSelectionList";
import { verifyOperationHomepage } from "../api";
import type { HomepageVerification } from "../api";
import type { OperationKind, OperationMode, Receipt } from "../api";

export type ReceiptViewProps = {
  /** 分支特定的完成回执。 */
  receipt: Receipt;
  /** 回执刷新回调（重新验证首页后把最新结果交回向导）。 */
  onVerification?: (result: HomepageVerification) => void;
};

const OPERATION_KIND_LABEL: Record<OperationKind, string> = {
  baremetal: "全新裸金属部署",
  import: "导入既有安装",
};

const OPERATION_MODE_LABEL: Record<OperationMode, string> = {
  adopt: "采纳既有安装",
  restore: "恢复既有部署",
};

/** 操作种类的中文名。 */
export function operationKindLabel(kind: OperationKind): string {
  return OPERATION_KIND_LABEL[kind] ?? "未知操作";
}

/** 操作模式的中文名；裸金属分支没有模式。 */
export function operationModeLabel(mode: OperationMode | ""): string {
  return mode ? OPERATION_MODE_LABEL[mode] ?? "未知模式" : "不适用（全新部署分支）";
}

// 粗判：主页地址里出现 SDK Handler 的字样时，提醒操作员核对。这只是提示，
// 真正的主页由服务端在回执里给出。
function looksLikeSdkHandlerControlEndpoint(url: string): boolean {
  const lowered = url.toLowerCase();
  return lowered.includes("sdk-handler") || lowered.includes("sdkhandler");
}

// formatTime 把回执时间戳呈现为本地可读时间；空值显示占位。
function formatTime(value?: string): string {
  if (!value || value.startsWith("0001-")) return "—";
  const parsed = new Date(value);
  if (Number.isNaN(parsed.getTime())) return value;
  return parsed.toLocaleString();
}

export function ReceiptView({ receipt, onVerification }: ReceiptViewProps) {
  const [verification, setVerification] = useState<HomepageVerification | null>(null);
  const [verifyPending, setVerifyPending] = useState(false);
  const [verifyError, setVerifyError] = useState("");
  const [copiedRoot, setCopiedRoot] = useState(false);
  const versions = useMemo(() => Object.entries(receipt.versions ?? {}), [receipt.versions]);
  const sdkRevisions = useMemo(
    () => Object.entries(receipt.sdk_build_revision ?? {}),
    [receipt.sdk_build_revision],
  );
  const serviceIds = receipt.service_ids ?? [];
  const dataVerified = receipt.data_verified ?? [];
  const degraded = receipt.degraded ?? [];

  const hostingOwner = receipt.hosting_owner;
  const isExternalHosting = hostingOwner === "external";
  const filesReady = receipt.files_ready_for_handoff === true;
  const homepageVerified = receipt.homepage_verified === true;
  const homepage = receipt.homepage ?? "";
  const homepageSuspicious = homepage.length > 0 && looksLikeSdkHandlerControlEndpoint(homepage);
  // 本地刚完成的验证优先于回执快照。
  const effectiveVerified = verification ? verification.homepage_verified : homepageVerified;
  const effectiveCheckedAt = verification?.homepage_checked_at ?? receipt.homepage_checked_at;
  const effectiveVerifiedAt = verification?.homepage_verified_at ?? receipt.homepage_verified_at;
  const effectiveNote = verification?.homepage_verify_note ?? receipt.homepage_verify_note;

  return (
    <div className="space-y-5">
      {/* 操作与模式 */}
      <Panel className="px-5 py-5">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex flex-wrap items-center gap-2">
            <h3 className="text-base font-bold text-ink">开荒完成回执</h3>
            <Badge tone="accent">{operationKindLabel(receipt.kind)}</Badge>
            <Badge tone="info">{operationModeLabel(receipt.mode)}</Badge>
          </div>
          <Badge tone="ok">
            <CircleCheck size={14} strokeWidth={2} aria-hidden />
            已完成
          </Badge>
        </div>
        <dl className="mt-3 grid gap-3 md:grid-cols-2">
          <div>
            <dt className="text-sm font-semibold uppercase tracking-wide text-ink-faint">操作 ID</dt>
            <dd className="mt-1 break-all font-mono text-sm text-ink">{receipt.operation_id}</dd>
          </div>
          <div>
            <dt className="text-sm font-semibold uppercase tracking-wide text-ink-faint">完成时间</dt>
            <dd className="mt-1 break-all font-mono text-sm text-ink">{receipt.completed_at}</dd>
          </div>
          <div>
            <dt className="text-sm font-semibold uppercase tracking-wide text-ink-faint">托管归属</dt>
            <dd className="mt-1 text-sm text-ink">
              {hostingOwner ? hostingOwnerLabel(hostingOwner) : "未记录"}
            </dd>
          </div>
          <div>
            <dt className="text-sm font-semibold uppercase tracking-wide text-ink-faint">公开地址</dt>
            <dd className="mt-1 break-all font-mono text-sm text-ink">
              {receipt.public_url || "（无）"}
            </dd>
          </div>
        </dl>
      </Panel>

      {/* 主页：给操作员的那一个 */}
      <div className="rounded-lg border border-accent/40 bg-accent/5 px-5 py-5">
        <div className="flex flex-wrap items-center gap-2">
          <h3 className="text-base font-bold text-ink">给操作员的主页</h3>
          {effectiveVerified ? <Badge tone="ok">主页已验证</Badge> : <Badge tone="warn">主页未验证</Badge>}
        </div>
        {homepage ? (
          <a
            href={homepage}
            target="_blank"
            rel="noreferrer noopener"
            className="mt-2 inline-flex items-center gap-2 break-all font-mono text-base text-accent underline"
          >
            {homepage}
            <ExternalLink size={16} strokeWidth={1.75} aria-hidden />
          </a>
        ) : (
          <p className="mt-2 text-sm text-ink-muted">回执没有给出主页地址。</p>
        )}
        <p className="mt-2 text-sm text-ink-muted">
          这是配置好的 Armorial 应用主页，不是 Cupbearer 登录页，也不是 SDK Handler
          控制端点；请把它交给操作员使用。
        </p>
        {homepageSuspicious ? (
          <div className="mt-3 flex items-start gap-2 rounded-md border border-warn/40 bg-warn/10 px-3 py-2 text-sm text-warn">
            <TriangleAlert size={16} strokeWidth={1.75} className="mt-0.5 shrink-0" aria-hidden />
            <span>这个地址看起来像 SDK Handler 的控制端点，请核对它确实是 Armorial 应用主页。</span>
          </div>
        ) : null}
      </div>

      {/* 接管缺口：已接管 · 缺少 <组件>（规格 §Adoption gaps） */}
      {(receipt.missing_components ?? []).length > 0 ? (
        <Panel className="border-warn/40 px-5 py-5">
          <div className="flex flex-wrap items-center gap-2">
            <h3 className="text-base font-bold text-ink">已接管 · 组件待补齐</h3>
            <Badge tone="warn">{receipt.missing_components!.length} 项缺口</Badge>
          </div>
          <div className="mt-3 space-y-2">
            {(receipt.missing_components ?? []).map((gap) => (
              <div
                key={gap.project}
                className="flex flex-wrap items-center gap-2 rounded-md border border-edge bg-base px-3 py-2 text-sm"
              >
                <span className="font-mono font-semibold text-ink">{gap.project}</span>
                <Badge tone="warn">
                  {gap.project === "ha-webui-sdkhandler" ? "缺少 SDK Handler" : "缺少组件"}
                </Badge>
                <span className="text-ink-muted">{gap.reason}</span>
              </div>
            ))}
          </div>
          <p className="mt-3 text-sm text-ink-muted">
            服务已按观察到的安装注册；关闭本回执不影响登记。用「补齐部署」开一份独立草稿，
            预选缺失组件与其必需依赖。
          </p>
        </Panel>
      ) : null}

      {/* 外部托管下的两种独立时间戳结果 + 动作 */}
      {isExternalHosting || (receipt.missing_components ?? []).length > 0 ? (
        <Panel className="px-5 py-5">
          <h3 className="text-base font-bold text-ink">外部托管交接状态</h3>
          <div className="mt-3 space-y-2">
            <div className="flex flex-wrap items-center gap-2 rounded-md border border-edge bg-base px-3 py-2 text-sm">
              <span className="font-semibold text-ink">静态文件已发布</span>
              {filesReady ? <Badge tone="ok">已发布</Badge> : <Badge tone="neutral">未发布</Badge>}
              <span className="text-ink-faint">时间：{formatTime(receipt.files_published_at)}</span>
              {receipt.published_root ? (
                <span className="break-all font-mono text-ink-muted">{receipt.published_root}</span>
              ) : null}
              {receipt.published_revision ? (
                <Badge tone="info">修订 {receipt.published_revision}</Badge>
              ) : null}
            </div>
            <div className="flex flex-wrap items-center gap-2 rounded-md border border-edge bg-base px-3 py-2 text-sm">
              <span className="font-semibold text-ink">
                {effectiveVerified ? "首页已验证" : "首页待验证"}
              </span>
              {effectiveVerified ? <Badge tone="ok">已验证</Badge> : <Badge tone="warn">待验证</Badge>}
              <span className="text-ink-faint">最近检查：{formatTime(effectiveCheckedAt)}</span>
              {effectiveVerified ? (
                <span className="text-ink-faint">验证通过：{formatTime(effectiveVerifiedAt)}</span>
              ) : null}
            </div>
            {effectiveNote ? (
              <p className="text-sm text-ink-muted">最近一次验证结论：{effectiveNote}</p>
            ) : null}
            {filesReady && !effectiveVerified ? (
              <p className="text-sm text-warn">
                当前只有「静态文件已发布」：产物已备好，但主页尚未验证通过。
              </p>
            ) : null}
            {verifyError ? <p className="text-sm text-warn">验证请求失败：{verifyError}</p> : null}
          </div>
          <div className="mt-3 flex flex-wrap items-center gap-2">
            {receipt.published_root ? (
              <Button
                variant="outline"
                onClick={() => {
                  void navigator.clipboard?.writeText(receipt.published_root ?? "").then(() => {
                    setCopiedRoot(true);
                    window.setTimeout(() => setCopiedRoot(false), 2000);
                  });
                }}
              >
                <Copy size={14} strokeWidth={2} aria-hidden />
                {copiedRoot ? "已复制" : "复制网站根目录"}
              </Button>
            ) : null}
            {homepage ? (
              <a
                href={homepage}
                target="_blank"
                rel="noreferrer noopener"
                className="inline-flex items-center gap-1 rounded-md border border-edge bg-base px-3 py-1.5 text-sm text-accent"
              >
                访问 Armorial 首页
                <ExternalLink size={14} strokeWidth={2} aria-hidden />
              </a>
            ) : null}
            {homepage ? (
              <Button
                variant="outline"
                disabled={verifyPending}
                onClick={() => {
                  setVerifyPending(true);
                  setVerifyError("");
                  verifyOperationHomepage(receipt.operation_id)
                    .then((result) => {
                      setVerification(result);
                      onVerification?.(result);
                    })
                    .catch((error: unknown) => {
                      setVerifyError(error instanceof Error ? error.message : String(error));
                    })
                    .finally(() => setVerifyPending(false));
                }}
              >
                {verifyPending ? "验证中…" : "重新验证首页"}
              </Button>
            ) : null}
          </div>
        </Panel>
      ) : null}

      {/* 选中的版本与服务 */}
      <Panel className="px-5 py-5">
        <h3 className="text-base font-bold text-ink">确切选中的版本</h3>
        {versions.length === 0 ? (
          <p className="mt-3 text-sm text-ink-muted">回执没有记录版本。</p>
        ) : (
          <div className="mt-3 space-y-2">
            {versions.map(([project, version]) => (
              <div
                key={project}
                className="flex flex-wrap items-center gap-2 rounded-md border border-edge bg-base px-3 py-2 text-sm"
              >
                <span className="font-mono text-ink">{project}</span>
                <span className="font-mono text-ink-muted">{version}</span>
              </div>
            ))}
          </div>
        )}
        {serviceIds.length > 0 ? (
          <div className="mt-3 flex flex-wrap items-center gap-2 text-sm">
            <span className="text-ink-faint">服务 ID：</span>
            {serviceIds.map((id) => (
              <Badge key={id} tone="neutral">
                {id}
              </Badge>
            ))}
          </div>
        ) : null}
      </Panel>

      {/* 数据校验与 SDK 构建修订 */}
      <div className="grid gap-4 lg:grid-cols-2">
        <Panel className="px-5 py-5">
          <h3 className="text-base font-bold text-ink">数据校验（{dataVerified.length}）</h3>
          {dataVerified.length === 0 ? (
            <p className="mt-3 text-sm text-ink-muted">本次操作没有数据校验项。</p>
          ) : (
            <ul className="mt-3 space-y-1 text-sm text-ink-muted">
              {dataVerified.map((item, index) => (
                <li key={`${item}-${index}`} className="break-words">
                  {item}
                </li>
              ))}
            </ul>
          )}
        </Panel>

        <Panel className="px-5 py-5">
          <h3 className="text-base font-bold text-ink">SDK 构建修订（{sdkRevisions.length}）</h3>
          {sdkRevisions.length === 0 ? (
            <p className="mt-3 text-sm text-ink-muted">本次操作没有 SDK 构建修订。</p>
          ) : (
            <div className="mt-3 space-y-2">
              {sdkRevisions.map(([identity, revision]) => (
                <div
                  key={identity}
                  className="flex flex-wrap items-center gap-2 rounded-md border border-edge bg-base px-3 py-2 text-sm"
                >
                  <span className="break-all font-mono text-ink">{identity}</span>
                  <span className="break-all font-mono text-ink-muted">{revision}</span>
                </div>
              ))}
            </div>
          )}
        </Panel>
      </div>

      {/* 降级项 */}
      {degraded.length > 0 ? (
        <Banner tone="warn">
          <div className="font-semibold">降级项（{degraded.length}）</div>
          <ul className="mt-2 space-y-1">
            {degraded.map((item, index) => (
              <li key={`${item}-${index}`} className="break-words text-sm">
                {item}
              </li>
            ))}
          </ul>
        </Banner>
      ) : null}

      {/* 次要入口与返回导航（导航由调用方接线） */}
      <Inset className="px-5 py-4">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="text-sm text-ink-muted">
            次要入口：<span className="font-semibold text-ink">开荒后设置</span>
            （该页面的设置项尚未设计；返回导航由向导接线）
          </div>
        </div>
      </Inset>
    </div>
  );
}

export default ReceiptView;
