package server

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"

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
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "code": upErr.Code, "message": "分发管理令牌无效"})
		return
	}
	if upErr != nil && upErr.Code == "distribution_origin_required" {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "code": upErr.Code, "message": "请在顶级原站维护版本状态"})
		return
	}
	writeRawPassthrough(c, "artifact state updated", raw, upErr)
}
