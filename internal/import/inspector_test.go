package importer

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"Cupbearer-WebUI/internal/manifests"
	"Cupbearer-WebUI/internal/models"
)

// 统一检视器的行为约束：
//   - 四来源喂同一个检视器，相同内容得到相同摘要与相同服务清单；
//   - 身份来自源路径下的 deploy-manifest.yaml（目录名不携带身份）；
//   - 清单缺失/项目重复必须指出具体路径；
//   - MySQL 目标库只取清单声明；
//   - 预览期零副作用；
//   - upload_id 路径穿越必须拒绝。

const instanceManifestFixture = `manifest_version: 1
kind: instance
supervisor: tinyvisor
services:
  - path: auth-service
    install_dir: /srv/armorial/core
    ports: {http: 2778}
    public_url: https://auth.example.org
    hosting: caddy
    credentials:
      oauth_client_secret: "never-returned"
    mysql:
      - path: database/hrpa.sql
        database: armorial_core
  - path: frontend
    public_url: https://armorial.example.org
    hosting: external
`

const authServiceManifestFixture = `manifest_version: 1
kind: service
project: hrpauth
display_name: Armorial Core
service_version: "1.4.0"
facts:
  ports:
    - name: http
      port: 2778
      exposure: loopback
  depends_on:
    - project: ha-mysql
      kind: required
  data_dirs:
    - ./storage
  config:
    - path: config.yaml
      template_version: "1"
  external:
    - project: ha-mysql
      kind: mysql
      requirement: "MySQL 8.0 account hrpa"
`

const frontendServiceManifestFixture = `manifest_version: 1
kind: service
project: armorial-webui
display_name: Armorial WebUI
service_version: "2.1.0"
static_assets: ./dist
facts:
  ports:
    - name: http
      port: 8080
`

// fixtureFiles 是标准样例包（对应规格 §Example bundle）。
func fixtureFiles() map[string]string {
	return map[string]string{
		"instance-manifest.yaml":            instanceManifestFixture,
		"auth-service/deploy-manifest.yaml": authServiceManifestFixture,
		"auth-service/config.yaml":          "server:\n  http:\n    port: 2778\n",
		"auth-service/storage/state.db":     "state",
		"frontend/deploy-manifest.yaml":     frontendServiceManifestFixture,
		"database/hrpa.sql":                 "CREATE DATABASE armorial_core;\n",
	}
}

// writeTree 写出一组文件（相对路径 → 内容）。
func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", full, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}
}

// zipTree 把目录树打成 zip 字节。
func zipTree(t *testing.T, root string) []byte {
	t.Helper()
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		target, err := writer.Create(filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		_, err = target.Write(content)
		return err
	})
	if err != nil {
		t.Fatalf("zip tree: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return buf.Bytes()
}

// snapshotTree 记录目录树下所有文件（路径 → 大小），用于零副作用比对。
func snapshotTree(t *testing.T, root string) map[string]int64 {
	t.Helper()
	out := map[string]int64{}
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		out[filepath.ToSlash(path)] = info.Size()
		return nil
	})
	if err != nil {
		t.Fatalf("snapshot tree: %v", err)
	}
	return out
}

// stageBytes 把内容落到暂存区，返回 upload 条目。
func stageBytes(t *testing.T, stagingDir, name string, content []byte) *Upload {
	t.Helper()
	upload, err := NewStaging(stagingDir).Save(bytes.NewReader(content), name, DefaultMaxBytes)
	if err != nil {
		t.Fatalf("stage upload: %v", err)
	}
	return upload
}

func TestInspectServerPathAndUploadProduceSameInventory(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, fixtureFiles())
	stagingDir := t.TempDir()
	inspector := NewInspector(Options{ImportRoots: []string{root}, StagingDir: stagingDir})

	serverInventory, err := inspector.Inspect(models.ImportSource{
		Kind: models.SourceServerManifest,
		Path: filepath.Join(root, "instance-manifest.yaml"),
	})
	if err != nil {
		t.Fatalf("inspect server manifest: %v", err)
	}
	if len(serverInventory.Services) != 2 {
		t.Fatalf("expected 2 services, got %d (%+v)", len(serverInventory.Services), serverInventory.Services)
	}

	upload := stageBytes(t, stagingDir, "armorial.zip", zipTree(t, root))
	uploadedInventory, err := inspector.Inspect(models.ImportSource{
		Kind:     models.SourceUploadedArchive,
		UploadID: upload.ID,
	})
	if err != nil {
		t.Fatalf("inspect uploaded archive: %v", err)
	}

	if serverInventory.Digest == "" || !strings.HasPrefix(serverInventory.Digest, "sha256:") {
		t.Fatalf("unexpected digest %q", serverInventory.Digest)
	}
	if serverInventory.Digest != uploadedInventory.Digest {
		t.Fatalf("digest mismatch: server %q uploaded %q", serverInventory.Digest, uploadedInventory.Digest)
	}
	if !reflect.DeepEqual(serverInventory.Services, uploadedInventory.Services) {
		t.Fatalf("services mismatch:\nserver   = %+v\nuploaded = %+v", serverInventory.Services, uploadedInventory.Services)
	}
	if !reflect.DeepEqual(serverInventory.Backups, uploadedInventory.Backups) {
		t.Fatalf("backups mismatch:\nserver   = %+v\nuploaded = %+v", serverInventory.Backups, uploadedInventory.Backups)
	}
	if serverInventory.Kind != uploadedInventory.Kind || serverInventory.Supervisor != uploadedInventory.Supervisor {
		t.Fatalf("manifest metadata mismatch: %+v vs %+v", serverInventory, uploadedInventory)
	}
}

