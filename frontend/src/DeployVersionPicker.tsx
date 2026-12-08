import type { DeployManifestEntry } from "./api";

export default function DeployVersionPicker({
  entry,
  active,
  value,
  onChange,
  disabled,
}: {
  entry: DeployManifestEntry;
  active?: string;
  value: string;
  onChange: (version: string) => void;
  disabled: boolean;
}) {
  const versions = entry.available_versions ?? [];
  const defaultTarget = entry.artifact_source === "grail" ? "按 Grail 清单解析" : entry.service_version;
  return (
    <div className="flex flex-wrap items-center gap-3 text-sm">
      <span className="font-mono text-ink-faint">当前 {active || "—"}</span>
      {versions.length > 0 ? (
        <select
          aria-label={`${entry.project} 目标版本`}
          className="max-w-full rounded-md border border-edge bg-base px-2 py-1 font-mono text-ink disabled:opacity-60"
          disabled={disabled}
          value={value}
          onChange={(event) => onChange(event.target.value)}
        >
          <option value="">默认版本 · {defaultTarget}</option>
          {versions.map((version) => <option key={version} value={version}>{version}</option>)}
        </select>
      ) : (
        <span className="font-mono text-ink-faint">默认 {defaultTarget}</span>
      )}
    </div>
  );
}
