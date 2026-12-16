# i18n Conventions (Cupbearer-WebUI frontend)

- Stack: `i18next` + `react-i18next` + `i18next-browser-languagedetector`.
  Baseline language is `zh-CN`（fallback），second language `en`.
- Namespaces: `common`, `app`, `wizard`, `firstrun`, `orchestration`, `api`,
  `errors`, `mirror`, `delivery`, `sites`. Locale files:
  `src/i18n/locales/<lng>/<ns>.json`. Edit only your
  assigned namespace files; `src/i18n/index.ts` already registers them.
- Components: `const { t } = useTranslation("<ns>")`; key lookup is
  ns-internal (`t("section.key")`). Non-component modules (e.g. `api.ts`)
  import the singleton: `import i18n from "../i18n"` and call
  `i18n.t("api:key")`.
- Key style: lowerCamel, grouped by screen/section, max 2 levels deep
  (`channelStep.title`, not `wizard.channel.step.title`).
- Interpolation: `t("runs.count", { n })` + `"Showing {{n}} runs"`. Never
  concatenate partial sentences across languages.
- Lists: keep ordered JSON arrays under one key (`"steps": ["...", "..."]`)
  and index them, rather than step1/step2 keys.
- Chinese stays verbatim in `zh-CN` files (it is the QA baseline); `en`
  files carry the translation. Both files must have identical key sets.
- Backend failure responses carry a stable snake_case `code`
  (MC-Contract error registry). `ApiError.failure.code` is translated via
  the `errors` namespace (`errors:<code>`); when the code is missing or not
  in the dictionary, fall back to the raw backend `message`. Do not
  translate data-embedded strings (blockers, upstream logs) — those render
  verbatim until backend codes land.
- Do not extract: code comments, log-only strings, test fixtures.
- Language switch: `LanguageToggle` in the header; detection order is
  localStorage → navigator; persisted under
  `cupbearer-webui.lang`.
