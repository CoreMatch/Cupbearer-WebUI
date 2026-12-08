// 采纳与恢复共用的同一张设置表。
//
// 规格 knowledge/0009-armorial-first-run.md §One settings form：
//   采纳读宿主上当前的服务配置，恢复读备份里带的服务配置；两者打开
//   的是同一张预填表单。完整的源配置可以在「零必填输入」的前提下直接
//   进入审查。每行显示字段名、生效值与来源徽标；凭据字段显示"使用既有"
//   与其来源，永不回显明文；重置一次编辑即恢复继承值；只有真正未解析
//   的必填字段才提示需要处理。
//
// 本组件是纯展示 + 受控表单：不发请求、不读本地存储、不自己保存状态。
// 所有变更都通过 onEditChange / onResetField 抛给调用方。

import { useId, useMemo } from "react";
import { useTranslation } from "react-i18next";
import { Badge, Banner, Button, Inset, Input, Panel } from "@ha/ui";
import { FieldSourceBadge } from "./FieldSourceBadge";
import { messageText } from "../api";
import type { FieldSource, ResolvedField } from "../api";

export type SharedSettingsFormProps = {
  /** 待配置的字段（已按来源解析过）。 */
  fields: ResolvedField[];
  /**
   * 操作员本次的显式编辑，键为字段的完整 path。
   * 表单自身不持有草稿，只读这里的值并把改动抛出去。
   */
  edits: Record<string, string>;
  /** 字段被改动：回调携带所属服务项目 ID、字段完整 path 与新值。 */
  onEditChange: (project: string, path: string, value: string) => void;
  /** 恢复继承值：清掉该字段的操作员显式编辑。 */
  onResetField: (project: string, path: string) => void;
  /** 禁用全部输入与操作（预览锁定、应用进行中……）。 */
  disabled?: boolean;
  /**
   * 可选：这张表覆盖的服务项目 ID。
   * 多服务场景请按服务分组渲染并显式传入；缺省时回调的项目 ID 为空串。
   */
  project?: string;
};

type FormRow = {
  field: ResolvedField;
  project: string;
  /** 未被操作员覆盖时的继承值。 */
  inherited: string;
  /** 当前生效值（操作员编辑优先）。 */
  effective: string;
  /** 是否存在操作员显式编辑。 */
  edited: boolean;
  /** 当前生效值的来源。 */
  source: FieldSource;
  /** 是否需要操作员处理（未解析且可编辑的必填项）。 */
  needsAttention: boolean;
  /** 是否可以在本表里直接编辑。 */
  editable: boolean;
};

// edits 的键可能不存在于字典里；用 hasOwnProperty 区分"没编辑过"与
// "编辑成了空串"（清空可选域名是一个明确的操作）。
function readEdit(edits: Record<string, string>, key: string): string | undefined {
  return Object.prototype.hasOwnProperty.call(edits, key) ? edits[key] : undefined;
}

// 字段级 project 是可选扩展（后端尚未提供时不必存在）；读取时做一次
// 结构收窄，避免把 unknown 泄漏到类型里。
function ownerProject(field: ResolvedField): string | undefined {
  const extended = field as ResolvedField & { project?: string };
  return typeof extended.project === "string" && extended.project ? extended.project : undefined;
}

