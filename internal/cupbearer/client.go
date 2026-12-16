package cupbearer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"Cupbearer-WebUI/internal/models"
)

// RequestRecorder 记录每一次对 Cupbearer 的代理调用（元数据级，
// 绝不记录请求头/凭据/请求体）。形态对齐 MatchCoreArena-MaintenanceView
// knowledge 0008 的请求日志环形缓冲。
type RequestRecorder interface {
	Record(method, path string, status int, code string, ok bool)
}

// UpstreamError 是一次失败的 Cupbearer 调用：
// Transport=true 表示根本没拿到 HTTP 响应（网络/解析失败），
// 否则 Status/Code/Message 来自上游响应；Data 保留上游错误信封里的
// data 段（如校验分项错误），供代理层原样透传。
type UpstreamError struct {
	Transport bool
	Status    int
	Code      string
	Message   string
	// MessageCode/MessageParams 是上游 i18n 伴生字段（顶层 message_code/
	// message_params，如 distribution 信封），代理层原样透传。
	MessageCode   string
	MessageParams map[string]any
	// Params 是上游顶层 code 的插值参数（bootstrap 信封的 code+params 伴生，
	// handlers_bootstrap.go 全部响应），代理层原样透传。
	Params map[string]any
	Data   json.RawMessage
}

func (e *UpstreamError) Error() string {
	if e.Transport {
		return fmt.Sprintf("cupbearer unreachable: %s", e.Message)
	}
	return fmt.Sprintf("cupbearer returned HTTP %d (code %s): %s", e.Status, e.Code, e.Message)
}

type Client struct {
	baseURL    string
	token      string
	httpClient *http.Client
	recorder   RequestRecorder
	// operatorToken 是站点采纳/退役批准的操作员凭据（独立于部署凭据）：
	// 服务端保管，仅注入出站 X-Operator-Token，绝不下发浏览器或写日志。
	operatorToken string
	// 分发管理面（镜像专区需要）：distributionURL 为分发节点监听器地址
	// （/v1/admin/nodes 注册表只存在于该监听器）；留空时按 deploy status 的
	// distribution.listen 派生。distributionAdminToken 是原站分发管理凭据
	// （Bearer），服务端保管、注入出站 Authorization 头，绝不下发浏览器。
	distributionURL        string
	distributionAdminToken string
	// distBaseCache 缓存派生出的分发管理面地址（60 秒）。
	distBaseCache   string
	distBaseCacheAt time.Time
	distBaseCacheMu sync.Mutex
	// triggerProbe 缓存「上游容器触发端点是否可用」的探测结论（60 秒）。
	triggerProbe   ContainerTriggerVerdict
	triggerProbeAt time.Time
	triggerProbeMu sync.Mutex
}

// ContainerTriggerVerdict 是上游容器触发端点的可用性结论。
type ContainerTriggerVerdict struct {
	// Available 为真表示端点在位、鉴权按契约强制、本地持有部署凭据，
	// 因此一次带凭据的真实触发有合理成功预期。
	Available bool
	// Reason 是稳定码（snake_case，供前端字典定位人话）；Available 为真时为空。
	// token_missing / route_missing / orchestration_disabled / upstream_refused /
	// upstream_unreachable / probe_inconclusive / probe_accepted_without_token
	Reason string
	// Status 是上游返回的 HTTP 状态码；未发起请求时为 0。
	Status int
}

// containerTriggerProbeTTL 是容器触发面探测结论的缓存时长。计划端点在向导里会被
// 反复刷新，每次都重探等于把只读浏览变成连环 POST。
const containerTriggerProbeTTL = 60 * time.Second

func NewClient(baseURL string) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		httpClient: &http.Client{
			Timeout: 10 * time.Second,
		},
	}
}

// SetDistributionAdmin 配置分发管理面地址（可留空自动派生）与原站分发管理
// 凭据。凭据只存在于服务端，仅用于出站请求头，绝不出现在任何日志或响应中。
func (c *Client) SetDistributionAdmin(distributionURL, adminToken string) {
	c.distributionURL = strings.TrimRight(strings.TrimSpace(distributionURL), "/")
	c.distributionAdminToken = strings.TrimSpace(adminToken)
}

// DistributionAdminConfigured 报告是否已配置原站分发管理凭据（只暴露布尔）。
func (c *Client) DistributionAdminConfigured() bool {
	return c.distributionAdminToken != ""
}

