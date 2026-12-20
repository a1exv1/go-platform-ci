package toolset

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"regexp"
	"strings"
	"text/template"

	"go.yaml.in/yaml/v4"
)

// SourceEmbedded — значение Tool.Source для записей встроенного манифеста.
const SourceEmbedded = "embedded"

// platforms — единственные поддерживаемые платформы.
var platforms = [][2]string{
	{"linux", "amd64"},
	{"linux", "arm64"},
	{"darwin", "arm64"},
	{"darwin", "amd64"},
}

var (
	nameRe = regexp.MustCompile(`^[a-z0-9-]+$`)
	// versionRe — безопасный компонент пути (версия идёт в .bin/tools/<имя>/<версия>/).
	versionRe = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._+-]*$`)
	// tagRe — тег выпуска для записи с repo.
	tagRe    = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+([-+][0-9A-Za-z.-]+)?$`)
	sha256Re = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// PlatformOverride — исключение для одной платформы: замена OS/Arch в именах
// или None (вложения нет, инструмент запускается из исходников).
type PlatformOverride struct {
	OS, Arch string
	None     bool
}

// UnmarshalYAML принимает скаляр `none` или словарь с ключами os и arch.
func (p *PlatformOverride) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		if n.Value != "none" {
			return fmt.Errorf("строка %d: ожидалось none или {os, arch}, получено %q", n.Line, n.Value)
		}
		*p = PlatformOverride{None: true}
		return nil
	case yaml.MappingNode:
		var out PlatformOverride
		if len(n.Content) == 0 {
			return fmt.Errorf("строка %d: пустое исключение платформы, ожидалось none или {os, arch}", n.Line)
		}
		for i := 0; i+1 < len(n.Content); i += 2 {
			k, v := n.Content[i], n.Content[i+1]
			if v.Kind != yaml.ScalarNode || v.Value == "" {
				return fmt.Errorf("строка %d: значение %q должно быть непустой строкой", v.Line, k.Value)
			}
			switch k.Value {
			case "os":
				out.OS = v.Value
			case "arch":
				out.Arch = v.Value
			default:
				return fmt.Errorf("строка %d: неизвестное поле %q (допустимы os, arch)", k.Line, k.Value)
			}
		}
		*p = out
		return nil
	default:
		return fmt.Errorf("строка %d: ожидалось none или {os, arch}", n.Line)
	}
}

// Tool — запись манифеста.
type Tool struct {
	Name            string                      `yaml:"name"`
	Repo            string                      `yaml:"repo"`
	Version         string                      `yaml:"version"`
	ChecksumsSHA256 string                      `yaml:"checksums_sha256"`
	Checksums       string                      `yaml:"checksums"`
	Asset           string                      `yaml:"asset"`
	Binary          string                      `yaml:"binary"`
	Format          string                      `yaml:"format"`
	GoPackage       string                      `yaml:"go_package"`
	OS              map[string]string           `yaml:"os"`
	Arch            map[string]string           `yaml:"arch"`
	Platforms       map[string]PlatformOverride `yaml:"platforms"`

	// Source — «embedded» или путь файла дополнения.
	Source string `yaml:"-"`
}

type file struct {
	Tools []Tool `yaml:"tools"`
}

// Load читает встроенный манифест и по порядку накладывает дополнения (у потребителя — файл
// платформы .platform-tools.platform.yaml, затем файл автора .platform-tools.yaml). Запись
// дополнения с существующим именем заменяет прежнюю целиком, новое имя добавляется; повтор имени
// внутри одного файла — ошибка. Пустой путь и отсутствующий файл пропускаются.
func Load(overlays ...string) ([]Tool, error) {
	tools, err := parse(manifestYAML, SourceEmbedded, "встроенный манифест")
	if err != nil {
		return nil, err
	}
	for _, overlayPath := range overlays {
		if overlayPath == "" {
			continue
		}
		data, err := os.ReadFile(overlayPath) //nolint:gosec // путь дополнения задаёт вызывающий
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", overlayPath, err)
		}
		extra, err := parse(data, overlayPath, overlayPath)
		if err != nil {
			return nil, err
		}
		for _, t := range extra {
			replaced := false
			for i := range tools {
				if tools[i].Name == t.Name {
					tools[i] = t
					replaced = true
					break
				}
			}
			if !replaced {
				tools = append(tools, t)
			}
		}
	}
	return tools, nil
}

