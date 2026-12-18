package cli

import (
	"bytes"
	"context"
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
	if code != 0 || len(lines) != 8 || lines[0] != "PLATFORM_CI_HOST=gitlab" || lines[4] != "PLATFORM_CI_TAG=v1.0.0" {
		t.Fatalf("код %d, вывод %q", code, stdout)
	}
}
