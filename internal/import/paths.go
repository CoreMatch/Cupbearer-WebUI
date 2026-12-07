package importer

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// 本文件负责"路径包含关系"这一组基础设施：
//   - 服务器端来源的路径必须落在 cfg.Server.ImportRoots 之内（规则 B）；
//   - 包内相对路径的归一化与越界判定（相对清单解析，绝不允许逃出包）；
//   - 目录包（服务器端清单所在目录）的只读访问实现。
//
// 判定一律使用 filepath.Rel + ".." 前缀检查，并在做包含判断之前完成符号链接
// 求值（EvalSymlinks），避免用软链绕过导入根。

var (
	// ErrImportRootsNotConfigured 表示未配置服务器端导入根。
	// 规格规则 B：导入根为空时服务器端来源一律拒绝（HTTP 403）。
	ErrImportRootsNotConfigured = errors.New("server-side import roots are not configured")
	// ErrPathOutsideImportRoots 表示路径越出配置的导入根。
	ErrPathOutsideImportRoots = errors.New("path is outside the configured import roots")
)

// withinRoot 判断 target 是否位于 root 之下。
// 根与目标自身视为"在内"（相对路径为 "."）。
func withinRoot(root, target string) bool {
	if root == "" || target == "" {
		return false
	}
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return true
}

// resolveRoots 归一化导入根：绝对化 + 符号链接求值。
// 不存在或不可解析的根直接跳过（后续路径解析会因此报"找不到"）。
func resolveRoots(roots []string) []string {
	out := make([]string, 0, len(roots))
	for _, root := range roots {
		root = strings.TrimSpace(root)
		if root == "" {
			continue
		}
		abs, err := filepath.Abs(root)
		if err != nil {
			continue
		}
		if resolved, err := filepath.EvalSymlinks(abs); err == nil {
			abs = resolved
		}
		out = append(out, abs)
	}
	return out
}

// resolveServerPath 在导入根内解析服务器端路径。
//
// 规则 B：
//   - 导入根为空 → ErrImportRootsNotConfigured（调用方回 403）；
//   - 相对路径按导入根解析；
//   - 绝对路径必须落在某个导入根之下（符号链接求值后再判定）；
//   - 越界一律 ErrPathOutsideImportRoots。
func resolveServerPath(roots []string, target string) (string, error) {
	target = strings.TrimSpace(target)
	if target == "" {
		return "", errors.New("path is required")
	}
	resolvedRoots := resolveRoots(roots)
	if len(resolvedRoots) == 0 {
		return "", ErrImportRootsNotConfigured
	}

	var candidates []string
	for _, root := range resolvedRoots {
		candidate := target
		if !filepath.IsAbs(candidate) {
			candidate = filepath.Join(root, candidate)
		}
		candidate = filepath.Clean(candidate)
		if !withinRoot(root, candidate) {
			continue
		}
		candidates = append(candidates, candidate)
	}
	if len(candidates) == 0 {
		return "", fmt.Errorf("%w: %s", ErrPathOutsideImportRoots, target)
	}

	var lastErr error
	for _, candidate := range candidates {
		info, err := os.Stat(candidate)
		if err != nil {
			lastErr = err
			continue
		}
		if info.IsDir() {
			return "", fmt.Errorf("path %s is a directory, expected a manifest or archive file", candidate)
		}
		// 符号链接求值后再判定包含关系：软链不能把路径带出导入根。
		resolved, err := filepath.EvalSymlinks(candidate)
		if err == nil {
			contained := false
			for _, root := range resolvedRoots {
				if withinRoot(root, resolved) {
					contained = true
					break
				}
			}
			if !contained {
				return "", fmt.Errorf("%w: %s", ErrPathOutsideImportRoots, target)
			}
		}
		return candidate, nil
	}
	return "", fmt.Errorf("path %s not found under the configured import roots: %v", target, lastErr)
}

// slashJoin 拼接包内相对路径（斜杠分隔，根目录用 "." 表示）。
func slashJoin(dir, name string) string {
	dir = strings.Trim(strings.ReplaceAll(dir, "\\", "/"), "/")
	if dir == "" || dir == "." {
		return name
	}
	return dir + "/" + name
}

// cleanRelPath 归一化包内相对路径。
// 绝对路径、盘符路径或含 ".." 的越界路径返回 ok=false（必须拒绝）。
func cleanRelPath(p string) (string, bool) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", false
	}
	p = strings.ReplaceAll(p, "\\", "/")
	if strings.HasPrefix(p, "/") {
		return "", false
	}
	if len(p) >= 2 && p[1] == ':' {
		return "", false
	}
	parts := strings.Split(p, "/")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		switch part {
		case "", ".":
			continue
		case "..":
			return "", false
		default:
			out = append(out, part)
		}
	}
	if len(out) == 0 {
		return ".", true
	}
	return strings.Join(out, "/"), true
}

