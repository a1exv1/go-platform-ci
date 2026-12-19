package cli

import (
	"bytes"
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func run(t *testing.T, env map[string]string, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := Run(context.Background(), args, &out, &errb, func(k string) string { return env[k] })
	return code, out.String(), errb.String()
}

func TestRunNoArgs(t *testing.T) {
	code, _, stderr := run(t, nil)
	if code != 2 {
		t.Fatalf("код %d, want 2", code)
	}
	if !strings.Contains(stderr, "использование") {
		t.Fatalf("нет usage: %q", stderr)
	}
}

func TestRunUnknownCommand(t *testing.T) {
	code, _, stderr := run(t, nil, "nope")
	if code != 2 {
		t.Fatalf("код %d, want 2", code)
	}
	for _, name := range []string{"version", "env"} {
		if !strings.Contains(stderr, name) {
			t.Errorf("в списке подкоманд нет %q: %q", name, stderr)
		}
	}
}

func TestVersion(t *testing.T) {
	code, stdout, _ := run(t, nil, "version")
	if code != 0 || strings.TrimSpace(stdout) == "" {
		t.Fatalf("код %d, вывод %q", code, stdout)
	}
}

func TestEnvCommand(t *testing.T) {
	code, stdout, _ := run(t, map[string]string{"GITLAB_CI": "true", "CI_COMMIT_TAG": "v1.0.0"}, "env")
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	if code != 0 || len(lines) != 9 || lines[0] != "PLATFORM_CI_HOST=gitlab" || lines[4] != "PLATFORM_CI_TAG=v1.0.0" {
		t.Fatalf("код %d, вывод %q", code, stdout)
	}
}

// TestVersionLdflags — версия выпуска приходит из -ldflags -X и печатается подкомандой version.
func TestVersionLdflags(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "platform-ci")
	build := exec.Command("go", "build", "-o", bin,
		"-ldflags", "-X github.com/a1exv1/go-platform-ci/internal/cli.version=v9.9.9",
		"github.com/a1exv1/go-platform-ci/cmd/platform-ci")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	out, err := exec.Command(bin, "version").Output()
	if err != nil {
		t.Fatalf("version: %v", err)
	}
	if got := strings.TrimSpace(string(out)); got != "v9.9.9" {
		t.Fatalf("version = %q, want v9.9.9", got)
	}
}
