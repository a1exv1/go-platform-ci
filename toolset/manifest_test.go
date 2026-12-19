package toolset

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeOverlay(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), ".platform-tools.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func mustFind(t *testing.T, tools []Tool, name string) Tool {
	t.Helper()
	tool, ok := Find(tools, name)
	if !ok {
		t.Fatalf("инструмент %q не найден", name)
	}
	return tool
}

func TestEmbeddedManifestValid(t *testing.T) {
	tools, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools {
		if tool.Source != SourceEmbedded {
			t.Errorf("%s: Source = %q", tool.Name, tool.Source)
		}
		if tool.Repo == "" {
			continue
		}
		names := map[string]bool{}
		for _, pl := range platforms {
			r, err := tool.Resolve(pl[0], pl[1])
			if err != nil {
				t.Fatalf("%s %v: %v", tool.Name, pl, err)
			}
			if r.Asset == "" || r.FromSource {
				t.Errorf("%s %v: пустое вложение или FromSource", tool.Name, pl)
			}
			names[r.Asset] = true
		}
		if len(names) != 4 {
			t.Errorf("%s: имён вложений %d, ждали 4", tool.Name, len(names))
		}
	}

	want := []struct {
		tool, goos, goarch, asset, binary string
	}{
		{"gotestsum", "linux", "arm64", "gotestsum_1.13.0_linux_arm64.tar.gz", "gotestsum"},
		{"buf", "linux", "arm64", "buf-Linux-aarch64.tar.gz", "buf/bin/buf"},
		{"buf", "darwin", "arm64", "buf-Darwin-arm64.tar.gz", "buf/bin/buf"},
		{"ko", "linux", "arm64", "ko_0.19.2_Linux_arm64.tar.gz", "ko"},
		{"golangci-lint", "linux", "arm64", "golangci-lint-2.16.0-linux-arm64.tar.gz", "golangci-lint-2.16.0-linux-arm64/golangci-lint"},
	}
	for _, w := range want {
		r, err := mustFind(t, tools, w.tool).Resolve(w.goos, w.goarch)
		if err != nil {
			t.Fatal(err)
		}
		if r.Asset != w.asset || r.Binary != w.binary {
			t.Errorf("%s %s/%s: asset=%q binary=%q", w.tool, w.goos, w.goarch, r.Asset, r.Binary)
		}
	}
}

func TestPairAdjacent(t *testing.T) {
	lines := strings.Split(string(manifestYAML), "\n")
	pairs := 0
	for i, line := range lines {
		if !strings.Contains(line, "version:") || !strings.Contains(line, "renovate-pair:") {
			continue
		}
		pairs++
		if i+1 >= len(lines) || !strings.HasPrefix(strings.TrimSpace(lines[i+1]), "checksums_sha256:") {
			t.Errorf("строка %d: после version нет checksums_sha256", i+1)
		}
	}
	if pairs == 0 {
		t.Fatal("в манифесте нет ни одной пары renovate-pair")
	}
}

func TestOverlayReplacesWhole(t *testing.T) {
	path := writeOverlay(t, `
tools:
  - name: buf
    repo: bufbuild/buf
    version: v9.9.9
    checksums_sha256: `+strings.Repeat("a", 64)+`
    checksums: sha256.txt
    asset: buf-{{.OS}}-{{.Arch}}.tar.gz
    binary: buf
    go_package: github.com/bufbuild/buf/cmd/buf
  - name: extra
    version: v1.0.0
    go_package: example.com/extra
`)
	tools, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	buf := mustFind(t, tools, "buf")
	if buf.OS != nil || buf.Arch != nil || buf.Platforms != nil {
		t.Errorf("запись buf слилась со встроенной: %+v", buf)
	}
	if buf.Version != "v9.9.9" || buf.Source != path {
		t.Errorf("buf: Version=%q Source=%q", buf.Version, buf.Source)
	}
	if extra := mustFind(t, tools, "extra"); extra.Source != path {
		t.Errorf("extra.Source = %q", extra.Source)
	}
	if mustFind(t, tools, "ko").Source != SourceEmbedded {
		t.Error("ko должен остаться встроенным")
	}
}