// DistributionAdminFingerprint 返回凭据的短指纹（sha256 前 8 位十六进制），
// 供凭据保管状态页确认“是不是那把”，绝不回显凭据本身。
func (c *Client) DistributionAdminFingerprint() string {
	if !c.DistributionAdminConfigured() {
		return ""
	}
	sum := sha256.Sum256([]byte(c.distributionAdminToken))
	return hex.EncodeToString(sum[:4])
}

// distAdminBaseURL 解析分发管理面基址：显式配置优先；否则读 deploy status
// 的 distribution.listen，用主编排地址的协议与主机替换端口派生（缓存 60s）。
func (c *Client) distAdminBaseURL(ctx context.Context) (string, *UpstreamError) {
	if strings.TrimSpace(c.distributionURL) != "" {
		return c.distributionURL, nil
	}
	c.distBaseCacheMu.Lock()
	defer c.distBaseCacheMu.Unlock()
	if c.distBaseCache != "" && time.Since(c.distBaseCacheAt) < time.Minute {
		return c.distBaseCache, nil
	}
	raw, uerr := c.DeployStatusRaw(ctx)
	if uerr != nil {
		return "", uerr
	}
	var status struct {
		Distribution struct {
			Enabled bool   `json:"enabled"`
			Listen  string `json:"listen"`
		} `json:"distribution"`
	}
	if err := json.Unmarshal(raw, &status); err != nil || !status.Distribution.Enabled || status.Distribution.Listen == "" {
		return "", &UpstreamError{Transport: true, Message: "distribution admin surface is not reachable from status (is distribution enabled upstream?)"}
	}
	listen := status.Distribution.Listen
	host, port, err := net.SplitHostPort(listen)
	if err != nil { // ":2881" 这类无前导主机的写法
		host, port = "", strings.TrimPrefix(listen, ":")
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1" // 监听在全部接口时按回环访问（面板与后端同机部署形态）
	}
	base, perr := url.Parse(c.baseURL)
	if perr != nil {
		return "", &UpstreamError{Transport: true, Message: perr.Error()}
	}
	scheme := base.Scheme
	if scheme == "https" {
		scheme = "http" // 分发监听器没有面板侧 TLS 配置约定，内部访问按明文回环
	}
	derived := scheme + "://" + host + ":" + port
	c.distBaseCache = derived
	c.distBaseCacheAt = time.Now()
	return derived, nil
}

// SetToken 配置 Cupbearer 变更端点的部署凭据。凭据只存在于服务端，
// 仅用于出站请求头，绝不出现在任何日志或响应中。
func (c *Client) SetToken(token string) {
	c.token = token
}

// TokenConfigured 报告是否已配置部署凭据（只暴露布尔状态）。
func (c *Client) TokenConfigured() bool {
	return strings.TrimSpace(c.token) != ""
}

// SetRecorder 挂接请求日志记录器。
func (c *Client) SetRecorder(recorder RequestRecorder) {
	c.recorder = recorder
}

func (c *Client) Healthz(ctx context.Context) (map[string]any, error) {
	return c.getEnvelope(ctx, "/api/v1/healthz")
}

func (c *Client) Manifest(ctx context.Context) (map[string]any, error) {
	return c.getEnvelope(ctx, "/api/v1/manifest")
}

func (c *Client) Projects(ctx context.Context) (*models.RemoteProjectsEnvelope, error) {
	var payload models.RemoteProjectsEnvelope
	if err := c.getData(ctx, "/api/v1/projects", &payload); err != nil {
		return nil, err
	}
	if payload.Projects == nil {
		payload.Projects = []models.RemoteProject{}
	}
	return &payload, nil
}

// --- 编排端点（与 Cupbearer 实际实现对齐：/api/v1/deploy/*，
// 变更端点认 X-Deploy-Token 请求头） ---

// DeployManifestsRaw 透传聚合 Manifest 视图的 data 段原始 JSON。
func (c *Client) DeployManifestsRaw(ctx context.Context) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodGet, "/api/v1/deploy/manifests", nil, false)
}

// DeployManifests 解析聚合 Manifest 视图（供代理读取 Cupbearer 的操作能力）。
func (c *Client) DeployManifests(ctx context.Context) (*models.DeployManifests, *UpstreamError) {
	raw, uerr := c.DeployManifestsRaw(ctx)
	if uerr != nil {
		return nil, uerr
	}
	var manifests models.DeployManifests
	if err := json.Unmarshal(raw, &manifests); err != nil {
		return nil, &UpstreamError{Transport: true, Message: "invalid manifests payload from cupbearer: " + err.Error()}
	}
	return &manifests, nil
}

func (c *Client) DeployDiscoveryRaw(ctx context.Context) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodGet, "/api/v1/deploy/discovery", nil, false)
}

