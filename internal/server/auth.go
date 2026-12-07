package server

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	sessionCookieName = "mvs_session"
	// cookieMaxAge 是浏览器侧 Cookie 的保留时长。服务端会话永不过期，
	// 会话生命周期完全由服务端会话表决定；400 天是主流浏览器（Chrome/
	// Firefox）强制的 Max-Age 上限，取上限让浏览器尽量长期保留 Cookie，
	// Cookie 被浏览器清掉后重新登录即可，服务端不会主动失效任何会话。
	cookieMaxAge = 400 * 24 * time.Hour
)

// SessionStore 是会话表（会话 ID 集合），服务端无过期。
// path 非空时会话落盘（JSON 数组，tmp+rename 原子写），服务重启后
// 已登录会话仍然有效；path 为空则纯内存（测试用）。
type SessionStore struct {
	mu       sync.Mutex
	path     string
	sessions map[string]struct{}
}

func NewSessionStore(path string) *SessionStore {
	s := &SessionStore{
		path:     path,
		sessions: map[string]struct{}{},
	}
	if path == "" {
		return s
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("session store: cannot read %s: %v (starting with empty sessions)", path, err)
		}
		return s
	}
	var ids []string
	if err := json.Unmarshal(data, &ids); err != nil {
		// 损坏文件显式告警并降级为空表：所有人重新登录，而不是拒绝启动。
		log.Printf("session store: %s is corrupt: %v (starting with empty sessions, operators must log in again)", path, err)
		return s
	}
	for _, id := range ids {
		s.sessions[id] = struct{}{}
	}
	return s
}

// persistLocked 把会话表原子写盘（调用方必须持有 s.mu）。
// CreateTemp 默认 0600，目录 0700：会话 ID 即凭据，不落宽松权限。
func (s *SessionStore) persistLocked() error {
	if s.path == "" {
		return nil
	}
	ids := make([]string, 0, len(s.sessions))
	for id := range s.sessions {
		ids = append(ids, id)
	}
	data, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".sessions-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // rename 成功后是 no-op，失败时清理残片
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, s.path)
}

// Create 生成新会话并落盘，返回会话 ID。落盘失败则回滚内存并报错
// （宁可登录失败，也不签发一个重启即丢的"持久"会话）。
func (s *SessionStore) Create() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	id := hex.EncodeToString(buf)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions[id] = struct{}{}
	if err := s.persistLocked(); err != nil {
		delete(s.sessions, id)
		return "", err
	}
	return id, nil
}

// Valid 校验会话（只查成员，无过期）。
func (s *SessionStore) Valid(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.sessions[id]
	return ok
}

// Revoke 注销会话并落盘。落盘失败仅告警：内存删除保留（本次运行内
// 立即失效），最坏情况是重启后该会话复活，操作员可再次登出。
func (s *SessionStore) Revoke(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, id)
	if err := s.persistLocked(); err != nil {
		log.Printf("session store: failed to persist revocation to %s: %v", s.path, err)
	}
}

// authEnabled 报告面板会话鉴权是否启用。
// 作者决策：复用既有运维身份（部署凭据）做登录验证，不为面板另起账号
// 体系。因此"是否配置了 cupbearer.token"同时决定：登录是否必需、变更
// 代理是否可用。未配置时保持历史行为：免登录（界面显示醒目提示），
// 变更端点 fail-closed。
func (h *Handler) authEnabled() bool {
	return h.cfg.Cupbearer.Token != ""
}

// loopbackTrusted 报告当前请求是否享受回环免登录：仅当配置开启
// loopback_session（Cupbearer 自启的受管形态）且对端确为回环地址。
// 面板被钉在 127.0.0.1，回环信任等价于本机操作员；部署凭据仍由服务端
// 持有转发，浏览器不接触凭据，安全边界不变。
//
// 安全前提：这里取 Context.ClientIP()，而 NewRouter 默认 SetTrustedProxies(nil)
// （不信任任何代理）——此时 ClientIP() 恒为直连远端地址，伪造
// X-Forwarded-For: 127.0.0.1 不会被当作回环。只有显式配置了
// server.trusted_proxies 才会解析 X-Forwarded-For（见 NewRouter 注释）。
func (h *Handler) loopbackTrusted(c *gin.Context) bool {
	if !h.cfg.Server.LoopbackSession {
		return false
	}
	ip := net.ParseIP(c.ClientIP())
	return ip != nil && ip.IsLoopback()
}

// authMiddleware 保护 /api/* 中在其后注册的路由。
func (h *Handler) authMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !h.authEnabled() || h.loopbackTrusted(c) {
			c.Next()
			return
		}

		id, err := c.Cookie(sessionCookieName)
		if err != nil || !h.sessions.Valid(id) {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"success": false,
				"message": "authentication required",
			})
			return
		}
		c.Next()
	}
}

// SessionStatus 返回会话状态（只含布尔标志，不含任何凭据）。
// 回环受信形态对浏览器表现为"无需登录"（auth_required=false）。
func (h *Handler) SessionStatus(c *gin.Context) {
	authenticated := false
	required := h.authEnabled()
	if required && h.loopbackTrusted(c) {
		required = false
		authenticated = true
	}
	if h.authEnabled() && !h.loopbackTrusted(c) {
		if id, err := c.Cookie(sessionCookieName); err == nil {
			authenticated = h.sessions.Valid(id)
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "session status",
		"data": gin.H{
			"auth_required": required,
			"authenticated": authenticated,
		},
	})
}

// SessionLogin 校验操作员输入的运维身份（部署凭据）并签发会话 Cookie。
// 凭据只用于这一次常量时间比较，之后浏览器仅持有随机会话 ID；
// 任何响应都不回显凭据本身。
func (h *Handler) SessionLogin(c *gin.Context) {
	if !h.authEnabled() {
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"message": "authentication is not enabled on this instance",
			"data":    gin.H{"auth_required": false},
		})
		return
	}

	var input struct {
		Token string `json:"token"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "invalid login payload",
		})
		return
	}

	if subtle.ConstantTimeCompare([]byte(input.Token), []byte(h.cfg.Cupbearer.Token)) != 1 {
		c.JSON(http.StatusUnauthorized, gin.H{
			"success": false,
			"message": "operator token rejected",
		})
		return
	}

	id, err := h.sessions.Create()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "failed to create session",
		})
		return
	}

	// Secure 位由 server.cookie_secure 控制：本机 HTTP 默认关闭，经 HTTPS
	// 对外暴露时置 true。httpOnly 恒为 true（脚本不可读）。
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(sessionCookieName, id, int(cookieMaxAge.Seconds()), "/", "", h.cfg.Server.CookieSecure, true)
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "session established",
		"data":    gin.H{"auth_required": true},
	})
}

// SessionLogout 注销当前会话。
func (h *Handler) SessionLogout(c *gin.Context) {
	if id, err := c.Cookie(sessionCookieName); err == nil {
		h.sessions.Revoke(id)
	}
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(sessionCookieName, "", -1, "/", "", h.cfg.Server.CookieSecure, true)
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "session revoked",
	})
}
