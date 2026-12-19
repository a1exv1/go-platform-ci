package cli

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/a1exv1/go-platform-ci/internal/cienv"
	"github.com/a1exv1/go-platform-ci/internal/ciout"
	"github.com/a1exv1/go-platform-ci/internal/forge"
	"github.com/a1exv1/go-platform-ci/internal/gitremote"
	"github.com/a1exv1/go-platform-ci/internal/release"
)

// secondCINote — пометка выпуска, у которого не проверен второй CI.
const secondCINote = "Адаптер GitLab в этой версии не проверен."

// runReleasePublish создаёт тег и релиз после проверок. Единственная подкоманда, которая пишет на сервер;
// --dry-run показывает, что было бы создано, и ничего не меняет.
func runReleasePublish(ctx context.Context, args []string, env Env) int {
	const cmd = "release-publish"
	ci := cienv.Detect(env.Getenv)
	fs := newFlags(cmd, env.Stderr)
	version := fs.String("version", "", "выпускаемая версия vX.Y.Z (обязательно)")
	changelog := fs.String("changelog", "CHANGELOG.md", "путь к CHANGELOG")
	today := fs.String("today", time.Now().UTC().Format(time.DateOnly), "дата выпуска YYYY-MM-DD (UTC)")
	repoURL := fs.String("repo-url", ci.RepoURL(), "адрес репозитория (по умолчанию из окружения CI, вне CI — git remote origin)")
	sha := fs.String("sha", ci.SHA, "коммит выпуска (по умолчанию из окружения CI, вне CI — HEAD рабочей копии)")
	dryRun := fs.Bool("dry-run", false, "показать, что будет создано, ничего не меняя на сервере")
	secondSkipped := fs.Bool("second-ci-skipped", false, "второй CI не проверялся: дописать в текст релиза и сводку «"+secondCINote+"»")
	summary := fs.String("summary", ciout.Dir+"/summary/release.md", "куда записать сводку Markdown")
	assetsDir := fs.String("assets-dir", "", "каталог вложений выпуска: все файлы и обязательный "+checksumsFile+"; пусто — без вложений")
	var fo forgeFlags
	fo.register(fs)
	if !parse(fs, args, env.Stderr) {
		return 2
	}
	if *version == "" {
		fail(env, cmd, "укажите --version")
		return 2
	}
	if err := ciout.Remove(*summary); err != nil {
		fail(env, cmd, "%v", err)
		return 2
	}
	// Набор вложений сверяется до любых проверок на сервере, чтобы не опубликовать несогласованный набор.
	var assets []forge.Asset
	if *assetsDir != "" {
		// На GitLab вложения не реализованы: ошибка на этапе аргументов, в том числе в dry-run.
		if kind := cmp.Or(*fo.kind, ci.Host); kind == "gitlab" {
			fail(env, cmd, "--assets-dir: %v", forge.ErrAssetsUnsupported)
			return 2
		}
		var err error
		if assets, err = readAssets(*assetsDir); err != nil {
			fail(env, cmd, "вложения %s: %v", *assetsDir, err)
			return 2
		}
	}
	if *sha == "" {
		*sha = gitHead(ctx)
	}
	if *sha == "" {
		fail(env, cmd, "укажите --sha (нет ни окружения CI, ни git)")
		return 2
	}
	remote := remoteURL(ctx, *repoURL)
	if remote == "" {
		fail(env, cmd, "не задан адрес репозитория: укажите --repo-url")
		return 2
	}
	cl, ok := readFile(cmd, *changelog, env.Stderr)
	if !ok {
		return 2
	}

	// Повторная проверка тегов и CHANGELOG: пока шла проверка выпуска, параллельный выпуск мог
	// создать этот или больший тег. Прокси проверен до этого на том же коммите.
	tags, code := loadTags(ctx, env, cmd, ci, "", remote)
	if code != 0 {
		return code
	}
	problems, err := release.Check(release.CheckOptions{
		Version: *version, Today: *today, Changelog: cl, Tags: tags, RepoURL: hintURL(*repoURL, remote),
	})
	if err != nil {
		fail(env, cmd, "%v", err)
		return 2
	}
	if len(problems) > 0 {
		fail(env, cmd, "%s нельзя выпускать:\n- %s", *version, strings.Join(problems, "\n- "))
		return 1
	}
	notes, err := release.Notes(cl, *version)
	if err != nil {
		fail(env, cmd, "%v", err)
		return 1
	}

	if *secondSkipped {
		notes = strings.TrimRight(notes, "\n") + "\n\n" + secondCINote
	}

	if *dryRun {
		fmt.Fprintf(env.Stdout, "%s: dry-run: создал бы тег %s на %s и релиз %s с текстом:\n%s\n", cmd, *version, *sha, *version, notes)
		if len(assets) > 0 {
			fmt.Fprintf(env.Stdout, "%s: dry-run: вложения:\n%s", cmd, assetList(assets))
		}
		text := fmt.Sprintf("### Выпуск %s (dry-run)\n\nБыл бы создан тег %s на %s. Ничего не изменено.\n", *version, *version, *sha)
		if len(assets) > 0 {
			text += "\nВложения:\n\n" + assetList(assets)
		}
		if *secondSkipped {
			text += "\n" + secondCINote + "\n"
		}
		return writeSummary(env, cmd, *summary, text)
	}

	f, err := newForge(ci, env.Getenv, fo.options())
	if err != nil {
		fail(env, cmd, "%v", err)
		return 2
	}
	url, err := f.CreateRelease(ctx, *version, *sha, notes, assets)
	if err != nil {
		fail(env, cmd, "не удалось создать релиз %s: %v", *version, err)
		return 1
	}
	// Контроль: тег указывает на проверенный коммит. Если тег появился между проверкой и созданием
	// релиза (вручную или чужим процессом), релиз висит на чужом коммите.
	r := gitremote.Remote{URL: remote, Auth: gitremote.Auth(ci, env.Getenv, remote), Run: gitRun}
	got, found, err := publishedTag(ctx, r, *version)
	// Релиз уже опубликован: повторный выпуск той же версии невозможен, нужны только проверка и запуск CI на теге.
	next := fmt.Sprintf("Релиз опубликован, выпуск не повторяйте. Проверьте вручную: git ls-remote %s refs/tags/%s должен дать %s; "+
		"если так — запустите CI на теге, который не запустился из-за этой ошибки (на GitHub — gh workflow run <dispatch-workflow> --ref %s)",
		remote, *version, *sha, *version)
	switch {
	case err != nil:
		fail(env, cmd, "релиз %s создан (%s), но тег не удалось прочитать: %v. %s", *version, url, err, next)
		return 1
	case !found:
		fail(env, cmd, "релиз %s создан (%s), но тег %s не виден на сервере после %d попыток. %s", *version, url, *version, len(tagWaits)+1, next)
		return 1
	case got != *sha:
		fail(env, cmd, "тег %s указывает на %s, а не на проверенный %s: релиз %s создан на чужом теге. Нужны ручные действия: удалите релиз (тег, уже попавший в proxy.golang.org, не переиспользуйте) и выпустите следующую версию", *version, got, *sha, *version)
		return 1
	}
	fmt.Fprintf(env.Stdout, "%s: выпущен %s на %s: %s\n", cmd, *version, *sha, url)
	text := fmt.Sprintf("### Выпущен %s\n\nКоммит %s, релиз: %s\n", *version, *sha, url)
	if len(assets) > 0 {
		text += "\nВложения:\n\n" + assetList(assets)
	}
	if *secondSkipped {
		text += "\n" + secondCINote + "\n"
	}
	return writeSummary(env, cmd, *summary, text)
}