// relFromRoot 计算 target 相对 root 的斜杠相对路径（允许 ".."，用于展示）。
func relFromRoot(root, target string) string {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return target
	}
	return filepath.ToSlash(rel)
}

// dirBundle 是服务器端来源的只读包：包根 = 服务器端清单所在目录。
// 读取范围受导入根约束（相对清单目录的同级引用允许，但必须落在导入根内）。
type dirBundle struct {
	root  string
	roots []string
}

func newDirBundle(root string, roots []string) *dirBundle {
	return &dirBundle{root: root, roots: roots}
}

func (d *dirBundle) Kind() string { return "directory" }

func (d *dirBundle) Root() string { return d.root }

// PhysicalPath 返回包内条目在磁盘上的真实路径（归档包返回空串）。
func (d *dirBundle) PhysicalPath(rel string) string {
	if rel == "" {
		return ""
	}
	if filepath.IsAbs(rel) {
		return filepath.Clean(rel)
	}
	return filepath.Join(d.root, filepath.FromSlash(rel))
}

// withinRoots 判断绝对路径是否落在任一导入根之下（符号链接求值后判定）。
func (d *dirBundle) withinRoots(abs string) bool {
	resolved := abs
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		resolved = r
	}
	for _, root := range d.roots {
		if withinRoot(root, resolved) {
			return true
		}
	}
	return false
}

// Resolve 把清单里声明的源路径解析为包内相对路径；越界返回 false。
func (d *dirBundle) Resolve(baseDir, declared string) (string, bool) {
	declared = strings.TrimSpace(declared)
	if declared == "" {
		return "", false
	}
	if filepath.IsAbs(declared) {
		abs := filepath.Clean(declared)
		if !d.withinRoots(abs) {
			return "", false
		}
		return abs, true
	}
	joined := filepath.Clean(filepath.Join(d.root, filepath.FromSlash(slashJoin(baseDir, declared))))
	if !d.withinRoots(joined) {
		return "", false
	}
	return relFromRoot(d.root, joined), true
}

// Read 读取包内文件内容（只读）。
func (d *dirBundle) Read(rel string) ([]byte, error) {
	abs := d.PhysicalPath(rel)
	if abs == "" {
		return nil, fmt.Errorf("empty path")
	}
	return os.ReadFile(abs)
}

// Stat 返回包内条目信息。
func (d *dirBundle) Stat(rel string) bundleStat {
	abs := d.PhysicalPath(rel)
	if abs == "" {
		return bundleStat{}
	}
	info, err := os.Stat(abs)
	if err != nil {
		return bundleStat{}
	}
	return bundleStat{Exists: true, IsDir: info.IsDir(), Size: info.Size()}
}

// List 返回包内目录下的直接子项。
func (d *dirBundle) List(prefix string) []bundleEntry {
	dir := d.PhysicalPath(prefix)
	if dir == "" {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := make([]bundleEntry, 0, len(entries))
	for _, e := range entries {
		out = append(out, bundleEntry{Name: e.Name(), IsDir: e.IsDir()})
	}
	return out
}

// fileBundle 是"上传的独立清单"包：包内只有被上传的那一个文件。
// 规则 H：上传的独立清单不得访问操作员电脑上的相邻文件，
// 因此除清单本身外的任何引用都必须失败。
type fileBundle struct {
	path string
	name string
}

func newFileBundle(path, name string) *fileBundle {
	return &fileBundle{path: path, name: name}
}

func (f *fileBundle) Kind() string { return "file" }

func (f *fileBundle) Root() string { return filepath.Dir(f.path) }

// PhysicalPath 返回被上传文件的真实路径。
func (f *fileBundle) PhysicalPath(rel string) string {
	if rel == f.name {
		return f.path
	}
	return ""
}

// Resolve 只接受清单自身。
func (f *fileBundle) Resolve(baseDir, declared string) (string, bool) {
	declared = strings.TrimSpace(declared)
	if declared == "" {
		return "", false
	}
	if declared == f.name || declared == "./"+f.name {
		return f.name, true
	}
	return "", false
}

func (f *fileBundle) Read(rel string) ([]byte, error) {
	if rel != f.name {
		return nil, fmt.Errorf("uploaded manifest may only reference files inside the same uploaded package: %s", rel)
	}
	return os.ReadFile(f.path)
}

func (f *fileBundle) Stat(rel string) bundleStat {
	if rel != f.name {
		return bundleStat{}
	}
	info, err := os.Stat(f.path)
	if err != nil {
		return bundleStat{}
	}
	return bundleStat{Exists: true, IsDir: info.IsDir(), Size: info.Size()}
}

func (f *fileBundle) List(prefix string) []bundleEntry { return nil }
