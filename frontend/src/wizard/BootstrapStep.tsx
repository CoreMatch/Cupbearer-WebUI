import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Trans, useTranslation } from "react-i18next";
import {
  Badge,
  Banner,
  Button,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Field,
  Inset,
  Input,
  Panel,
  Spinner,
  type BadgeTone,
} from "@ha/ui";
import {
  api,
  ApiError,
  detailText,
  pairedMessages,
  type BootstrapInfra,
  type BootstrapInfraInstance,
  type BootstrapPlan,
  type BootstrapRun,
  type BootstrapStatus,
  type CredentialHint,
  type CredentialHintsReport,
} from "../api";
import type { DbPolicy, DeployPath, WizardState } from "./state";

// 第 3 步：密钥与初始化。完全复用 Cupbearer bootstrap 层的幂等能力
//（plan/run，重跑即续跑）——本组件不另写一套。与旧单页表单的区别：
//   - 渲染目标由第 1 步的部署路径单选决定（不再双勾选）；
//   - 人填的输入经向导状态持久化（刷新/重开不丢）；
//   - 既有库/账号冲突的处置（skip/reuse/takeover）在这里显式选择，
//     探测结论与运行结果都可见（契约 1.6.0）。

export type BootstrapInputsState = WizardState["bootstrapInputs"];

// 三种处置的展示定义。默认 skip：最保守——不动任何既有对象；
// 探测不到冲突时该选择不生效（照常创建），所以默认它不会挡住首次初始化。
// 词条在 bootstrap.policy.<id>.name / .summary；破坏性标记是数据，留在代码里。
const DB_POLICY_IDS: DbPolicy[] = ["skip", "reuse", "takeover"];
const DESTRUCTIVE_POLICIES: DbPolicy[] = ["takeover"];

type PublicUrlKey = "hrpauth" | "frontend" | "ygg" | "haskinproxy" | "winnerproxy" | "webui";

// 六个对外地址的本机默认值，一律 = 回环 + 配置模板默认端口，不编造数字。
// 端口的单一事实源（改动须同步这里与 knowledge/0008 的记载）：
//   HA-Cupbearer/internal/bootstrap/render.go 变量字典 ——
//   HRPAUTH_PORT=2778、YGG_PORT=2770、HASKINPROXY_PORT=2702、
//   WINNERPROXY_PORT=2777、CUPBEARER_WEBUI_PORT=2771、WEBUI_PORT=8080；
//   与 Cupbearer/deploy/.env.example、deploy/docker-compose.yml 的默认一致。
// 生产部署把这些换成真实域名（可带反向代理路径，如 YGG 挂在 /yggdrasil-api）。
// 标签、用途、演练提示与占位符走 publicUrl.<key>.* 词条。
const PUBLIC_URL_FIELDS: { key: PublicUrlKey; defaultUrl: string }[] = [
  { key: "hrpauth", defaultUrl: "http://127.0.0.1:2778" },
  { key: "frontend", defaultUrl: "http://127.0.0.1:8080" },
  { key: "ygg", defaultUrl: "http://127.0.0.1:2770" },
  { key: "haskinproxy", defaultUrl: "http://127.0.0.1:2702" },
  { key: "winnerproxy", defaultUrl: "http://127.0.0.1:2777" },
  { key: "webui", defaultUrl: "http://127.0.0.1:2771" },
];

// 判定一个对外地址的形态：空 / 非法 / 本机回环（演练）/ 公网域名。
// 回环 + 端口是合法的本地演练形态，与公网域名走不同分支——别让"本地能跑"
// 的人被域名格式校验挡住。
function classifyUrl(value: string): "empty" | "invalid" | "local" | "public" {
  const s = value.trim();
  if (!s) return "empty";
  if (!/^https?:\/\/.+/i.test(s)) return "invalid";
  try {
    const host = new URL(s).hostname;
    if (host === "127.0.0.1" || host === "localhost" || host === "::1" || host === "[::1]" || host === "0.0.0.0") {
      return "local";
    }
    return "public";
  } catch {
    return "invalid";
  }
}

// 后端分项校验错误（数据）：有则逐字段展示，无则回落整条错误。message 带
// bootstrap_validate_ 伴生码时走 errors 字典，缺登记回退中文原文。
type FieldErrorItem = { field: string; message: string; code?: string; params?: Record<string, unknown> };

function extractFieldErrors(err: unknown): FieldErrorItem[] {
  if (err instanceof ApiError) {
    return err.failure.data?.field_errors ?? [];
  }
  return [];
}

// 后端来源枚举（snake_case）→ 词条名（lowerCamel）。
function sourceKey(source: string): string {
  return source.replace(/_([a-z0-9])/g, (_, char: string) => char.toUpperCase());
}

