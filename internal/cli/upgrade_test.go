package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestPlatformUpgrade(t *testing.T) {
	d := t.TempDir()
	write(t, d, ".platform.yaml", "template: v0.1.0\n")
	f := filepath.Join(d, ".platform.yaml")
	if code, out, _ := run(t, nil, "platform-upgrade", "--file", f, "--latest", "v0.2.0"); code != 0 || strings.TrimSpace(out) != "current=v0.1.0 latest=v0.2.0 upgrade=true" {
		t.Fatalf("код %d, %q", code, out)
	}
	if code, out, _ := run(t, nil, "platform-upgrade", "--file", f); code != 0 || strings.TrimSpace(out) != "current=v0.1.0" {
		t.Fatalf("режим проверки: код %d, %q", code, out)
	}
	if code, _, errOut := run(t, nil, "platform-upgrade", "--file", filepath.Join(d, "missing.yaml")); code != 2 || !strings.Contains(errOut, "не найден") {
		t.Fatalf("нет файла: код %d, %q", code, errOut)
	}
	if code, _, _ := run(t, nil, "platform-upgrade", "--file", f, "--latest", "v0.2"); code != 2 {
		t.Fatalf("неверная версия: код %d", code)
	}
	if code, _, _ := run(t, nil, "platform-upgrade", "--file", f, "a"); code != 2 {
		t.Fatalf("лишний аргумент: код %d", code)
	}
}