// Find ищет инструмент по имени.
func Find(tools []Tool, name string) (Tool, bool) {
	for _, t := range tools {
		if t.Name == name {
			return t, true
		}
	}
	return Tool{}, false
}

func parse(data []byte, source, label string) ([]Tool, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var f file
	if err := dec.Decode(&f); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s: %w", label, err)
	}
	if err := checkPairs(data); err != nil {
		return nil, fmt.Errorf("%s: %w", label, err)
	}
	seen := map[string]bool{}
	for i := range f.Tools {
		t := &f.Tools[i]
		t.Source = source
		if seen[t.Name] {
			return nil, fmt.Errorf("%s: имя %q повторяется", label, t.Name)
		}
		seen[t.Name] = true
		if err := t.validate(); err != nil {
			return nil, fmt.Errorf("%s: %w", label, err)
		}
	}
	return f.Tools, nil
}

// checkPairs проверяет, что у каждой записи с repo строка checksums_sha256
// стоит сразу за строкой version: иначе Renovate не обновит пару одним изменением.
func checkPairs(data []byte) error {
	var doc yaml.Node
	if err := yaml.NewDecoder(bytes.NewReader(data)).Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return fmt.Errorf("разбор YAML: %w", err)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil
	}
	root := doc.Content[0]
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value != "tools" || root.Content[i+1].Kind != yaml.SequenceNode {
			continue
		}
		for _, rec := range root.Content[i+1].Content {
			if rec.Kind != yaml.MappingNode {
				continue
			}
			lines := map[string]int{}
			for j := 0; j+1 < len(rec.Content); j += 2 {
				lines[rec.Content[j].Value] = rec.Content[j].Line
			}
			if _, ok := lines["repo"]; !ok {
				continue
			}
			v, hasV := lines["version"]
			c, hasC := lines["checksums_sha256"]
			if hasV && hasC && c != v+1 {
				return fmt.Errorf("строка %d: checksums_sha256 должна идти сразу за version (строка %d)", c, v)
			}
		}
	}
	return nil
}

// checkPathParts проверяет name и version: они становятся компонентами пути
// <dir>/<имя>/<версия>/.
func (t Tool) checkPathParts() error {
	if !nameRe.MatchString(t.Name) {
		return fmt.Errorf("имя %q: допустимы [a-z0-9-]+", t.Name)
	}
	if !versionRe.MatchString(t.Version) || strings.Contains(t.Version, "..") {
		return fmt.Errorf("%s: version %q не годится как имя каталога (без '/', '..', пустого значения)", t.Name, t.Version)
	}
	return nil
}

func (t Tool) validate() error {
	if err := t.checkPathParts(); err != nil {
		return err
	}
	if t.GoPackage == "" {
		return fmt.Errorf("%s: не задан go_package", t.Name)
	}
	for key := range t.Platforms {
		if !knownPlatform(key) {
			return fmt.Errorf("%s: платформа %q не поддерживается (linux/amd64, linux/arm64, darwin/arm64, darwin/amd64)", t.Name, key)
		}
	}
	if t.Repo == "" {
		if t.Asset != "" || t.Checksums != "" || t.ChecksumsSHA256 != "" || t.Binary != "" ||
			t.Format != "" || len(t.OS) > 0 || len(t.Arch) > 0 || len(t.Platforms) > 0 {
			return fmt.Errorf("%s: поля вложения (asset, checksums, checksums_sha256, binary, format, os, arch, platforms) заданы без repo", t.Name)
		}
		return nil
	}
	if !tagRe.MatchString(t.Version) {
		return fmt.Errorf("%s: version %q у записи с repo должна быть тегом vX.Y.Z", t.Name, t.Version)
	}
	if !sha256Re.MatchString(t.ChecksumsSHA256) {
		return fmt.Errorf("%s: checksums_sha256 должен быть 64 символа hex в нижнем регистре", t.Name)
	}
	if t.Checksums == "" {
		return fmt.Errorf("%s: у записи с repo не задан checksums", t.Name)
	}
	if t.Asset == "" {
		return fmt.Errorf("%s: у записи с repo не задан asset", t.Name)
	}
	switch t.format() {
	case "tar.gz", "zip":
		if t.Binary == "" {
			return fmt.Errorf("%s: у архива не задан binary", t.Name)
		}
	case "binary":
		if t.Binary != "" {
			return fmt.Errorf("%s: у формата binary поле binary не задаётся", t.Name)
		}
	default:
		return fmt.Errorf("%s: format %q неизвестен (tar.gz, zip, binary)", t.Name, t.Format)
	}
	// Шаблоны должны выполняться, а имена вложений — различаться по платформам.
	names := map[string]string{}
	for _, pl := range platforms {
		r, err := t.Resolve(pl[0], pl[1])
		if err != nil {
			return err
		}
		if r.FromSource {
			continue
		}
		p := pl[0] + "/" + pl[1]
		if prev, dup := names[r.Asset]; dup {
			return fmt.Errorf("%s: вложение %q одно и то же для %s и %s", t.Name, r.Asset, prev, p)
		}
		names[r.Asset] = p
	}
	return nil
}

