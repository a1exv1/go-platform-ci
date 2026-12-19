package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

var ghEnv = map[string]string{"GITHUB_ACTIONS": "true", "GITHUB_SERVER_URL": "https://github.com", "GITHUB_REPOSITORY": "o/lib"}

func TestVersionCheckDefaultAllowedFromWorkflowRef(t *testing.T) {
	d := t.TempDir()
	write(t, d, "Taskfile.yml", "includes:\n  go: https://github.com/a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=v0.2.0\n")
	code, stdout, stderr := run(t, ghEnv, "version-check",
		"--workflow-ref", "a1exv1/go-platform-ci/.github/workflows/go-library.yml@refs/tags/v0.2.0",
		"--workflow-sha", "abc", "--taskfile", filepath.Join(d, "Taskfile.yml"))
	if code != 0 || !strings.Contains(stdout, "версии совпадают") {
		t.Fatalf("код %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestVersionCheckMirrorNeedsAllowedRepo(t *testing.T) {
	d := t.TempDir()
	write(t, d, "Taskfile.yml", "includes:\n  go: https://gitlab.com/g/go-platform-ci.git//taskfiles/go.yml?ref=v0.2.0\n")
	args := []string{
		"version-check", "--workflow-ref", "a1exv1/go-platform-ci/.github/workflows/go-library.yml@refs/tags/v0.2.0",
		"--workflow-sha", "abc", "--taskfile", filepath.Join(d, "Taskfile.yml"),
	}
	if code, _, _ := run(t, ghEnv, args...); code != 1 {
		t.Fatalf("без --allowed-repo: код %d", code)
	}
	args = append(args, "--allowed-repo", "https://github.com/a1exv1/go-platform-ci", "--allowed-repo", "https://gitlab.com/g/go-platform-ci")
	if code, stdout, stderr := run(t, ghEnv, args...); code != 0 {
		t.Fatalf("с зеркалом: код %d, %q %q", code, stdout, stderr)
	}
}

func TestVersionCheckBadInput(t *testing.T) {
	d := t.TempDir()
	if code, _, _ := run(t, ghEnv, "version-check", "--workflow-sha", "abc"); code != 2 {
		t.Fatalf("нет --workflow-ref: код %d", code)
	}
	code, _, stderr := run(t, ghEnv, "version-check", "--workflow-ref", "a/b/.github/workflows/x.yml@refs/tags/v1.0.0",
		"--workflow-sha", "abc", "--taskfile", filepath.Join(d, "missing.yml"))
	if code != 2 || !strings.Contains(stderr, "не найден") {
		t.Fatalf("нет Taskfile: код %d, %q", code, stderr)
	}
}

func TestVersionCheckAllowedRepoCommaList(t *testing.T) {
	d := t.TempDir()
	write(t, d, "Taskfile.yml", "includes:\n  go: https://gitlab.com/g/go-platform-ci.git//taskfiles/go.yml?ref=v0.2.0\n")
	code, stdout, stderr := run(t, ghEnv, "version-check", "--workflow-ref", "a1exv1/go-platform-ci/.github/workflows/go-library.yml@refs/tags/v0.2.0",
		"--workflow-sha", "abc", "--taskfile", filepath.Join(d, "Taskfile.yml"),
		"--allowed-repo", "https://github.com/a1exv1/go-platform-ci, https://gitlab.com/g/go-platform-ci")
	if code != 0 {
		t.Fatalf("код %d, %q %q", code, stdout, stderr)
	}
}

func TestVersionCheckDefaultAllowedFromGitLabRef(t *testing.T) {
	d := t.TempDir()
	write(t, d, "Taskfile.yml", "includes:\n  go: https://gitlab.com/a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=v0.4.0\n")
	glEnv := map[string]string{"GITLAB_CI": "true", "CI_SERVER_URL": "https://gitlab.com", "CI_PROJECT_PATH": "o/lib"}
	args := []string{
		"version-check", "--workflow-ref", "gitlab.com/a1exv1/go-platform-ci/go-library@v0.4.0",
		"--workflow-sha", "abc", "--taskfile", filepath.Join(d, "Taskfile.yml"),
	}
	if code, stdout, stderr := run(t, glEnv, args...); code != 0 || !strings.Contains(stdout, "версии совпадают") {
		t.Fatalf("код %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	// Ref без хоста и без /.github/ — адрес не вывести.
	args[2] = "a1exv1/go-library@v0.4.0"
	if code, _, stderr := run(t, glEnv, args...); code != 2 || !strings.Contains(stderr, "--allowed-repo") {
		t.Fatalf("код %d, stderr %q", code, stderr)
	}
}
