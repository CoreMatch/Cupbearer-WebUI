package state

import (
	"os"
	"path/filepath"
	"testing"

	"Cupbearer-WebUI/internal/models"
)

func TestOperationsStorePersistsAcrossRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "operations.json")
	store := NewOperationsStore(path)

	operation := models.Operation{
		ID:     "op-1",
		Kind:   models.OperationKindBareMetal,
		Status: models.OperationStatusDraft,
		Draft:  map[string]any{"supervisor": "tinyvisor"},
	}
	if err := store.Put(operation); err != nil {
		t.Fatalf("put: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("operations file missing: %v", err)
	}

	// 重启：换一个 store 实例（同一路径）读回记录。
	reopened := NewOperationsStore(path)
	loaded, err := reopened.Get("op-1")
	if err != nil {
		t.Fatalf("get after restart: %v", err)
	}
	if loaded == nil {
		t.Fatal("operation lost after restart")
	}
	if loaded.Kind != models.OperationKindBareMetal || loaded.Status != models.OperationStatusDraft {
		t.Fatalf("unexpected operation after restart: %+v", loaded)
	}
	if loaded.Draft["supervisor"] != "tinyvisor" {
		t.Fatalf("draft lost after restart: %+v", loaded.Draft)
	}
}

func TestOperationsStoreSameIDDoesNotDuplicate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "operations.json")
	store := NewOperationsStore(path)

	first := models.Operation{ID: "op-1", Kind: models.OperationKindImport, Mode: models.ModeAdopt, Status: models.OperationStatusDraft}
	second := models.Operation{ID: "op-1", Kind: models.OperationKindImport, Mode: models.ModeAdopt, Status: models.OperationStatusPreviewed}

	if err := store.Put(first); err != nil {
		t.Fatalf("put first: %v", err)
	}
	if err := store.Put(second); err != nil {
		t.Fatalf("put second: %v", err)
	}

	all, err := store.Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(all) != 1 {
		t.Fatalf("expected exactly one record, got %d", len(all))
	}
	if all[0].Status != models.OperationStatusPreviewed {
		t.Fatalf("same ID must overwrite in place, got status %q", all[0].Status)
	}
}

func TestOperationsStoreGetMissingReturnsNil(t *testing.T) {
	store := NewOperationsStore(filepath.Join(t.TempDir(), "operations.json"))
	found, err := store.Get("missing")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if found != nil {
		t.Fatalf("expected nil for unknown operation, got %+v", found)
	}
}

func TestOperationsStoreLoadWithoutFile(t *testing.T) {
	store := NewOperationsStore(filepath.Join(t.TempDir(), "operations.json"))
	all, err := store.Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(all) != 0 {
		t.Fatalf("expected no operations before first write, got %d", len(all))
	}
}

func TestOperationsStoreUpdateMutatesExistingRecord(t *testing.T) {
	path := filepath.Join(t.TempDir(), "operations.json")
	store := NewOperationsStore(path)

	if err := store.Put(models.Operation{ID: "op-1", Status: models.OperationStatusDraft}); err != nil {
		t.Fatalf("put: %v", err)
	}

	updated, err := store.Update("op-1", func(op *models.Operation) error {
		op.Status = models.OperationStatusCompleted
		op.Receipt = &models.Receipt{OperationID: op.ID, Homepage: "https://armorial.example.org"}
		return nil
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated == nil || updated.Status != models.OperationStatusCompleted {
		t.Fatalf("update did not apply: %+v", updated)
	}

	reloaded, err := NewOperationsStore(path).Get("op-1")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if reloaded == nil || reloaded.Receipt == nil || reloaded.Receipt.Homepage != "https://armorial.example.org" {
		t.Fatalf("receipt not persisted: %+v", reloaded)
	}
}

func TestOperationsStoreUpdateMissingRecord(t *testing.T) {
	store := NewOperationsStore(filepath.Join(t.TempDir(), "operations.json"))
	updated, err := store.Update("missing", func(op *models.Operation) error {
		t.Fatal("mutate must not run for an unknown operation")
		return nil
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated != nil {
		t.Fatalf("expected nil for unknown operation, got %+v", updated)
	}
}
