<div align="center">
  <h1>Cupbearer WebUI</h1>
  <p><strong>部署之间的运维工作，一个控制台完成。</strong></p>
  <p><a href="./README.md">English</a></p>
</div>

Cupbearer WebUI 为 Armorial 运维人员提供一个浏览器控制台，涵盖初始化、预检、部署、回滚、状态与运行记录检查。它支持裸金属和容器路径，同时将部署凭据保留在服务端。

## 为什么选择 Cupbearer WebUI

- **向导可续跑。** 七步初始化流程在中断后保留进度，便于继续。
- **双路径共用。** 运维人员可在同一控制台处理裸金属服务与托管容器。
- **凭据留在服务端。** 服务端持有令牌并据此启用条件式会话登录，浏览器不会接触该令牌。
- **默认拒绝变更。** 配置响应经过脱敏；凭据不可用时，变更操作会被拒绝。
- **过程有据可查。** 状态与运行详情展示实际过程，而不只给出一个成功标志。

## 进一步了解

- [Cupbearer 后端](https://github.com/CoreMatch/Cupbearer) — 部署与交付服务
- [控制台前端](frontend/src/) — 浏览器界面源码
- [Armorial Cupbearer API 契约](https://github.com/CoreMatch/MC-Contract/blob/main/docs/api/openapi/ha-cupbearer.yaml) — 版本化集成接口
- [Cupbearer 文档](https://wiki.mcnb.dev/deploy/) — Armorial 运维指引

## 本地构建和测试

```sh
git submodule update --init ha-ui
npm --prefix frontend ci
npm --prefix frontend run build
go test ./...
go build -o cupbearer-webui .
```

前端产物在 `frontend/dist`。Go 服务读取工作目录的 `config.yaml`，可按 [config.example.yaml](config.example.yaml) 设置目标 Cupbearer 后端。

## 边界

它目前不编排生产中的实际服务，不保证零停机，也不提供 RBAC、多用户支持或默认安全的运行条件；容器触发路径没有自动回滚。

## 许可证

[许可证条款](LICENSE)