export function SharedSettingsForm({
  fields,
  edits,
  onEditChange,
  onResetField,
  disabled = false,
  project: projectProp,
}: SharedSettingsFormProps) {
  const { t } = useTranslation("firstrun");
  const baseId = useId();

  const rows = useMemo<FormRow[]>(
    () =>
      fields.map((field) => {
        const editedValue = readEdit(edits, field.path);
        const edited = editedValue !== undefined;
        const inherited = field.value ?? "";
        const effective = edited ? editedValue : inherited;
        const project = ownerProject(field) ?? projectProp ?? "";
        return {
          field,
          project,
          inherited,
          effective,
          edited,
          // 操作员一改，来源即变成"操作员显式编辑"（四级优先级的第一级）。
          source: edited ? "operator_edit" : field.source,
          needsAttention: field.source === "unresolved" && field.overridable,
          // 凭据字段永不在这张表里回显或改写，只能整体"使用既有"。
          editable: field.overridable && !field.secret,
        };
      }),
    [fields, edits, projectProp],
  );

  // 按服务分组（一张表跨多个服务时给出分组标题）。
  const groups = useMemo(() => {
    const map = new Map<string, FormRow[]>();
    for (const row of rows) {
      const bucket = map.get(row.project);
      if (bucket) {
        bucket.push(row);
      } else {
        map.set(row.project, [row]);
      }
    }
    return [...map.entries()];
  }, [rows]);

  const pendingCount = rows.filter((row) => row.needsAttention).length;
  const editedCount = rows.filter((row) => row.edited).length;

  return (
    <div className="space-y-4">
      {rows.length === 0 ? (
        <Panel className="px-5 py-6 text-sm text-ink-muted">
          {t("settings.empty")}
        </Panel>
      ) : (
        <>
          {pendingCount > 0 ? (
            <Banner tone="warn">
              {t("settings.pendingBanner", { n: pendingCount })}
            </Banner>
          ) : (
            <Banner tone="ok">
              {t("settings.allResolvedBanner", {
                n: rows.length,
                edited: editedCount > 0 ? t("settings.editedPart", { n: editedCount }) : "",
              })}
            </Banner>
          )}

          {groups.map(([project, groupRows]) => (
            <section key={project || "ungrouped"} className="space-y-3">
              {groups.length > 1 ? (
                <h3 className="text-base font-bold text-ink">
                  {project ? t("settings.serviceGroup", { project }) : t("settings.ungrouped")}
                </h3>
              ) : null}

              {groupRows.map((row) => {
                const inputId = `${baseId}-${row.field.path}`;
                return (
                  <Inset key={row.field.path} className="px-5 py-4">
                    <div className="flex flex-wrap items-start justify-between gap-3">
                      <div className="min-w-0">
                        <div className="text-base font-semibold text-ink">{messageText(row.field.label)}</div>
                        <div className="break-all font-mono text-xs text-ink-faint">{row.field.path}</div>
                      </div>
                      <FieldSourceBadge source={row.source} origin={row.field.origin_code ? messageText({ code: row.field.origin_code, text: row.field.origin }) : row.field.origin} />
                    </div>

                    {row.field.secret ? (
                      <div className="mt-3 flex flex-wrap items-center gap-2">
                        <Badge tone="gold">{t("settings.useExisting")}</Badge>
                        <span className="text-sm text-ink-muted">
                          {t("settings.secretHint")}
                        </span>
                      </div>
                    ) : row.editable ? (
                      <div className="mt-3">
                        <label
                          htmlFor={inputId}
                          className="mb-2 block text-sm font-semibold uppercase tracking-wide text-ink-faint"
                        >
                          {t("settings.effectiveLabel")}
                        </label>
                        <Input
                          id={inputId}
                          value={row.effective}
                          disabled={disabled}
                          placeholder={t("settings.effectivePlaceholder")}
                          onChange={(event) => onEditChange(row.project, row.field.path, event.target.value)}
                        />
                      </div>
                    ) : (
                      <div className="mt-3 text-sm">
                        {t("settings.effectiveLine", { value: row.effective || t("shared.notSet") })}
                      </div>
                    )}

                    {row.edited ? (
                      <div className="mt-3 flex flex-wrap items-center gap-3 text-sm">
                        {row.field.secret ? null : (
                          <span className="text-ink-muted">
                            {t("settings.inheritedLine", { value: row.inherited || t("shared.emptyValue") })}
                          </span>
                        )}
                        <Button
                          size="sm"
                          variant="ghost"
                          disabled={disabled}
                          onClick={() => onResetField(row.project, row.field.path)}
                        >
                          {t("settings.resetButton")}
                        </Button>
                      </div>
                    ) : null}

                    {row.needsAttention ? (
                      <div className="mt-2 text-sm text-danger">
                        {t("settings.needsAttention")}
                      </div>
                    ) : null}

                    {!row.needsAttention && row.field.source === "unresolved" ? (
                      <div className="mt-2 text-sm text-ink-faint">
                        {t("settings.unresolvedReadonly")}
                      </div>
                    ) : null}
                  </Inset>
                );
              })}
            </section>
          ))}
        </>
      )}
    </div>
  );
}

export default SharedSettingsForm;
