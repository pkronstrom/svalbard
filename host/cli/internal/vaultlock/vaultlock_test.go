package vaultlock

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLockExcludesSecondHolder(t *testing.T) {
	root := t.TempDir()
	_, release, err := Lock(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := Lock(context.Background(), root); !errors.Is(err, ErrBusy) {
		t.Fatalf("second lock: got %v, want ErrBusy", err)
	}
	release()
	_, again, err := Lock(context.Background(), root)
	if err != nil {
		t.Fatalf("after release: %v", err)
	}
	again()
}

func TestLockIsReentrantThroughContext(t *testing.T) {
	root := t.TempDir()
	ctx, release, err := Lock(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	inner, innerRelease, err := Lock(ctx, root)
	if err != nil || inner != ctx {
		t.Fatalf("nested lock: ctx reused %v, err %v", inner == ctx, err)
	}
	innerRelease() // must not unlock the outer holder
	if _, _, err := Lock(context.Background(), root); !errors.Is(err, ErrBusy) {
		t.Fatal("releasing the nested lock unlocked the vault")
	}
}

func TestLockRootsAreIndependent(t *testing.T) {
	_, releaseA, err := Lock(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer releaseA()
	_, releaseB, err := Lock(context.Background(), t.TempDir())
	if err != nil {
		t.Fatalf("second vault: %v", err)
	}
	releaseB()
}

func TestLockContextForOtherRootDoesNotCount(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	ctx, release, err := Lock(context.Background(), a)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	_, releaseB, err := Lock(ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	defer releaseB()
	if _, _, err := Lock(context.Background(), b); !errors.Is(err, ErrBusy) {
		t.Fatal("a context holding another vault's lock skipped locking this one")
	}
}

func TestLockFileLocation(t *testing.T) {
	root := t.TempDir()
	_, release, err := Lock(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := os.Stat(filepath.Join(root, "data", "change.lock")); err != nil {
		t.Fatalf("lock file: %v", err)
	}
}
