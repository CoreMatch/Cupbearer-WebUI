package state

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// MirrorOperation 是镜像专区/交付快照一次变更在面板操作台账里的记录
// （契约 cupbearer-webui 1.2.0：代理面的变更要“记入面板操作台账”，含
// 操作者、范围/目标、请求动作与结果标识）。台账只存元数据：
// 绝不记录凭据、请求体原文或一次性密钥。
type MirrorOperation struct {
	ID        string         `json:"id"`
	Kind      string         `json:"kind"` // sync_trigger / policy_apply / node_register / node_revoke / artifact_action / delivery_approve / delivery_apply / snapshot_delete
	Action    string         `json:"action"`
	Target    map[string]any `json:"target,omitempty"`
	Operator  string         `json:"operator"`
	Status    string         `json:"status"` // ok / rejected / unreachable
	HTTP      int            `json:"http,omitempty"`
	Code      string         `json:"code,omitempty"`
	Result    map[string]any `json:"result,omitempty"` // run_id / node_id / delivery_id / snapshot_id ...
	CreatedAt time.Time      `json:"created_at"`
}

// MirrorOpsLog 是追加式的操作台账（原子落盘 JSON，上限 500 条、滚动保留
// 400 条）。契约没有为它注册读取端点：它是服务端事实源，面板 UI 的可见
// 历史以上游运行记录为准。
type MirrorOpsLog struct {
	mu   sync.Mutex
	path string
}

func NewMirrorOpsLog(path string) *MirrorOpsLog {
	return &MirrorOpsLog{path: path}
}

const (
	mirrorOpsMax  = 500
	mirrorOpsKeep = 400
)

type mirrorOpsFile struct {
	Version    int               `json:"version"`
	Operations []MirrorOperation `json:"operations"`
}

// Append 尽力而为地追加一条记录；台账不可写不影响代理本身（fail-open，
// 上游审计与面板请求日志仍有凭证）。
func (l *MirrorOpsLog) Append(op MirrorOperation) {
	if l == nil || l.path == "" {
		return
	}
	if op.ID == "" {
		op.ID = newMirrorOpID()
	}
	if op.CreatedAt.IsZero() {
		op.CreatedAt = time.Now().UTC()
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	file := mirrorOpsFile{Version: 1}
	if data, err := os.ReadFile(l.path); err == nil && len(data) > 0 {
		if json.Unmarshal(data, &file) != nil {
			var list []MirrorOperation
			if json.Unmarshal(data, &list) == nil {
				file.Operations = list
			}
		}
	}
	file.Operations = append(file.Operations, op)
	if len(file.Operations) > mirrorOpsMax {
		file.Operations = file.Operations[len(file.Operations)-mirrorOpsKeep:]
	}
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return
	}
	dir := filepath.Dir(l.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, ".mirror-ops-*")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return
	}
	if err := tmp.Close(); err != nil {
		return
	}
	// 与开荒操作台账同级别对待：私密数据 0600。
	if err := os.Chmod(tmpName, 0o600); err != nil {
		return
	}
	if errors.Is(os.Rename(tmpName, l.path), os.ErrExist) {
		return
	}
}

func newMirrorOpID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
