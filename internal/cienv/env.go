// Package cienv приводит окружение GitHub Actions и GitLab CI к одному виду.
// Это единственное место platform-ci, которое читает переменные GITHUB_* и CI_*.
package cienv

import (
	"strconv"
	"strings"
)

// Env — нормализованное окружение CI.
type Env struct {
	// Host — github, gitlab или local (не CI).
	Host string
	// ServerURL — адрес сервера, например https://github.com.
	ServerURL string
	// Repository — owner/repo на GitHub, путь проекта на GitLab.
	Repository string
	// Branch — ветка; в PR/MR — исходная ветка.
	Branch string
	// Tag — тег, если пайплайн запущен по тегу.
	Tag string
	// SHA — коммит пайплайна.
	SHA string
	// IsPR — пайплайн pull request или merge request.
	IsPR bool
	// BaseBranch — целевая ветка PR/MR.
	BaseBranch string
	// RegistryImage — репозиторий образа проекта во встроенном реестре хостинга: ghcr.io/<owner>/<repo>
	// строчными на GitHub, CI_REGISTRY_IMAGE на GitLab; вне CI пусто.
	RegistryImage string
}

// Detect читает окружение через getenv. Переменные — из документации GitHub
// («Variables reference») и GitLab («Predefined CI/CD variables»).
func Detect(getenv func(string) string) Env {
	switch {
	case getenv("GITHUB_ACTIONS") == "true":
		e := Env{
			Host:       "github",
			ServerURL:  getenv("GITHUB_SERVER_URL"),
			Repository: getenv("GITHUB_REPOSITORY"),
			SHA:        getenv("GITHUB_SHA"),
		}
		if e.Repository != "" {
			e.RegistryImage = "ghcr.io/" + strings.ToLower(e.Repository)
		}
		name := getenv("GITHUB_REF_NAME")
		switch getenv("GITHUB_REF_TYPE") {
		case "tag":
			e.Tag = name
		default:
			e.Branch = name
		}
		switch getenv("GITHUB_EVENT_NAME") {
		case "pull_request", "pull_request_target":
			e.IsPR = true
			e.Branch = getenv("GITHUB_HEAD_REF")
			e.BaseBranch = getenv("GITHUB_BASE_REF")
		}
		return e
	case getenv("GITLAB_CI") == "true":
		e := Env{
			Host:       "gitlab",
			ServerURL:  getenv("CI_SERVER_URL"),
			Repository: getenv("CI_PROJECT_PATH"),
			Branch:     getenv("CI_COMMIT_BRANCH"),
			Tag:        getenv("CI_COMMIT_TAG"),
			SHA:        getenv("CI_COMMIT_SHA"),

			RegistryImage: getenv("CI_REGISTRY_IMAGE"),
		}
		if getenv("CI_MERGE_REQUEST_IID") != "" {
			e.IsPR = true
			e.Branch = getenv("CI_MERGE_REQUEST_SOURCE_BRANCH_NAME")
			e.BaseBranch = getenv("CI_MERGE_REQUEST_TARGET_BRANCH_NAME")
		}
		return e
	default:
		return Env{Host: "local"}
	}
}

// RepoURL — адрес репозитория (ServerURL/Repository) или пустая строка, если он неизвестен.
func (e Env) RepoURL() string {
	if e.ServerURL == "" || e.Repository == "" {
		return ""
	}
	return strings.TrimRight(e.ServerURL, "/") + "/" + e.Repository
}

// Lines — окружение строками KEY=value в постоянном порядке (публичный контракт подкоманды env).
func (e Env) Lines() []string {
	return []string{
		"PLATFORM_CI_HOST=" + e.Host,
		"PLATFORM_CI_SERVER_URL=" + e.ServerURL,
		"PLATFORM_CI_REPOSITORY=" + e.Repository,
		"PLATFORM_CI_BRANCH=" + e.Branch,
		"PLATFORM_CI_TAG=" + e.Tag,
		"PLATFORM_CI_SHA=" + e.SHA,
		"PLATFORM_CI_IS_PR=" + strconv.FormatBool(e.IsPR),
		"PLATFORM_CI_BASE_BRANCH=" + e.BaseBranch,
		"PLATFORM_CI_REGISTRY_IMAGE=" + e.RegistryImage,
	}
}

// NoticeLine — строка аннотации-уведомления в формате CI или "" (см. ErrorLine).
func (e Env) NoticeLine(title, msg string) string {
	l := e.ErrorLine(title, msg)
	if l == "" {
		return ""
	}
	return "::notice" + strings.TrimPrefix(l, "::error")
}

// ErrorLine — строка аннотации ошибки в формате CI или "", если у CI нет такого формата.
// Единственное место, где platform-ci знает формат сообщений конкретного CI (кроме Detect):
// GitHub — workflow command «::error title=…::…» (% \r \n экранируются, документация GitHub
// «Workflow commands»); GitLab и локальный запуск — без аннотаций.
func (e Env) ErrorLine(title, msg string) string {
	if e.Host != "github" {
		return ""
	}
	esc := strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A")
	prop := strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A", ":", "%3A", ",", "%2C")
	return "::error title=" + prop.Replace(title) + "::" + esc.Replace(msg)
}