func TestInspectServerArchivePathMatchesUploadedArchive(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, fixtureFiles())
	archiveRoot := t.TempDir()
	archivePath := filepath.Join(archiveRoot, "armorial.zip")
	if err := os.WriteFile(archivePath, zipTree(t, root), 0o600); err != nil {
		t.Fatalf("write archive: %v", err)
	}
	stagingDir := t.TempDir()
	inspector := NewInspector(Options{ImportRoots: []string{archiveRoot}, StagingDir: stagingDir})

	serverInventory, err := inspector.Inspect(models.ImportSource{
		Kind: models.SourceServerArchive,
		Path: archivePath,
	})
	if err != nil {
		t.Fatalf("inspect server archive: %v", err)
	}
	upload := stageBytes(t, stagingDir, "armorial.zip", zipTree(t, root))
	uploadedInventory, err := inspector.Inspect(models.ImportSource{
		Kind:     models.SourceUploadedArchive,
		UploadID: upload.ID,
	})
	if err != nil {
		t.Fatalf("inspect uploaded archive: %v", err)
	}
	if serverInventory.Digest != uploadedInventory.Digest {
		t.Fatalf("digest mismatch: %q vs %q", serverInventory.Digest, uploadedInventory.Digest)
	}
	if !reflect.DeepEqual(serverInventory.Services, uploadedInventory.Services) {
		t.Fatalf("services mismatch: %+v vs %+v", serverInventory.Services, uploadedInventory.Services)
	}
}

func TestInspectRejectsPathOutsideImportRoot(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	writeTree(t, outside, fixtureFiles())
	inspector := NewInspector(Options{ImportRoots: []string{root}, StagingDir: t.TempDir()})

	inventory, err := inspector.Inspect(models.ImportSource{
		Kind: models.SourceServerManifest,
		Path: filepath.Join(outside, "instance-manifest.yaml"),
	})
	if err == nil {
		t.Fatal("path outside the import roots must be rejected")
	}
	if len(inventory.Errors) == 0 {
		t.Fatal("rejected inventory must list the reason")
	}
}

func TestInspectAcceptsPathInsideImportRoot(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, fixtureFiles())
	inspector := NewInspector(Options{ImportRoots: []string{root}, StagingDir: t.TempDir()})

	inventory, err := inspector.Inspect(models.ImportSource{
		Kind: models.SourceServerManifest,
		Path: filepath.Join(root, "instance-manifest.yaml"),
	})
	if err != nil {
		t.Fatalf("inspect inside import root: %v", err)
	}
	if len(inventory.Errors) != 0 {
		t.Fatalf("unexpected errors: %v", inventory.Errors)
	}
}

func TestInspectWithoutImportRootsRejectsServerSource(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, fixtureFiles())
	inspector := NewInspector(Options{StagingDir: t.TempDir()})

	_, err := inspector.Inspect(models.ImportSource{
		Kind: models.SourceServerManifest,
		Path: filepath.Join(root, "instance-manifest.yaml"),
	})
	if err == nil {
		t.Fatal("server-side source must be rejected when no import root is configured")
	}
	var reject *RejectError
	if !errors.As(err, &reject) || reject.Status != statusForbidden {
		t.Fatalf("expected a 403 rejection, got %v", err)
	}
}