func (c *Client) ImportDiscoveryRaw(ctx context.Context, body json.RawMessage) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodPost, "/api/v1/deploy/discovery/import", body, true)
}

func (c *Client) DeployValidateRaw(ctx context.Context) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodGet, "/api/v1/deploy/validate", nil, false)
}

// DeployPreflightRaw 透传只读前置检查报告；scope 为可选的
// "?projects=...&group=..." 查询串（已编码，空串 = 全量）。
func (c *Client) DeployPreflightRaw(ctx context.Context, scope string) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodGet, "/api/v1/deploy/preflight"+scope, nil, false)
}

func (c *Client) DeployStatusRaw(ctx context.Context) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodGet, "/api/v1/deploy/status", nil, false)
}

func (c *Client) DeployRunsRaw(ctx context.Context) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodGet, "/api/v1/deploy/runs", nil, false)
}

func (c *Client) DeployRunRaw(ctx context.Context, id string) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodGet, "/api/v1/deploy/runs/"+id, nil, false)
}

// TriggerDeploy 触发部署运行，返回运行快照原始 JSON（上游直接回 Run 对象）。
func (c *Client) TriggerDeploy(ctx context.Context, opts models.RunOptions) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodPost, "/api/v1/deploy/run", opts, true)
}

// TriggerRollback 触发回滚运行（单项目 + 可选级联），返回运行快照原始 JSON。
func (c *Client) TriggerRollback(ctx context.Context, req models.RollbackRequest) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodPost, "/api/v1/deploy/rollback", req, true)
}

// TriggerContainerDeploy 触发容器路径一键触发（compose override + up -d），
// 返回运行快照原始 JSON（运行类型 container-trigger）。
func (c *Client) TriggerContainerDeploy(ctx context.Context) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodPost, "/api/v1/deploy/container/trigger", struct{}{}, true)
}

// ReleaseChannelRaw 透传全局发布通道常驻值与可选词表（只读，契约 1.11.0）。
func (c *Client) ReleaseChannelRaw(ctx context.Context) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodGet, "/api/v1/deploy/release-channel", nil, false)
}

// ContainerTriggerProbe 探测上游 POST /api/v1/deploy/container/trigger 是否真的可用。
//
// 上游契约里这个端点没有请求体，也没有任何只读镜像（status/preflight 都不声明它），
// 唯一能区分「路由在位」与「旧上游没有这个路由」的手段就是打一个 POST。这里刻意
// **不携带部署凭据**（withAuth=false）：契约要求 deployAuth fail-closed，缺凭据的请求
// 在鉴权中间件里就被 401/503 拒绝、走不到触发逻辑，探测本身不产生运行。
//   - 401/403 → 路由在位且鉴权生效，带凭据的真实调用有成功预期 → Available
//   - 404 → 上游没有这个端点（旧版本），不启用
//   - 503 → 路由在位但上游自拒（编排面关闭 / 上游没配令牌）：点了只会失败
//   - 2xx → 上游未按契约鉴权（本探测可能已经真触发了一次），结论不作数、不启用
//
// 结论缓存 containerTriggerProbeTTL，避免向导每次刷新计划都重探一次。
func (c *Client) ContainerTriggerProbe(ctx context.Context) ContainerTriggerVerdict {
	verdict := ContainerTriggerVerdict{}
	if !c.TokenConfigured() {
		// 本实例没有部署凭据：代理层只会 503 deploy_token_missing，不打扰上游。
		verdict.Reason = "token_missing"
		return verdict
	}
	c.triggerProbeMu.Lock()
	if cached, fresh := c.triggerProbe, time.Now().Before(c.triggerProbeAt); fresh {
		verdict = cached
		c.triggerProbeMu.Unlock()
		return verdict
	}
	c.triggerProbeMu.Unlock()

	_, uerr := c.doRaw(ctx, http.MethodPost, "/api/v1/deploy/container/trigger", struct{}{}, false)
	if uerr == nil {
		verdict = ContainerTriggerVerdict{Status: http.StatusOK, Reason: "probe_accepted_without_token"}
	} else if uerr.Transport {
		verdict = ContainerTriggerVerdict{Reason: "upstream_unreachable"}
	} else {
		switch uerr.Status {
		case http.StatusUnauthorized, http.StatusForbidden:
			verdict = ContainerTriggerVerdict{Available: true, Status: uerr.Status}
		case http.StatusNotFound:
			verdict = ContainerTriggerVerdict{Status: uerr.Status, Reason: "route_missing"}
		case http.StatusServiceUnavailable:
			verdict = ContainerTriggerVerdict{Status: uerr.Status, Reason: "upstream_refused"}
			if strings.Contains(uerr.Message, "orchestration disabled") {
				verdict.Reason = "orchestration_disabled"
			}
		default:
			verdict = ContainerTriggerVerdict{Status: uerr.Status, Reason: "probe_inconclusive"}
		}
	}

	c.triggerProbeMu.Lock()
	c.triggerProbe = verdict
	c.triggerProbeAt = time.Now().Add(containerTriggerProbeTTL)
	c.triggerProbeMu.Unlock()
	return verdict
}

