package forge

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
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

// CreateRelease создаёт тег и релиз на коммите sha. Без вложений — один POST, как в v0.4.
// С вложениями выпуск публикуется атомарно, без окна «тег есть, вложений нет»:
//  1. черновики с тем же tag_name, оставшиеся от прерванного запуска, удаляются (тега у черновика нет);
//  2. создаётся черновик (draft: true) на коммите sha — тег ещё не создаётся;
//  3. каждое вложение загружается на upload_url черновика (для GitHub Enterprise адрес загрузки тоже берётся
//     из ответа, а не из настроек), тем же токеном;
//  4. PATCH draft: false публикует выпуск: в этот момент создаются тег и защита неизменяемости.
//
// Если шаги 3–4 не удались, черновик удаляется (без гарантии успеха) и возвращается ошибка. Повтор безопасен: шаг 1.
func (g *GitHub) CreateRelease(ctx context.Context, tag, sha, notes string, assets []Asset) (string, error) {
	body := map[string]any{"tag_name": tag, "target_commitish": sha, "name": tag, "body": notes}
	var resp struct {
		ID        int64  `json:"id"`
		HTMLURL   string `json:"html_url"`
		UploadURL string `json:"upload_url"`
	}
	if len(assets) == 0 {
		if err := g.do(ctx, http.MethodPost, "/repos/"+g.Repo+"/releases", body, &resp); err != nil {
			return "", err
		}
		return resp.HTMLURL, nil
	}
	if err := g.deleteDrafts(ctx, tag); err != nil {
		return "", err
	}
	body["draft"] = true
	if err := g.do(ctx, http.MethodPost, "/repos/"+g.Repo+"/releases", body, &resp); err != nil {
		return "", fmt.Errorf("черновик выпуска %s: %w", tag, err)
	}
	u, err := g.publishDraft(ctx, resp.ID, resp.UploadURL, assets)
	if err != nil {
		// Удаление не зависит от отмены ctx: черновик не должен остаться и после прерванного запуска.
		path := fmt.Sprintf("/repos/%s/releases/%d", g.Repo, resp.ID)
		if derr := g.do(context.WithoutCancel(ctx), http.MethodDelete, path, nil, nil); derr != nil {
			return "", fmt.Errorf("%w; черновик выпуска %d не удалён, удалите вручную: %w", err, resp.ID, derr)
		}
		return "", err
	}
	return u, nil
}

// deleteDrafts удаляет черновики с тегом tag. Черновики в списке видны только с правом push; черновик
// прерванного запуска — среди последних выпусков, поэтому достаточно первой страницы.
func (g *GitHub) deleteDrafts(ctx context.Context, tag string) error {
	var list []struct {
		ID      int64  `json:"id"`
		TagName string `json:"tag_name"`
		Draft   bool   `json:"draft"`
	}
	if err := g.do(ctx, http.MethodGet, "/repos/"+g.Repo+"/releases?per_page=100", nil, &list); err != nil {
		return fmt.Errorf("поиск старого черновика %s: %w", tag, err)
	}
	for _, r := range list {
		if !r.Draft || r.TagName != tag {
			continue
		}
		path := fmt.Sprintf("/repos/%s/releases/%d", g.Repo, r.ID)
		if err := g.do(ctx, http.MethodDelete, path, nil, nil); err != nil {
			return fmt.Errorf("удаление старого черновика %s: %w", tag, err)
		}
	}
	return nil
}

// publishDraft загружает вложения в черновик id и публикует его; возвращает адрес выпуска.
func (g *GitHub) publishDraft(ctx context.Context, id int64, uploadURL string, assets []Asset) (string, error) {
	// upload_url — шаблон RFC 6570: https://uploads.github.com/repos/o/r/releases/1/assets{?name,label}.
	base, _, _ := strings.Cut(uploadURL, "{")
	if base == "" {
		return "", fmt.Errorf("в ответе на создание черновика %d нет upload_url", id)
	}
	for _, a := range assets {
		if err := g.upload(ctx, base, a); err != nil {
			return "", fmt.Errorf("вложение %s: %w", a.Name, err)
		}
	}
	var resp struct {
		HTMLURL string `json:"html_url"`
	}
	path := fmt.Sprintf("/repos/%s/releases/%d", g.Repo, id)
	if err := g.do(ctx, http.MethodPatch, path, map[string]any{"draft": false}, &resp); err != nil {
		return "", fmt.Errorf("публикация черновика: %w", err)
	}
	return resp.HTMLURL, nil
}

// upload загружает файл a.Path вложением a.Name. Ответ 422 — вложение с таким именем уже есть, это ошибка.
func (g *GitHub) upload(ctx context.Context, base string, a Asset) error {
	u, err := url.Parse(base)
	if err != nil {
		return fmt.Errorf("upload_url %q: %w", base, err)
	}
	u.RawQuery = url.Values{"name": {a.Name}}.Encode()
	f, err := os.Open(a.Path)
	if err != nil {
		return fmt.Errorf("файл вложения: %w", err)
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		return fmt.Errorf("файл вложения: %w", err)
	}
	client := *g.Client
	client.Timeout = UploadTimeout
	return g.send(ctx, &client, http.MethodPost, u.String(), u.Path+"?"+u.RawQuery, "application/octet-stream", f, st.Size(), nil)
}

// do выполняет запрос к API и разбирает JSON-ответ.
func (g *GitHub) do(ctx context.Context, method, path string, in, out any) error {
	var rd io.Reader
	var size int64
	contentType := ""
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("тело запроса %s %s: %w", method, path, err)
		}
		rd, size, contentType = bytes.NewReader(b), int64(len(b)), "application/json"
	}
	return g.send(ctx, g.Client, method, g.API+path, path, contentType, rd, size, out)
}

// send выполняет запрос на адрес target и разбирает JSON-ответ в out. Текст ошибки содержит метод, label
// (путь без адреса сервера), код и сообщение API, но не заголовки запроса и не токен.
func (g *GitHub) send(ctx context.Context, client *http.Client, method, target, label, contentType string, body io.Reader, size int64, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return fmt.Errorf("%s %s: %s", method, label, g.scrub(err.Error()))
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("Authorization", "Bearer "+g.Token)
	if body != nil {
		req.Header.Set("Content-Type", contentType)
		req.ContentLength = size
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("%s %s: %s", method, label, g.scrub(err.Error()))
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("%s %s: чтение ответа: %w", method, label, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var apiErr struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(b, &apiErr)
		msg := apiErr.Message
		if msg == "" {
			msg = strings.TrimSpace(string(b))
		}
		return fmt.Errorf("%s %s: HTTP %d: %s", method, label, resp.StatusCode, scrubTruncate(msg, g.Token))
	}
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			return fmt.Errorf("%s %s: ответ не JSON: %w", method, label, err)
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
