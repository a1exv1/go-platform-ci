// Package gitremote узнаёт теги и SHA удалённого репозитория через git ls-remote — одинаково на любом
// хостинге (ADR 0009: всё, что можно узнать через git, узнаётся через git, а не через API).
package gitremote

import (
	"bufio"
	"context"
	"encoding/base64"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/a1exv1/go-platform-ci/internal/cienv"
	"github.com/a1exv1/go-platform-ci/internal/semver"
)

// Runner выполняет git с дополнительными переменными окружения env и возвращает stdout.
type Runner func(ctx context.Context, env []string, args ...string) ([]byte, error)

// Git — Runner настоящего git. GIT_TERMINAL_PROMPT=0: без доступа git падает, а не ждёт пароль.
func Git(ctx context.Context, env []string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", args...) //nolint:gosec // исполняемый файл фиксирован, аргументы — аргументы git
	cmd.Env = append(append(os.Environ(), "GIT_TERMINAL_PROMPT=0"), env...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// Remote — удалённый репозиторий: адрес и переменные окружения доступа (Auth).
type Remote struct {
	URL  string
	Auth []string
	Run  Runner
}

// refs — вывод git ls-remote: ref → SHA; у аннотированного тега — SHA коммита (строка ^{}).
func (r Remote) refs(ctx context.Context, patterns ...string) (map[string]string, error) {
	out, err := r.Run(ctx, r.Auth, append([]string{"ls-remote", r.URL}, patterns...)...)
	if err != nil {
		return nil, err
	}
	m := map[string]string{}
	sc := bufio.NewScanner(strings.NewReader(string(out)))
	for sc.Scan() {
		sha, ref, ok := strings.Cut(sc.Text(), "\t")
		if !ok {
			continue
		}
		if base, peeled := strings.CutSuffix(ref, "^{}"); peeled {
			m[base] = sha
			continue
		}
		if _, seen := m[ref]; !seen {
			m[ref] = sha
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("вывод git ls-remote: %w", err)
	}
	return m, nil
}

// Tags — имена тегов вида vX.Y.Z (без refs/tags/); остальные теги отбрасываются.
func (r Remote) Tags(ctx context.Context) ([]string, error) {
	m, err := r.refs(ctx, "refs/tags/v*")
	if err != nil {
		return nil, err
	}
	var tags []string
	for ref := range m {
		if t, ok := strings.CutPrefix(ref, "refs/tags/"); ok && semver.Valid(t) {
			tags = append(tags, t)
		}
	}
	return tags, nil
}

// Latest — наибольший тег vX.Y.Z или "", если таких тегов нет.
func (r Remote) Latest(ctx context.Context) (string, error) {
	tags, err := r.Tags(ctx)
	if err != nil {
		return "", err
	}
	latest := ""
	for _, t := range tags {
		if latest == "" || semver.Less(latest, t) {
			latest = t
		}
	}
	return latest, nil
}

// Commit — SHA коммита, на который указывает ref (refs/heads/… или refs/tags/…; тег разыменовывается);
// found=false, если ref нет.
func (r Remote) Commit(ctx context.Context, ref string) (sha string, found bool, err error) {
	m, err := r.refs(ctx, ref)
	if err != nil {
		return "", false, err
	}
	sha, found = m[ref]
	return sha, found, nil
}

// Auth — переменные окружения git с заголовком авторизации для адреса repoURL, если его хост совпадает
// с хостом сервера CI и токен задан; иначе nil (публичный репозиторий читается без токена).
// Токен передаётся через GIT_CONFIG_* (http.<адрес>.extraHeader), а не в argv или URL: так он не виден
// в списке процессов и не попадает в тексты ошибок git.
// GitHub: Basic x-access-token:<GH_TOKEN|GITHUB_TOKEN>. GitLab: Basic gitlab-ci-token:<CI_JOB_TOKEN>
// (проверить в ci-3).
func Auth(e cienv.Env, getenv func(string) string, repoURL string) []string {
	u, err := url.Parse(repoURL)
	srv, err2 := url.Parse(e.ServerURL)
	if err != nil || err2 != nil || u.Host == "" || !strings.EqualFold(u.Host, srv.Host) {
		return nil
	}
	var user, token string
	switch e.Host {
	case "github":
		//nolint:gosec // имя пользователя для токена GitHub, а не пароль
		user, token = "x-access-token", firstNonEmpty(getenv("GH_TOKEN"), getenv("GITHUB_TOKEN"))
	case "gitlab":
		//nolint:gosec // имя пользователя для CI_JOB_TOKEN, а не пароль
		user, token = "gitlab-ci-token", getenv("CI_JOB_TOKEN")
	}
	if token == "" {
		return nil
	}
	cred := base64.StdEncoding.EncodeToString([]byte(user + ":" + token))
	// Пары GIT_CONFIG_* окружения (например, помощник учётных данных приватных модулей из адаптера)
	// сохраняются: своя пара дописывается следующим номером.
	n, err := strconv.Atoi(getenv("GIT_CONFIG_COUNT"))
	if err != nil || n < 0 {
		n = 0
	}
	i := strconv.Itoa(n)
	return []string{
		"GIT_CONFIG_COUNT=" + strconv.Itoa(n+1),
		"GIT_CONFIG_KEY_" + i + "=http." + u.Scheme + "://" + u.Host + "/.extraheader",
		"GIT_CONFIG_VALUE_" + i + "=AUTHORIZATION: basic " + cred,
	}
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}
