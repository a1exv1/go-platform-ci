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
)

// GitHub — операции хостинга через REST API GitHub.
type GitHub struct {
	// API — адрес API без завершающего /, например https://api.github.com.
	API string
	// Repo — owner/repo.
	Repo string
	// Token — токен (Authorization: Bearer). Не попадает в тексты ошибок.
	Token  string
	Client *http.Client
}

// CIStatus — последний запуск workflow по push на коммите sha в ветке ref.
func (g *GitHub) CIStatus(ctx context.Context, sha, ref, workflow string) (Status, error) {
	q := url.Values{"head_sha": {sha}, "branch": {ref}, "event": {"push"}, "per_page": {"1"}}
	path := "/repos/" + g.Repo + "/actions/workflows/" + url.PathEscape(workflow) + "/runs?" + q.Encode()
	var resp struct {
		TotalCount int `json:"total_count"`
		Runs       []struct {
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
			HTMLURL    string `json:"html_url"`
		} `json:"workflow_runs"`
	}
	if err := g.do(ctx, http.MethodGet, path, nil, &resp); err != nil {
		return Status{}, err
	}
	if len(resp.Runs) == 0 {
		return Status{State: StateNone}, nil
	}
	r := resp.Runs[0] // новые запуски — первыми
	switch {
	case r.Status != "completed":
		return Status{State: StatePending, URL: r.HTMLURL}, nil
	case r.Conclusion == "success":
		return Status{State: StateSuccess, URL: r.HTMLURL}, nil
	default:
		return Status{State: StateFailure, URL: r.HTMLURL}, nil
	}
}

// CreateRelease создаёт тег и релиз на коммите sha.
func (g *GitHub) CreateRelease(ctx context.Context, tag, sha, notes string) (string, error) {
	body := map[string]any{"tag_name": tag, "target_commitish": sha, "name": tag, "body": notes}
	var resp struct {
		HTMLURL string `json:"html_url"`
	}
	if err := g.do(ctx, http.MethodPost, "/repos/"+g.Repo+"/releases", body, &resp); err != nil {
		return "", err
	}
	return resp.HTMLURL, nil
}

// do выполняет запрос и разбирает JSON-ответ. Текст ошибки содержит метод, путь, код и сообщение API,
// но не заголовки запроса и не токен.
func (g *GitHub) do(ctx context.Context, method, path string, in, out any) error {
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
		return fmt.Errorf("%s %s: %w", method, path, err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("Authorization", "Bearer "+g.Token)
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
		var apiErr struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(b, &apiErr)
		msg := apiErr.Message
		if msg == "" {
			msg = strings.TrimSpace(string(b))
			if len(msg) > 200 {
				msg = msg[:200] + "…"
			}
		}
		return fmt.Errorf("%s %s: HTTP %d: %s", method, path, resp.StatusCode, g.scrub(msg))
	}
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			return fmt.Errorf("%s %s: ответ не JSON: %w", method, path, err)
		}
	}
	return nil
}

// scrub убирает токен из текста на случай, если сервер или транспорт его повторили.
func (g *GitHub) scrub(s string) string {
	if g.Token == "" {
		return s
	}
	return strings.ReplaceAll(s, g.Token, "***")
}
