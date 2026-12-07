package importer

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// 服务器端路径必须在导入根内：在内 → 通过，越界 → 拒绝。

func TestWithinRoot(t *testing.T) {
	root := "/srv/import"
	cases := []struct {
		target string
		want   bool
	}{
		{"/srv/import", true},
		{"/srv/import/instance-manifest.yaml", true},
		{"/srv/import/a/b/c.zip", true},
		{"/srv/import-other", false},
		{"/srv", false},
		{"/etc/passwd", false},
		{"/srv/import/../secret", false},
	}
	for _, tc := range cases {
		if got := withinRoot(root, tc.target); got != tc.want {
			t.Fatalf("withinRoot(%q, %q) = %v, want %v", root, tc.target, got, tc.want)
		}
	}
}

func TestCleanRelPath(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"auth-service", "auth-service", true},
		{"./auth-service", "auth-service", true},
		{"auth-service/", "auth-service", true},
		{".", ".", true},
		{"../escape", "", false},
		{"a/../../b", "", false},
		{"/etc/passwd", "", false},
		{"C:\\windows", "", false},
		{"", "", false},
	}
	for _, tc := range cases {
		got, ok := cleanRelPath(tc.in)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Fatalf("cleanRelPath(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestResolveServerPathInsideRoot(t *testing.T) {
	root := t.TempDir()
	manifest := filepath.Join(root, "instance-manifest.yaml")
	if err := os.WriteFile(manifest, []byte("manifest_version: 1\nkind: instance\n"), 0o600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}

	got, err := resolveServerPath([]string{root}, manifest)
	if err != nil {
		t.Fatalf("resolveServerPath: %v", err)
	}
	if got != manifest {
		t.Fatalf("resolved = %q, want %q", got, manifest)
	}

	// 相对路径按导入根解析。
	got, err = resolveServerPath([]string{root}, "instance-manifest.yaml")
	if err != nil {
		t.Fatalf("resolveServerPath(relative): %v", err)
	}
	if got != manifest {
		t.Fatalf("resolved relative = %q, want %q", got, manifest)
	}
}

func TestResolveServerPathOutsideRootIsRejected(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "instance-manifest.yaml")
	if err := os.WriteFile(outside, []byte("manifest_version: 1\n"), 0o600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}

	if _, err := resolveServerPath([]string{root}, outside); !errors.Is(err, ErrPathOutsideImportRoots) {
		t.Fatalf("err = %v, want ErrPathOutsideImportRoots", err)
	}
	// 相对路径同样不得越界。
	if _, err := resolveServerPath([]string{root}, "../outside.yaml"); !errors.Is(err, ErrPathOutsideImportRoots) {
		t.Fatalf("err = %v, want ErrPathOutsideImportRoots", err)
	}
}

func TestResolveServerPathWithoutImportRootsIsRejected(t *testing.T) {
	if _, err := resolveServerPath(nil, "/tmp/instance-manifest.yaml"); !errors.Is(err, ErrImportRootsNotConfigured) {
		t.Fatalf("err = %v, want ErrImportRootsNotConfigured", err)
	}
}

func TestResolveServerPathRejectsSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.yaml")
	if err := os.WriteFile(secret, []byte("manifest_version: 1\n"), 0o600); err != nil {
		t.Fatalf("write secret: %v", err)
	}
	link := filepath.Join(root, "link.yaml")
	if err := os.Symlink(secret, link); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}

	if _, err := resolveServerPath([]string{root}, link); !errors.Is(err, ErrPathOutsideImportRoots) {
		t.Fatalf("err = %v, want ErrPathOutsideImportRoots", err)
	}
}

func TestDirBundleResolveRejectsEscape(t *testing.T) {
	root := t.TempDir()
	bundle := newDirBundle(root, []string{root})

	if _, ok := bundle.Resolve("", "auth-service"); !ok {
		t.Fatal("relative path inside root should resolve")
	}
	if _, ok := bundle.Resolve("", "../outside"); ok {
		t.Fatal("path escaping the package must not resolve")
	}
	if _, ok := bundle.Resolve("", "/etc/passwd"); ok {
		t.Fatal("absolute path outside the import roots must not resolve")
	}
}