// 单个口令字段的预填附注：有预填且值未被改动 → 来源徽标；无可追溯来源
// 且字段为空 → 情境化提示（受管但不可读 / 外部实例），不留纯空格子。
function CredentialHintNote({ hint, currentValue }: { hint?: CredentialHint; currentValue: string }) {
  const { t } = useTranslation("wizard");
  if (!hint) return null;
  if (hint.found && hint.value && currentValue === hint.value) {
    return (
      <div className="mt-1 flex flex-wrap items-center gap-2 text-xs">
        <Badge tone="ok">{t("bootstrap.prefilledBadge")}</Badge>
        <span className="text-ink-faint">
          {hint.provenance
            ? t("bootstrap.sourceWithProvenance", {
                source: t(`bootstrap.source.${sourceKey(hint.source)}`, { defaultValue: hint.source }),
                provenance: detailText(hint.provenance, hint.provenance_code, hint.provenance_params),
              })
            : t("bootstrap.sourceLine", {
                source: t(`bootstrap.source.${sourceKey(hint.source)}`, { defaultValue: hint.source }),
              })}
        </span>
      </div>
    );
  }
  if (!hint.found && !currentValue.trim()) {
    return (
      <div className="mt-1 text-xs text-ink-muted">
        {detailText(hint.detail, hint.detail_code, hint.detail_params)}
      </div>
    );
  }
  return null;
}

// 口令预填取值：字段已有值（人填过/已持久化）绝不覆盖；仅空字段取
// "找到且验证通过"的预填值。
function prefillPassword(
  current: string,
  rep: CredentialHintsReport | null,
  target: CredentialHint["target"]
): string {
  if (current.trim()) return current;
  const hint = rep?.hints.find((h) => h.target === target);
  return hint?.found && hint.value ? hint.value : current;
}

function actionTone(action: string): BadgeTone {
  switch (action) {
    case "generate":
    case "write":
    case "execute":
    case "merge":
      return "info";
    case "reuse":
    case "skip-exists":
      return "ok";
    case "warn-drift":
      return "warn";
    case "blocker":
      return "danger";
    default:
      return "neutral";
  }
}

function stepTone(status: string): BadgeTone {
  switch (status) {
    case "ok":
      return "ok";
    case "skipped":
      return "neutral";
    case "warn":
      return "warn";
    case "failed":
      return "danger";
    default:
      return "neutral";
  }
}

function InfraCard({
  inst,
  busy,
  onLaunch,
  hint,
}: {
  inst: BootstrapInfraInstance;
  busy: boolean;
  onLaunch: () => void;
  hint?: CredentialHint;
}) {
  const { t } = useTranslation("wizard");
  const name = inst.kind === "mysql" ? "MySQL" : "Redis";
  const modeBadge =
    inst.mode === "container" ? (
      <Badge tone="ok">{t("bootstrap.infraManaged")}</Badge>
    ) : inst.mode === "external" ? (
      <Badge tone="info">{t("bootstrap.infraReused")}</Badge>
    ) : (
      <Badge tone="warn">{t("bootstrap.infraAbsent")}</Badge>
    );
  const sourceLabel = t(`bootstrap.source.${sourceKey(hint?.source ?? "")}`, { defaultValue: hint?.source ?? "" });
  return (
    <Panel className="flex-1 min-w-[320px] p-5">
      <div className="flex items-center justify-between gap-3">
        <div className="flex items-center gap-2">
          <span className="text-base font-semibold text-ink">{name}</span>
          {modeBadge}
          {inst.mode !== "absent" ? (
            inst.healthy ? (
              <Badge tone="ok">{t("bootstrap.infraHealthy")}</Badge>
            ) : (
              <Badge tone="warn">{t("bootstrap.infraUnconfirmed")}</Badge>
            )
          ) : null}
        </div>
        {inst.mode === "absent" ? (
          <Button size="sm" variant="primary" onClick={onLaunch} disabled={busy}>
            {busy ? <Spinner size={14} /> : null}
            {t("bootstrap.infraLaunch")}
          </Button>
        ) : null}
      </div>
      <Inset className="mt-3 space-y-1 px-4 py-3 text-sm text-ink-muted">
        {inst.mode !== "absent" ? (
          <>
            <div>
              <Trans
                ns="wizard"
                i18nKey="bootstrap.infraBaremetalLink"
                values={{ address: inst.baremetal_address }}
                components={{ code: <code className="text-ink" /> }}
              />
            </div>
            <div>
              <Trans
                ns="wizard"
                i18nKey="bootstrap.infraComposeLink"
                values={{ address: inst.compose_address }}
                components={{ code: <code className="text-ink" /> }}
              />
            </div>
            {inst.image ? <div>{t("bootstrap.infraImage", { image: inst.image })}</div> : null}
            {inst.data_volume ? <div>{t("bootstrap.infraVolume", { volume: inst.data_volume })}</div> : null}
          </>
        ) : (
          <div>{t("bootstrap.infraMissing")}</div>
        )}
        {inst.detail ? (
          <div className="text-ink-faint">{detailText(inst.detail, inst.detail_code, inst.detail_params)}</div>
        ) : null}
        {hint ? (
          hint.found && hint.value ? (
            <div className="flex flex-wrap items-center gap-2">
              <Badge tone="ok">{t("bootstrap.infraCredentialFound")}</Badge>
              <span>
                {hint.provenance
                  ? t("bootstrap.sourceWithProvenance", {
                      source: sourceLabel,
                      provenance: detailText(hint.provenance, hint.provenance_code, hint.provenance_params),
                    })
                  : t("bootstrap.sourceLine", { source: sourceLabel })}
              </span>
            </div>
          ) : (
            <div>{detailText(hint.detail, hint.detail_code, hint.detail_params)}</div>
          )
        ) : null}
      </Inset>
    </Panel>
  );
}