func TestInspectReportsMissingDeveloperManifestPath(t *testing.T) {
	root := t.TempDir()
	files := fixtureFiles()
	delete(files, "frontend/deploy-manifest.yaml")
	writeTree(t, root, files)
	inspector := NewInspector(Options{ImportRoots: []string{root}, StagingDir: t.TempDir()})

	inventory, err := inspector.Inspect(models.ImportSource{
		Kind: models.SourceServerManifest,
		Path: filepath.Join(root, "instance-manifest.yaml"),
	})
	if err == nil {
		t.Fatal("missing developer manifest must be rejected")
	}
	joined := strings.Join(inventory.Errors, ";")
	if !strings.Contains(joined, "frontend/deploy-manifest.yaml") {
		t.Fatalf("errors must point at the missing manifest path: %v", inventory.Errors)
	}
}

func TestInspectReportsDuplicateProjectPaths(t *testing.T) {
	root := t.TempDir()
	files := fixtureFiles()
	files["auth-service-copy/deploy-manifest.yaml"] = authServiceManifestFixture
	files["instance-manifest.yaml"] = strings.Replace(instanceManifestFixture,
		"  - path: frontend",
		"  - path: auth-service-copy\n  - path: frontend", 1)
	writeTree(t, root, files)
	inspector := NewInspector(Options{ImportRoots: []string{root}, StagingDir: t.TempDir()})

	inventory, err := inspector.Inspect(models.ImportSource{
		Kind: models.SourceServerManifest,
		Path: filepath.Join(root, "instance-manifest.yaml"),
	})
	if err == nil {
		t.Fatal("duplicate project must be rejected")
	}
	joined := strings.Join(inventory.Errors, ";")
	if !strings.Contains(joined, "auth-service/deploy-manifest.yaml") || !strings.Contains(joined, "auth-service-copy/deploy-manifest.yaml") {
		t.Fatalf("errors must point at both conflicting paths: %v", inventory.Errors)
	}
	if !strings.Contains(joined, "hrpauth") {
		t.Fatalf("errors must name the conflicting project: %v", inventory.Errors)
	}
}

func TestInspectMySQLTargetDatabaseComesFromManifest(t *testing.T) {
	root := t.TempDir()
	files := fixtureFiles()
	// 文件名与目标库无关；改文件名不改目标库。
	delete(files, "database/hrpa.sql")
	files["database/renamed-dump.sql"] = "CREATE DATABASE armorial_core;\n"
	files["instance-manifest.yaml"] = strings.Replace(instanceManifestFixture,
		"path: database/hrpa.sql", "path: database/renamed-dump.sql", 1)
	writeTree(t, root, files)
	inspector := NewInspector(Options{ImportRoots: []string{root}, StagingDir: t.TempDir()})

	inventory, err := inspector.Inspect(models.ImportSource{
		Kind: models.SourceServerManifest,
		Path: filepath.Join(root, "instance-manifest.yaml"),
	})
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	if len(inventory.Backups) != 1 {
		t.Fatalf("expected one backup, got %+v", inventory.Backups)
	}
	backup := inventory.Backups[0]
	if backup.Database != "armorial_core" {
		t.Fatalf("target database = %q, want the declared %q", backup.Database, "armorial_core")
	}
	if backup.Path != "database/renamed-dump.sql" {
		t.Fatalf("backup path = %q", backup.Path)
	}
	if backup.Service != "hrpauth" {
		t.Fatalf("backup service = %q, want hrpauth", backup.Service)
	}
}

func TestInspectRecordsMissingBackup(t *testing.T) {
	root := t.TempDir()
	files := fixtureFiles()
	delete(files, "database/hrpa.sql")
	writeTree(t, root, files)
	inspector := NewInspector(Options{ImportRoots: []string{root}, StagingDir: t.TempDir()})

	inventory, err := inspector.Inspect(models.ImportSource{
		Kind: models.SourceServerManifest,
		Path: filepath.Join(root, "instance-manifest.yaml"),
	})
	if err != nil {
		t.Fatalf("a missing backup is not a rejection: %v", err)
	}
	joined := strings.Join(inventory.Missing, ";")
	if !strings.Contains(joined, "database/hrpa.sql") {
		t.Fatalf("missing backup must be listed: %v", inventory.Missing)
	}
	if len(inventory.Backups) != 0 {
		t.Fatalf("missing dump must not be imported: %+v", inventory.Backups)
	}
}

func TestInspectHasNoSideEffects(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, fixtureFiles())
	before := snapshotTree(t, root)

	inspector := NewInspector(Options{ImportRoots: []string{root}, StagingDir: t.TempDir()})
	if _, err := inspector.Inspect(models.ImportSource{
		Kind: models.SourceServerManifest,
		Path: filepath.Join(root, "instance-manifest.yaml"),
	}); err != nil {
		t.Fatalf("inspect: %v", err)
	}

	after := snapshotTree(t, root)
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("inspection must not create files:\nbefore = %v\nafter  = %v", before, after)
	}
}

