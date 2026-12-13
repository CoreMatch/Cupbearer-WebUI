package cupbearer

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// 镜像专区 / 交付快照代理方法（契约 cupbearer-webui 1.2.0）。
//
// 两条上游通道：
//   - 主编排监听器 /api/v1/distribution/* 与 /api/v1/deploy/*：标准信封，
//     复用 doRaw（X-Deploy-Token 由服务端注入）；
//   - 分发监听器 /v1/admin/nodes 注册表：不在主编排监听器上，且响应是裸
//     JSON（无 success/data 信封），必须走 doAdminRaw 并以服务端保管的
//     原站分发管理凭据（Authorization: Bearer）访问。凭据绝不下发浏览器。

// --- 主编排监听器：镜像区 ---

func (c *Client) MirrorSyncRunsRaw(ctx context.Context, query string) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodGet, "/api/v1/distribution/sync/runs"+query, nil, true)
}

// TriggerMirrorSyncRaw 透传同步触发。body 已按上游形态组装
// （scope{projects,channels} + retry_failed/force_full）。
func (c *Client) TriggerMirrorSyncRaw(ctx context.Context, body any) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodPost, "/api/v1/distribution/sync/runs", body, true)
}

func (c *Client) MirrorPolicyRaw(ctx context.Context) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodGet, "/api/v1/distribution/mirror/policy", nil, true)
}

func (c *Client) MirrorPolicyPreviewRaw(ctx context.Context, body any) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodPost, "/api/v1/distribution/mirror/policy/preview", body, true)
}

func (c *Client) MirrorPolicyApplyRaw(ctx context.Context, body any) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodPost, "/api/v1/distribution/mirror/policy/apply", body, true)
}

// MirrorNodeDetailRaw 透传下游节点详情（主编排监听器镜像路由）。
func (c *Client) MirrorNodeDetailRaw(ctx context.Context, node string) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodGet, "/api/v1/distribution/nodes/"+node, nil, true)
}

// --- 主编排监听器：交付与快照 ---

func (c *Client) DeliveriesRaw(ctx context.Context, query string) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodGet, "/api/v1/deploy/deliveries"+query, nil, true)
}

func (c *Client) DeliveryDetailRaw(ctx context.Context, delivery string) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodGet, "/api/v1/deploy/deliveries/"+delivery, nil, true)
}

func (c *Client) DeliveryApproveRaw(ctx context.Context, delivery string, body any) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodPost, "/api/v1/deploy/deliveries/"+delivery+"/approve", body, true)
}

func (c *Client) DeliveryApplyRaw(ctx context.Context, delivery string, body any) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodPost, "/api/v1/deploy/deliveries/"+delivery+"/apply", body, true)
}

func (c *Client) SnapshotsRaw(ctx context.Context, query string) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodGet, "/api/v1/deploy/snapshots"+query, nil, true)
}

// SnapshotDetailRaw / SnapshotDeleteRaw 按快照 ID 定位；上游要求 project
// 查询参数唯一定位部署单元（缺失回 400 snapshot_project_required）。
func (c *Client) SnapshotDetailRaw(ctx context.Context, snapshot, project string) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodGet, "/api/v1/deploy/snapshots/"+url.PathEscape(snapshot)+"?project="+url.QueryEscape(project), nil, true)
}

func (c *Client) SnapshotDeleteRaw(ctx context.Context, snapshot, project string) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodDelete, "/api/v1/deploy/snapshots/"+url.PathEscape(snapshot)+"?project="+url.QueryEscape(project), nil, true)
}

// SnapshotArchive 是一次成功的归档下载握手：调用方负责 Close(Body)。
// 非 2xx 一律以 *UpstreamError 返回（含 snapshot_archive_immutable 的 5xx）。
type SnapshotArchive struct {
	Status             int
	ContentType        string
	ContentDisposition string
	ContentLength      int64
	LogicalBytes       string
	Body               io.ReadCloser
}

