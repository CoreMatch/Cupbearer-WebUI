package main

import (
	"log"

	"Cupbearer-WebUI/internal/config"
	"Cupbearer-WebUI/internal/cupbearer"
	"Cupbearer-WebUI/internal/server"
	"Cupbearer-WebUI/internal/state"
)

func main() {
	cfg, err := config.Load("config.yaml")
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	requestLog := server.NewRequestLog()

	client := cupbearer.NewClient(cfg.Cupbearer.BaseURL)
	// 部署凭据只存在于服务端：注入出站请求头，绝不出现在日志或响应中。
	client.SetToken(cfg.Cupbearer.Token)
	// 站点批准的操作员凭据（独立于部署凭据，契约 1.4.0）：服务端保管，
	// 只注入出站 X-Operator-Token，绝不下发浏览器。
	client.SetOperatorToken(cfg.Cupbearer.OperatorToken)
	client.SetRecorder(requestLog)
	// 原站分发管理凭据同样只存在于服务端（契约 1.2.0）：分发面地址可显式
	// 配置，留空由后端按 deploy status 派生；凭据只注入出站头，绝不下发。
	client.SetDistributionAdmin(cfg.Cupbearer.DistributionURL, cfg.Cupbearer.DistributionAdminToken)

	store := state.NewStore(cfg.State.ProjectsPath)
	sessions := server.NewSessionStore(cfg.State.SessionsPath)
	// 开荒操作（草稿/预览/分支回执）的落盘路径：留空时用默认路径。处理器按
	// 这个路径构造存储（state.NewOperationsStore），也可以在接线路由时显式
	// 注入同一个存储实例。
	if cfg.State.OperationsPath == "" {
		cfg.State.OperationsPath = "./data/operations.json"
	}
	router := server.NewRouter(cfg, client, store, sessions, requestLog)

	log.Printf("Cupbearer WebUI listening on %s", cfg.Server.Listen)
	if err := router.Run(cfg.Server.Listen); err != nil {
		log.Fatalf("run server: %v", err)
	}
}
