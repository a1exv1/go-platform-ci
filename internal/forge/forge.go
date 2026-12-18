// Package forge — операции хостинга, которых нет в git: статус CI на коммите и создание релиза.
// Теги и SHA узнаются через git (пакет gitremote), а не здесь. Реализация выбирается по окружению CI.
package forge

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/a1exv1/go-platform-ci/internal/cienv"
)

// Состояния Status.State.
const (
	StateSuccess = "success"
	StateFailure = "failure"
	StatePending = "pending"
	StateNone    = "none"
)

// Status — итог последнего запуска CI на коммите.
type Status struct {
	// State — success, failure, pending (запуск не завершён) или none (запусков нет).
	State string
	// URL — адрес запуска; пусто при none.
	URL string
}

// Forge — операции хостинга.
type Forge interface {
	// CIStatus — итог последнего запуска CI по push на коммите sha в ветке ref.
	// GitHub: GET /repos/{repo}/actions/workflows/{workflow}/runs?head_sha&branch&event=push&per_page=1.
	// GitLab: GET /projects/:id/pipelines?sha&ref, workflow не используется (проверить в ci-3).
	CIStatus(ctx context.Context, sha, ref, workflow string) (Status, error)
	// CreateRelease создаёт тег tag на коммите sha и релиз с заголовком tag и текстом notes; возвращает адрес релиза.
	// GitHub: POST /repos/{repo}/releases {tag_name, target_commitish, name, body}.
	// GitLab: POST /projects/:id/releases {tag_name, ref, name, description}; права CI_JOB_TOKEN
	// на создание релиза и тега — проверить в ci-3.
	CreateRelease(ctx context.Context, tag, sha, notes string) (url string, err error)
}

// Timeout — таймаут одного запроса к API.
const Timeout = 30 * time.Second

// Options — выбор реализации вне CI и перекрытие адреса API.
type Options struct {
	// Kind — github или gitlab; пусто — по окружению CI.
	Kind string
	// APIURL — адрес API; пусто — из окружения CI (GITHUB_API_URL, CI_API_V4_URL) или из адреса сервера.
	APIURL string
	// Repo — owner/repo (GitHub) или путь проекта (GitLab); пусто — из окружения CI.
	Repo string
}

// New выбирает реализацию по o.Kind или по e.Host.
func New(e cienv.Env, getenv func(string) string, o Options) (Forge, error) {
	kind := o.Kind
	if kind == "" {
		kind = e.Host
	}
	repo := o.Repo
	if repo == "" {
		repo = e.Repository
	}
	client := &http.Client{Timeout: Timeout}
	switch kind {
	case "github":
		api := o.APIURL
		if api == "" {
			api = getenv("GITHUB_API_URL")
		}
		if api == "" {
			api = githubAPIFromServer(e.ServerURL)
		}
		if repo == "" {
			return nil, errors.New("не задан репозиторий owner/repo (нет GITHUB_REPOSITORY): укажите --repo")
		}
		token := getenv("GH_TOKEN")
		if token == "" {
			token = getenv("GITHUB_TOKEN")
		}
		if token == "" {
			return nil, errors.New("нет токена GitHub: задайте GH_TOKEN или GITHUB_TOKEN")
		}
		return &GitHub{API: strings.TrimRight(api, "/"), Repo: repo, Token: token, Client: client}, nil
	case "gitlab":
		return nil, errors.New("операции хостинга для GitLab будут в go-platform-ci v0.4")
	case "", "local":
		return nil, errors.New("хостинг не определён (запуск вне CI): укажите --forge github|gitlab")
	default:
		return nil, fmt.Errorf("неизвестный хостинг %q: ожидается github или gitlab", kind)
	}
}

// githubAPIFromServer: github.com → api.github.com, GitHub Enterprise Server — <сервер>/api/v3.
func githubAPIFromServer(server string) string {
	s := strings.TrimRight(server, "/")
	if s == "" || s == "https://github.com" {
		return "https://api.github.com"
	}
	return s + "/api/v3"
}