func knownPlatform(key string) bool {
	for _, pl := range platforms {
		if pl[0]+"/"+pl[1] == key {
			return true
		}
	}
	return false
}

// format — явный Format или определённый по расширению asset.
func (t Tool) format() string {
	if t.Format != "" {
		return t.Format
	}
	switch {
	case strings.HasSuffix(t.Asset, ".tar.gz"):
		return "tar.gz"
	case strings.HasSuffix(t.Asset, ".zip"):
		return "zip"
	default:
		return "binary"
	}
}

// Resolved — имена для конкретной платформы.
type Resolved struct {
	Asset, Binary, Format, ChecksumsName string
	// FromSource — вложения нет, инструмент запускается через go run.
	FromSource bool
	// Reason — причина FromSource для строки в stderr.
	Reason string
}

type tmplData struct{ Version, Tag, OS, Arch string }

// Resolve подставляет платформу в шаблоны имён.
func (t Tool) Resolve(goos, goarch string) (Resolved, error) {
	if t.Repo == "" {
		return Resolved{FromSource: true, Reason: "у инструмента нет выпусков с бинарниками"}, nil
	}
	key := goos + "/" + goarch
	if !knownPlatform(key) {
		return Resolved{}, fmt.Errorf("%s: платформа %s не поддерживается", t.Name, key)
	}
	ov := t.Platforms[key]
	if ov.None {
		return Resolved{FromSource: true, Reason: "нет вложения для " + key}, nil
	}
	osName, archName := goos, goarch
	if v, ok := t.OS[goos]; ok {
		osName = v
	}
	if v, ok := t.Arch[goarch]; ok {
		archName = v
	}
	if ov.OS != "" {
		osName = ov.OS
	}
	if ov.Arch != "" {
		archName = ov.Arch
	}
	data := tmplData{Version: strings.TrimPrefix(t.Version, "v"), Tag: t.Version, OS: osName, Arch: archName}
	var r Resolved
	var err error
	if r.Asset, err = render(t.Name, "asset", t.Asset, data); err != nil {
		return Resolved{}, err
	}
	if r.ChecksumsName, err = render(t.Name, "checksums", t.Checksums, data); err != nil {
		return Resolved{}, err
	}
	if t.Binary != "" {
		if r.Binary, err = render(t.Name, "binary", t.Binary, data); err != nil {
			return Resolved{}, err
		}
	}
	r.Format = t.format()
	return r, nil
}

func render(tool, field, text string, data tmplData) (string, error) {
	tpl, err := template.New(field).Option("missingkey=error").Parse(text)
	if err != nil {
		return "", fmt.Errorf("%s: шаблон %s: %w", tool, field, err)
	}
	var b strings.Builder
	if err := tpl.Execute(&b, data); err != nil {
		return "", fmt.Errorf("%s: шаблон %s: %w", tool, field, err)
	}
	return b.String(), nil
}
