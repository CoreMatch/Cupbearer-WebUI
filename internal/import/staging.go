package importer

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"Cupbearer-WebUI/internal/manifests"
)

// 本文件实现上传暂存：预览期唯一的写盘位置。
//
// 规格依据 knowledge/0009-armorial-first-run.md §Import, adoption and restore：
// "Inspect within configured import roots or private upload staging."、
// "No hooks, service starts, database writes, or credential generation during
// preview."——因此除上传暂存外，检视期不得在磁盘产生任何文件。
//
// 规则 I：暂存目录取 cfg.State.ImportStagingDir（默认 ./data/import-staging）；
// 上传落盘后给出 upload_id 与内容摘要；upload_id 必须能安全映射回暂存文件
// （拒绝路径穿越）。

const (
	// uploadKindManifest 表示暂存的是清单（.yaml/.yml）。
	uploadKindManifest = "manifest"
	// uploadKindArchive 表示暂存的是归档（.zip）。
	uploadKindArchive = "archive"
)

var (
	// ErrUploadTooLarge 表示上传超过大小上限。
	ErrUploadTooLarge = errors.New("upload exceeds the import size limit")
	// ErrEmptyUpload 表示上传内容为空。
	ErrEmptyUpload = errors.New("uploaded file is empty")
	// ErrInvalidUploadID 表示 upload_id 非法（含路径穿越尝试）。
	ErrInvalidUploadID = errors.New("invalid upload id")
	// ErrUploadNotFound 表示暂存区没有该 upload_id。
	ErrUploadNotFound = errors.New("upload not found")
	// ErrUnsupportedUpload 表示上传文件类型不受支持。
	ErrUnsupportedUpload = errors.New("unsupported upload file type")
)

// uploadIDPattern 限定 upload_id 形态：16 字节随机数的十六进制。
// 任何路径穿越形态（../、/、含分隔符）都不匹配，直接拒绝。
var uploadIDPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

// Upload 是一个已暂存的上传条目。
type Upload struct {
	// ID 是 upload_id。
	ID string `json:"upload_id"`
	// Name 是原始文件名（只用于判定清单/归档与展示）。
	Name string `json:"name"`
	// Kind 是 uploadKindManifest / uploadKindArchive。
	Kind string `json:"kind"`
	// Digest 是内容摘要（sha256:…）。
	Digest string `json:"digest"`
	// Size 是字节数。
	Size int64 `json:"size"`
	// Path 是暂存文件的真实路径（不对外暴露）。
	Path string `json:"-"`
}

// Staging 是上传暂存区。
type Staging struct {
	dir string
}

// NewStaging 构造暂存区；空目录取默认 ./data/import-staging。
func NewStaging(dir string) *Staging {
	return &Staging{dir: strings.TrimSpace(dir)}
}

// Dir 返回暂存目录。
func (s *Staging) Dir() string {
	if s.dir == "" {
		return DefaultStagingDir
	}
	return s.dir
}

// Save 把上传内容写入暂存区，返回 upload_id 与内容摘要。
// 任何失败都会清掉半成品，暂存区不留残骸。
func (s *Staging) Save(r io.Reader, name string, maxBytes int64) (*Upload, error) {
	safeName := sanitizeUploadName(name)
	if safeName == "" {
		return nil, fmt.Errorf("%w: missing file name", ErrUnsupportedUpload)
	}
	kind := classifyUpload(safeName)
	if kind == "" {
		return nil, fmt.Errorf("%w: %s (expected a .yaml/.yml manifest or a .zip archive)", ErrUnsupportedUpload, safeName)
	}

	dir := s.Dir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create staging dir: %w", err)
	}
	id, err := newUploadID()
	if err != nil {
		return nil, err
	}
	target := filepath.Join(dir, id)
	if !withinRoot(dir, target) {
		return nil, fmt.Errorf("%w: %s", ErrInvalidUploadID, id)
	}
	if err := os.Mkdir(target, 0o700); err != nil {
		return nil, fmt.Errorf("create staging entry: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(target) }

	contentPath := filepath.Join(target, "content")
	file, err := os.OpenFile(contentPath, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		cleanup()
		return nil, fmt.Errorf("create staged file: %w", err)
	}
	hasher := sha256.New()
	reader := r
	if maxBytes > 0 {
		reader = io.LimitReader(r, maxBytes+1)
	}
	size, err := io.Copy(io.MultiWriter(file, hasher), reader)
	closeErr := file.Close()
	if err != nil {
		cleanup()
		return nil, fmt.Errorf("write staged file: %w", err)
	}
	if closeErr != nil {
		cleanup()
		return nil, fmt.Errorf("close staged file: %w", closeErr)
	}
	if maxBytes > 0 && size > maxBytes {
		cleanup()
		return nil, fmt.Errorf("%w: %d bytes exceeds %d bytes", ErrUploadTooLarge, size, maxBytes)
	}
	if size == 0 {
		cleanup()
		return nil, ErrEmptyUpload
	}

	upload := &Upload{
		ID:     id,
		Name:   safeName,
		Kind:   kind,
		Digest: "sha256:" + hex.EncodeToString(hasher.Sum(nil)),
		Size:   size,
		Path:   contentPath,
	}
	meta, err := json.Marshal(upload)
	if err != nil {
		cleanup()
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(target, "meta.json"), meta, 0o600); err != nil {
		cleanup()
		return nil, fmt.Errorf("write staging metadata: %w", err)
	}
	return upload, nil
}

// Resolve 把 upload_id 安全地映射回暂存条目。
// upload_id 形态非法（含路径穿越）一律拒绝。
func (s *Staging) Resolve(id string) (*Upload, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("%w: empty upload id", ErrInvalidUploadID)
	}
	if !uploadIDPattern.MatchString(id) {
		return nil, fmt.Errorf("%w: %q", ErrInvalidUploadID, id)
	}
	dir := s.Dir()
	target := filepath.Join(dir, id)
	if !withinRoot(dir, target) {
		return nil, fmt.Errorf("%w: %q", ErrInvalidUploadID, id)
	}
	meta, err := os.ReadFile(filepath.Join(target, "meta.json"))
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrUploadNotFound, id)
	}
	var upload Upload
	if err := json.Unmarshal(meta, &upload); err != nil {
		return nil, fmt.Errorf("read staging metadata: %w", err)
	}
	upload.ID = id
	upload.Path = filepath.Join(target, "content")
	return &upload, nil
}

// sanitizeUploadName 只保留文件名字符，拒绝带路径的原始名。
func sanitizeUploadName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	name = strings.ReplaceAll(name, "\\", "/")
	if strings.Contains(name, "/") {
		name = path.Base(name)
	}
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." {
		return ""
	}
	return name
}

// classifyUpload 判定上传内容是清单还是归档。
func classifyUpload(name string) string {
	if manifests.LooksLikeManifestPath(name) {
		return uploadKindManifest
	}
	if strings.HasSuffix(strings.ToLower(name), ".zip") {
		return uploadKindArchive
	}
	return ""
}

// newUploadID 生成 16 字节随机 upload_id。
func newUploadID() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate upload id: %w", err)
	}
	return hex.EncodeToString(buf), nil
}
