package server

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"Cupbearer-WebUI/internal/cupbearer"
	"github.com/gin-gonic/gin"
)

var distributionPart = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

func (h *Handler) GetDistributionArtifacts(c *gin.Context) {
	query := url.Values{}
	for _, key := range []string{"project", "channel", "cursor"} {
		if value := c.Query(key); value != "" {
			query.Set(key, value)
		}
	}
	raw, upErr := h.client.DistributionArtifacts(c.Request.Context(), query)
	writeRawPassthrough(c, "distribution artifacts fetched", raw, upErr)
}

func (h *Handler) ChangeDistributionArtifact(c *gin.Context) {
	parts := []string{c.Param("project"), c.Param("channel"), c.Param("version"), c.Param("action")}
	for _, value := range parts {
		if !distributionPart.MatchString(value) {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_request", "message": "invalid artifact version reference or action"})
			return
		}
	}
	raw, upErr := h.client.ChangeDistributionArtifact(c.Request.Context(), strings.Join(parts, "/"), c.GetHeader("Authorization"))
	if upErr != nil && upErr.Code == "invalid_credentials" {
		body := gin.H{"success": false, "code": upErr.Code, "message": "分发管理令牌无效"}
		addMessageCompanion(body, upErr)
		c.JSON(http.StatusUnauthorized, body)
		return
	}
	if upErr != nil && upErr.Code == "distribution_origin_required" {
		body := gin.H{"success": false, "code": upErr.Code, "message": "请在顶级原站维护版本状态"}
		addMessageCompanion(body, upErr)
		c.JSON(http.StatusForbidden, body)
		return
	}
	writeRawPassthrough(c, "artifact state updated", raw, upErr)
}

// addMessageCompanion 透传上游 i18n 伴生字段（顶层 message_code/message_params）。
func addMessageCompanion(body gin.H, upErr *cupbearer.UpstreamError) {
	if upErr == nil || upErr.MessageCode == "" {
		return
	}
	body["message_code"] = upErr.MessageCode
	if upErr.MessageParams != nil {
		body["message_params"] = upErr.MessageParams
	}
}
