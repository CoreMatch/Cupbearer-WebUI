package state

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"Cupbearer-WebUI/internal/models"
)

// OperationsStore 落盘开荒操作（草稿 / 预览 / 分支回执）。
//
// 规格 knowledge/0009-armorial-first-run.md §Entry and navigation：刷新后
// 按服务端草稿或 run ID 续跑；同一操作 ID 续跑不产生重复记录。因此这里
// 以操作 ID 为主键保存一份记录，写入按 ID 覆盖。
//
// 落盘格式是 {"version":1,"operations":[...]}；读取时兼容裸数组格式。
// 写入走"临时文件 + rename"，避免进程中断留下半截文件。
type OperationsStore struct {
	mu   sync.Mutex
	path string
}

// operationsFileVersion 是落盘格式版本号。
const operationsFileVersion = 1

// operationsFile 是落盘文件结构。
type operationsFile struct {
	Version    int                `json:"version"`
	Operations []models.Operation `json:"operations"`
}

// NewOperationsStore 构造落盘存储。path 为空时只在内存里操作（不落盘）。
func NewOperationsStore(path string) *OperationsStore {
	return &OperationsStore{path: path}
}

// Path 返回落盘路径。
func (s *OperationsStore) Path() string {
	return s.path
}

// Load 读取全部操作记录。文件不存在 = 还没有记录（首次运行）。
func (s *OperationsStore) Load() ([]models.Operation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadLocked()
}

// Get 按操作 ID 取回记录；不存在返回 (nil, nil)。
func (s *OperationsStore) Get(id string) (*models.Operation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ops, err := s.loadLocked()
	if err != nil {
		return nil, err
	}
	for i := range ops {
		if ops[i].ID == id {
			found := ops[i]
			return &found, nil
		}
	}
	return nil, nil
}

// Put 按操作 ID 覆盖落盘：同一 ID 续跑不产生重复记录。
func (s *OperationsStore) Put(op models.Operation) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ops, err := s.loadLocked()
	if err != nil {
		return err
	}
	replaced := false
	for i := range ops {
		if ops[i].ID == op.ID {
			ops[i] = op
			replaced = true
			break
		}
	}
	if !replaced {
		ops = append(ops, op)
	}
	return s.saveLocked(ops)
}

// Update 原子读改写：mutate 拿到记录副本，返回落盘后的记录。
// 记录不存在时返回 (nil, nil)；mutate 返回错误时不落盘。
func (s *OperationsStore) Update(id string, mutate func(*models.Operation) error) (*models.Operation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ops, err := s.loadLocked()
	if err != nil {
		return nil, err
	}
	index := -1
	for i := range ops {
		if ops[i].ID == id {
			index = i
			break
		}
	}
	if index < 0 {
		return nil, nil
	}
	if err := mutate(&ops[index]); err != nil {
		return nil, err
	}
	if err := s.saveLocked(ops); err != nil {
		return nil, err
	}
	updated := ops[index]
	return &updated, nil
}

// loadLocked 读取全部记录（调用方持有锁）。
func (s *OperationsStore) loadLocked() ([]models.Operation, error) {
	if s.path == "" {
		return nil, nil
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	if len(data) == 0 {
		return nil, nil
	}
	var file operationsFile
	if err := json.Unmarshal(data, &file); err == nil {
		return file.Operations, nil
	}
	// 兼容早期写出的裸数组格式。
	var list []models.Operation
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, err
	}
	return list, nil
}

// saveLocked 原子落盘（调用方持有锁）。
func (s *OperationsStore) saveLocked(ops []models.Operation) error {
	if s.path == "" {
		return nil
	}
	if ops == nil {
		ops = []models.Operation{}
	}
	data, err := json.MarshalIndent(operationsFile{Version: operationsFileVersion, Operations: ops}, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".operations-*")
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
	// 草稿只应含掩码值，但仍按私密数据对待（0600）。
	if err := os.Chmod(tmpName, 0o600); err != nil {
		return err
	}
	return os.Rename(tmpName, s.path)
}
