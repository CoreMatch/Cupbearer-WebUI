package server

import (
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"Cupbearer-WebUI/frontend"
	"Cupbearer-WebUI/internal/cupbearer"
	"Cupbearer-WebUI/internal/models"
	"Cupbearer-WebUI/internal/state"
	"github.com/gin-gonic/gin"
)

func NewRouter(cfg *models.Config, client *cupbearer.Client, store *state.Store, sessions *SessionStore, requestLog *RequestLog) *gin.Engine {
	router := gin.Default()

	// 代理信任：默认不信任任何代理——Context.ClientIP() 一律取直连远端地址，
	// 伪造 X-Forwarded-For: 127.0.0.1 无法冒充回环、绕过回环免登录门。仅当
	// server.trusted_proxies 显式列出反代 CIDR 时才解析 X-Forwarded-For；
	// 该场景要求反代用真实客户端 IP 覆写 XFF、且防火墙只放行代理来源。
	// 非法 CIDR 属安全配置错误：响亮失败，绝不静默放行。
	if len(cfg.Server.TrustedProxies) > 0 {
		if err := router.SetTrustedProxies(cfg.Server.TrustedProxies); err != nil {
			log.Fatalf("invalid server.trusted_proxies %v: %v", cfg.Server.TrustedProxies, err)
		}
	} else {
		_ = router.SetTrustedProxies(nil)
	}

	handler := NewHandler(cfg, client, store, sessions, requestLog)
	// 镜像专区/交付快照操作台账（契约 1.2.0）：路径留空用默认，构造失败
	// 只影响台账留痕、不影响代理本身（MirrorOpsLog 尽力而为语义）。
	mirrorOpsPath := strings.TrimSpace(cfg.State.MirrorOpsPath)
	if mirrorOpsPath == "" {
		mirrorOpsPath = "./data/mirror-ops.json"
	}
	handler.SetMirrorOpsLog(state.NewMirrorOpsLog(mirrorOpsPath))

	router.GET("/healthz", handler.Healthz)

	// Grail can upgrade the binary while an older JS bundle remains on disk.
	serveBrand := func(path, contentType string, data []byte) {
		serve := func(c *gin.Context) {
			c.Header("Cache-Control", "no-cache")
			c.Data(http.StatusOK, contentType, data)
		}
		router.GET(path, serve)
		router.HEAD(path, serve)
	}
	serveBrand("/favicon.ico", "image/x-icon", frontend.Favicon)
	serveBrand("/brand/ha-cupbearer-symbol-reverse-white.svg", "image/svg+xml", frontend.Symbol)
	serveBrand("/brand/armorial-symbol-reverse-white.svg", "image/svg+xml", frontend.Symbol)

	api := router.Group("/api")
	{
		// 会话端点必须在鉴权中间件之前注册：
		// 登录本身不能要求已有会话，/api/session 供前端判断是否需要登录。
		api.GET("/healthz", handler.Healthz)
		api.GET("/session", handler.SessionStatus)
		api.POST("/session/login", handler.SessionLogin)
		api.POST("/session/logout", handler.SessionLogout)

		// 其后注册的路由全部受会话门保护（auth.operator_token 为空时放行，
		// 保持历史行为）。
		api.Use(handler.authMiddleware())

		api.GET("/setup", handler.GetSetupStatus)
		api.GET("/config", handler.GetConfig)
		api.GET("/projects", handler.GetProjects)
		api.PUT("/projects/:name/deployment", handler.SaveProjectDeployment)
		api.POST("/projects/:name/precheck", handler.RunProjectPrecheck)
		api.POST("/projects/:name/initialize", handler.InitializeProject)
		api.GET("/cupbearer/healthz", handler.GetCupbearerHealthz)
		api.GET("/cupbearer/manifest", handler.GetCupbearerManifest)
		api.GET("/distribution/artifacts", handler.GetDistributionArtifacts)
		api.POST("/distribution/artifacts/:project/:channel/:version/:action", handler.ChangeDistributionArtifact)
		// 契约 1.2.0：原站管理凭据改为服务端保管，浏览器只查保管状态。
		api.GET("/distribution/credential", handler.GetDistributionCredential)
		api.GET("/request-log", handler.GetRequestLog)

		// 镜像专区（契约 1.2.0 `/api/mirror/*`）。
		mirror := api.Group("/mirror")
		{
			mirror.GET("/overview", handler.GetMirrorOverview)
			mirror.GET("/sync/runs", handler.ListMirrorSyncRuns)
			mirror.POST("/sync/runs", handler.TriggerMirrorSync)
			mirror.GET("/policy", handler.GetMirrorPolicy)
			mirror.POST("/policy/preview", handler.PreviewMirrorPolicy)
			mirror.POST("/policy/apply", handler.ApplyMirrorPolicy)
			mirror.GET("/nodes", handler.ListMirrorNodes)
			mirror.POST("/nodes", handler.RegisterMirrorNode)
			mirror.GET("/nodes/:node", handler.GetMirrorNodeDetail)
			mirror.DELETE("/nodes/:node", handler.RevokeMirrorNode)
		}

		orchestration := api.Group("/orchestration")
		{
			orchestration.GET("/manifest", handler.GetOrchestrationManifest)
			orchestration.GET("/validation", handler.GetOrchestrationValidation)
			orchestration.GET("/preflight", handler.GetOrchestrationPreflight)
			orchestration.GET("/status", handler.GetOrchestrationStatus)
			orchestration.GET("/runs", handler.GetOrchestrationRuns)
			orchestration.GET("/runs/:id", handler.GetOrchestrationRun)
			orchestration.GET("/discovery", handler.GetOrchestrationDiscovery)
			orchestration.POST("/discovery/import", handler.TriggerDiscoveryImport)
			orchestration.POST("/deploy", handler.TriggerDeploy)
			orchestration.POST("/rollback", handler.TriggerRollback)
			orchestration.POST("/container-trigger", handler.TriggerContainerDeploy)
			orchestration.GET("/release-channel", handler.GetOrchestrationReleaseChannel)
			orchestration.POST("/release-channel", handler.SetOrchestrationReleaseChannel)
			// 交付记录与快照面（契约 1.2.0）：编排连贯流的批准/应用与快照留存。
			orchestration.GET("/deliveries", handler.GetDeliveries)
			orchestration.GET("/deliveries/:delivery", handler.GetDelivery)
			orchestration.POST("/deliveries/:delivery/approve", handler.PostDeliveryApprove)
			orchestration.POST("/deliveries/:delivery/apply", handler.PostDeliveryApply)
			orchestration.GET("/snapshots", handler.GetSnapshots)
			orchestration.GET("/snapshots/:snapshot", handler.GetSnapshot)
			orchestration.DELETE("/snapshots/:snapshot", handler.DeleteSnapshot)
			orchestration.GET("/snapshots/:snapshot/download", handler.DownloadSnapshotArchive)
			// 静态站点面（契约 1.4.0）：只读清单/详情 + 操作员采纳/批准/
			// 应用/证书/回滚/退役/校验（凭据边界见 handlers_sites.go）。
			orchestration.GET("/sites", handler.GetSites)
			orchestration.GET("/sites/:site", handler.GetSite)
			orchestration.POST("/sites/:site/adopt", handler.PostSiteAdopt)
			orchestration.POST("/sites/:site/approve", handler.PostSiteApprove)
			orchestration.POST("/sites/:site/apply", handler.PostSiteApply)
			orchestration.POST("/sites/:site/certificate", handler.PostSiteCertificate)
			orchestration.POST("/sites/:site/rollback", handler.PostSiteRollback)
			orchestration.POST("/sites/:site/retire", handler.PostSiteRetire)
			orchestration.POST("/sites/:site/verify", handler.PostSiteVerify)
		}

		// 首次运行初始化向导（一键开荒）：透传 Cupbearer bootstrap 层。
		bootstrap := api.Group("/bootstrap")
		{
			bootstrap.GET("/status", handler.GetBootstrapStatus)
			bootstrap.GET("/infra", handler.GetBootstrapInfra)
			bootstrap.POST("/infra/mysql", handler.PostBootstrapInfraMySQL)
			bootstrap.POST("/infra/redis", handler.PostBootstrapInfraRedis)
			bootstrap.POST("/credential-hints", handler.PostBootstrapCredentialHints)
			bootstrap.POST("/plan", handler.PostBootstrapPlan)
			bootstrap.POST("/run", handler.PostBootstrapRun)
			bootstrap.GET("/runs", handler.GetBootstrapRuns)
			bootstrap.GET("/runs/:id", handler.GetBootstrapRun)
		}

		// 开荒操作：草稿/预览/分支回执的持久化记录。
		// 规格：刷新按服务端草稿或 run ID 续跑，故状态必须在服务端。
		operations := api.Group("/operations")
		{
			operations.POST("", handler.CreateOperation)
			operations.GET("/:id", handler.GetOperation)
			operations.GET("/:id/receipt", handler.GetOperationReceipt)
			operations.POST("/:id/complete", handler.CompleteOperation)
			operations.POST("/:id/complete-draft", handler.PostOperationCompleteDraft)
			operations.POST("/:id/verify-homepage", handler.PostOperationVerifyHomepage)
			operations.GET("/:id/ledger", handler.GetOperationLedger)
			operations.POST("/:id/ledger/steps", handler.PostOperationLedgerStep)
			operations.POST("/:id/ledger/retry", handler.PostOperationLedgerRetry)
			operations.POST("/:id/ledger/rollback", handler.PostOperationRollbackPoint)
			operations.GET("/:id/rollback-points", handler.GetOperationRollbackPoints)
		}

		// 统一设置表单：字段四级优先级解析、预览与唯一应用动作。
		settings := api.Group("/settings")
		{
			settings.POST("/preview", handler.PostSettingsPreview)
			settings.POST("/apply", handler.PostSettingsApply)
		}

		// 服务选择：依赖闭包、锁定项与 SDK 能力事实。
		api.POST("/selection/resolve", handler.PostSelectionResolve)

		// 容器编排开荒：环境探针与确认计划（纯读，无 pull / 无 start）。
		container := api.Group("/container")
		{
			container.POST("/environment", handler.PostContainerEnvironment)
			container.POST("/plan", handler.PostContainerPlan)
		}

		// 开荒后设置：实例范围的只读总览。
		api.POST("/postsetup/overview", handler.PostSetupOverview)

		// 导入：四种来源喂同一个检视器；预览期零副作用。
		imports := api.Group("/import")
		{
			imports.POST("/inspect", handler.PostImportInspect)
			imports.POST("/upload", handler.PostImportUpload)
		}
	}

	router.NoRoute(func(c *gin.Context) {
		requestedPath := strings.TrimPrefix(filepath.Clean(c.Request.URL.Path), "/")
		candidatePath := filepath.Join(cfg.Server.FrontendDist, requestedPath)
		if requestedPath != "" {
			if info, err := os.Stat(candidatePath); err == nil && !info.IsDir() {
				c.File(candidatePath)
				return
			}
		}

		indexPath := filepath.Join(cfg.Server.FrontendDist, "index.html")
		if _, err := os.Stat(indexPath); err == nil {
			c.File(indexPath)
			return
		}

		c.JSON(http.StatusServiceUnavailable, gin.H{
			"success": false,
			"message": "frontend build not found",
			"hint":    "run npm install && npm run build in Cupbearer-WebUI/frontend (Cupbearer WebUI)",
		})
	})

	return router
}