// SetReleaseChannelRaw 写入全局发布通道（一次改全部项目，Cupbearer 侧
// 落盘持久、下次部署生效；不回写任何项目清单）。
func (c *Client) SetReleaseChannelRaw(ctx context.Context, body json.RawMessage) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodPost, "/api/v1/deploy/release-channel", body, true)
}

// --- 首次运行初始化（向导）端点：/api/v1/deploy/bootstrap/* ---

// BootstrapStatusRaw 透传初始化层现状与向导元数据（只读）。
func (c *Client) BootstrapStatusRaw(ctx context.Context) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodGet, "/api/v1/deploy/bootstrap/status", nil, false)
}

// BootstrapInfraRaw 透传共享 MySQL/Redis 基础设施现状（只读探测）。
func (c *Client) BootstrapInfraRaw(ctx context.Context) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodGet, "/api/v1/deploy/bootstrap/infra", nil, false)
}

// BootstrapInfraMySQL 一键确保 MySQL 可用（等真能查询才返回，长耗时）。
func (c *Client) BootstrapInfraMySQL(ctx context.Context, body any) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodPost, "/api/v1/deploy/bootstrap/infra/mysql", body, true)
}

// BootstrapInfraRedis 一键确保 Redis 可用（等真能 PING 才返回，长耗时）。
func (c *Client) BootstrapInfraRedis(ctx context.Context, body any) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodPost, "/api/v1/deploy/bootstrap/infra/redis", body, true)
}

// BootstrapCredentialHints 计算凭据预填提示（契约 1.7.0；只读，仅可追溯
// 且验证通过的凭据回显明文，回显在上游记审计）。
func (c *Client) BootstrapCredentialHints(ctx context.Context, body any) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodPost, "/api/v1/deploy/bootstrap/credential-hints", body, true)
}

// BootstrapPlan 透传 dry-run 计划（校验缺值，上游 400 携带分项人话错误）。
func (c *Client) BootstrapPlan(ctx context.Context, inputs any) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodPost, "/api/v1/deploy/bootstrap/plan", inputs, true)
}

// BootstrapRun 触发一键初始化运行（异步），返回运行快照原始 JSON。
func (c *Client) BootstrapRun(ctx context.Context, inputs any) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodPost, "/api/v1/deploy/bootstrap/run", inputs, true)
}

// BootstrapRunsRaw 透传初始化运行历史。
func (c *Client) BootstrapRunsRaw(ctx context.Context) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodGet, "/api/v1/deploy/bootstrap/runs", nil, false)
}

// BootstrapRunRaw 透传单条初始化运行记录（断点续跑的可见面）。
func (c *Client) BootstrapRunRaw(ctx context.Context, id string) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodGet, "/api/v1/deploy/bootstrap/runs/"+id, nil, false)
}

// doRaw 发送请求并返回标准信封中的 data 段原始 JSON。
// withAuth 为 true 时注入部署凭据（X-Deploy-Token）；未配置则 fail-closed。
func (c *Client) doRaw(ctx context.Context, method, path string, body any, withAuth bool) (json.RawMessage, *UpstreamError) {
	return c.doRawWithAuthorization(ctx, method, path, body, withAuth, "")
}

