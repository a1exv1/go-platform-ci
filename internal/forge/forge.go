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

// Status — итог запусков CI на коммите (forge.CIStatus сводит их в один).
type Status struct {
	// State — success, failure, pending (запуск не завершён) или none (запусков нет).
	State string
	// URL — адрес запуска; пусто при none.
	URL string
}

// Forge — операции хостинга.
type Forge interface {
	// CIStatus — итог всех запусков CI по push на коммите sha в ветке ref (см. combine).
	// GitHub: GET /repos/{repo}/actions/workflows/{workflow}/runs?head_sha&branch&event=push&per_page=1.
	// GitLab: GET /projects/:id/pipelines?sha&ref&per_page=1&order_by=id&sort=desc, workflow не используется.
	CIStatus(ctx context.Context, sha, ref, workflow string) (Status, error)
	// CreateRelease создаёт тег tag на коммите sha и релиз с заголовком tag, текстом notes и вложениями assets;
	// возвращает адрес релиза. Пустой assets:
	// GitHub — POST /repos/{repo}/releases {tag_name, target_commitish, name, body};
	// GitLab — POST /projects/:id/releases {tag_name, ref, name, description}.
	// С вложениями GitHub публикует выпуск атомарно (черновик → загрузка → публикация, см. GitHub.CreateRelease),
	// GitLab возвращает ErrAssetsUnsupported без запросов к API.
	CreateRelease(ctx context.Context, tag, sha, notes string, assets []Asset) (url string, err error)
	// Visibility — видимость репозитория: cienv.VisibilityPublic, VisibilityPrivate или VisibilityInternal.
	// GitHub: GET /repos/{repo} (метаданные доступны GITHUB_TOKEN с любыми правами);
	// GitLab: GET /projects/:id. Неизвестное значение — ошибка.
	Visibility(ctx context.Context) (string, error)
}

// Asset — вложение выпуска.
type Asset struct {
	// Name — имя в выпуске.
	Name string
	// Path — путь к файлу.
	Path string
	// SHA256 — проверенная сумма файла (hex); с ней сверяются байты, фактически отправленные на сервер.
	SHA256 string
}

// ErrAssetsUnsupported — вложения выпуска на GitLab не реализованы (решение 20 спецификации v0.5).
var ErrAssetsUnsupported = errors.New("вложения на GitLab не поддерживаются")

// Timeout — таймаут одного запроса к API.
const Timeout = 30 * time.Second

// UploadTimeout — таймаут загрузки одного вложения: файл больше тела обычного запроса.
const UploadTimeout = 10 * time.Minute

// Options — выбор реализации вне CI и перекрытие адреса API.
type Options struct {
	// Kind — github или gitlab; пусто — по окружению CI.
	Kind string
	// APIURL — адрес API; пусто — из окружения CI (GITHUB_API_URL, CI_API_V4_URL) или из адреса сервера.
	APIURL string
	// Repo — owner/repo (GitHub) или путь проекта (GitLab); пусто — из окружения CI.
	Repo string
	// AllowAnonymous — разрешить работу без токена (чтение CI-статуса публичного проекта).
	// Без него отсутствие токена — ошибка.
	AllowAnonymous bool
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
		api := o.APIURL
		if api == "" {
			api = getenv("CI_API_V4_URL")
		}
		if api == "" {
			api = gitlabAPIFromServer(e.ServerURL)
		}
		if repo == "" {
			return nil, errors.New("не задан путь проекта (нет CI_PROJECT_PATH): укажите --repo")
		}
		g := &GitLab{API: strings.TrimRight(api, "/"), Project: repo, Client: client}
		switch {
		case getenv("GITLAB_TOKEN") != "":
			g.Token, g.TokenHeader = getenv("GITLAB_TOKEN"), "PRIVATE-TOKEN"
		case getenv("CI_JOB_TOKEN") != "":
			g.Token, g.TokenHeader = getenv("CI_JOB_TOKEN"), "JOB-TOKEN"
		case !o.AllowAnonymous:
			return nil, errors.New("нет токена GitLab: задайте GITLAB_TOKEN или CI_JOB_TOKEN")
		}
		return g, nil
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

// gitlabAPIFromServer: пусто → gitlab.com, иначе <сервер>/api/v4.
func gitlabAPIFromServer(server string) string {
	s := strings.TrimRight(server, "/")
	if s == "" {
		return "https://gitlab.com/api/v4"
	}
	return s + "/api/v4"
}

// scrubTruncate убирает token из текста ошибки API и обрезает его до 200 рун.
// Сначала scrub, потом обрезка: иначе токен на границе утечёт частью; обрезка по рунам не режет UTF-8.
func scrubTruncate(msg, token string) string {
	if token != "" {
		msg = strings.ReplaceAll(msg, token, "***")
	}
	if r := []rune(msg); len(r) > 200 {
		msg = string(r[:200]) + "…"
	}
	return msg
}

// combine сводит статусы запусков на одном коммите (новые — первыми): первый неуспешный — StateFailure,
// иначе первый незавершённый — StatePending, иначе первый (самый новый) — StateSuccess; пусто — StateNone.
func combine(states []Status) Status {
	for _, want := range []string{StateFailure, StatePending, StateSuccess} {
		for _, s := range states {
			if s.State == want {
				return s
			}
		}
	}
	return Status{State: StateNone}
}
