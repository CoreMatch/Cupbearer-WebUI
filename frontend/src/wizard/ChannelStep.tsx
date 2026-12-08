import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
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

const CHANNEL_OPTIONS: ReleaseChannel[] = ["default", "release", "candidate", "ci"];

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
  const { t } = useTranslation("wizard");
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
      <Banner tone="info">{t("channel.banner")}</Banner>
      {containerLocked ? <Banner tone="warn">{t("channel.containerLockedBanner")}</Banner> : null}
      <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
        {CHANNEL_OPTIONS.map((id) => {
          const disabled = containerLocked && id !== "release";
          const selected = channel === id && !disabled;
          const points = t(`channel.${id}.points`, { returnObjects: true }) as unknown as string[];
          return (
            <Panel
              key={id}
              className={`cursor-pointer p-6 transition-colors ${
                disabled
                  ? "border-edge opacity-40"
                  : selected
                    ? "border-accent"
                    : "hover:bg-raised"
              }`}
              onClick={() => {
                if (!disabled) choose(id);
              }}
              onKeyDown={(event) => {
                if (!disabled && (event.key === "Enter" || event.key === " ")) {
                  event.preventDefault();
                  choose(id);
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
                <span className="text-lg font-bold text-ink">{t(`channel.${id}.name`)}</span>
                {selected ? <Badge tone="accent">{t("shared.selected")}</Badge> : null}
                {disabled ? <Badge tone="neutral">{t("channel.unavailableBadge")}</Badge> : null}
              </div>
              <p className="mb-3 text-base leading-relaxed text-ink-muted">{t(`channel.${id}.summary`)}</p>
              <Inset className="px-4 py-3">
                <ul className="list-disc space-y-1 pl-5 text-sm text-ink-muted">
                  {points.map((point, index) => (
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
          {busy ? t("channel.saving") : t("channel.confirm")}
        </Button>
        {saved && saved === channel ? (
          <span className="text-sm text-ok">{t("channel.savedNote")}</span>
        ) : null}
      </div>
      {error ? <p className="text-sm text-danger">{t("channel.saveFailed", { error })}</p> : null}
    </div>
  );
}
