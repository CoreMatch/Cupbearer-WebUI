import { useCallback, useEffect, useRef, useState } from "react";
import { Badge, Banner, Button, Field, Input, Spinner } from "@ha/ui";
import { api, ApiError, type DistributionStatus, type SessionStatus } from "./api";
import OrchestrationView from "./OrchestrationView";
import DistributionArtifacts from "./DistributionArtifacts";
import WizardView from "./WizardView";
import ImportView from "./ImportView";
import { clearWizardState, loadWizardState } from "./wizard/state";

// 会话门：配置了 cupbearer.token 的实例必须先登录（登录校验复用的就是
// 部署凭据本身，面板不另设账号体系）；未配置时保持免登录，界面给出
// 醒目提示，变更端点由后端 fail-closed。

type SetupView = "choose" | "deploy" | "import" | "services";

function DistributionSummary({ canOperate }: { canOperate: boolean }) {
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
        <h2 className="text-xl font-bold text-ink">分发节点</h2>
        {canOperate ? (
          <Button size="sm" variant="outline" aria-expanded={showArtifacts} onClick={() => setShowArtifacts(!showArtifacts)}>
            {showArtifacts ? "收起分发产物" : status.role === "root" ? "管理分发产物" : "查看分发产物"}
          </Button>
        ) : null}
      </div>
      <dl className="flex flex-wrap gap-x-8 gap-y-3">
        <div>
          <dt className="text-sm text-ink-muted">节点角色</dt>
          <dd>{status.role === "root" ? "顶级原站" : "下级镜像"}</dd>
        </div>
        <div>
          <dt className="text-sm text-ink-muted">监听地址</dt>
          <dd>{status.listen}</dd>
        </div>
        {status.role === "mirror" ? (
          <div>
            <dt className="text-sm text-ink-muted">直接上游</dt>
            <dd>{status.upstream_host}</dd>
          </div>
        ) : (
          <div>
            <dt className="text-sm text-ink-muted">发布入口</dt>
            <dd>Grail CLI</dd>
          </div>
        )}
      </dl>
      {canOperate && showArtifacts ? <DistributionArtifacts canManage={status.role === "root"} /> : null}
    </section>
  );
}

function LoginScreen({ onLoggedIn }: { onLoggedIn: () => void }) {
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
        setError("运维身份校验未通过：请检查输入是否与 Cupbearer 部署凭据一致。");
      } else {
        setError(err instanceof Error ? err.message : String(err));
      }
    } finally {
      setBusy(false);
    }
  }

  return (
    <main className="flex min-h-screen items-center justify-center px-6">
      <div className="w-full max-w-md rounded-lg border border-edge bg-panel px-8 py-10">
        <p className="text-sm font-semibold uppercase tracking-wide text-ink-faint">Cupbearer WebUI</p>
        <h1 className="mb-2 mt-2 text-2xl font-bold text-ink">操作员登录</h1>
        <p className="mb-6 text-base leading-relaxed text-ink-muted">
          本面板复用既有运维身份：输入 Cupbearer 部署凭据即可登录。凭据只用于这一次校验，
          浏览器之后只持有随机会话，任何响应都不回显凭据。
        </p>
        <form
          onSubmit={(event) => {
            event.preventDefault();
            void submit();
          }}
        >
          <Field label="部署凭据（部署/回滚共用的运维身份）">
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
            登录
          </Button>
        </form>
      </div>
    </main>
  );
}

