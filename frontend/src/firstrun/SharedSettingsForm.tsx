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
import { Badge, Banner, Button, Inset, Input, Panel } from "@ha/ui";
import { FieldSourceBadge } from "./FieldSourceBadge";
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
          没有需要配置的字段：来源配置已完整解析，可直接进入审查。
        </Panel>
      ) : (
        <>
          {pendingCount > 0 ? (
            <Banner tone="warn">
              还有 {pendingCount} 个必填字段没有解析出可用值，填好之后再继续；其余字段不受影响。
            </Banner>
          ) : (
            <Banner tone="ok">
              全部 {rows.length} 个字段均已解析，可在零必填输入的情况下继续
              {editedCount > 0 ? `；当前有 ${editedCount} 处操作员显式编辑` : ""}。
            </Banner>
          )}

          {groups.map(([project, groupRows]) => (
            <section key={project || "ungrouped"} className="space-y-3">
              {groups.length > 1 ? (
                <h3 className="text-base font-bold text-ink">
                  {project ? `服务 ${project}` : "未归属服务的字段"}
                </h3>
              ) : null}

              {groupRows.map((row) => {
                const inputId = `${baseId}-${row.field.path}`;
                return (
                  <Inset key={row.field.path} className="px-5 py-4">
                    <div className="flex flex-wrap items-start justify-between gap-3">
                      <div className="min-w-0">
                        <div className="text-base font-semibold text-ink">{row.field.label}</div>
                        <div className="break-all font-mono text-xs text-ink-faint">{row.field.path}</div>
                      </div>
                      <FieldSourceBadge source={row.source} origin={row.field.origin} />
                    </div>

                    {row.field.secret ? (
                      <div className="mt-3 flex flex-wrap items-center gap-2">
                        <Badge tone="gold">使用既有</Badge>
                        <span className="text-sm text-ink-muted">
                          凭据字段永不回显明文；保持不动即保留既有密钥。凭据轮换走独立的轮换流程。
                        </span>
                      </div>
                    ) : row.editable ? (
                      <div className="mt-3">
                        <label
                          htmlFor={inputId}
                          className="mb-2 block text-sm font-semibold uppercase tracking-wide text-ink-faint"
                        >
                          生效值
                        </label>
                        <Input
                          id={inputId}
                          value={row.effective}
                          disabled={disabled}
                          placeholder="留空表示不设置该值"
                          onChange={(event) => onEditChange(row.project, row.field.path, event.target.value)}
                        />
                      </div>
                    ) : (
                      <div className="mt-3 text-sm">
                        <span className="text-ink-faint">生效值：</span>
                        <span className="font-mono text-ink">{row.effective || "（未设置）"}</span>
                        <span className="ml-2 text-ink-faint">（不可编辑）</span>
                      </div>
                    )}

                    {row.edited ? (
                      <div className="mt-3 flex flex-wrap items-center gap-3 text-sm">
                        {row.field.secret ? null : (
                          <span className="text-ink-muted">
                            继承值：<span className="font-mono text-ink-faint">{row.inherited || "（空）"}</span>
                          </span>
                        )}
                        <Button
                          size="sm"
                          variant="ghost"
                          disabled={disabled}
                          onClick={() => onResetField(row.project, row.field.path)}
                        >
                          恢复继承值
                        </Button>
                      </div>
                    ) : null}

                    {row.needsAttention ? (
                      <div className="mt-2 text-sm text-danger">
                        需处理：该项尚未解析出可用值，请填写后再继续。
                      </div>
                    ) : null}

                    {!row.needsAttention && row.field.source === "unresolved" ? (
                      <div className="mt-2 text-sm text-ink-faint">
                        该项未解析且不可编辑，请检查开发者清单与根实例清单。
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