export default function BootstrapStep({
  path,
  inputs,
  onInputsChange,
  onDone,
}: {
  path: DeployPath | null;
  inputs: BootstrapInputsState;
  onInputsChange: (next: BootstrapInputsState) => void;
  onDone: (done: boolean) => void;
}) {
  const { t } = useTranslation("wizard");
  const [status, setStatus] = useState<BootstrapStatus | null>(null);
  const [infra, setInfra] = useState<BootstrapInfra | null>(null);
  const [loadError, setLoadError] = useState<string | null>(null);

  // 校验只存"错在哪一类"，渲染时再取词，切语言不会留下旧语言的提示。
  const [urlErrors, setUrlErrors] = useState<Record<string, "required" | "invalid">>({});
  const [policyError, setPolicyError] = useState(false);
  const [fieldErrors, setFieldErrors] = useState<FieldErrorItem[]>([]);
  const [plan, setPlan] = useState<BootstrapPlan | null>(null);
  const [run, setRun] = useState<BootstrapRun | null>(null);
  const [busy, setBusy] = useState<"plan" | "run" | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const [launchingMysql, setLaunchingMysql] = useState(false);
  const [launchingRedis, setLaunchingRedis] = useState(false);
  // 凭据预填（契约 1.7.0）：后端按三类可追溯来源判定并验证后的结论。
  // null = 尚未探测或探测失败（不阻塞向导，只是没有预填）。
  const [hints, setHints] = useState<CredentialHint[] | null>(null);
  const [hintsBusy, setHintsBusy] = useState(false);
  const pollRef = useRef<number | null>(null);

  const targets = useMemo(
    () => ({ container: path === "container", baremetal: path === "baremetal" }),
    [path]
  );

  // 预填探测请求体：只给目标定位字段（管理口地址/账号、Redis 端口），
  // 缺省由后端按默认推导。
  function hintsRequestBody() {
    const database: Record<string, unknown> = {};
    if (inputs.adminHost.trim()) database.admin_host = inputs.adminHost.trim();
    if (inputs.adminPort.trim()) database.admin_port = Number(inputs.adminPort.trim());
    if (inputs.adminUser.trim()) database.admin_user = inputs.adminUser.trim();
    const redis: Record<string, unknown> = {};
    if (inputs.redisHostPort.trim()) redis.port = Number(inputs.redisHostPort.trim());
    const body: Record<string, unknown> = {};
    if (Object.keys(database).length > 0) body.database = database;
    if (Object.keys(redis).length > 0) body.redis = redis;
    return body;
  }

  // 重新探测预填（人改过高级区的目标地址后手动触发；仍只填空字段）。
  async function refreshHints() {
    setHintsBusy(true);
    try {
      const rep = await api.bootstrapCredentialHints(hintsRequestBody());
      setHints(rep.hints);
      onInputsChange({
        ...inputs,
        existingPassword: prefillPassword(inputs.existingPassword, rep, "app_user"),
        adminPassword: prefillPassword(inputs.adminPassword, rep, "mysql_admin"),
        redisPassword: prefillPassword(inputs.redisPassword, rep, "redis"),
      });
    } catch {
      // 探测失败不阻塞向导：保留现值，只是没有预填。
    } finally {
      setHintsBusy(false);
    }
  }

  const hintByTarget = useMemo(() => {
    const m: Partial<Record<CredentialHint["target"], CredentialHint>> = {};
    for (const h of hints ?? []) m[h.target] = h;
    return m;
  }, [hints]);

  const loadAll = useCallback(async () => {
    setLoadError(null);
    try {
      // 预填探测失败不阻塞向导（例如尚未配置部署凭据）：只当作无预填。
      const [st, inf, hintRep] = await Promise.all([
        api.bootstrapStatus(),
        api.bootstrapInfra(),
        api.bootstrapCredentialHints(hintsRequestBody()).catch(() => null),
      ]);
      setStatus(st);
      setInfra(inf);
      setHints(hintRep ? hintRep.hints : null);
      // 输出路径预填：后端按清单推导优先；已有的人填值不覆盖。
      const files = st.defaults?.config_files ?? {};
      const outputs = st.defaults?.baremetal_outputs ?? {};
      // 对外地址预填：仅对空字段填入本机默认值（回环 + 模板默认端口）；
      // 已持久化 / 人改过的值一律不覆盖。与 bmOutputs 同一次提交，避免
      // 两次 onInputsChange 各自基于旧快照互相覆盖。
      // 口令预填（契约 1.7.0）同理：只填空字段，来源见 hints 徽标。
      onInputsChange({
        ...inputs,
        bmOutputs: (() => {
          const next = { ...inputs.bmOutputs };
          for (const svc of Object.keys(files)) {
            if (!(svc in next) || !next[svc]) next[svc] = outputs[svc] ?? "";
          }
          return next;
        })(),
        urls: (() => {
          const next = { ...inputs.urls };
          for (const f of PUBLIC_URL_FIELDS) {
            if ((!(f.key in next) || !next[f.key]?.trim()) && f.defaultUrl) {
              next[f.key] = f.defaultUrl;
            }
          }
          return next;
        })(),
        existingPassword: prefillPassword(inputs.existingPassword, hintRep, "app_user"),
        adminPassword: prefillPassword(inputs.adminPassword, hintRep, "mysql_admin"),
        redisPassword: prefillPassword(inputs.redisPassword, hintRep, "redis"),
      });
    } catch (err) {
      setLoadError(err instanceof Error ? err.message : String(err));
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    void loadAll();
  }, [loadAll]);

  useEffect(() => {
    return () => {
      if (pollRef.current) window.clearInterval(pollRef.current);
    };
  }, []);

  function buildInputs() {
    const outputs: Record<string, string> = {};
    for (const [svc, outputPath] of Object.entries(inputs.bmOutputs)) {
      if (outputPath.trim()) outputs[svc] = outputPath.trim();
    }
    const urls: Record<string, string> = {};
    for (const f of PUBLIC_URL_FIELDS) {
      urls[f.key] = inputs.urls[f.key] ?? "";
    }
    const infra: Record<string, unknown> = { launch: inputs.launchAllowed };
    if (inputs.mysqlHostPort.trim()) infra.mysql_host_port = Number(inputs.mysqlHostPort.trim());
    if (inputs.redisHostPort.trim()) infra.redis_host_port = Number(inputs.redisHostPort.trim());
    const database: Record<string, unknown> = {};
    if (inputs.adminHost.trim()) database.admin_host = inputs.adminHost.trim();
    if (inputs.adminPort.trim()) database.admin_port = Number(inputs.adminPort.trim());
    if (inputs.adminUser.trim()) database.admin_user = inputs.adminUser.trim();
    if (inputs.adminPassword.trim()) database.admin_password = inputs.adminPassword.trim();
    if (inputs.dbPolicy) database.policy = inputs.dbPolicy;
    if (inputs.dbPolicy === "reuse" && inputs.existingPassword.trim()) {
      database.existing_password = inputs.existingPassword.trim();
    }
    // Redis 口令：仅在给出时下发（接管外部实例用；受管容器由后端生成）。
    const redis: Record<string, unknown> = {};
    if (inputs.redisPassword.trim()) redis.password = inputs.redisPassword.trim();
    return {
      targets,
      infra,
      database,
      ...(Object.keys(redis).length > 0 ? { redis } : {}),
      public_urls: urls,
      paths: { baremetal_outputs: outputs },
    };
  }

  // 一键恢复默认：把六个对外地址显式重置为本机默认值（回环 + 模板默认端口）。
  // 与"仅填空"的自动预填不同，这是人的显式动作，会覆盖当前值。
  function restoreDefaultUrls() {
    const next: Record<string, string> = {};
    for (const f of PUBLIC_URL_FIELDS) next[f.key] = f.defaultUrl;
    onInputsChange({ ...inputs, urls: next });
    setUrlErrors({});
  }

  function validateLocally(): boolean {
    const errs: Record<string, "required" | "invalid"> = {};
    for (const f of PUBLIC_URL_FIELDS) {
      // 回环 + 端口（本地演练）与公网域名都合法，分支不同；只拦空值与非法格式。
      const kind = classifyUrl(inputs.urls[f.key] ?? "");
      if (kind === "empty") errs[f.key] = "required";
      else if (kind === "invalid") errs[f.key] = "invalid";
    }
    setUrlErrors(errs);
    const reuseNeedsPassword = inputs.dbPolicy === "reuse" && !inputs.existingPassword.trim();
    setPolicyError(reuseNeedsPassword);
    return Object.keys(errs).length === 0 && !reuseNeedsPassword;
  }

  async function doPlan() {
    setActionError(null);
    setFieldErrors([]);
    setPlan(null);
    if (!validateLocally()) return;
    setBusy("plan");
    try {
      setPlan(await api.bootstrapPlan(buildInputs()));
    } catch (err) {
      const fe = extractFieldErrors(err);
      if (fe.length) setFieldErrors(fe);
      else setActionError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(null);
    }
  }

  function pollRun(id: string) {
    if (pollRef.current) window.clearInterval(pollRef.current);
    pollRef.current = window.setInterval(async () => {
      try {
        const r = await api.bootstrapRunById(id);
        setRun(r);
        if (r.state !== "running" && pollRef.current) {
          window.clearInterval(pollRef.current);
          pollRef.current = null;
          onDone(r.state === "done");
          void loadAll();
        }
      } catch (err) {
        if (pollRef.current) window.clearInterval(pollRef.current);
        pollRef.current = null;
        setActionError(err instanceof Error ? err.message : String(err));
      }
    }, 1500);
  }

  async function doRun() {
    setActionError(null);
    setFieldErrors([]);
    if (!validateLocally()) return;
    setBusy("run");
    try {
      const r = await api.bootstrapRun(buildInputs());
      setRun(r);
      pollRun(r.id);
    } catch (err) {
      const fe = extractFieldErrors(err);
      if (fe.length) setFieldErrors(fe);
      else setActionError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(null);
    }
  }

  async function launchInfra(kind: "mysql" | "redis") {
    setActionError(null);
    if (kind === "mysql") setLaunchingMysql(true);
    else setLaunchingRedis(true);
    try {
      if (kind === "mysql") await api.bootstrapInfraMySQL({});
      else await api.bootstrapInfraRedis({});
      await loadAll();
    } catch (err) {
      setActionError(err instanceof Error ? err.message : String(err));
    } finally {
      if (kind === "mysql") setLaunchingMysql(false);
      else setLaunchingRedis(false);
    }
  }

  function fillFromRoot() {
    const root = inputs.bmRoot.trim().replace(/\/+$/, "");
    if (!root || !status) return;
    const files = status.defaults?.config_files ?? {};
    const next = { ...inputs.bmOutputs };
    for (const [svc, file] of Object.entries(files)) {
      if (!next[svc]?.trim()) {
        next[svc] = `${root}/${svc}/${file || "config.yaml"}`;
      }
    }
    onInputsChange({ ...inputs, bmOutputs: next });
  }

  const running = run?.state === "running";
  const secretEntries = useMemo(() => Object.entries(status?.secrets ?? {}), [status]);
  const configFiles = status?.defaults?.config_files ?? {};
  const policyName = (id: DbPolicy) => t(`bootstrap.policy.${id}.name`);
  const currentPolicyName = inputs.dbPolicy ? policyName(inputs.dbPolicy) : t("bootstrap.policyNone");
  const appUserHint = hintByTarget.app_user;

  return (
    <div className="space-y-6">
      {loadError ? (
        <Banner tone="danger">
          <div>
            <div className="font-semibold">{t("bootstrap.loadFailed")}</div>
            <div className="mt-1">{loadError}</div>
          </div>
          <Button variant="outline" size="sm" onClick={() => void loadAll()}>
            {t("shared.retry")}
          </Button>
        </Banner>
      ) : null}

      {status && !status.deploy_token_configured ? (
        <Banner tone="warn">{t("bootstrap.noTokenBanner")}</Banner>
      ) : null}

      <section>
        <h3 className="mb-2 text-lg font-semibold text-ink">{t("bootstrap.infraTitle")}</h3>
        <p className="mb-3 text-sm text-ink-muted">
          {t("bootstrap.infraIntro", {
            path: t(path === "container" ? "deployPath.container" : "deployPath.baremetal"),
          })}
        </p>
        {infra ? (
          <div className="flex flex-wrap gap-4">
            <InfraCard
              inst={infra.mysql}
              busy={launchingMysql}
              onLaunch={() => void launchInfra("mysql")}
              hint={hintByTarget.mysql_admin}
            />
            <InfraCard
              inst={infra.redis}
              busy={launchingRedis}
              onLaunch={() => void launchInfra("redis")}
              hint={hintByTarget.redis}
            />
          </div>
        ) : (
          <Spinner size={20} />
        )}
      </section>

      <section>
        <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
          <h3 className="text-lg font-semibold text-ink">{t("bootstrap.dbTitle")}</h3>
          <Button variant="outline" size="sm" onClick={() => void refreshHints()} disabled={hintsBusy}>
            {hintsBusy ? <Spinner size={14} /> : null}
            {t("bootstrap.reprobe")}
          </Button>
        </div>
        <p className="mb-3 text-sm text-ink-muted">{t("bootstrap.dbIntro")}</p>
        {appUserHint?.found ? (
          <p className="mb-3 flex flex-wrap items-center gap-2 text-sm">
            <Badge tone="ok">{t("bootstrap.prefillReady")}</Badge>
            <span className="text-ink-muted">
              {appUserHint.provenance
                ? t("bootstrap.prefillFoundWithProvenance", {
                    account: appUserHint.account ?? "",
                    source: t(`bootstrap.source.${sourceKey(appUserHint.source)}`, {
                      defaultValue: appUserHint.source,
                    }),
                    provenance: detailText(
                      appUserHint.provenance,
                      appUserHint.provenance_code,
                      appUserHint.provenance_params
                    ),
                  })
                : t("bootstrap.prefillFound", {
                    account: appUserHint.account ?? "",
                    source: t(`bootstrap.source.${sourceKey(appUserHint.source)}`, {
                      defaultValue: appUserHint.source,
                    }),
                  })}
            </span>
          </p>
        ) : appUserHint && !appUserHint.found ? (
          <p className="mb-3 text-sm text-ink-faint">
            {detailText(appUserHint.detail, appUserHint.detail_code, appUserHint.detail_params)}
          </p>
        ) : null}
        <div className="grid grid-cols-1 gap-4 md:grid-cols-3">
          {DB_POLICY_IDS.map((id) => {
            const selected = inputs.dbPolicy === id;
            return (
              <Panel
                key={id}
                className={`cursor-pointer p-5 transition-colors ${selected ? "border-accent" : "hover:bg-raised"}`}
                onClick={() => onInputsChange({ ...inputs, dbPolicy: id })}
                onKeyDown={(event) => {
                  if (event.key === "Enter" || event.key === " ") {
                    event.preventDefault();
                    onInputsChange({ ...inputs, dbPolicy: id });
                  }
                }}
                role="radio"
                aria-checked={selected}
                tabIndex={0}
              >
                <div className="mb-2 flex items-center gap-2">
                  <span
                    className={`inline-block h-4 w-4 rounded-full border ${selected ? "border-accent bg-accent" : "border-edge-strong"}`}
                  />
                  <span className="font-semibold text-ink">{policyName(id)}</span>
                  {selected ? <Badge tone="accent">{t("shared.selected")}</Badge> : null}
                  {DESTRUCTIVE_POLICIES.includes(id) ? (
                    <Badge tone="danger">{t("shared.destructive")}</Badge>
                  ) : null}
                </div>
                <p className="text-sm leading-relaxed text-ink-muted">{t(`bootstrap.policy.${id}.summary`)}</p>
              </Panel>
            );
          })}
        </div>
        <p className="mt-2 text-sm text-ink-faint">{t("bootstrap.skipRationale")}</p>
        {inputs.dbPolicy === "reuse" ? (
          <div className="mt-3 max-w-xl">
            <Field label={t("bootstrap.existingPwdLabel")}>
              <Input
                type="password"
                value={inputs.existingPassword}
                onChange={(e) => onInputsChange({ ...inputs, existingPassword: e.target.value })}
                placeholder={t("bootstrap.existingPwdPlaceholder")}
              />
              <CredentialHintNote hint={hintByTarget.app_user} currentValue={inputs.existingPassword} />
            </Field>
          </div>
        ) : null}
        {policyError ? <div className="mt-2 text-sm text-danger">{t("bootstrap.reuseNeedsPassword")}</div> : null}
      </section>

      <section>
        <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
          <h3 className="text-lg font-semibold text-ink">{t("bootstrap.urlsTitle")}</h3>
          <Button variant="outline" size="sm" onClick={restoreDefaultUrls}>
            {t("bootstrap.restoreDefaults")}
          </Button>
        </div>
        <p className="mb-3 text-sm text-ink-muted">{t("bootstrap.urlsIntro")}</p>
        <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
          {PUBLIC_URL_FIELDS.map((f) => {
            const kind = classifyUrl(inputs.urls[f.key] ?? "");
            return (
              <Field key={f.key} label={t(`publicUrl.${f.key}.label`)}>
                <Input
                  value={inputs.urls[f.key] ?? ""}
                  placeholder={f.defaultUrl ? t(`publicUrl.${f.key}.placeholder`) : t("bootstrap.noLocalDefault")}
                  onChange={(e) => onInputsChange({ ...inputs, urls: { ...inputs.urls, [f.key]: e.target.value } })}
                />
                <div className="mt-1 text-xs text-ink-faint">
                  {t(`publicUrl.${f.key}.service`)} · {t(`publicUrl.${f.key}.usage`)}
                </div>
                <div className="text-xs text-ink-faint">
                  {t("bootstrap.localDrillPrefix", { hint: t(`publicUrl.${f.key}.localHint`) })}
                </div>
                {!urlErrors[f.key] && kind === "local" ? (
                  <div className="mt-1 text-xs text-ink-muted">{t("bootstrap.localOnlyNote")}</div>
                ) : null}
                {urlErrors[f.key] ? (
                  <div className="mt-1 text-sm text-danger">
                    {urlErrors[f.key] === "required" ? t("bootstrap.urlRequired") : t("bootstrap.urlInvalid")}
                  </div>
                ) : null}
              </Field>
            );
          })}
        </div>

        <Collapsible className="mt-4">
          <CollapsibleTrigger className="text-sm text-ink-muted hover:text-ink">
            {t("bootstrap.advanced")}
          </CollapsibleTrigger>
          <CollapsibleContent>
            <Inset className="mt-2 space-y-3 px-4 py-3">
              <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
                <Field label={t("bootstrap.adminHostLabel")}>
                  <Input
                    value={inputs.adminHost}
                    onChange={(e) => onInputsChange({ ...inputs, adminHost: e.target.value })}
                    placeholder="127.0.0.1"
                  />
                </Field>
                <Field label={t("bootstrap.adminPortLabel")}>
                  <Input
                    value={inputs.adminPort}
                    onChange={(e) => onInputsChange({ ...inputs, adminPort: e.target.value })}
                    placeholder="3306"
                  />
                </Field>
                <Field label={t("bootstrap.adminUserLabel")}>
                  <Input
                    value={inputs.adminUser}
                    onChange={(e) => onInputsChange({ ...inputs, adminUser: e.target.value })}
                    placeholder="root"
                  />
                </Field>
                <Field label={t("bootstrap.adminPwdLabel")}>
                  <Input
                    type="password"
                    value={inputs.adminPassword}
                    onChange={(e) => onInputsChange({ ...inputs, adminPassword: e.target.value })}
                    placeholder={t("bootstrap.adminPwdPlaceholder")}
                  />
                  <CredentialHintNote hint={hintByTarget.mysql_admin} currentValue={inputs.adminPassword} />
                </Field>
                <Field label={t("bootstrap.mysqlPortLabel")}>
                  <Input
                    value={inputs.mysqlHostPort}
                    onChange={(e) => onInputsChange({ ...inputs, mysqlHostPort: e.target.value })}
                    placeholder="3306"
                  />
                </Field>
                <Field label={t("bootstrap.redisPortLabel")}>
                  <Input
                    value={inputs.redisHostPort}
                    onChange={(e) => onInputsChange({ ...inputs, redisHostPort: e.target.value })}
                    placeholder="6379"
                  />
                </Field>
                <Field label={t("bootstrap.redisPwdLabel")}>
                  <Input
                    type="password"
                    value={inputs.redisPassword}
                    onChange={(e) => onInputsChange({ ...inputs, redisPassword: e.target.value })}
                    placeholder={t("bootstrap.redisPwdPlaceholder")}
                  />
                  <CredentialHintNote hint={hintByTarget.redis} currentValue={inputs.redisPassword} />
                </Field>
              </div>
              <label className="flex cursor-pointer items-center gap-3">
                <input
                  type="checkbox"
                  checked={inputs.launchAllowed}
                  onChange={(e) => onInputsChange({ ...inputs, launchAllowed: e.target.checked })}
                  className="h-4 w-4 accent-[var(--ha-accent)]"
                />
                <span>
                  {t("bootstrap.allowLaunch")}
                  <span className="block text-sm text-ink-faint">{t("bootstrap.allowLaunchHint")}</span>
                </span>
              </label>
              <p className="text-sm text-ink-faint">{t("bootstrap.derivedNote")}</p>
            </Inset>
          </CollapsibleContent>
        </Collapsible>
      </section>

      {targets.baremetal ? (
        <section>
          <h3 className="mb-2 text-lg font-semibold text-ink">{t("bootstrap.renderTitle")}</h3>
          <p className="mb-3 text-sm text-ink-muted">{t("bootstrap.renderIntro")}</p>
          <div className="mb-3 flex flex-wrap items-end gap-3">
            <div className="min-w-[320px] flex-1">
              <Field label={t("bootstrap.rootDirLabel")}>
                <Input
                  value={inputs.bmRoot}
                  onChange={(e) => onInputsChange({ ...inputs, bmRoot: e.target.value })}
                  placeholder="/www/wwwroot"
                />
              </Field>
            </div>
            <Button variant="outline" size="sm" onClick={fillFromRoot} disabled={!inputs.bmRoot.trim()}>
              {t("bootstrap.fillEmpty")}
            </Button>
          </div>
          <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
            {Object.keys(configFiles)
              .sort()
              .map((svc) => {
                const file = configFiles[svc] || "config.yaml";
                return (
                  <Field key={svc} label={t("bootstrap.outputLabel", { svc, file })}>
                    <Input
                      value={inputs.bmOutputs[svc] ?? ""}
                      onChange={(e) => onInputsChange({ ...inputs, bmOutputs: { ...inputs.bmOutputs, [svc]: e.target.value } })}
                      placeholder={t("bootstrap.outputPlaceholder", { svc, file })}
                    />
                  </Field>
                );
              })}
          </div>
        </section>
      ) : null}

      <section className="flex flex-wrap items-center gap-3">
        <Button variant="outline" onClick={() => void doPlan()} disabled={busy !== null}>
          {busy === "plan" ? <Spinner size={14} /> : null}
          {t("bootstrap.preview")}
        </Button>
        <Button variant="primary" onClick={() => void doRun()} disabled={busy !== null || running}>
          {busy === "run" || running ? <Spinner size={14} /> : null}
          {running ? t("bootstrap.running") : t("bootstrap.runNow")}
        </Button>
        {run && run.state !== "running" ? (
          <Button variant="outline" onClick={() => void doRun()}>
            {t("bootstrap.rerun")}
          </Button>
        ) : null}
        <span className="text-sm text-ink-faint">
          {inputs.dbPolicy === "reuse"
            ? t("bootstrap.currentPolicyReuse", { policy: currentPolicyName })
            : t("bootstrap.currentPolicy", { policy: currentPolicyName })}
        </span>
      </section>

      {actionError ? <Banner tone="danger">{actionError}</Banner> : null}

      {fieldErrors.length > 0 ? (
        <Banner tone="danger">
          <div className="font-semibold">{t("bootstrap.fieldErrorsTitle")}</div>
          <ul className="mt-1 list-disc pl-5">
            {fieldErrors.map((e) => (
              <li key={e.field}>
                <Trans
                  ns="wizard"
                  i18nKey="bootstrap.fieldErrorLine"
                  values={{
                    field: e.field,
                    message: detailText(e.message, e.code, e.params),
                  }}
                  components={{ code: <code /> }}
                />
              </li>
            ))}
          </ul>
        </Banner>
      ) : null}

      {plan ? (
        <section>
          <h3 className="mb-2 text-lg font-semibold text-ink">{t("bootstrap.planTitle")}</h3>
          <Panel className="p-5">
            <div className="space-y-2">
              {plan.items.map((item, i) => (
                <div key={i} className="flex items-start gap-2 text-sm">
                  <Badge tone={actionTone(item.action)}>{item.action}</Badge>
                  <span className="text-ink-faint">[{item.step}]</span>
                  <span className="text-ink">{detailText(item.target, item.target_code, item.target_params)}</span>
                  <span className="text-ink-muted">{detailText(item.detail, item.detail_code, item.detail_params)}</span>
                </div>
              ))}
            </div>
          </Panel>
        </section>
      ) : null}

      {run ? (
        <section>
          <h3 className="mb-2 text-lg font-semibold text-ink">
            {t("bootstrap.runTitle", { id: run.id })}{" "}
            {run.state === "running" ? (
              <Badge tone="info">{t("bootstrap.runStateRunning")}</Badge>
            ) : run.state === "done" ? (
              <Badge tone="ok">{t("bootstrap.runStateDone")}</Badge>
            ) : (
              <Badge tone="danger">{t("bootstrap.runStateFailed")}</Badge>
            )}
          </h3>
          <Panel className="p-5">
            <div className="space-y-3">
              {(run.step_order ?? []).map((name) => {
                const step = run.steps?.[name];
                if (!step) return null;
                return (
                  <div key={name} className="flex items-start gap-2 text-sm">
                    <Badge tone={stepTone(step.status)}>{step.status}</Badge>
                    <span className="font-semibold text-ink">{name}</span>
                    <span className="text-ink-muted">{detailText(step.detail, step.detail_code, step.detail_params)}</span>
                  </div>
                );
              })}
            </div>
            {(run.notes?.length ?? 0) > 0 ? (
              <Inset className="mt-3 space-y-1 px-4 py-3 text-sm text-ink-muted">
                {pairedMessages(run.notes, run.note_messages).map((n, i) => (
                  <div key={i}>{n}</div>
                ))}
              </Inset>
            ) : null}
            {run.secrets && Object.keys(run.secrets).length > 0 ? (
              <div className="mt-3">
                <div className="mb-1 text-sm font-semibold text-ink">{t("bootstrap.generatedSecrets")}</div>
                <div className="grid grid-cols-1 gap-1 md:grid-cols-2">
                  {Object.entries(run.secrets).map(([k, v]) => (
                    <div key={k} className="text-xs text-ink-muted">
                      <code className="text-ink">{k}</code> = {v}
                    </div>
                  ))}
                </div>
              </div>
            ) : null}
          </Panel>
        </section>
      ) : null}

      {status && secretEntries.length > 0 ? (
        <section>
          <h3 className="mb-2 text-lg font-semibold text-ink">{t("bootstrap.currentSecrets")}</h3>
          <Panel className="p-5">
            <div className="grid grid-cols-1 gap-1 md:grid-cols-2">
              {secretEntries.map(([k, v]) => (
                <div key={k} className="text-xs text-ink-muted">
                  <code className="text-ink">{k}</code> = {v}
                </div>
              ))}
            </div>
          </Panel>
        </section>
      ) : null}
    </div>
  );
}
