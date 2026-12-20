package forge

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/a1exv1/go-platform-ci/internal/cienv"
)

// GitLab — операции хостинга через REST API GitLab v4.
type GitLab struct {
	// API — адрес API без завершающего /, например https://gitlab.com/api/v4.
	API string
	// Project — путь проекта (группа/проект); в адреса попадает в закодированном виде (%2F).
	Project string
	// Token — токен; не попадает в тексты ошибок. Пусто — запросы без авторизации.
	Token string
	// TokenHeader — заголовок токена: JOB-TOKEN (CI_JOB_TOKEN) или PRIVATE-TOKEN (личный токен).
	TokenHeader string
	Client      *http.Client
}

// CIStatus — итог всех пайплайнов на коммите sha в ветке ref, как у GitHub: хотя бы один неуспешен —
// StateFailure, иначе хотя бы один не завершён — StatePending, иначе StateSuccess; workflow не используется.
// Повтор задач (Retry) остаётся в том же пайплайне; новый пайплайн после упавшего итог не исправит.
func (g *GitLab) CIStatus(ctx context.Context, sha, ref, _ string) (Status, error) {
	q := url.Values{"sha": {sha}, "ref": {ref}, "per_page": {"100"}, "order_by": {"id"}, "sort": {"desc"}}
	var resp []struct {
		Status string `json:"status"`
		WebURL string `json:"web_url"`
	}
	if err := g.do(ctx, http.MethodGet, g.projectPath()+"/pipelines?"+q.Encode(), nil, &resp); err != nil {
		return Status{}, err
	}
	states := make([]Status, 0, len(resp))
	for _, p := range resp {
		switch p.Status {
		case "success":
			states = append(states, Status{State: StateSuccess, URL: p.WebURL})
		case "failed", "canceled", "skipped":
			states = append(states, Status{State: StateFailure, URL: p.WebURL})
		case "created", "waiting_for_resource", "preparing", "waiting_for_callback",
			"pending", "running", "scheduled", "manual", "canceling":
			states = append(states, Status{State: StatePending, URL: p.WebURL})
		default:
			return Status{}, fmt.Errorf("неизвестный статус пайплайна GitLab %q", p.Status)
		}
	}
	return combine(states), nil
}

// CreateRelease создаёт тег и релиз на коммите sha. Вложения не поддерживаются: с непустым assets —
// ErrAssetsUnsupported без запросов к API.
func (g *GitLab) CreateRelease(ctx context.Context, tag, sha, notes string, assets []Asset) (string, error) {
	if len(assets) > 0 {
		return "", ErrAssetsUnsupported
	}
	body := map[string]any{"tag_name": tag, "ref": sha, "name": tag, "description": notes}
	var resp struct {
		Links struct {
			Self string `json:"self"`
		} `json:"_links"`
	}
	if err := g.do(ctx, http.MethodPost, g.projectPath()+"/releases", body, &resp); err != nil {
		return "", err
	}
	return resp.Links.Self, nil
}

// projectPath — /projects/<путь проекта с %2F>.
func (g *GitLab) projectPath() string {
	return "/projects/" + url.PathEscape(g.Project)
}

// do выполняет запрос и разбирает JSON-ответ. Текст ошибки содержит метод, путь, код и сообщение API,
// но не заголовки запроса и не токен. Закодированный %2F в пути сохраняется: url.Parse кладёт его в RawPath.
func (g *GitLab) do(ctx context.Context, method, path string, in, out any) error {
	var rd io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("тело запроса %s %s: %w", method, path, err)
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, g.API+path, rd)
	if err != nil {
		return fmt.Errorf("%s %s: %s", method, path, g.scrub(err.Error()))
	}
	req.Header.Set("Accept", "application/json")
	if g.Token != "" && g.TokenHeader != "" {
		req.Header.Set(g.TokenHeader, g.Token)
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := g.Client.Do(req)
	if err != nil {
		return fmt.Errorf("%s %s: %s", method, path, g.scrub(err.Error()))
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("%s %s: чтение ответа: %w", method, path, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		// GitLab отвечает {"message": "..."} или {"error": "..."}; message бывает и не строкой.
		var apiErr struct {
			Message any    `json:"message"`
			Error   string `json:"error"`
		}
		_ = json.Unmarshal(b, &apiErr)
		msg := apiErr.Error
		switch m := apiErr.Message.(type) {
		case string:
			msg = m
		case nil:
		default:
			if mb, err := json.Marshal(m); err == nil {
				msg = string(mb)
			}
		}
		if msg == "" {
			msg = strings.TrimSpace(string(b))
		}
		msg = scrubTruncate(msg, g.Token)
		return fmt.Errorf("%s %s: HTTP %d: %s", method, path, resp.StatusCode, msg)
	}
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			return fmt.Errorf("%s %s: ответ не JSON: %w", method, path, err)
		}
	}
	return nil
}

// scrub убирает токен из текста на случай, если сервер или транспорт его повторили.
func (g *GitLab) scrub(s string) string {
	if g.Token == "" {
		return s
	}
	return strings.ReplaceAll(s, g.Token, "***")
}

// Visibility — видимость репозитория по ответу API (см. Forge.Visibility).
func (g *GitLab) Visibility(ctx context.Context) (string, error) {
	var resp struct {
		Visibility string `json:"visibility"`
		Private    *bool  `json:"private"`
	}
	if err := g.do(ctx, http.MethodGet, g.projectPath(), nil, &resp); err != nil {
		return "", err
	}
	v := cienv.NormVisibility(resp.Visibility, resp.Private)
	if v == "" {
		return "", fmt.Errorf("неизвестная видимость репозитория %q", resp.Visibility)
	}
	return v, nil
}
