<div align="center">
  <h1>Cupbearer WebUI</h1>
  <p><strong>One console for the work between deployments.</strong></p>
  <p><a href="./README.zh-CN.md">简体中文</a></p>
</div>

Cupbearer WebUI gives Armorial operators one browser console for initialization, preflight, deployment, rollback, status, and run inspection. It supports bare-metal and container paths while keeping deployment credentials on the server.

## Why Cupbearer WebUI

- **Resume the wizard.** A seven-step initialization flow preserves progress across interrupted runs.
- **Support both paths.** Operators can work with bare-metal services and managed containers from the same console.
- **Keep credentials server-side.** A server-held token enables conditional session login without exposing the token to the browser.
- **Fail closed.** Configuration responses are redacted, and mutations are rejected when credentials are unavailable.
- **Inspect the record.** Status and run details show what happened instead of reducing operations to a single success indicator.

## Learn more

- [Cupbearer backend](https://github.com/CoreMatch/Cupbearer) — deployment and delivery service
- [Console frontend](frontend/src/) — browser interface source
- [Armorial Cupbearer API contract](https://github.com/CoreMatch/MC-Contract/blob/main/docs/api/openapi/ha-cupbearer.yaml) — versioned integration surface
- [Cupbearer documentation](https://wiki.mcnb.dev/deploy/) — Armorial operations guidance

## Local build and tests

```sh
git submodule update --init ha-ui
npm --prefix frontend ci
npm --prefix frontend run build
go test ./...
go build -o cupbearer-webui .
```

The frontend output is in `frontend/dist`. The Go server reads `config.yaml` from its working directory. Start from [config.example.yaml](config.example.yaml) and point the backend URL to the intended Cupbearer instance.

## Boundary

It does not currently orchestrate active production, guarantee zero downtime, or provide RBAC, multi-user support, or secure-by-default operation; container triggers lack automatic rollback.

## License

[License terms](LICENSE)
