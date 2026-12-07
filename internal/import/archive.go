package importer

import (
	"archive/zip"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"sort"
	"strings"
)

// 本文件实现归档（ZIP）包：按"预览即数据"处理条目，不做任何写入。
//
// 规格依据 knowledge/0009-armorial-first-run.md §Import, adoption and restore：
// "Treat preview inputs as data. … Reject archive traversal, links escaping the
// bundle, duplicate destinations, invalid manifests, oversized expansions, and
// mismatched checksums."
//
// 拒绝项（规则 C）：
//   - 条目路径含 ".." 穿越；
//   - 绝对路径条目；
//   - 符号链接指向包外（逃逸）；
//   - 展开后总字节超过 ImportMaxBytes（0 时 512MiB 默认）；
//   - 条目数超过上限；
//   - 校验和不符。

// zipBundle 是归档包的只读视图。
type zipBundle struct {
	reader *zip.Reader
	name   string
	closer io.Closer
	files  map[string]*zip.File
	dirs   map[string]bool
	kids   map[string][]bundleEntry
}

func (z *zipBundle) Kind() string { return "archive" }

func (z *zipBundle) Root() string { return z.name }

// PhysicalPath：归档条目没有磁盘路径（内容在内存里）。
func (z *zipBundle) PhysicalPath(rel string) string { return "" }

// Close 关闭底层文件。
func (z *zipBundle) Close() error {
	if z.closer != nil {
		return z.closer.Close()
	}
	return nil
}

// Resolve 把清单声明的路径解析为归档内相对路径；越界返回 false。
// 规则 H：归档内的路径相对实例清单解析且必须落在包内。
func (z *zipBundle) Resolve(baseDir, declared string) (string, bool) {
	declared = strings.TrimSpace(declared)
	if declared == "" {
		return "", false
	}
	if path.IsAbs(declared) || strings.HasPrefix(declared, "/") {
		return "", false
	}
	cleaned, ok := cleanRelPath(slashJoin(baseDir, declared))
	if !ok {
		return "", false
	}
	return cleaned, true
}

