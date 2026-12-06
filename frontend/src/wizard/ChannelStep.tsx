import { useEffect, useState } from "react";
import { Badge, Banner, Button, Inset, Panel } from "@ha/ui";
import { api, ApiError } from "../api";
import type { DeployPath, ReleaseChannel } from "./state";

// 第 2 步：全局发布通道（开荒必选）。
//   - 这是一个全局常驻值：一次选择作用于所有走 Grail 取件的裸金属项目，
//     不存在"某项目单独钦点通道"；
//   - "default" = 不覆盖，各项目沿用自家清单声明的渠道；
//   - 确认后立即写入后端常驻值，下次部署生效（不触发自动重部、
//     绝不回写任何项目仓库的 deploy-manifest.yaml）；
//   - Docker/容器路径不使用 Grail 渠道（产物走镜像）：容器链路下
//     candidate/ci 置灰，通道锁定为 Release。

const CHANNELS: { id: ReleaseChannel; name: string; summary: string; points: string[] }[] = [
  {
    id: "default",
    name: "默认（各项目清单声明）",
    summary: "不覆盖：每个项目沿用自家 deploy-manifest.yaml 里声明的 Grail 渠道。",
    points: ["保持清单原语义", "适合各项目渠道需求不一致的日常形态"],
  },
  {
    id: "release",
    name: "Release",
    summary: "全局覆盖为正式发布产物。",
    points: ["所有 Grail 取件项目统一走正式渠道", "容器路径唯一允许的通道"],
  },
  {
    id: "candidate",
    name: "Candidate",
    summary: "全局覆盖为候选（预发布）产物。",
    points: ["用于批量试用候选版本", "仅裸金属 Grail 链路可用"],
  },
  {
    id: "ci",
    name: "CI",
    summary: "全局覆盖为最新 CI 构建产物。",
    points: ["用于联调排障，随时可能不稳定", "仅裸金属 Grail 链路可用"],
  },
];

function failureMessage(err: unknown): string {
  if (err instanceof ApiError) {
    return err.message;
  }
  return err instanceof Error ? err.message : String(err);
}

export default function ChannelStep({
  path,
  channel,
  onChoose,
  onSaved,
}: {
  path: DeployPath | null;
  channel: ReleaseChannel | null;
  onChoose: (channel: ReleaseChannel) => void;
  onSaved: (saved: boolean) => void;
}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [saved, setSaved] = useState<ReleaseChannel | null>(null);
  const containerLocked = path === "container";

  // 容器链路：通道强制锁定 Release（含从旧持久化状态恢复的场景）。
  useEffect(() => {
    if (containerLocked && channel !== "release") {
      setSaved(null);
      onChoose("release");
      onSaved(false);
    }
  }, [containerLocked, channel, onChoose, onSaved]);

  function choose(id: ReleaseChannel) {
    if (containerLocked && id !== "release") {
      return;
    }
    setSaved(null);
    setError(null);
    onChoose(id);
  }

  async function confirm() {
    if (!channel) {
      return;
    }
    setBusy(true);
    setError(null);
    try {
      await api.releaseChannelSet(channel);
      setSaved(channel);
      onSaved(true);
    } catch (err) {
      setSaved(null);
      onSaved(false);
      setError(failureMessage(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="space-y-4">
      <Banner tone="info">
        全局发布通道是一个常驻值：开荒时必须显式选择一次，之后在"编排操作"页签仍可修改——
        但每次修改都是对全部 Grail 取件项目同时生效（下次部署生效，不回写任何项目清单）。
      </Banner>
      {containerLocked ? (
        <Banner tone="warn">
          Docker 通道仅限 Release：容器路径的产物是镜像引用，不使用 Grail 渠道；
          本向导在容器链路下将发布通道锁定为 Release，Candidate/CI 不可选。
        </Banner>
      ) : null}
      <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
        {CHANNELS.map((option) => {
          const disabled = containerLocked && option.id !== "release";
          const selected = channel === option.id && !disabled;
          return (
            <Panel
              key={option.id}
              className={`cursor-pointer p-6 transition-colors ${
                disabled
                  ? "border-edge opacity-40"
                  : selected
                    ? "border-accent"
                    : "hover:bg-raised"
              }`}
              onClick={() => {
                if (!disabled) choose(option.id);
              }}
              onKeyDown={(event) => {
                if (!disabled && (event.key === "Enter" || event.key === " ")) {
                  event.preventDefault();
                  choose(option.id);
                }
              }}
              role="radio"
              aria-checked={selected}
              aria-disabled={disabled}
              tabIndex={disabled ? -1 : 0}
            >
              <div className="mb-2 flex items-center gap-3">
                <span
                  className={`inline-block h-4 w-4 rounded-full border ${selected ? "border-accent bg-accent" : "border-edge-strong"}`}
                />
                <span className="text-lg font-bold text-ink">{option.name}</span>
                {selected ? <Badge tone="accent">已选择</Badge> : null}
                {disabled ? <Badge tone="neutral">容器路径不可用</Badge> : null}
              </div>
              <p className="mb-3 text-base leading-relaxed text-ink-muted">{option.summary}</p>
              <Inset className="px-4 py-3">
                <ul className="list-disc space-y-1 pl-5 text-sm text-ink-muted">
                  {option.points.map((point, index) => (
                    <li key={index}>{point}</li>
                  ))}
                </ul>
              </Inset>
            </Panel>
          );
        })}
      </div>
      <div className="flex flex-wrap items-center gap-4">
        <Button variant="primary" onClick={confirm} disabled={!channel || busy}>
          {busy ? "保存中…" : "确认并保存发布通道"}
        </Button>
        {saved && saved === channel ? (
          <span className="text-sm text-ok">已保存为全局常驻值：将在下次部署生效（不触发自动重部）。</span>
        ) : null}
      </div>
      {error ? <p className="text-sm text-danger">保存失败：{error}</p> : null}
    </div>
  );
}
