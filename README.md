<div align="center">
  <h1>Armorial MaintenanceView</h1>
  <p><strong>One console for the work between deployments.</strong></p>
  <p><a href="./README.zh-CN.md">简体中文</a></p>
</div>

Armorial MaintenanceView gives Armorial operators one browser console for initialization, preflight, deployment, rollback, status, and run inspection. It supports bare-metal and container paths while keeping deployment credentials on the server.

## Why MaintenanceView

- **Resume the wizard.** A seven-step initialization flow preserves progress across interrupted runs.
- **Support both paths.** Operators can work with bare-metal services and managed containers from the same console.
- **Keep credentials server-side.** A server-held token enables conditional session login without exposing the token to the browser.
- **Fail closed.** Configuration responses are redacted, and mutations are rejected when credentials are unavailable.
- **Inspect the record.** Status and run details show what happened instead of reducing operations to a single success indicator.

## Learn more

- [Cupbearer backend](https://github.com/CoreMatch/HA-Cupbearer) — deployment and delivery service
- [Console frontend](frontend/src/) — browser interface source
- [Armorial Cupbearer API contract](https://github.com/CoreMatch/HA-Contract/blob/main/docs/api/openapi/ha-cupbearer.yaml) — versioned integration surface
- [Deployer documentation](https://wiki.mcnb.dev/deploy/) — Armorial operations guidance

## Boundary

It does not currently orchestrate active production, guarantee zero downtime, or provide RBAC, multi-user support, or secure-by-default operation; container triggers lack automatic rollback.

## License

[License terms](LICENSE)
