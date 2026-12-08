// 字段来源徽标：把「生效值从哪来」这件事讲清楚。
//
// 规格 knowledge/0009-armorial-first-run.md §One settings form：
//   解析每个可编辑字段时按降序优先级取一个值——
//     1) 操作员在本次草稿中的最新显式编辑；
//     2) 操作员根实例清单里的显式部署覆盖；
//     3) 从服务配置读到的值；
//     4) 该字段允许时的声明默认值。
//   四级都没解析出可用值才是 unresolved（只有这种才需要操作员处理）。
//
// 本组件是纯展示：无副作用、不发请求、不读本地存储。

import { useId } from "react";
import { useTranslation } from "react-i18next";
import { Badge, type BadgeTone } from "@ha/ui";
import i18n from "../i18n";
import type { FieldSource } from "../api";

export type FieldSourceBadgeProps = {
  /** 生效值来源（四级优先级 + 未解析）。 */
  source: FieldSource;
  /** 来源位置：配置文件路径或清单条目；给出时一并显示。 */
  origin?: string;
  className?: string;
};

// 来源 → 徽标配色。操作员显式编辑是唯一的"人主动为之"，用强调色；
// 未解析是唯一需要人处理的状态，用危险色。
const SOURCE_TONE: Record<FieldSource, BadgeTone> = {
  operator_edit: "accent",
  manifest_override: "info",
  service_config: "ok",
  declared_default: "neutral",
  unresolved: "danger",
};

// 来源 → 文案 key（firstrun 命名空间内）。
const SOURCE_LABEL_KEY: Record<FieldSource, string> = {
  operator_edit: "fieldSource.operatorEdit",
  manifest_override: "fieldSource.manifestOverride",
  service_config: "fieldSource.serviceConfig",
  declared_default: "fieldSource.declaredDefault",
  unresolved: "fieldSource.unresolved",
};

/** 来源的显示名；遇到后端给出的未知取值时回落为"未知来源"。 */
export function fieldSourceLabel(source: FieldSource): string {
  const key = SOURCE_LABEL_KEY[source];
  return key ? i18n.t(`firstrun:${key}`) : i18n.t("firstrun:fieldSource.unknown");
}

/** 来源对应的徽标配色。 */
export function fieldSourceTone(source: FieldSource): BadgeTone {
  return SOURCE_TONE[source] ?? "neutral";
}

export function FieldSourceBadge({ source, origin, className = "" }: FieldSourceBadgeProps) {
  const { t } = useTranslation("firstrun");
  const originId = useId();
  const label = fieldSourceLabel(source);

  return (
    <span className={`inline-flex flex-wrap items-center gap-2 ${className}`}>
      <Badge
        tone={fieldSourceTone(source)}
        strong={source === "operator_edit"}
        aria-describedby={origin ? originId : undefined}
      >
        {label}
      </Badge>
      {origin ? (
        <span
          id={originId}
          title={t("fieldSource.originTitle", { origin })}
          className="max-w-[22rem] truncate font-mono text-xs text-ink-faint"
        >
          {origin}
        </span>
      ) : null}
    </span>
  );
}

export default FieldSourceBadge;
