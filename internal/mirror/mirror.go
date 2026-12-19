// Package mirror отправляет main и теги выпуска ci из GitHub в зеркало на gitlab.com и сверяет их SHA.
// Это внутренний инструмент репозитория (не подкоманда platform-ci): потребители его не запускают.
package mirror

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/a1exv1/go-platform-ci/internal/gitremote"
	"github.com/a1exv1/go-platform-ci/internal/semver"
)

// KeyEnv — переменная окружения с закрытым ключом зеркала (секрет репозитория GITLAB_MIRROR_SSH_KEY).
// Ключ читается только из окружения: в argv ему не место.
const KeyEnv = "GITLAB_MIRROR_SSH_KEY"

// KnownHosts — ключ хоста gitlab.com (ed25519), литерал из официальной документации GitLab:
// https://docs.gitlab.com/user/gitlab_com/ (раздел «SSH known_hosts entries»).
// Отпечаток: SHA256:eUXGGm1YGsMAS7vkcx6JOJdOGHPem5gQp4taiCfCLB8. Без ssh-keyscan: доверие задано в коде.
const KnownHosts = "gitlab.com ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAfuCHKVTjquxvt6CM6tdG4SLp1Btn/nOeHHE5UOzRdf\n"

// Deps — внешний мир: git, окружение и каталог временных файлов (в тестах подменяются).
type Deps struct {
	Run    gitremote.Runner
	Getenv func(string) string
	// TempDir — каталог для файлов ключа; пусто — $RUNNER_TEMP, а если он не задан, os.TempDir().
	TempDir string
}

// Retry — команда ручного повтора отправки ref.
func Retry(ref string) string { return "task mirror-push REF=" + ref }

func validRef(ref string) bool {
	if ref == "refs/heads/main" {
		return true
	}
	tag, ok := strings.CutPrefix(ref, "refs/tags/")
	return ok && semver.Valid(tag)
}

// Push отправляет ref (refs/heads/main или refs/tags/vX.Y.Z) в зеркало url без --force.
// Если в зеркале ref уже указывает на тот же коммит — ничего не делает (повтор безопасен).
// Отказ (расхождение истории, тег с другим SHA, нет доступа) — ошибка с командой ручного повтора.
func Push(ctx context.Context, d Deps, url, ref string) (err error) {
	if !validRef(ref) {
		return fmt.Errorf("недопустимый ref %q: нужен refs/heads/main или refs/tags/vX.Y.Z", ref)
	}
	key := d.Getenv(KeyEnv)
	if strings.TrimSpace(key) == "" {
		return fmt.Errorf("не задан секрет %s", KeyEnv)
	}
	env, cleanup, err := sshEnv(d, key)
	if err != nil {
		return err
	}
	defer cleanup()
	defer func() {
		if err != nil {
			err = fmt.Errorf("%s\nповтор вручную: %s", scrub(err.Error(), key), Retry(ref))
		}
	}()

	local, err := d.Run(ctx, nil, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	if err != nil {
		return fmt.Errorf("локального %s нет: %w", ref, err)
	}
	want := strings.TrimSpace(string(local))
	have, found, err := gitremote.Remote{URL: url, Auth: env, Run: d.Run}.Commit(ctx, ref)
	if err != nil {
		return fmt.Errorf("зеркало %s: %w", ref, err)
	}
	if found && have == want {
		return nil
	}
	_, err = d.Run(ctx, env, "push", url, ref+":"+ref)
	return err
}

// Verify проверяет, что тег указывает на один и тот же коммит на GitHub (source) и в зеркале (mirror).
// Адреса — публичные https, ключ не нужен.
func Verify(ctx context.Context, run gitremote.Runner, tag, source, mirror string) error {
	if !semver.Valid(tag) {
		return fmt.Errorf("недопустимый тег %q: нужен vX.Y.Z", tag)
	}
	ref := "refs/tags/" + tag
	get := func(url string) (string, error) {
		sha, found, err := gitremote.Remote{URL: url, Run: run}.Commit(ctx, ref)
		if err != nil {
			return "", fmt.Errorf("%s: %w", url, err)
		}
		if !found {
			return "", nil
		}
		return sha, nil
	}
	a, err := get(source)
	if err != nil {
		return err
	}
	b, err := get(mirror)
	if err != nil {
		return err
	}
	if a == "" || a != b {
		return fmt.Errorf("тег %s расходится: %s → %s, %s → %s (пусто — тега нет); повтор вручную: %s",
			tag, source, a, mirror, b, Retry(ref))
	}
	return nil
}

// sshEnv пишет ключ и known_hosts во временные файлы (0600) и возвращает окружение git и функцию
// удаления файлов.
func sshEnv(d Deps, key string) (env []string, cleanup func(), err error) {
	dir := d.TempDir
	if dir == "" {
		dir = d.Getenv("RUNNER_TEMP")
	}
	if dir == "" {
		dir = os.TempDir()
	}
	var files []string
	cleanup = func() {
		for _, f := range files {
			_ = os.Remove(f)
		}
	}
	write := func(pattern, content string) (string, error) {
		f, err := os.CreateTemp(dir, pattern)
		if err != nil {
			return "", fmt.Errorf("временный файл: %w", err)
		}
		files = append(files, f.Name())
		// os.CreateTemp создаёт файл с правами 0600, отдельный Chmod не нужен.
		if _, err := f.WriteString(content); err != nil {
			_ = f.Close()
			return "", errors.New("запись временного файла не удалась")
		}
		return f.Name(), f.Close()
	}
	if !strings.HasSuffix(key, "\n") {
		key += "\n"
	}
	keyFile, err := write("mirror-key-*", key)
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	hostsFile, err := write("mirror-known-hosts-*", KnownHosts)
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	// GIT_SSH_COMMAND разбирает оболочка: пути — в одинарных кавычках, а путь с кавычкой отвергается.
	if strings.ContainsRune(keyFile+hostsFile, '\'') {
		cleanup()
		return nil, nil, errors.New("в пути временного файла есть одинарная кавычка")
	}
	ssh := fmt.Sprintf("ssh -i '%s' -o IdentitiesOnly=yes -o StrictHostKeyChecking=yes -o 'UserKnownHostsFile=%s'",
		keyFile, hostsFile)
	return []string{"GIT_SSH_COMMAND=" + ssh}, cleanup, nil
}

// scrub убирает ключ (целиком и построчно) из текста ошибки.
func scrub(s, key string) string {
	s = strings.ReplaceAll(s, key, "***")
	for _, line := range strings.Split(key, "\n") {
		if line = strings.TrimSpace(line); len(line) >= 8 {
			s = strings.ReplaceAll(s, line, "***")
		}
	}
	return s
}
