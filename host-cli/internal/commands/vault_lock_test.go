package commands

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLockVaultExcludesSecondHolder(t *testing.T) {
	root := t.TempDir()
	_, release, err := LockVault(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := LockVault(context.Background(), root); !errors.Is(err, ErrVaultBusy) {
		t.Fatalf("second lock: got %v, want ErrVaultBusy", err)
	}
	release()
	_, again, err := LockVault(context.Background(), root)
	if err != nil {
		t.Fatalf("after release: %v", err)
	}
	again()
}

func TestLockVaultIsReentrantThroughContext(t *testing.T) {
	root := t.TempDir()
	ctx, release, err := LockVault(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	inner, innerRelease, err := LockVault(ctx, root)
	if err != nil || inner != ctx {
		t.Fatalf("nested lock: ctx reused %v, err %v", inner == ctx, err)
	}
	innerRelease() // must not unlock the outer holder
	if _, _, err := LockVault(context.Background(), root); !errors.Is(err, ErrVaultBusy) {
		t.Fatal("releasing the nested lock unlocked the vault")
	}
}

func TestLockVaultRootsAreIndependent(t *testing.T) {
	_, releaseA, err := LockVault(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer releaseA()
	_, releaseB, err := LockVault(context.Background(), t.TempDir())
	if err != nil {
		t.Fatalf("second vault: %v", err)
	}
	releaseB()
}

func TestLockVaultContextForOtherRootDoesNotCount(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	ctx, release, err := LockVault(context.Background(), a)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	_, releaseB, err := LockVault(ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	defer releaseB()
	if _, _, err := LockVault(context.Background(), b); !errors.Is(err, ErrVaultBusy) {
		t.Fatal("a context holding another vault's lock skipped locking this one")
	}
}

func TestLockVaultFileLocation(t *testing.T) {
	root := t.TempDir()
	_, release, err := LockVault(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := os.Stat(filepath.Join(root, "data", "change.lock")); err != nil {
		t.Fatalf("lock file: %v", err)
	}
}
