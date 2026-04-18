package registry

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/cloudflare/artifact-fs/internal/meta"
	"github.com/cloudflare/artifact-fs/internal/model"
)

func TestRepoCloneOptionsPersist(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store, err := New(ctx, filepath.Join(t.TempDir(), "repos.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	cfg := testRepoConfig()
	if err := store.AddRepo(ctx, cfg); err != nil {
		t.Fatal(err)
	}

	got, err := store.GetRepo(ctx, "repo")
	if err != nil {
		t.Fatal(err)
	}
	if got.CloneDepth != 1 {
		t.Fatalf("CloneDepth = %d, want 1", got.CloneDepth)
	}
	if got.GitBlobs != model.GitBlobsHead {
		t.Fatalf("GitBlobs = %q, want %q", got.GitBlobs, model.GitBlobsHead)
	}
}

func TestRepoCloneOptionColumnsAddedToExistingRegistry(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "repos.sqlite")
	db, err := meta.OpenDB(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE repos (
	  repo_id TEXT PRIMARY KEY,
	  name TEXT NOT NULL UNIQUE,
	  mount_root TEXT NOT NULL,
	  mount_path TEXT NOT NULL,
	  remote_url_redacted TEXT NOT NULL,
	  remote_url_secret_ref TEXT,
	  branch TEXT NOT NULL,
	  refresh_interval_seconds INTEGER NOT NULL,
	  git_dir TEXT NOT NULL,
	  overlay_dir TEXT NOT NULL,
	  blob_cache_dir TEXT NOT NULL,
	  meta_db_path TEXT NOT NULL,
	  overlay_db_path TEXT NOT NULL,
	  enabled INTEGER NOT NULL DEFAULT 1,
	  created_at_ns INTEGER NOT NULL,
	  updated_at_ns INTEGER NOT NULL
	);`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	store, err := New(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	cfg := testRepoConfig()
	if err := store.AddRepo(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetRepo(ctx, "repo")
	if err != nil {
		t.Fatal(err)
	}
	if got.CloneDepth != 1 || got.GitBlobs != model.GitBlobsHead {
		t.Fatalf("clone options = (%d, %q), want (1, %q)", got.CloneDepth, got.GitBlobs, model.GitBlobsHead)
	}
}

func testRepoConfig() model.RepoConfig {
	return model.RepoConfig{
		ID:                "repo",
		Name:              "repo",
		MountRoot:         "/mnt",
		MountPath:         "/mnt/repo",
		RemoteURLRedacted: "https://example.com/repo.git",
		Branch:            "main",
		CloneDepth:        1,
		GitBlobs:          model.GitBlobsHead,
		RefreshInterval:   30 * time.Second,
		GitDir:            "/state/repo/git",
		OverlayDir:        "/state/repo/overlay",
		BlobCacheDir:      "/state/repo/cache",
		MetaDBPath:        "/state/repo/meta.sqlite",
		OverlayDBPath:     "/state/repo/overlay.sqlite",
		Enabled:           true,
	}
}
