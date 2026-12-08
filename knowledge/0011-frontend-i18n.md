<!-- anchor-policy: archival -->
# 0011 — Frontend i18n (zh-CN + en)

## Status

Accepted (2026-12-08, author-approved decisions). Frontend implementation
landed; upstream HA-Cupbearer companion fields in progress (see Consequences).

## Context

The whole panel was Chinese-only hardcoded (~1300 lines across 28 frontend
source files; the Go layer also embedded Chinese in failure `message` fields
and in response data: blockers, validation reasons, field labels). The author
asked for i18n with these confirmed decisions:

- Languages: zh-CN (baseline/fallback) + en only.
- Library: `i18next` + `react-i18next` + `i18next-browser-languagedetector`.
- Backend failure responses: stable machine `code` only (no server-side
  locale negotiation); the frontend dictionary renders the text.
- Unknown codes (e.g. new upstream values): fall back to the raw backend
  text so no detail is lost.
- Detection: navigator language first visit, manual `LanguageToggle` after,
  persisted in localStorage.
- This service's own data-embedded strings: fully keyed (structured
  `Message{code, params, text}`).
- Upstream HA-Cupbearer (contract-covered surface): compatible extension —
  companion structured fields alongside the untouched Chinese strings;
  upstream text stays raw until those fields are consumed.

## Decision

- Frontend: namespaces `common / app / wizard / firstrun / orchestration /
  api / errors` under `frontend/src/i18n/locales/<lng>/<ns>.json`
  (`frontend/src/i18n/index.ts (i18n init)`); conventions in
  `frontend/src/i18n/CONVENTIONS.md`. Key sets are identical between zh-CN
  and en per namespace (109 error keys, 413 wizard, 315 firstrun, 153
  orchestration).
- Error handling: `requestEnvelope` resolves `errors:<code>` at throw time,
  so every existing `err.message` render site is localized without touching
  the views (`frontend/src/api.ts (failureFromEnvelope)`);
  `messageText()` does the same for data-embedded `BackendMessage` objects
  (`frontend/src/api.ts (messageText)`).
- Backend: `internal/models/message.go (Message)` carries
  `{code, params, text}`; blockers/labels/reasons switched from `string` to
  this type across settings/container/postsetup/gate-rejection surfaces.
  Failure envelopes without a code got five new registered codes
  (`invalid_bootstrap_request`, `cupbearer_unreachable`,
  `deploy_token_missing`, `unsupported_deploy_target`,
  `setup_state_failed`) — added to the MC-Contract error registry on
  2026-12-08 with author approval (this project itself remains outside
  contract coverage; the registry edit only extends the shared code list).
- Success-envelope Chinese `message`s were left as-is: the frontend never
  renders success messages (`requestEnvelope` returns only `data`).

## Consequences

- zh-CN stays the QA baseline: en misses fall back to Chinese via
  `defaultValue`, never to a bare key.
- Strings stored in React state at generation time (notices, wizard
  issue descriptors) re-translate on language switch only for the
  key+params descriptors; a few captured plain notices keep their original
  language until regenerated. Accepted.
- Upstream Chinese (preflight details, validation lines, run-step texts,
  discovery blockers) still renders verbatim until HA-Cupbearer ships its
  companion fields and this panel consumes them; the `errors` namespace is
  the single dictionary point for that follow-up.
- `frontend/dist` remains uncommitted; a production build must run
  `npm run build` (adds the i18next deps).
- The 0006 gap list is not closed by this entry; i18n was a new direction,
  not a listed gap.

## Evidence

- Commits (Cupbearer-WebUI): `36375ff` foundation, `b2fb30c` failure codes,
  `0fe1986` backend data keying, `b182a27` ApiError localization,
  `a9690e2`/`2db25cf`/`359171d` view extractions, `fa73929` Message
  consumption. MC-Contract `84a8eac` registry additions. HA-Cupbearer
  `e303c69` Message type.
- Cross-references: 0008 (wizard/plain-language errors), 0009-0010 (spec
  texts the keyed codes were derived from), 0007 (proxy contract
  reconciliation — unchanged semantics, additive `code` fields only).
