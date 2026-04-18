package gitstore

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cloudflare/artifact-fs/internal/model"
)

func TestResolveHEADAndBuildTreeIndex(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "repo")
	run(t, "git", "init", repo)
	os.WriteFile(filepath.Join(repo, "README.md"), []byte("hello"), 0o644)
	run(t, "git", "-C", repo, "add", "README.md")
	run(t, "git", "-C", repo, "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "-m", "init")

	cfg := model.RepoConfig{ID: "x", GitDir: filepath.Join(repo, ".git")}
	store := New(nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	oid, ref, err := store.ResolveHEAD(ctx, cfg)
	if err != nil {
		t.Fatalf("ResolveHEAD: %v", err)
	}
	if oid == "" || ref == "" {
		t.Fatalf("expected oid/ref, got %q %q", oid, ref)
	}
	nodes, err := store.BuildTreeIndex(ctx, cfg, oid)
	if err != nil {
		t.Fatalf("BuildTreeIndex: %v", err)
	}
	found := false
	for _, n := range nodes {
		if n.Path == "README.md" {
			found = true
			if n.Type != "file" {
				t.Fatalf("expected type file, got %q", n.Type)
			}
		}
	}
	if !found {
		t.Fatalf("expected README.md in tree")
	}
}

func TestBlobToCacheBinarySafe(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "repo")
	run(t, "git", "init", repo)
	// Write a file ending with a newline (should be preserved)
	os.WriteFile(filepath.Join(repo, "file.txt"), []byte("line\n"), 0o644)
	run(t, "git", "-C", repo, "add", "file.txt")
	run(t, "git", "-C", repo, "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "-m", "init")

	cfg := model.RepoConfig{ID: "x", GitDir: filepath.Join(repo, ".git"), BlobCacheDir: filepath.Join(tmp, "cache")}
	store := New(nil)
	ctx := context.Background()
	oid, _, _ := store.ResolveHEAD(ctx, cfg)
	nodes, _ := store.BuildTreeIndex(ctx, cfg, oid)
	var blobOID string
	for _, n := range nodes {
		if n.Path == "file.txt" {
			blobOID = n.ObjectOID
		}
	}
	if blobOID == "" {
		t.Fatal("no blob OID found")
	}
	dst := filepath.Join(tmp, "cache", blobOID)
	size, err := store.BlobToCache(ctx, cfg, blobOID, dst)
	if err != nil {
		t.Fatalf("BlobToCache: %v", err)
	}
	if size != 5 {
		t.Fatalf("expected size 5 (line\\n), got %d", size)
	}
	data, _ := os.ReadFile(dst)
	if string(data) != "line\n" {
		t.Fatalf("expected 'line\\n', got %q", data)
	}
}

func TestBuildTreeIndexNonASCIIPaths(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "repo")
	run(t, "git", "init", repo)
	// Create files with non-ASCII names that git would C-quote without -z.
	os.WriteFile(filepath.Join(repo, "café.txt"), []byte("latte"), 0o644)
	os.WriteFile(filepath.Join(repo, "日本語.md"), []byte("hello"), 0o644)
	run(t, "git", "-C", repo, "add", ".")
	run(t, "git", "-C", repo, "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "-m", "non-ascii files")

	cfg := model.RepoConfig{ID: "x", GitDir: filepath.Join(repo, ".git")}
	store := New(nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	oid, _, err := store.ResolveHEAD(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	nodes, err := store.BuildTreeIndex(ctx, cfg, oid)
	if err != nil {
		t.Fatal(err)
	}
	paths := map[string]bool{}
	for _, n := range nodes {
		paths[n.Path] = true
	}
	if !paths["café.txt"] {
		t.Fatalf("expected café.txt in tree, got paths: %v", paths)
	}
	if !paths["日本語.md"] {
		t.Fatalf("expected 日本語.md in tree, got paths: %v", paths)
	}
}

func TestCommitTimestamp(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "repo")
	run(t, "git", "init", repo)
	os.WriteFile(filepath.Join(repo, "f.txt"), []byte("x"), 0o644)
	run(t, "git", "-C", repo, "add", ".")
	run(t, "git", "-C", repo, "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "-m", "init")

	cfg := model.RepoConfig{ID: "x", GitDir: filepath.Join(repo, ".git")}
	store := New(nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	oid, _, err := store.ResolveHEAD(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	ts, err := store.CommitTimestamp(ctx, cfg, oid)
	if err != nil {
		t.Fatal(err)
	}
	// Timestamp should be recent (within last minute).
	now := time.Now().Unix()
	if ts < now-60 || ts > now+60 {
		t.Fatalf("timestamp %d not within 60s of now %d", ts, now)
	}
}

func TestReadTreeHEAD(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "repo")
	run(t, "git", "init", repo)
	os.WriteFile(filepath.Join(repo, "f.txt"), []byte("x"), 0o644)
	run(t, "git", "-C", repo, "add", ".")
	run(t, "git", "-C", repo, "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "-m", "init")

	cfg := model.RepoConfig{ID: "x", GitDir: filepath.Join(repo, ".git")}
	store := New(nil)
	ctx := context.Background()
	// Should not error on a clean repo.
	if err := store.ReadTreeHEAD(ctx, cfg); err != nil {
		t.Fatal(err)
	}
}

func TestCloneBloblessLeavesHeadBlobsMissingByDefault(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	src, headOID, _ := makePartialCloneSource(t, tmp)

	cfg := model.RepoConfig{
		ID:        "x",
		Name:      "x",
		RemoteURL: "file://" + src,
		Branch:    "main",
		GitDir:    filepath.Join(tmp, "state", "git-default"),
	}
	store := New(nil)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := store.CloneBlobless(ctx, cfg); err != nil {
		t.Fatalf("CloneBlobless: %v", err)
	}
	if localObjectExists(cfg.GitDir, headOID) {
		t.Fatalf("expected default blobless clone to leave HEAD blob %s missing locally", headOID)
	}
	if got := strings.TrimSpace(runOutput(t, "git", "--git-dir", cfg.GitDir, "config", "--get", "remote.origin.partialclonefilter")); got != "blob:none" {
		t.Fatalf("partialclonefilter = %q, want blob:none", got)
	}
}

func TestCloneBloblessHeadBlobsUsesUnfilteredShallowClone(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	src, headOID, oldOID := makePartialCloneSource(t, tmp)

	cfg := model.RepoConfig{
		ID:         "x",
		Name:       "x",
		RemoteURL:  "file://" + src,
		Branch:     "main",
		CloneDepth: 1,
		GitBlobs:   model.GitBlobsHead,
		GitDir:     filepath.Join(tmp, "state", "git-head"),
	}
	store := New(nil)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := store.CloneBlobless(ctx, cfg); err != nil {
		t.Fatalf("CloneBlobless: %v", err)
	}
	if got := strings.TrimSpace(runOutput(t, "git", "--git-dir", cfg.GitDir, "rev-list", "--count", "HEAD")); got != "1" {
		t.Fatalf("rev-list count = %s, want 1", got)
	}
	if !localObjectExists(cfg.GitDir, headOID) {
		t.Fatalf("expected HEAD blob %s to be present locally", headOID)
	}
	if localObjectExists(cfg.GitDir, oldOID) {
		t.Fatalf("expected non-HEAD blob %s to stay missing locally", oldOID)
	}
	assertNoPartialCloneFilter(t, cfg.GitDir)
}

func TestCloneBloblessHeadBlobsDefaultsToDepthOne(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	src, headOID, oldOID := makePartialCloneSource(t, tmp)

	cfg := model.RepoConfig{
		ID:        "x",
		Name:      "x",
		RemoteURL: "file://" + src,
		Branch:    "main",
		GitBlobs:  model.GitBlobsHead,
		GitDir:    filepath.Join(tmp, "state", "git-head-default-depth"),
	}
	store := New(nil)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := store.CloneBlobless(ctx, cfg); err != nil {
		t.Fatalf("CloneBlobless: %v", err)
	}
	if got := strings.TrimSpace(runOutput(t, "git", "--git-dir", cfg.GitDir, "rev-list", "--count", "HEAD")); got != "1" {
		t.Fatalf("rev-list count = %s, want 1", got)
	}
	if !localObjectExists(cfg.GitDir, headOID) {
		t.Fatalf("expected HEAD blob %s to be present locally", headOID)
	}
	if localObjectExists(cfg.GitDir, oldOID) {
		t.Fatalf("expected non-HEAD blob %s to stay missing locally", oldOID)
	}
	assertNoPartialCloneFilter(t, cfg.GitDir)
}

func TestFetchAfterHeadBlobCloneAccumulatesNewGitBlobs(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	src, _, _ := makePartialCloneSource(t, tmp)

	cfg := model.RepoConfig{
		ID:         "x",
		Name:       "x",
		RemoteURL:  "file://" + src,
		Branch:     "main",
		CloneDepth: 1,
		GitBlobs:   model.GitBlobsHead,
		GitDir:     filepath.Join(tmp, "state", "git-head-fetch"),
	}
	store := New(nil)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := store.CloneBlobless(ctx, cfg); err != nil {
		t.Fatalf("CloneBlobless: %v", err)
	}

	pointer := "version https://git-lfs.github.com/spec/v1\n" +
		"oid sha256:0000000000000000000000000000000000000000000000000000000000000001\n" +
		"size 12\n"
	newOID := commitFile(t, src, "asset.bin", []byte(pointer), "lfs pointer")
	if err := store.Fetch(ctx, cfg); err != nil {
		t.Fatalf("Fetch: %v", err)
	}

	if got := strings.TrimSpace(runOutput(t, "git", "--git-dir", cfg.GitDir, "rev-list", "--count", "origin/main")); got != "2" {
		t.Fatalf("origin/main rev-list count = %s, want 2", got)
	}
	if got := localBlobContent(t, cfg.GitDir, newOID); got != pointer {
		t.Fatalf("fetched blob content = %q, want %q", got, pointer)
	}
}

func TestCredentialEnvEscapesSingleQuotes(t *testing.T) {
	t.Parallel()
	// Password with a single quote should be escaped
	safeURL, env := credentialEnv("https://user:p@ss'word@github.com/org/repo.git")
	if safeURL == "" {
		t.Fatal("expected non-empty safe URL")
	}
	if strings.Contains(safeURL, "p@ss") {
		t.Fatalf("safe URL should not contain password: %s", safeURL)
	}
	// The credential helper env var should contain escaped quote
	found := false
	for _, e := range env {
		if val, ok := strings.CutPrefix(e, "GIT_CONFIG_VALUE_0="); ok {
			found = true
			if strings.Contains(val, "p@ss'word") {
				t.Fatalf("unescaped password in helper: %s", val)
			}
			// Should contain the escaped form
			if !strings.Contains(val, `'\''`) {
				t.Fatalf("expected escaped single quote in helper, got: %s", val)
			}
		}
	}
	if !found {
		t.Fatal("expected GIT_CONFIG_VALUE_0 in env")
	}
}

func TestCredentialEnvNoCredentials(t *testing.T) {
	t.Parallel()
	safeURL, env := credentialEnv("https://github.com/org/repo.git")
	if safeURL != "https://github.com/org/repo.git" {
		t.Fatalf("expected unchanged URL, got %s", safeURL)
	}
	if len(env) != 0 {
		t.Fatalf("expected no env vars, got %v", env)
	}
}

func TestCredentialEnvTokenAsUsername(t *testing.T) {
	t.Parallel()
	safeURL, env := credentialEnv("https://ghp_abc123@github.com/org/repo.git")
	if strings.Contains(safeURL, "ghp_abc123") {
		t.Fatalf("token should be stripped from safe URL: %s", safeURL)
	}
	if len(env) == 0 {
		t.Fatal("expected credential helper env vars")
	}
}

func TestSetBatchPoolSizeUpdatesExistingAndNewPools(t *testing.T) {
	t.Parallel()
	store := New(nil)
	first := store.getPool("/tmp/repo-a.git")
	if first.maxSize != 4 {
		t.Fatalf("initial pool maxSize = %d, want 4", first.maxSize)
	}

	store.SetBatchPoolSize(12)
	if first.maxSize != 12 {
		t.Fatalf("updated existing pool maxSize = %d, want 12", first.maxSize)
	}
	second := store.getPool("/tmp/repo-b.git")
	if second.maxSize != 12 {
		t.Fatalf("new pool maxSize = %d, want 12", second.maxSize)
	}
}

func run(t *testing.T, name string, args ...string) {
	t.Helper()
	cmd := exec.Command(name, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %v failed: %v\n%s", name, args, err, string(out))
	}
}

func runOutput(t *testing.T, name string, args ...string) string {
	t.Helper()
	cmd := exec.Command(name, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %v failed: %v\n%s", name, args, err, string(out))
	}
	return string(out)
}

func makePartialCloneSource(t *testing.T, tmp string) (src string, headOID string, oldOID string) {
	t.Helper()
	src = filepath.Join(tmp, "src")
	run(t, "git", "init", "-b", "main", src)
	run(t, "git", "-C", src, "config", "uploadpack.allowFilter", "true")
	os.WriteFile(filepath.Join(src, "old.txt"), []byte("old blob"), 0o644)
	run(t, "git", "-C", src, "add", "old.txt")
	run(t, "git", "-C", src, "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "-m", "old")
	oldOID = strings.TrimSpace(runOutput(t, "git", "-C", src, "rev-parse", "HEAD:old.txt"))
	if err := os.Remove(filepath.Join(src, "old.txt")); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(src, "head.txt"), []byte("head blob"), 0o644)
	run(t, "git", "-C", src, "add", "-A")
	run(t, "git", "-C", src, "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "-m", "head")
	headOID = strings.TrimSpace(runOutput(t, "git", "-C", src, "rev-parse", "HEAD:head.txt"))
	return src, headOID, oldOID
}

func commitFile(t *testing.T, repo string, path string, content []byte, message string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(repo, path), content, 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, "git", "-C", repo, "add", path)
	run(t, "git", "-C", repo, "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "-m", message)
	return strings.TrimSpace(runOutput(t, "git", "-C", repo, "rev-parse", "HEAD:"+path))
}

func localObjectExists(gitDir string, oid string) bool {
	cmd := exec.Command("git", "cat-file", "-e", oid)
	cmd.Env = append(os.Environ(), "GIT_DIR="+gitDir, "GIT_NO_LAZY_FETCH=1")
	return cmd.Run() == nil
}

func localBlobContent(t *testing.T, gitDir string, oid string) string {
	t.Helper()
	cmd := exec.Command("git", "cat-file", "-p", oid)
	cmd.Env = append(os.Environ(), "GIT_DIR="+gitDir, "GIT_NO_LAZY_FETCH=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git cat-file -p %s failed: %v\n%s", oid, err, string(out))
	}
	return string(out)
}

func assertNoPartialCloneFilter(t *testing.T, gitDir string) {
	t.Helper()
	cmd := exec.Command("git", "--git-dir", gitDir, "config", "--get", "remote.origin.partialclonefilter")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("unexpected partial clone filter %q", strings.TrimSpace(string(out)))
	}
}