// SnapshotArchiveRaw 以流式方式取快照归档（不进 JSON 信封透传路径）。
func (c *Client) SnapshotArchiveRaw(ctx context.Context, snapshot, project string) (*SnapshotArchive, *UpstreamError) {
	if !c.TokenConfigured() {
		return nil, &UpstreamError{Transport: true, Message: "deploy token is not configured on this Cupbearer-WebUI"}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		c.baseURL+"/api/v1/deploy/snapshots/"+url.PathEscape(snapshot)+"/download?project="+url.QueryEscape(project), nil)
	if err != nil {
		return nil, &UpstreamError{Transport: true, Message: err.Error()}
	}
	req.Header.Set("X-Deploy-Token", c.token)
	// 归档可能很大：不设整体超时（挂在专用 client 上）。
	httpClient := &http.Client{}
	resp, err := httpClient.Do(req)
	if err != nil {
		c.record(http.MethodGet, "/api/v1/deploy/snapshots/"+snapshot+"/download", 0, "", false)
		return nil, &UpstreamError{Transport: true, Message: err.Error()}
	}
	if resp.StatusCode >= http.StatusBadRequest {
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		code, message, _ := parseEnvelope(raw)
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		c.record(http.MethodGet, req.URL.Path, resp.StatusCode, code, false)
		uerr := &UpstreamError{Status: resp.StatusCode, Code: code, Message: message}
		var envelope struct {
			Data          json.RawMessage `json:"data"`
			MessageCode   string          `json:"message_code"`
			MessageParams map[string]any  `json:"message_params"`
			Params        map[string]any  `json:"params"`
		}
		if json.Unmarshal(raw, &envelope) == nil {
			uerr.Data = envelope.Data
			uerr.MessageCode = envelope.MessageCode
			uerr.MessageParams = envelope.MessageParams
			uerr.Params = envelope.Params
		}
		return nil, uerr
	}
	c.record(http.MethodGet, req.URL.Path, resp.StatusCode, "", true)
	return &SnapshotArchive{
		Status:             resp.StatusCode,
		ContentType:        resp.Header.Get("Content-Type"),
		ContentDisposition: resp.Header.Get("Content-Disposition"),
		ContentLength:      resp.ContentLength,
		LogicalBytes:       resp.Header.Get("X-Snapshot-Logical-Bytes"),
		Body:               resp.Body,
	}, nil
}

// --- 分发监听器：下游节点注册表（裸 JSON + Bearer 管理凭据） ---

// AdminNodesListRaw 取 /v1/admin/nodes 的完整 JSON 对象（形如 {"nodes":[...]}）。
func (c *Client) AdminNodesListRaw(ctx context.Context) (json.RawMessage, *UpstreamError) {
	return c.doAdminRaw(ctx, http.MethodGet, "/v1/admin/nodes", nil)
}

// AdminNodesRegisterRaw 注册下游节点，返回上游裸 JSON（node_id/public_key/
// private_key/channels）。一次性私钥只在本次响应中出现，面板不落盘、不缓存。
func (c *Client) AdminNodesRegisterRaw(ctx context.Context, body any) (json.RawMessage, *UpstreamError) {
	return c.doAdminRaw(ctx, http.MethodPost, "/v1/admin/nodes", body)
}

// AdminNodesDeleteRaw 撤销（软撤销）节点注册。
func (c *Client) AdminNodesDeleteRaw(ctx context.Context, node string) (json.RawMessage, *UpstreamError) {
	return c.doAdminRaw(ctx, http.MethodDelete, "/v1/admin/nodes/"+node, nil)
}

// doAdminRaw 访问分发管理面。上游错误响应同样是 {success:false,...} 信封或
// 裸错误对象；非 2xx 一律转 *UpstreamError 原样携带状态码/错误码。
func (c *Client) doAdminRaw(ctx context.Context, method, path string, body any) (json.RawMessage, *UpstreamError) {
	if !c.DistributionAdminConfigured() {
		return nil, &UpstreamError{Transport: true, Code: "distribution_credential_missing",
			Message: "no origin distribution admin credential is configured on this Cupbearer-WebUI"}
	}
	base, uerr := c.distAdminBaseURL(ctx)
	if uerr != nil {
		return nil, uerr
	}
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, &UpstreamError{Transport: true, Message: err.Error()}
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, reader)
	if err != nil {
		return nil, &UpstreamError{Transport: true, Message: err.Error()}
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+c.distributionAdminToken)

	httpClient := &http.Client{Timeout: 30 * time.Second}
	resp, err := httpClient.Do(req)
	if err != nil {
		c.record(method, path, 0, "", false)
		return nil, &UpstreamError{Transport: true, Message: err.Error()}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		c.record(method, path, resp.StatusCode, "", false)
		return nil, &UpstreamError{Transport: true, Message: err.Error()}
	}
	code, message, ok := parseEnvelope(raw)
	c.record(method, path, resp.StatusCode, code, resp.StatusCode < http.StatusBadRequest)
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
		if json.Unmarshal(raw, &envelope) == nil {
			uerr.Data = envelope.Data
			uerr.MessageCode = envelope.MessageCode
			uerr.MessageParams = envelope.MessageParams
			uerr.Params = envelope.Params
		}
		return nil, uerr
	}
	if !ok && code == "" && message == "" {
		// 裸 JSON 成功响应（列表/注册/撤销均为无信封形态），原样返回。
		return json.RawMessage(bytes.TrimSpace(raw)), nil
	}
	if !ok {
		return nil, &UpstreamError{Status: resp.StatusCode, Code: code, Message: message}
	}
	// 带 success 信封的上游响应：取 data 段，缺 data 时回整个对象。
	var envelope struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err == nil && len(envelope.Data) > 0 {
		return envelope.Data, nil
	}
	return json.RawMessage(bytes.TrimSpace(raw)), nil
}

// OriginAdminAuthorization 返回注入上游变更请求的原站管理 Authorization 头
// （服务端保管的凭据；未配置返回空串，由调用方 fail-closed）。
func (c *Client) OriginAdminAuthorization() string {
	if !c.DistributionAdminConfigured() {
		return ""
	}
	return "Bearer " + c.distributionAdminToken
}
