import { useTranslation } from "react-i18next";
import { Badge, Banner, Inset, Panel } from "@ha/ui";
import type { DeployPath } from "./state";

// 第 1 步：部署路径显式单选。一次部署只走一条路径——选完后向导只渲染
// 对应链路（初始化目标、预检范围、执行入口都随之收窄）。

const PATH_OPTIONS: DeployPath[] = ["baremetal", "container"];

export default function PathStep({
  path,
  onChoose,
}: {
  path: DeployPath | null;
  onChoose: (path: DeployPath) => void;
}) {
  const { t } = useTranslation("wizard");

  return (
    <div className="space-y-4">
      <Banner tone="info">{t("path.banner")}</Banner>
      <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
        {PATH_OPTIONS.map((id) => {
          const selected = path === id;
          const points = t(`path.${id}.points`, { returnObjects: true }) as unknown as string[];
          return (
            <Panel
              key={id}
              className={`cursor-pointer p-6 transition-colors ${selected ? "border-accent" : "hover:bg-raised"}`}
              onClick={() => onChoose(id)}
              onKeyDown={(event) => {
                if (event.key === "Enter" || event.key === " ") {
                  event.preventDefault();
                  onChoose(id);
                }
              }}
              role="radio"
              aria-checked={selected}
              tabIndex={0}
            >
              <div className="mb-2 flex items-center gap-3">
                <span
                  className={`inline-block h-4 w-4 rounded-full border ${selected ? "border-accent bg-accent" : "border-edge-strong"}`}
                />
                <span className="text-lg font-bold text-ink">{t(`path.${id}.name`)}</span>
                {selected ? <Badge tone="accent">{t("shared.selected")}</Badge> : null}
              </div>
              <p className="mb-3 text-base leading-relaxed text-ink-muted">{t(`path.${id}.summary`)}</p>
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
    </div>
  );
}
