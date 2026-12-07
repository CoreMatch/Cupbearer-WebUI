package importer

import (
	"archive/zip"
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"Cupbearer-WebUI/internal/models"
)

// 归档按数据检视：穿越、绝对路径、逃逸符号链接、超限展开、条目数超限一律拒绝。

type zipEntry struct {
	Name    string
	Content string
	Mode    fs.FileMode
}

// buildZip 组装一个 zip 字节流。
func buildZip(t *testing.T, entries []zipEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	for _, entry := range entries {
		header := &zip.FileHeader{Name: entry.Name, Method: zip.Deflate}
		if entry.Mode != 0 {
			header.SetMode(entry.Mode)
		}
		target, err := writer.CreateHeader(header)
		if err != nil {
			t.Fatalf("create zip entry %s: %v", entry.Name, err)
		}
		if _, err := target.Write([]byte(entry.Content)); err != nil {
			t.Fatalf("write zip entry %s: %v", entry.Name, err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return buf.Bytes()
}

// openTestBundle 把 zip 字节写盘后按归档包打开（走生产路径 openZipBundle）。
func openTestBundle(t *testing.T, content []byte, maxBytes int64, maxEntries int) (*zipBundle, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "bundle.zip")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatalf("write archive: %v", err)
	}
	return openZipBundle(path, maxBytes, maxEntries)
}

func TestArchiveRejectsTraversalEntry(t *testing.T) {
	content := buildZip(t, []zipEntry{
		{Name: "instance-manifest.yaml", Content: "manifest_version: 1\nkind: instance\n"},
		{Name: "../evil.txt", Content: "owned"},
	})
	if _, err := openTestBundle(t, content, DefaultMaxBytes, DefaultMaxEntries); err == nil {
		t.Fatal("archive with a traversal entry must be rejected")
	} else if !strings.Contains(err.Error(), "escapes the package") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestArchiveRejectsAbsolutePathEntry(t *testing.T) {
	content := buildZip(t, []zipEntry{
		{Name: "/etc/passwd", Content: "owned"},
	})
	if _, err := openTestBundle(t, content, DefaultMaxBytes, DefaultMaxEntries); err == nil {
		t.Fatal("archive with an absolute path entry must be rejected")
	}
}

func TestArchiveRejectsEscapingSymlink(t *testing.T) {
	content := buildZip(t, []zipEntry{
		{Name: "instance-manifest.yaml", Content: "manifest_version: 1\nkind: instance\n"},
		{Name: "link", Content: "../../etc/passwd", Mode: fs.ModeSymlink | 0o777},
	})
	if _, err := openTestBundle(t, content, DefaultMaxBytes, DefaultMaxEntries); err == nil {
		t.Fatal("archive with an escaping symlink must be rejected")
	} else if !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestArchiveRejectsOversizedExpansion(t *testing.T) {
	content := buildZip(t, []zipEntry{
		{Name: "instance-manifest.yaml", Content: "manifest_version: 1\nkind: instance\n"},
		{Name: "big.bin", Content: strings.Repeat("a", 4096)},
	})
	if _, err := openTestBundle(t, content, 1024, DefaultMaxEntries); err == nil {
		t.Fatal("archive expanding beyond the limit must be rejected")
	} else if !strings.Contains(err.Error(), "limit") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestArchiveRejectsTooManyEntries(t *testing.T) {
	entries := []zipEntry{{Name: "instance-manifest.yaml", Content: "manifest_version: 1\nkind: instance\n"}}
	for i := 0; i < 20; i++ {
		entries = append(entries, zipEntry{Name: "file-" + string(rune('a'+i)) + ".txt", Content: "x"})
	}
	content := buildZip(t, entries)
	if _, err := openTestBundle(t, content, DefaultMaxBytes, 5); err == nil {
		t.Fatal("archive with too many entries must be rejected")
	} else if !strings.Contains(err.Error(), "entries") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestArchiveRejectsDuplicateEntries(t *testing.T) {
	content := buildZip(t, []zipEntry{
		{Name: "instance-manifest.yaml", Content: "manifest_version: 1\nkind: instance\n"},
		{Name: "instance-manifest.yaml", Content: "manifest_version: 1\nkind: instance\n"},
	})
	if _, err := openTestBundle(t, content, DefaultMaxBytes, DefaultMaxEntries); err == nil {
		t.Fatal("archive with duplicate entries must be rejected")
	}
}

func TestArchiveStripsSingleTopLevelDirectory(t *testing.T) {
	content := buildZip(t, []zipEntry{
		{Name: "armorial/instance-manifest.yaml", Content: "manifest_version: 1\nkind: instance\n"},
		{Name: "armorial/auth-service/deploy-manifest.yaml", Content: "project: hrpauth\n"},
	})
	bundle, err := openTestBundle(t, content, DefaultMaxBytes, DefaultMaxEntries)
	if err != nil {
		t.Fatalf("open archive: %v", err)
	}
	if !bundle.Stat("instance-manifest.yaml").Exists {
		t.Fatal("top level prefix should be stripped")
	}
	if !bundle.Stat("auth-service/deploy-manifest.yaml").Exists {
		t.Fatal("nested entry should be addressable after stripping the prefix")
	}
}

func TestArchiveRejectsChecksumMismatch(t *testing.T) {
	// 校验和不符由检视器统一判定（包内 SHA256SUMS）。
	content := buildZip(t, []zipEntry{
		{Name: "deploy-manifest.yaml", Content: authServiceManifestFixture},
		{Name: "SHA256SUMS", Content: "0000000000000000000000000000000000000000000000000000000000000000  deploy-manifest.yaml\n"},
	})
	bundle, err := openTestBundle(t, content, DefaultMaxBytes, DefaultMaxEntries)
	if err != nil {
		t.Fatalf("open archive: %v", err)
	}
	inv, err := (&Inspector{opts: Options{}}).inspect(newInventory(models.SourceUploadedArchive), bundle, "deploy-manifest.yaml", "")
	if err == nil {
		t.Fatal("checksum mismatch must be rejected")
	}
	if len(inv.Errors) == 0 {
		t.Fatal("errors must list the checksum mismatch")
	}
	if !strings.Contains(strings.Join(inv.Errors, ";"), "checksum mismatch") {
		t.Fatalf("unexpected errors: %v", inv.Errors)
	}
}