// tagWaits — паузы между чтениями тега после публикации релиза (в сумме 30 с): ls-remote может увидеть
// тег не сразу. Переменная, чтобы тесты не ждали.
var tagWaits = []time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second}

// publishedTag читает тег version на сервере, повторяя чтение по tagWaits, пока тег не виден или ls-remote
// падает. Найденный тег возвращается сразу, даже на другом коммите: это ответ, а не задержка.
func publishedTag(ctx context.Context, r gitremote.Remote, version string) (sha string, found bool, err error) {
	for i := 0; ; i++ {
		sha, found, err = r.Commit(ctx, "refs/tags/"+version)
		if (err == nil && found) || i == len(tagWaits) || !sleep(ctx, tagWaits[i]) {
			break
		}
	}
	if err != nil {
		return "", false, fmt.Errorf("git ls-remote: %w", err)
	}
	return sha, found, nil
}

// sleep ждёт d; false — контекст отменён раньше.
func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func writeSummary(env Env, cmd, path, text string) int {
	if err := ciout.WriteFile(path, []byte(text)); err != nil {
		fail(env, cmd, "сводка не записана: %v", err)
		return 2
	}
	return 0
}

// checksumsFile — обязательный файл сумм в каталоге вложений, формат sha256sum.
const checksumsFile = "checksums.txt"

