import { useTranslation } from "react-i18next";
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
  const { t } = useTranslation("orchestration");
  const versions = entry.available_versions ?? [];
  const defaultTarget = entry.artifact_source === "grail" ? t("versionPicker.grailResolve") : entry.service_version;
  return (
    <div className="flex flex-wrap items-center gap-3 text-sm">
      <span className="font-mono text-ink-faint">{t("versionPicker.current", { version: active || "—" })}</span>
      {versions.length > 0 ? (
        <select
          aria-label={t("versionPicker.targetAria", { project: entry.project })}
          className="max-w-full rounded-md border border-edge bg-base px-2 py-1 font-mono text-ink disabled:opacity-60"
          disabled={disabled}
          value={value}
          onChange={(event) => onChange(event.target.value)}
        >
          <option value="">{t("versionPicker.defaultOption", { target: defaultTarget })}</option>
          {versions.map((version) => <option key={version} value={version}>{version}</option>)}
        </select>
      ) : (
        <span className="font-mono text-ink-faint">{t("versionPicker.defaultLabel", { target: defaultTarget })}</span>
      )}
    </div>
  );
}