func TestInspectRejectsUploadIDTraversal(t *testing.T) {
	stagingDir := t.TempDir()
	inspector := NewInspector(Options{StagingDir: stagingDir})

	for _, id := range []string{"../../etc/passwd", "..", "a/b", "", "NOTHEX"} {
		inventory, err := inspector.Inspect(models.ImportSource{
			Kind:     models.SourceUploadedArchive,
			UploadID: id,
		})
		if err == nil {
			t.Fatalf("upload_id %q must be rejected", id)
		}
		if len(inventory.Errors) == 0 {
			t.Fatalf("upload_id %q rejection must list the reason", id)
		}
	}

	if _, err := NewStaging(stagingDir).Resolve("../../etc/passwd"); !errors.Is(err, ErrInvalidUploadID) {
		t.Fatalf("staging resolve err = %v, want ErrInvalidUploadID", err)
	}
}

func TestInspectRejectsUnsafeArchives(t *testing.T) {
	stagingDir := t.TempDir()
	inspector := NewInspector(Options{StagingDir: stagingDir})

	cases := []struct {
		name    string
		entries []zipEntry
	}{
		{name: "traversal", entries: []zipEntry{{Name: "../evil.txt", Content: "x"}}},
		{name: "absolute", entries: []zipEntry{{Name: "/etc/passwd", Content: "x"}}},
		{name: "symlink", entries: []zipEntry{{Name: "link", Content: "../../etc/passwd", Mode: 0o777 | 0o120000}}},
		{name: "oversized", entries: []zipEntry{{Name: "big.bin", Content: strings.Repeat("a", 4096)}}},
	}
	for _, tc := range cases {
		upload := stageBytes(t, stagingDir, "bundle.zip", buildZip(t, tc.entries))
		inventory, err := inspector.Inspect(models.ImportSource{
			Kind:     models.SourceUploadedArchive,
			UploadID: upload.ID,
		})
		if err == nil {
			t.Fatalf("%s: unsafe archive must be rejected", tc.name)
		}
		if len(inventory.Errors) == 0 {
			t.Fatalf("%s: rejection must list the reason", tc.name)
		}
	}
}

func TestInspectRejectsTooManyArchiveEntries(t *testing.T) {
	stagingDir := t.TempDir()
	inspector := NewInspector(Options{StagingDir: stagingDir, MaxEntries: 3})
	entries := []zipEntry{{Name: "instance-manifest.yaml", Content: instanceManifestFixture}}
	for i := 0; i < 10; i++ {
		entries = append(entries, zipEntry{Name: "file-" + string(rune('a'+i)), Content: "x"})
	}
	upload := stageBytes(t, stagingDir, "bundle.zip", buildZip(t, entries))
	inventory, err := inspector.Inspect(models.ImportSource{
		Kind:     models.SourceUploadedArchive,
		UploadID: upload.ID,
	})
	if err == nil {
		t.Fatal("archive with too many entries must be rejected")
	}
	if len(inventory.Errors) == 0 {
		t.Fatal("rejection must list the reason")
	}
}

func TestUploadedManifestCannotReachAdjacentFiles(t *testing.T) {
	stagingDir := t.TempDir()
	inspector := NewInspector(Options{StagingDir: stagingDir})

	upload := stageBytes(t, stagingDir, "instance-manifest.yaml", []byte(instanceManifestFixture))
	inventory, err := inspector.Inspect(models.ImportSource{
		Kind:     models.SourceUploadedManifest,
		UploadID: upload.ID,
	})
	if err == nil {
		t.Fatal("an uploaded standalone manifest must not resolve sibling paths")
	}
	joined := strings.Join(inventory.Errors, ";")
	if !strings.Contains(joined, "auth-service") {
		t.Fatalf("errors must point at the unreachable service path: %v", inventory.Errors)
	}
}

func TestInspectLoneServiceManifest(t *testing.T) {
	stagingDir := t.TempDir()
	inspector := NewInspector(Options{StagingDir: stagingDir})

	upload := stageBytes(t, stagingDir, "deploy-manifest.yaml", []byte(authServiceManifestFixture))
	inventory, err := inspector.Inspect(models.ImportSource{
		Kind:     models.SourceUploadedManifest,
		UploadID: upload.ID,
	})
	if err != nil {
		t.Fatalf("inspect lone service manifest: %v", err)
	}
	if inventory.Kind != "service" {
		t.Fatalf("kind = %q, want service", inventory.Kind)
	}
	if len(inventory.Services) != 1 {
		t.Fatalf("expected one service, got %+v", inventory.Services)
	}
	service := inventory.Services[0]
	if service.Project != "hrpauth" || service.Version != "1.4.0" {
		t.Fatalf("unexpected service identity: %+v", service)
	}
	if service.SDKCapability != models.SDKCapabilityUnknown {
		t.Fatalf("sdk capability = %q, want unknown", service.SDKCapability)
	}
}