// checksumLine — строка sha256sum: «<sha256>  <имя>» (текстовый режим) или «<sha256> *<имя>» (двоичный).
var checksumLine = regexp.MustCompile(`^([0-9a-f]{64}) [ *](\S.*)$`)

// readAssets читает каталог вложений: все обычные файлы — вложения, подкаталоги и прочее — ошибка.
// checksums.txt обязателен, покрывает ровно остальные файлы, и каждая сумма сходится. Вложения — по имени.
func readAssets(dir string) ([]forge.Asset, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("каталог: %w", err)
	}
	var assets []forge.Asset
	var errs []error
	for _, e := range entries {
		switch {
		case e.IsDir():
			errs = append(errs, fmt.Errorf("%s: подкаталог, вложениями могут быть только файлы", e.Name()))
			continue
		case !e.Type().IsRegular():
			errs = append(errs, fmt.Errorf("%s: не обычный файл", e.Name()))
			continue
		}
		p := filepath.Join(dir, e.Name())
		sum, err := fileSHA256(p)
		if err != nil {
			return nil, err
		}
		assets = append(assets, forge.Asset{Name: e.Name(), Path: p, SHA256: sum})
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	sums, err := readChecksums(filepath.Join(dir, checksumsFile))
	if err != nil {
		return nil, err
	}
	if len(assets) < 2 {
		return nil, fmt.Errorf("нет вложений кроме %s", checksumsFile)
	}
	if _, ok := sums[checksumsFile]; ok {
		errs = append(errs, fmt.Errorf("%s содержит строку для самого себя: сумма файла сумм в нём не записывается", checksumsFile))
		delete(sums, checksumsFile)
	}
	for _, a := range assets {
		if a.Name == checksumsFile {
			continue
		}
		want, ok := sums[a.Name]
		switch {
		case !ok:
			errs = append(errs, fmt.Errorf("%s: нет строки в %s", a.Name, checksumsFile))
		case want != a.SHA256:
			errs = append(errs, fmt.Errorf("%s: sha256 %s, а в %s — %s", a.Name, a.SHA256, checksumsFile, want))
		}
		delete(sums, a.Name)
	}
	for _, name := range slices.Sorted(maps.Keys(sums)) {
		errs = append(errs, fmt.Errorf("%s: строка есть, файла нет", name))
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return assets, nil
}

// readChecksums читает файл сумм: имя → sha256; имена не повторяются.
func readChecksums(path string) (map[string]string, error) {
	data, err := os.ReadFile(path) //nolint:gosec // файл сумм в каталоге вложений, который задаёт вызывающий
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("нет %s: он обязателен и покрывает все остальные файлы", checksumsFile)
	}
	if err != nil {
		return nil, fmt.Errorf("файл сумм: %w", err)
	}
	sums := map[string]string{}
	n := 0
	for line := range strings.Lines(string(data)) {
		n++
		line = strings.TrimRight(line, "\r\n")
		m := checksumLine.FindStringSubmatch(line)
		if m == nil {
			return nil, fmt.Errorf("%s:%d: строка не в формате sha256sum: %q", checksumsFile, n, line)
		}
		if _, dup := sums[m[2]]; dup {
			return nil, fmt.Errorf("%s:%d: %s повторяется", checksumsFile, n, m[2])
		}
		sums[m[2]] = m[1]
	}
	return sums, nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path) //nolint:gosec // файл из каталога вложений
	if err != nil {
		return "", fmt.Errorf("вложение: %w", err)
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// assetList — список вложений Markdown: имя и sha256.
func assetList(assets []forge.Asset) string {
	var b strings.Builder
	for _, a := range assets {
		fmt.Fprintf(&b, "- `%s` sha256 `%s`\n", a.Name, a.SHA256)
	}
	return b.String()
}