func TestOverlayMissingFile(t *testing.T) {
	tools, err := Load(filepath.Join(t.TempDir(), "нет-такого.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := Find(tools, "gotestsum"); !ok {
		t.Error("встроенный манифест не загружен")
	}
}

func TestOverlayErrors(t *testing.T) {
	valid := `    repo: o/r
    version: v1.0.0
    checksums_sha256: ` + strings.Repeat("b", 64) + `
    checksums: sums.txt
    asset: x_{{.OS}}_{{.Arch}}.tar.gz
    binary: x
    go_package: example.com/x
`
	cases := map[string]string{
		"не YAML":                  "tools: [unclosed\n  - : :",
		"неизвестное поле":         "tools:\n  - name: x\n    version: v1\n    go_package: p\n    bogus: 1\n",
		"хеш не 64 hex":            "tools:\n  - name: x\n" + strings.Replace(valid, strings.Repeat("b", 64), "abc", 1),
		"repo без asset":           "tools:\n  - name: x\n" + strings.Replace(valid, "    asset: x_{{.OS}}_{{.Arch}}.tar.gz\n", "", 1),
		"повтор имени":             "tools:\n  - name: x\n    version: v1\n    go_package: p\n  - name: x\n    version: v2\n    go_package: p\n",
		"шаблон без платформы":     "tools:\n  - name: x\n" + strings.Replace(valid, "x_{{.OS}}_{{.Arch}}.tar.gz", "x.tar.gz", 1),
		"неизвестное поле шаблона": "tools:\n  - name: x\n" + strings.Replace(valid, "{{.OS}}", "{{.Nope}}", 1),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			path := writeOverlay(t, body)
			_, err := Load(path)
			if err == nil {
				t.Fatal("ожидалась ошибка")
			}
			if !strings.Contains(err.Error(), path) {
				t.Errorf("в ошибке нет имени файла: %v", err)
			}
		})
	}
}

func TestResolveFromSource(t *testing.T) {
	path := writeOverlay(t, `
tools:
  - name: nodarwin
    repo: o/r
    version: v1.0.0
    checksums_sha256: `+strings.Repeat("c", 64)+`
    checksums: sums.txt
    asset: nd_{{.OS}}_{{.Arch}}.tar.gz
    binary: nd
    go_package: example.com/nd
    platforms:
      darwin/amd64: none
`)
	tools, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	r, err := mustFind(t, tools, "govulncheck").Resolve("linux", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	if !r.FromSource || r.Reason != "у инструмента нет выпусков с бинарниками" {
		t.Errorf("govulncheck: %+v", r)
	}
	nd := mustFind(t, tools, "nodarwin")
	r, err = nd.Resolve("darwin", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	if !r.FromSource || r.Reason != "нет вложения для darwin/amd64" {
		t.Errorf("nodarwin darwin/amd64: %+v", r)
	}
	if r, _ := nd.Resolve("linux", "amd64"); r.FromSource {
		t.Error("linux/amd64 не должен идти из исходников")
	}
}

func TestFormatFromExtension(t *testing.T) {
	cases := []struct{ asset, format string }{
		{"x_{{.OS}}_{{.Arch}}.tar.gz", "tar.gz"},
		{"x_{{.OS}}_{{.Arch}}.zip", "zip"},
		{"x_{{.OS}}_{{.Arch}}", "binary"},
	}
	for _, c := range cases {
		tool := Tool{Name: "x", Repo: "o/r", Version: "v1.0.0", Asset: c.asset, Checksums: "s.txt", Binary: "x"}
		if c.format == "binary" {
			tool.Binary = ""
		}
		r, err := tool.Resolve("linux", "amd64")
		if err != nil {
			t.Fatal(err)
		}
		if r.Format != c.format {
			t.Errorf("%s: Format = %q, ждали %q", c.asset, r.Format, c.format)
		}
	}
}