export default function App() {
  const [session, setSession] = useState<SessionStatus | null>(null);
  const [sessionError, setSessionError] = useState<string | null>(null);
  const [setup, setSetup] = useState<{ complete: boolean } | null>(null);
  const [setupError, setSetupError] = useState<string | null>(null);
  const [view, setView] = useState<SetupView>("choose");
  const [importedCount, setImportedCount] = useState(0);
  const [setupNotice, setSetupNotice] = useState<string | null>(null);
  const [headerActions, setHeaderActions] = useState<HTMLSpanElement | null>(null);
  const rootRef = useRef<HTMLElement | null>(null);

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
        setSetupError("Cupbearer 尚未记录成功的部署或导入。");
        return;
      }
      clearWizardState();
      setSetup(result);
      setView("services");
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
      setSetupNotice(
        "开荒流程已结束，但后端尚未登记分支特定的完成回执（回执由后端在分支检查通过后生成）。可以先进入工作台查看当前状态。",
      );
      setView("services");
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
      <main className="flex min-h-screen items-center justify-center px-6">
        <Banner tone="danger">
          <div>
            <div className="font-semibold">无法获取会话状态</div>
            <div className="mt-1">{sessionError}</div>
          </div>
          <Button variant="outline" size="sm" onClick={() => void loadSession()}>
            重试
          </Button>
        </Banner>
      </main>
    );
  }

  if (!session) {
    return (
      <main className="flex min-h-screen items-center justify-center">
        <Spinner size={28} />
      </main>
    );
  }

  // 需要登录且无会话：前端整体隐藏，只给登录屏（后端同样拒绝）。
  if (session.auth_required && !session.authenticated) {
    return <LoginScreen onLoggedIn={() => void loadSession()} />;
  }

  return (
    <main className="min-h-screen px-6 py-8" ref={rootRef}>
      <div className="mx-auto max-w-6xl space-y-6">
        <header className="flex flex-wrap items-center justify-between gap-4">
          <div>
            <p className="text-sm font-semibold uppercase tracking-wide text-ink-faint">
              Cupbearer WebUI
            </p>
            <h1 className="mt-1 text-3xl font-bold text-ink">Cupbearer 工作台</h1>
          </div>
          <div className="ml-auto flex flex-wrap items-center justify-end gap-3">
            <span className="contents" ref={setHeaderActions} />
            {session.auth_required ? (
              <>
                <Badge tone="ok">已登录</Badge>
                <Button variant="ghost" size="sm" onClick={() => void logout()}>
                  退出登录
                </Button>
              </>
            ) : (
              <Badge tone={session.authenticated ? "ok" : "warn"}>{session.authenticated ? "本机受信会话" : "只读模式"}</Badge>
            )}
          </div>
        </header>

        <DistributionSummary canOperate={session.authenticated} />

        {!session.authenticated ? (
          <Banner tone="warn">
            本实例未配置部署凭据（cupbearer.token）：处于免登录模式，只读视图可用，
            触发部署/回滚会被后端拒绝（503）。
          </Banner>
        ) : null}

        {setupError ? (
          <Banner tone="danger">
            <div>无法确认开荒状态。{setupError}</div>
            <Button size="sm" variant="outline" onClick={() => void (setup ? finishSetup() : loadSetup())}>
              重试
            </Button>
          </Banner>
        ) : null}

        {setupNotice ? (
          <Banner tone="warn">
            <div>{setupNotice}</div>
          </Banner>
        ) : null}

        {setup?.complete || view === "services" ? (
          <>
            {!setup?.complete ? (
              <Button variant="ghost" onClick={() => { setView("choose"); void loadSetup(); }}>返回首次设置</Button>
            ) : null}
            <OrchestrationView canOperate={session.authenticated} headerActions={headerActions} />
          </>
        ) : !setup ? (
          setupError ? <Button variant="ghost" onClick={() => setView("services")}>查看工作台</Button> : <Spinner />
        ) : view === "choose" ? (
          <section className="space-y-4 rounded-lg border border-edge bg-panel p-6">
            <h2 className="text-xl font-bold text-ink">首次设置</h2>
            <div className="flex flex-wrap gap-3">
              <Button variant="primary" onClick={() => setView("deploy")}>
                {loadWizardState().path ? "继续部署向导" : "开荒部署"}
              </Button>
              <Button variant="outline" onClick={() => setView("import")}>开荒导入</Button>
              <Button variant="ghost" onClick={() => setView("services")}>查看工作台</Button>
            </div>
          </section>
        ) : (
          <>
            <Button variant="ghost" onClick={() => setView("choose")}>返回首次设置</Button>
            {view === "deploy" ? (
              <WizardView onComplete={() => void finishFirstRun()} />
            ) : (
              <>
                <ImportView
                  onImported={async (count) => setImportedCount((total) => total + count)}
                  onContinueToWizard={() => setView("deploy")}
                />
                {importedCount > 0 ? (
                  <Button variant="primary" onClick={() => void finishSetup()}>进入服务列表</Button>
                ) : null}
              </>
            )}
          </>
        )}
      </div>
    </main>
  );
}
