package cli

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestProtoBreaking(t *testing.T) {
	chdir(t, t.TempDir())
	old := gitRun
	gitRun = func(_ context.Context, _ []string, args ...string) ([]byte, error) {
		switch args[0] {
		case "rev-parse":
			if args[1] == "--show-prefix" {
				return []byte("svc/\n"), nil
			}
			return []byte("../\n"), nil
		default: // ls-tree
			return []byte("api/a.proto\n"), nil
		}
	}
	t.Cleanup(func() { gitRun = old })
	calls := stubTool(t, "", nil)
	pr := with(with(ghMain, "GITHUB_EVENT_NAME", "pull_request"), "GITHUB_BASE_REF", "main")
	if code, _, stderr := run(t, pr, "proto-breaking", "--buf-version", "v1.76.0"); code != 0 {
		t.Fatalf("код %d %s", code, stderr)
	}
	want := []string{"go", "run", "github.com/bufbuild/buf/cmd/buf@v1.76.0", "breaking", "--against", "../.git#branch=origin/main,subdir=svc"}
	if !slices.Equal((*calls)[0].args, want) {
		t.Fatalf("%q", (*calls)[0].args)
	}
	// CI вне PR — пропуск с уведомлением и сводкой, buf не вызывается.
	code, stdout, _ := run(t, ghMain, "proto-breaking", "--buf-version", "v1.76.0")
	if code != 0 || len(*calls) != 1 || !strings.Contains(stdout, "::notice title=proto-breaking::") {
		t.Fatalf("код %d, вызовы %d, %q", code, len(*calls), stdout)
	}
	if s, _ := os.ReadFile(filepath.Join(".ci-out", "summary", "proto-breaking.md")); !strings.Contains(string(s), "пропущено") {
		t.Fatalf("сводка %q", s)
	}
}
