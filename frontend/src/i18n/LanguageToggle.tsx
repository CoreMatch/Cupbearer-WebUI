import { Languages } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Button, Icon } from "@ha/ui";
import { setLang, type SupportedLang } from ".";

export default function LanguageToggle() {
  const { i18n, t } = useTranslation("common");
  const isZh = (i18n.resolvedLanguage ?? "zh-CN").startsWith("zh");
  const next: SupportedLang = isZh ? "en" : "zh-CN";

  return (
    <Button
      variant="ghost"
      size="sm"
      onClick={() => setLang(next)}
      title={t("switchLang")}
      aria-label={t("switchLang")}
    >
      <Icon as={Languages} size={16} />
      {isZh ? "EN" : "中文"}
    </Button>
  );
}