// Read 读取归档条目内容（解压 + CRC 校验）。
func (z *zipBundle) Read(rel string) ([]byte, error) {
	file, ok := z.files[rel]
	if !ok {
		return nil, fmt.Errorf("entry %s not found in archive", rel)
	}
	rc, err := file.Open()
	if err != nil {
		return nil, fmt.Errorf("open archive entry %s: %w", rel, err)
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

// Stat 返回归档条目信息。
func (z *zipBundle) Stat(rel string) bundleStat {
	if file, ok := z.files[rel]; ok {
		return bundleStat{Exists: true, Size: int64(file.UncompressedSize64)}
	}
	if z.dirs[rel] {
		return bundleStat{Exists: true, IsDir: true}
	}
	return bundleStat{}
}

// List 返回归档内某个目录下的直接子项。
func (z *zipBundle) List(prefix string) []bundleEntry {
	return z.kids[prefix]
}

// openZipBundle 打开并校验归档文件。
func openZipBundle(filePath string, maxBytes int64, maxEntries int) (*zipBundle, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("open archive %s: %w", filePath, err)
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, fmt.Errorf("stat archive %s: %w", filePath, err)
	}
	if maxBytes > 0 && info.Size() > maxBytes {
		file.Close()
		return nil, fmt.Errorf("archive %s is %d bytes, exceeding the import limit of %d bytes", filePath, info.Size(), maxBytes)
	}
	reader, err := zip.NewReader(file, info.Size())
	if err != nil {
		file.Close()
		return nil, fmt.Errorf("read archive %s: %w", filePath, err)
	}
	bundle, err := newZipBundle(reader, filePath, maxBytes, maxEntries)
	if err != nil {
		file.Close()
		return nil, err
	}
	bundle.closer = file
	return bundle, nil
}

// newZipBundle 校验归档条目并建立索引。任一安全项不通过即返回错误。
func newZipBundle(reader *zip.Reader, name string, maxBytes int64, maxEntries int) (*zipBundle, error) {
	if maxEntries > 0 && len(reader.File) > maxEntries {
		return nil, fmt.Errorf("archive contains %d entries, exceeding the limit of %d entries", len(reader.File), maxEntries)
	}

	// 第一遍：原始条目名必须先过安全闸（绝对路径与穿越在任何前缀剥离之前判定）。
	// 剥离前缀只会去掉首段目录，不会把越界条目变安全，因此先判更严。
	for _, file := range reader.File {
		name := file.Name
		if strings.HasPrefix(name, "__MACOSX/") || path.Base(name) == ".DS_Store" {
			continue
		}
		normalized := strings.ReplaceAll(name, "\\", "/")
		if _, ok := cleanRelPath(normalized); !ok {
			return nil, fmt.Errorf("archive entry %q escapes the package (traversal or absolute path)", name)
		}
	}

	prefix := detectTopPrefix(reader.File)

	bundle := &zipBundle{
		reader: reader,
		name:   name,
		files:  map[string]*zip.File{},
		dirs:   map[string]bool{},
		kids:   map[string][]bundleEntry{},
	}

	var total uint64
	for _, file := range reader.File {
		name := file.Name
		if strings.HasPrefix(name, "__MACOSX/") || path.Base(name) == ".DS_Store" {
			continue
		}
		normalized := strings.ReplaceAll(name, "\\", "/")
		stripped := strings.TrimPrefix(normalized, prefix)
		cleaned, ok := cleanRelPath(stripped)
		if !ok {
			return nil, fmt.Errorf("archive entry %q escapes the package (traversal or absolute path)", name)
		}
		if cleaned == "." {
			continue
		}
		if file.FileInfo().IsDir() {
			bundle.dirs[cleaned] = true
			continue
		}
		total += file.UncompressedSize64
		if maxBytes > 0 && int64(total) > maxBytes {
			return nil, fmt.Errorf("archive expands to more than the import limit of %d bytes", maxBytes)
		}
		if _, dup := bundle.files[cleaned]; dup {
			return nil, fmt.Errorf("archive contains duplicate entry %q", cleaned)
		}
		if file.Mode()&fs.ModeSymlink != 0 {
			if err := bundle.checkSymlink(cleaned, file); err != nil {
				return nil, err
			}
		}
		bundle.files[cleaned] = file
	}

	bundle.index()
	return bundle, nil
}

// checkSymlink 拒绝指向包外的符号链接。
func (z *zipBundle) checkSymlink(rel string, file *zip.File) error {
	target, err := readZipEntry(file)
	if err != nil {
		return fmt.Errorf("read symlink %q: %w", rel, err)
	}
	link := strings.TrimSpace(string(target))
	if link == "" {
		return fmt.Errorf("archive entry %q is an empty symlink", rel)
	}
	if path.IsAbs(link) || strings.HasPrefix(link, "/") {
		return fmt.Errorf("archive entry %q is a symlink to an absolute path %q", rel, link)
	}
	if _, ok := cleanRelPath(slashJoin(path.Dir(rel), link)); !ok {
		return fmt.Errorf("archive entry %q is a symlink escaping the package (%q)", rel, link)
	}
	return nil
}

// index 建立目录 → 子项索引。
func (z *zipBundle) index() {
	for name := range z.files {
		dir := path.Dir(name)
		if dir == "." {
			dir = ""
		}
		z.dirs[dir] = true
		z.kids[dir] = append(z.kids[dir], bundleEntry{Name: path.Base(name)})
	}
	for dir := range z.dirs {
		if dir == "" {
			continue
		}
		parent := path.Dir(dir)
		if parent == "." {
			parent = ""
		}
		z.kids[parent] = append(z.kids[parent], bundleEntry{Name: path.Base(dir), IsDir: true})
	}
	for dir := range z.kids {
		entries := z.kids[dir]
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name < entries[j].Name })
		z.kids[dir] = entries
	}
}

// detectTopPrefix 识别归档的统一顶层目录（形如 armorial.zip → armorial/）。
// 只有当所有条目都落在同一个顶层目录下时才剥离该前缀。
func detectTopPrefix(files []*zip.File) string {
	top := ""
	count := 0
	for _, file := range files {
		name := strings.ReplaceAll(file.Name, "\\", "/")
		if strings.HasPrefix(name, "__MACOSX/") {
			continue
		}
		trimmed := strings.TrimSuffix(name, "/")
		if trimmed == "" {
			continue
		}
		if file.FileInfo().IsDir() {
			// 目录条目不参与判定（zip -r 会写入目录条目）。
			continue
		}
		parts := strings.Split(trimmed, "/")
		if len(parts) == 1 {
			return ""
		}
		if count == 0 {
			top = parts[0]
			count++
			continue
		}
		if parts[0] != top {
			return ""
		}
	}
	if count == 0 {
		return ""
	}
	return top + "/"
}

// readZipEntry 读取一个归档条目的原始内容（用于符号链接目标）。
func readZipEntry(file *zip.File) ([]byte, error) {
	rc, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}