func (c *Client) doRawWithAuthorization(ctx context.Context, method, path string, body any, withAuth bool, authorization string) (json.RawMessage, *UpstreamError) {
	if withAuth && !c.TokenConfigured() {
		return nil, &UpstreamError{Transport: true, Message: "deploy token is not configured on this Cupbearer-WebUI"}
	}

	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, &UpstreamError{Transport: true, Message: err.Error()}
		}
		reader = bytes.NewReader(data)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return nil, &UpstreamError{Transport: true, Message: err.Error()}
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if withAuth {
		req.Header.Set("X-Deploy-Token", c.token)
	}
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}

	// 触发类调用允许上游做更久的计划/预检。基础设施一键端点要等
	// MySQL/Redis 真正就绪（拉镜像+首次初始化），给足 5 分钟。
	httpClient := c.httpClient
	if method == http.MethodPost {
		timeout := 30 * time.Second
		if strings.HasPrefix(path, "/api/v1/deploy/bootstrap/infra/") {
			timeout = 5 * time.Minute
		}
		httpClient = &http.Client{Timeout: timeout}
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		c.record(method, path, 0, "", false)
		return nil, &UpstreamError{Transport: true, Message: err.Error()}
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		c.record(method, path, resp.StatusCode, "", false)
		return nil, &UpstreamError{Transport: true, Message: err.Error()}
	}

	code, message, ok := parseEnvelope(raw)
	c.record(method, path, resp.StatusCode, code, ok && resp.StatusCode < http.StatusBadRequest)

	if resp.StatusCode >= http.StatusBadRequest {
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		uerr := &UpstreamError{Status: resp.StatusCode, Code: code, Message: message}
		var envelope struct {
			Data          json.RawMessage `json:"data"`
			MessageCode   string          `json:"message_code"`
			MessageParams map[string]any  `json:"message_params"`
			Params        map[string]any  `json:"params"`
		}
		if err := json.Unmarshal(raw, &envelope); err == nil {
			uerr.Data = envelope.Data
			uerr.MessageCode = envelope.MessageCode
			uerr.MessageParams = envelope.MessageParams
			uerr.Params = envelope.Params
		}
		return nil, uerr
	}
	if !ok {
		return nil, &UpstreamError{Status: resp.StatusCode, Code: code, Message: message}
	}

	var envelope struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil || envelope.Data == nil {
		return nil, &UpstreamError{Transport: true, Message: "cupbearer response missing data field"}
	}
	return envelope.Data, nil
}

func (c *Client) DistributionArtifacts(ctx context.Context, query url.Values) (json.RawMessage, *UpstreamError) {
	path := "/api/v1/distribution/artifacts"
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	return c.doRaw(ctx, http.MethodGet, path, nil, true)
}

func (c *Client) ChangeDistributionArtifact(ctx context.Context, suffix, authorization string) (json.RawMessage, *UpstreamError) {
	return c.doRawWithAuthorization(ctx, http.MethodPost, "/api/v1/distribution/artifacts/"+suffix, struct{}{}, true, authorization)
}

// ChangeDistributionArtifactBody 与上同，但透传动作参数（grace_seconds、
// reason 等，契约 1.2.0：宽限期等动作参数要能到达上游）。
func (c *Client) ChangeDistributionArtifactBody(ctx context.Context, suffix, authorization string, body any) (json.RawMessage, *UpstreamError) {
	if body == nil {
		body = struct{}{}
	}
	return c.doRawWithAuthorization(ctx, http.MethodPost, "/api/v1/distribution/artifacts/"+suffix, body, true, authorization)
}

// parseEnvelope 尽力解析 {success, message, code} 信封；解析失败返回零值。
func parseEnvelope(raw []byte) (code, message string, ok bool) {
	var envelope struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
		Code    string `json:"code"`
		Error   string `json:"error"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return "", "", true
	}
	msg := envelope.Message
	if msg == "" {
		msg = envelope.Error
	}
	return envelope.Code, msg, envelope.Success
}

func (c *Client) record(method, path string, status int, code string, ok bool) {
	if c.recorder != nil {
		c.recorder.Record(method, path, status, code, ok)
	}
}

// getEnvelope 保留历史行为：返回完整信封（含 success/message/data），
// 供 /api/cupbearer/* 透传端点原样使用。
func (c *Client) getEnvelope(ctx context.Context, path string) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return nil, err
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		c.record(http.MethodGet, path, 0, "", false)
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		c.record(http.MethodGet, path, resp.StatusCode, "", false)
		return nil, err
	}

	code, _, ok := parseEnvelope(body)
	c.record(http.MethodGet, path, resp.StatusCode, code, ok && resp.StatusCode < http.StatusBadRequest)

	if resp.StatusCode >= http.StatusBadRequest {
		return nil, fmt.Errorf("cupbearer request failed: %s", strings.TrimSpace(string(body)))
	}

	var envelope map[string]any
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, err
	}

	return envelope, nil
}

func (c *Client) getData(ctx context.Context, path string, target any) error {
	envelope, err := c.getEnvelope(ctx, path)
	if err != nil {
		return err
	}

	data, ok := envelope["data"]
	if !ok {
		return fmt.Errorf("cupbearer response missing data field")
	}

	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}

	return json.Unmarshal(raw, target)
}