func TestInspectMapsServiceFacts(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, fixtureFiles())
	inspector := NewInspector(Options{ImportRoots: []string{root}, StagingDir: t.TempDir()})

	inventory, err := inspector.Inspect(models.ImportSource{
		Kind: models.SourceServerManifest,
		Path: filepath.Join(root, "instance-manifest.yaml"),
	})
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	if inventory.ManifestVersion != 1 || inventory.Kind != "instance" || inventory.Supervisor != "tinyvisor" {
		t.Fatalf("unexpected manifest metadata: %+v", inventory)
	}

	var core *models.ImportService
	for i := range inventory.Services {
		if inventory.Services[i].Project == "hrpauth" {
			core = &inventory.Services[i]
		}
	}
	if core == nil {
		t.Fatalf("core service not found: %+v", inventory.Services)
	}
	if core.Path != "auth-service" || core.ManifestPath != "auth-service/deploy-manifest.yaml" {
		t.Fatalf("unexpected service paths: %+v", core)
	}
	if core.InstallDir != "/srv/armorial/core" || core.PublicURL != "https://auth.example.org" {
		t.Fatalf("unexpected deployment target: %+v", core)
	}
	if core.Hosting != models.HostingCaddy {
		t.Fatalf("hosting = %q, want caddy", core.Hosting)
	}
	if len(core.Listeners) != 1 || core.Listeners[0].Name != "http" || core.Listeners[0].Port != 2778 {
		t.Fatalf("unexpected listeners: %+v", core.Listeners)
	}
	if len(core.DependsOn) != 1 || core.DependsOn[0] != "ha-mysql" {
		t.Fatalf("unexpected dependencies: %+v", core.DependsOn)
	}
	if len(core.DataDirs) != 1 || core.DataDirs[0] != "./storage" {
		t.Fatalf("unexpected data dirs: %+v", core.DataDirs)
	}
	if core.ConfigPath != "auth-service/config.yaml" {
		t.Fatalf("config path = %q", core.ConfigPath)
	}
	if len(inventory.RequiredCredentials) == 0 {
		t.Fatal("required credentials must be listed")
	}
	for _, credential := range inventory.RequiredCredentials {
		if strings.Contains(credential, "never-returned") {
			t.Fatalf("credential values must never be returned: %v", inventory.RequiredCredentials)
		}
	}
	if len(inventory.Unsupported) == 0 {
		t.Fatal("unknown SDK capability must be reported as unsupported")
	}
}

func TestParseServiceManifestBytesMatchesSharedParser(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"auth-service/deploy-manifest.yaml": authServiceManifestFixture,
	})
	path := filepath.Join(root, "auth-service", "deploy-manifest.yaml")

	shared, err := manifests.ParseServiceManifest(path)
	if err != nil {
		t.Fatalf("shared parser: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	inMemory, err := parseServiceManifestBytes(data, path)
	if err != nil {
		t.Fatalf("in-memory parser: %v", err)
	}
	if !reflect.DeepEqual(shared, inMemory) {
		t.Fatalf("parsers disagree:\nshared   = %+v\ninMemory = %+v", shared, inMemory)
	}
}

func TestStagingRejectsEmptyAndOversizedUploads(t *testing.T) {
	stagingDir := t.TempDir()
	staging := NewStaging(stagingDir)

	if _, err := staging.Save(bytes.NewReader(nil), "empty.yaml", DefaultMaxBytes); !errors.Is(err, ErrEmptyUpload) {
		t.Fatalf("err = %v, want ErrEmptyUpload", err)
	}
	if _, err := staging.Save(bytes.NewReader([]byte("0123456789")), "big.zip", 4); !errors.Is(err, ErrUploadTooLarge) {
		t.Fatalf("err = %v, want ErrUploadTooLarge", err)
	}
	if _, err := staging.Save(bytes.NewReader([]byte("x")), "payload.bin", DefaultMaxBytes); !errors.Is(err, ErrUnsupportedUpload) {
		t.Fatalf("err = %v, want ErrUnsupportedUpload", err)
	}

	entries, err := os.ReadDir(stagingDir)
	if err != nil {
		t.Fatalf("read staging dir: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("failed uploads must not leave files behind: %v", entries)
	}
}
