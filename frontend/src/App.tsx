import { useCallback, useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { NavLink, Route, Routes, useLocation, useNavigate } from "react-router-dom";
import { Badge, Banner, Button, Field, Input, Spinner } from "@ha/ui";
import { api, ApiError, type DistributionStatus, type SessionStatus } from "./api";
import OrchestrationView from "./OrchestrationView";
import DistributionArtifacts from "./DistributionArtifacts";
import MirrorZone from "./MirrorZone";
import DeliveriesView from "./DeliveriesView";
import SnapshotsView from "./SnapshotsView";
import SitesView from "./SitesView";
import WizardView from "./WizardView";
import ImportView from "./ImportView";
import LanguageToggle from "./i18n/LanguageToggle";
import { clearWizardState, loadWizardState } from "./wizard/state";

// 会话门：配置了 cupbearer.token 的实例必须先登录（登录校验复用的就是
// 部署凭据本身，面板不另设账号体系）；未配置时保持免登录，界面给出
// 醒目提示，变更端点由后端 fail-closed。

type SetupView = "choose" | "deploy" | "import" | "services";

// 视图 ↔ 路由：开荒分支仍按原语义切换，工作台/镜像区/交付/快照各有地址。
const VIEW_PATHS: Record<SetupView, string> = {
  choose: "/",
  deploy: "/wizard",
  import: "/import",
  services: "/services",
};

function navClass({ isActive }: { isActive: boolean }): string {
  return `rounded-md border px-3 py-1.5 ${
    isActive ? "border-edge bg-panel text-ink" : "border-transparent text-ink-muted hover:text-ink"
  }`;
}

function pathToView(pathname: string): SetupView {
  const path = pathname.replace(/\/+$/, "") || "/";
  if (path === "/wizard") return "deploy";
  if (path === "/import") return "import";
  if (path === "/services") return "services";
  return "choose";
}

function DistributionSummary({ canOperate }: { canOperate: boolean }) {
  const { t } = useTranslation("app");
  const [status, setStatus] = useState<DistributionStatus>();
  const [showArtifacts, setShowArtifacts] = useState(false);

  useEffect(() => {
    const controller = new AbortController();
    api.cupbearerHealthz(controller.signal)
      .then((health) => {
        if (!controller.signal.aborted) setStatus(health.data?.distribution);
      })
      .catch(() => {
        if (!controller.signal.aborted) setStatus(undefined);
      });
    return () => controller.abort();
  }, []);

  if (!status?.enabled) return null;

  return (
    <section className="space-y-3 rounded-lg border border-edge bg-panel p-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h2 className="text-xl font-bold text-ink">{t("distribution.title")}</h2>
        {canOperate ? (
          <Button size="sm" variant="outline" aria-expanded={showArtifacts} onClick={() => setShowArtifacts(!showArtifacts)}>
            {showArtifacts
              ? t("distribution.collapseArtifacts")
              : status.role === "root"
                ? t("distribution.manageArtifacts")
                : t("distribution.viewArtifacts")}
          </Button>
        ) : null}
      </div>
      <dl className="flex flex-wrap gap-x-8 gap-y-3">
        <div>
          <dt className="text-sm text-ink-muted">{t("distribution.role")}</dt>
          <dd>{status.role === "root" ? t("distribution.rootRole") : t("distribution.mirrorRole")}</dd>
        </div>
        <div>
          <dt className="text-sm text-ink-muted">{t("distribution.listen")}</dt>
          <dd>{status.listen}</dd>
        </div>
        {status.role === "mirror" ? (
          <div>
            <dt className="text-sm text-ink-muted">{t("distribution.upstreamHost")}</dt>
            <dd>{status.upstream_host}</dd>
          </div>
        ) : (
          <div>
            <dt className="text-sm text-ink-muted">{t("distribution.publishEntry")}</dt>
            <dd>Grail CLI</dd>
          </div>
        )}
      </dl>
      {canOperate && showArtifacts ? <DistributionArtifacts canManage={status.role === "root"} /> : null}
    </section>
  );
}

function LoginScreen({ onLoggedIn }: { onLoggedIn: () => void }) {
  const { t } = useTranslation("app");
  const [token, setToken] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function submit() {
    if (!token.trim() || busy) {
      return;
    }
    setBusy(true);
    setError(null);
    try {
      await api.login(token.trim());
      setToken("");
      onLoggedIn();
    } catch (err) {
      if (err instanceof ApiError && err.failure.status === 401) {
        setError(t("login.invalidCredentials"));
      } else {
        setError(err instanceof Error ? err.message : String(err));
      }
    } finally {
      setBusy(false);
    }
  }

  return (
    <main className="cupbearer-web flex min-h-screen items-center justify-center px-6">
      <div className="w-full max-w-md rounded-lg border border-edge bg-panel px-8 py-10">
        <div className="mb-2 flex items-start justify-between gap-3">
          <p className="text-sm font-semibold text-ink-muted">Cupbearer WebUI</p>
          <LanguageToggle />
        </div>
        <h1 className="mb-2 mt-2 text-2xl font-bold text-ink">{t("login.title")}</h1>
        <p className="mb-6 text-base leading-relaxed text-ink-muted">{t("login.intro")}</p>
        <form
          onSubmit={(event) => {
            event.preventDefault();
            void submit();
          }}
        >
          <Field label={t("login.fieldLabel")}>
            <Input
              type="password"
              value={token}
              onChange={(event) => setToken(event.target.value)}
              placeholder="cupbearer.token"
              autoFocus
            />
          </Field>
          {error ? <div className="mt-3 text-sm text-danger">{error}</div> : null}
          <Button type="submit" variant="primary" className="mt-6 w-full" disabled={busy || !token.trim()}>
            {busy ? <Spinner size={16} /> : null}
            {t("login.submit")}
          </Button>
        </form>
      </div>
    </main>
  );
}

export default function App() {
  const { t } = useTranslation("app");
  const [session, setSession] = useState<SessionStatus | null>(null);
  const [sessionError, setSessionError] = useState<string | null>(null);
  const [setup, setSetup] = useState<{ complete: boolean } | null>(null);
  const [setupError, setSetupError] = useState<string | null>(null);
  const [importedCount, setImportedCount] = useState(0);
  const [setupNotice, setSetupNotice] = useState<string | null>(null);
  const [headerActions, setHeaderActions] = useState<HTMLSpanElement | null>(null);
  const rootRef = useRef<HTMLElement | null>(null);
  const location = useLocation();
  const navigate = useNavigate();
  const path = location.pathname.replace(/\/+$/, "") || "/";
  const view = pathToView(path);
  const goView = useCallback((next: SetupView) => navigate(VIEW_PATHS[next]), [navigate]);
  // 专区路由：这些地址下不再渲染开荒分支，避免两套界面叠在一起。
  const zone = path === "/mirrors" ? "mirrors"
    : path === "/orchestration/deliveries" ? "deliveries"
    : path === "/orchestration/snapshots" ? "snapshots"
    : path === "/orchestration/sites" ? "sites"
    : null;

  // 键盘激活语义：焦点在面板内按钮/勾选框上时，Enter/Space 显式接管激活
  //（preventDefault 收编浏览器默认动作后再 click，正常浏览器里也不会双
  // 触发）。整个面板可纯键盘操作——无障碍所需，也是部分受限渲染环境
  //（输入管线被节流）下唯一可靠的驱动方式。
  useEffect(() => {
    function onKeyDown(event: KeyboardEvent) {
      if (event.key !== "Enter" && event.key !== " ") return;
      const active = document.activeElement;
      if (!active || !rootRef.current?.contains(active)) return;
      if (active instanceof HTMLButtonElement) {
        event.preventDefault();
        active.click();
        return;
      }
      if (active instanceof HTMLInputElement && active.type === "checkbox") {
        event.preventDefault();
        active.click();
      }
    }
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, []);

  const loadSession = useCallback(async () => {
    setSessionError(null);
    try {
      setSession(await api.session());
    } catch (err) {
      setSession(null);
      setSessionError(err instanceof Error ? err.message : String(err));
    }
  }, []);

  useEffect(() => {
    void loadSession();
  }, [loadSession]);

  const loadSetup = useCallback(async (signal?: AbortSignal) => {
    setSetupError(null);
    try {
      const result = await api.setupStatus(signal);
      if (!signal?.aborted) setSetup(result);
    } catch (err) {
      if (!signal?.aborted) setSetupError(err instanceof Error ? err.message : String(err));
    }
  }, []);

  useEffect(() => {
    const controller = new AbortController();
    if (session && (!session.auth_required || session.authenticated)) {
      void loadSetup(controller.signal);
    }
    return () => controller.abort();
  }, [session, loadSetup]);

  async function finishSetup() {
    setSetupError(null);
    try {
      const result = await api.setupStatus();
      if (!result.complete) {
        setSetupError(t("setup.incomplete"));
        return;
      }
      clearWizardState();
      setSetup(result);
      goView("services");
    } catch (err) {
      setSetupError(err instanceof Error ? err.message : String(err));
    }
  }

  // 开荒流程走完后的收尾：只有后端确认 setup.complete 为真才走既有
  // finishSetup（进入工作台）；还没产生分支特定回执时如实说明，不假装完成。
  async function finishFirstRun() {
    setSetupError(null);
    setSetupNotice(null);
    try {
      const result = await api.setupStatus();
      if (result.complete) {
        await finishSetup();
        return;
      }
      setSetupNotice(t("setup.receiptPending"));
      goView("services");
    } catch (err) {
      setSetupError(err instanceof Error ? err.message : String(err));
    }
  }

  async function logout() {
    try {
      await api.logout();
    } finally {
      await loadSession();
    }
  }

  if (sessionError) {
    return (
      <main className="cupbearer-web flex min-h-screen items-center justify-center px-6">
        <Banner tone="danger">
          <div>
            <div className="font-semibold">{t("session.failed")}</div>
            <div className="mt-1">{sessionError}</div>
          </div>
          <Button variant="outline" size="sm" onClick={() => void loadSession()}>
            {t("retry", { ns: "common" })}
          </Button>
          <LanguageToggle />
        </Banner>
      </main>
    );
  }

  if (!session) {
    return (
      <main className="cupbearer-web flex min-h-screen items-center justify-center">
        <Spinner size={28} />
      </main>
    );
  }

  // 需要登录且无会话：前端整体隐藏，只给登录屏（后端同样拒绝）。
  if (session.auth_required && !session.authenticated) {
    return <LoginScreen onLoggedIn={() => void loadSession()} />;
  }

  return (
    <main className="cupbearer-web min-h-screen pb-8" ref={rootRef}>
      {/* 共享 header 几何（WEB-FAMILY-SPEC §3）：顶部 inset 16px、侧 gutter
          20px、max-width 1280、min-height 64（<600px 时 12/56）、全圆角、
          reversed Cupbearer mark（40px 画布置于 44px 热区）。 */}
      <div className="px-5 pt-4 max-[599px]:pt-3">
        <header className="mx-auto flex min-h-16 max-w-[1280px] flex-wrap items-center gap-3 rounded-full border border-edge bg-panel px-4 py-2 shadow-[0_1px_3px_rgba(0,0,0,0.12)] max-[599px]:min-h-14">
          <span className="flex min-h-11 min-w-11 shrink-0 items-center gap-4">
            <img
              src="/brand/ha-cupbearer-symbol-reverse-white.svg"
              alt=""
              width={40}
              height={40}
              className="h-10 w-10 shrink-0"
            />
            <span className="text-lg font-bold tracking-tight text-ink max-[599px]:hidden">
              Cupbearer WebUI
            </span>
          </span>
          <div className="ml-auto flex flex-wrap items-center justify-end gap-3">
            <span className="contents" ref={setHeaderActions} />
            <LanguageToggle />
            {session.auth_required ? (
              <>
                <Badge tone="ok">{t("shell.loggedIn")}</Badge>
                <Button variant="ghost" size="sm" onClick={() => void logout()}>
                  {t("shell.logout")}
                </Button>
              </>
            ) : (
              <Badge tone={session.authenticated ? "ok" : "warn"}>
                {session.authenticated ? t("shell.trustedSession") : t("shell.readOnlyMode")}
              </Badge>
            )}
          </div>
        </header>
      </div>

      <div className="mx-auto max-w-[1280px] space-y-6 px-5 pt-6">
        <h1 className="text-[32px] font-bold leading-10 text-ink">{t("shell.pageTitle")}</h1>

        {/* 专区导航：工作台 / 镜像 / 交付 / 快照（地址可分享，刷新不丢视图）。 */}
        <nav className="flex flex-wrap items-center gap-2 text-sm">
          <NavLink to="/services" className={navClass}>{t("shell.navWorkbench")}</NavLink>
          <NavLink to="/mirrors" className={navClass}>{t("shell.navMirrors")}</NavLink>
          <NavLink to="/orchestration/deliveries" className={navClass}>{t("shell.navDeliveries")}</NavLink>
          <NavLink to="/orchestration/snapshots" className={navClass}>{t("shell.navSnapshots")}</NavLink>
          <NavLink to="/orchestration/sites" className={navClass}>{t("shell.navSites")}</NavLink>
        </nav>

        {zone ? null : <DistributionSummary canOperate={session.authenticated} />}

        {!session.authenticated ? (
          <Banner tone="warn">{t("shell.noTokenBanner")}</Banner>
        ) : null}

        {setupError ? (
          <Banner tone="danger">
            <div>
              {t("setup.unknown")} {setupError}
            </div>
            <Button size="sm" variant="outline" onClick={() => void (setup ? finishSetup() : loadSetup())}>
              {t("retry", { ns: "common" })}
            </Button>
          </Banner>
        ) : null}

        {setupNotice ? (
          <Banner tone="warn">
            <div>{setupNotice}</div>
          </Banner>
        ) : null}

        {zone ? (
          <Routes>
            <Route path="/mirrors" element={<MirrorZone />} />
            <Route path="/orchestration/deliveries" element={<DeliveriesView />} />
            <Route path="/orchestration/snapshots" element={<SnapshotsView />} />
        <Route path="/orchestration/sites" element={<SitesView />} />
          </Routes>
        ) : setup?.complete || view === "services" ? (
          <>
            {!setup?.complete ? (
              <Button variant="ghost" onClick={() => { goView("choose"); void loadSetup(); }}>
                {t("shell.backToSetup")}
              </Button>
            ) : null}
            <OrchestrationView canOperate={session.authenticated} headerActions={headerActions} />
          </>
        ) : !setup ? (
          setupError ? <Button variant="ghost" onClick={() => goView("services")}>{t("shell.viewWorkbench")}</Button> : <Spinner />
        ) : view === "choose" ? (
          <section className="space-y-4 rounded-lg border border-edge bg-panel p-6">
            <h2 className="text-xl font-bold text-ink">{t("shell.firstSetup")}</h2>
            <div className="flex flex-wrap gap-3">
              <Button variant="primary" onClick={() => goView("deploy")}>
                {loadWizardState().path ? t("shell.continueWizard") : t("shell.startDeploy")}
              </Button>
              <Button variant="outline" onClick={() => goView("import")}>{t("shell.startImport")}</Button>
              <Button variant="ghost" onClick={() => goView("services")}>{t("shell.viewWorkbench")}</Button>
            </div>
          </section>
        ) : (
          <>
            <Button variant="ghost" onClick={() => goView("choose")}>{t("shell.backToSetup")}</Button>
            {view === "deploy" ? (
              <WizardView onComplete={() => void finishFirstRun()} />
            ) : (
              <>
                <ImportView
                  onImported={async (count) => setImportedCount((total) => total + count)}
                  onContinueToWizard={() => goView("deploy")}
                />
                {importedCount > 0 ? (
                  <Button variant="primary" onClick={() => void finishSetup()}>{t("shell.enterServices")}</Button>
                ) : null}
              </>
            )}
          </>
        )}
      </div>
    </main>
  );
}
