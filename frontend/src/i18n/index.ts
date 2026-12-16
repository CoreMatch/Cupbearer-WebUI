import i18n from "i18next";
import LanguageDetector from "i18next-browser-languagedetector";
import { initReactI18next } from "react-i18next";

import zhCNApp from "./locales/zh-CN/app.json";
import zhCNCommon from "./locales/zh-CN/common.json";
import zhCNWizard from "./locales/zh-CN/wizard.json";
import zhCNFirstrun from "./locales/zh-CN/firstrun.json";
import zhCNOrchestration from "./locales/zh-CN/orchestration.json";
import zhCNApi from "./locales/zh-CN/api.json";
import zhCNErrors from "./locales/zh-CN/errors.json";
import zhCNMirror from "./locales/zh-CN/mirror.json";
import zhCNDelivery from "./locales/zh-CN/delivery.json";
import zhCNSites from "./locales/zh-CN/sites.json";
import enApp from "./locales/en/app.json";
import enCommon from "./locales/en/common.json";
import enWizard from "./locales/en/wizard.json";
import enFirstrun from "./locales/en/firstrun.json";
import enOrchestration from "./locales/en/orchestration.json";
import enApi from "./locales/en/api.json";
import enErrors from "./locales/en/errors.json";
import enMirror from "./locales/en/mirror.json";
import enDelivery from "./locales/en/delivery.json";
import enSites from "./locales/en/sites.json";

export const SUPPORTED_LANGS = ["zh-CN", "en"] as const;
export type SupportedLang = (typeof SUPPORTED_LANGS)[number];

export const NAMESPACES = [
  "common",
  "app",
  "wizard",
  "firstrun",
  "orchestration",
  "api",
  "errors",
  // 镜像专区与交付/快照视图（Phase E）自成一组命名空间。
  "mirror",
  "delivery",
  // 静态站点专区（Stage 4）。
  "sites",
] as const;

export const STORAGE_LANG_KEY = "cupbearer-webui.lang";

void i18n
  .use(LanguageDetector)
  .use(initReactI18next)
  .init({
    resources: {
      "zh-CN": {
        app: zhCNApp,
        common: zhCNCommon,
        wizard: zhCNWizard,
        firstrun: zhCNFirstrun,
        orchestration: zhCNOrchestration,
        api: zhCNApi,
        errors: zhCNErrors,
        mirror: zhCNMirror,
        delivery: zhCNDelivery,
        sites: zhCNSites,
      },
      en: {
        app: enApp,
        common: enCommon,
        wizard: enWizard,
        firstrun: enFirstrun,
        orchestration: enOrchestration,
        api: enApi,
        errors: enErrors,
        mirror: enMirror,
        delivery: enDelivery,
        sites: enSites,
      },
    },
    supportedLngs: SUPPORTED_LANGS,
    // zh-TW 等中文变体与其余未支持语言都经 fallbackLng 归一到 zh-CN。
    // 不要开 nonExplicitSupportedLngs：i18next 27.2.11 下它会让 zh-CN
    // 本身的键查找失败（t() 返回原始 key）。
    fallbackLng: "zh-CN",
    fallbackNS: "common",
    ns: [...NAMESPACES],
    defaultNS: "common",
    detection: {
      order: ["localStorage", "navigator"],
      lookupLocalStorage: STORAGE_LANG_KEY,
      caches: ["localStorage"],
    },
    interpolation: { escapeValue: false },
  });

function syncDocumentLang(lng: string) {
  document.documentElement.lang = lng.startsWith("zh") ? "zh-CN" : lng;
}

syncDocumentLang(i18n.resolvedLanguage ?? "zh-CN");
i18n.on("languageChanged", syncDocumentLang);

export function setLang(lng: SupportedLang) {
  void i18n.changeLanguage(lng);
}

export default i18n;
