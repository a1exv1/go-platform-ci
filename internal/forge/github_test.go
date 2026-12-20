package forge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/a1exv1/go-platform-ci/internal/cienv"
)

const token = "ghs_secret_token_value"

func server(t *testing.T, h http.HandlerFunc) *GitHub {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return &GitHub{API: s.URL, Repo: "o/r", Token: token, Client: &http.Client{Timeout: 2 * time.Second}}
}

func TestCIStatus(t *testing.T) {
	cases := []struct {
		name, body, want string
	}{
		{"запусков нет", `{"total_count":0,"workflow_runs":[]}`, StateNone},
		{"идёт", `{"total_count":1,"workflow_runs":[{"status":"in_progress","conclusion":null,"html_url":"u"}]}`, StatePending},
		{"в очереди", `{"total_count":1,"workflow_runs":[{"status":"queued","html_url":"u"}]}`, StatePending},
		{"успех", `{"total_count":1,"workflow_runs":[{"status":"completed","conclusion":"success","html_url":"u"}]}`, StateSuccess},
		{"провал", `{"total_count":1,"workflow_runs":[{"status":"completed","conclusion":"failure","html_url":"u"}]}`, StateFailure},
		{"отменён", `{"total_count":1,"workflow_runs":[{"status":"completed","conclusion":"cancelled","html_url":"u"}]}`, StateFailure},
		// Несколько прогонов на одном sha (после слияния бывает два): итог — по всем.
		{"два: успех и идёт", `{"total_count":2,"workflow_runs":[{"status":"in_progress","html_url":"u"},{"status":"completed","conclusion":"success","html_url":"v"}]}`, StatePending},
		{"два: идёт и провал — отказ сразу", `{"total_count":2,"workflow_runs":[{"status":"in_progress","html_url":"u"},{"status":"completed","conclusion":"failure","html_url":"v"}]}`, StateFailure},
		{"два: оба успешны", `{"total_count":2,"workflow_runs":[{"status":"completed","conclusion":"success","html_url":"u"},{"status":"completed","conclusion":"success","html_url":"v"}]}`, StateSuccess},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g := server(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/repos/o/r/actions/workflows/ci.yml/runs" {
					t.Errorf("путь %s", r.URL.Path)
				}
				q := r.URL.Query()
				if q.Get("head_sha") != "abc" || q.Get("branch") != "main" || q.Get("event") != "push" || q.Get("per_page") != "100" {
					t.Errorf("query %s", r.URL.RawQuery)
				}
				if r.Header.Get("Authorization") != "Bearer "+token || r.Header.Get("X-GitHub-Api-Version") == "" {
					t.Errorf("заголовки %v", r.Header)
				}
				_, _ = io.WriteString(w, c.body)
			})
			st, err := g.CIStatus(context.Background(), "abc", "main", "ci.yml")
			if err != nil || st.State != c.want {
				t.Fatalf("%+v %v, want %s", st, err, c.want)
			}
			// Адрес — прогона, определившего итог (для двух прогонов «провал» — второй).
			if strings.Contains(c.name, "провал —") && st.URL != "v" {
				t.Fatalf("URL %q, ожидался адрес упавшего прогона", st.URL)
			}
		})
	}
}

// TestCreateReleaseNoAssets — без вложений запросы как в v0.4: один POST без draft.
func TestCreateReleaseNoAssets(t *testing.T) {
	requests := 0
	g := server(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Method != http.MethodPost || r.URL.Path != "/repos/o/r/releases" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if len(body) != 4 || body["tag_name"] != "v1.2.3" || body["target_commitish"] != "abc" || body["name"] != "v1.2.3" || body["body"] != "notes" {
			t.Errorf("тело %v", body)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"html_url":"https://github.com/o/r/releases/tag/v1.2.3"}`)
	})
	u, err := g.CreateRelease(context.Background(), "v1.2.3", "abc", "notes", nil)
	if err != nil || u != "https://github.com/o/r/releases/tag/v1.2.3" {
		t.Fatalf("%q %v", u, err)
	}
	if requests != 1 {
		t.Fatalf("запросов %d, want 1", requests)
	}
}

// fakeReleases — сервер выпусков GitHub в памяти: журнал запросов, список выпусков для GET и сбои по запросу.
type fakeReleases struct {
	t      *testing.T
	list   string // ответ GET /releases
	failOn string // «METHOD путь», на который сервер ответит 500 с токеном в тексте
	// patch — поведение PATCH: "" — публикует; "500-after-publish" — публикует и отвечает 500;
	// "timeout-after-publish" — публикует и не отвечает до отмены запроса.
	patch     string
	published bool
	log       []string
	uploaded  map[string]string // имя вложения → тело
	// mu — обработчики идут в разных горутинах сервера: запрос с таймаутом ещё ждёт,
	// когда клиент уже шлёт следующий.
	mu sync.Mutex
}

func (f *fakeReleases) handler(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t := f.t
	entry := r.Method + " " + r.URL.Path
	if r.URL.RawQuery != "" {
		entry += "?" + r.URL.RawQuery
	}
	f.log = append(f.log, entry)
	if r.Header.Get("Authorization") != "Bearer "+token {
		t.Errorf("%s: нет токена", entry)
	}
	if f.failOn != "" && strings.HasPrefix(entry, f.failOn) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"message":"boom `+r.Header.Get("Authorization")+`"}`)
		return
	}
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/repos/o/r/releases":
		_, _ = io.WriteString(w, f.list)
	case r.Method == http.MethodGet && r.URL.Path == "/repos/o/r/releases/7":
		_, _ = fmt.Fprintf(w, `{"id":7,"draft":%v}`, !f.published)
	case r.Method == http.MethodDelete:
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodPost && r.URL.Path == "/repos/o/r/releases":
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["tag_name"] != "v1.2.3" || body["target_commitish"] != "abc" || body["name"] != "v1.2.3" ||
			body["body"] != "notes" || body["draft"] != true {
			t.Errorf("тело черновика %v", body)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"id":7,"html_url":"https://github.com/o/r/releases/tag/untagged-1",`+
			`"upload_url":"http://`+r.Host+`/upload/repos/o/r/releases/7/assets{?name,label}"}`)
	case r.Method == http.MethodPost && r.URL.Path == "/upload/repos/o/r/releases/7/assets":
		if ct := r.Header.Get("Content-Type"); ct != "application/octet-stream" {
			t.Errorf("Content-Type %q", ct)
		}
		b, _ := io.ReadAll(r.Body)
		if len(r.TransferEncoding) > 0 {
			t.Errorf("загрузка %s: chunked, нужен Content-Length", r.URL.Query().Get("name"))
		}
		if r.ContentLength != int64(len(b)) {
			t.Errorf("Content-Length %d, тело %d", r.ContentLength, len(b))
		}
		f.uploaded[r.URL.Query().Get("name")] = string(b)
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"id":1}`)
	case r.Method == http.MethodPatch && r.URL.Path == "/repos/o/r/releases/7":
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if len(body) != 1 || body["draft"] != false {
			t.Errorf("тело публикации %v", body)
		}
		f.published = true
		switch f.patch {
		case "500-after-publish":
			w.WriteHeader(http.StatusInternalServerError)
			return
		case "timeout-after-publish":
			f.mu.Unlock()
			defer f.mu.Lock()
			select {
			case <-r.Context().Done():
			case <-time.After(3 * time.Second):
			}
			return
		}
		_, _ = io.WriteString(w, `{"html_url":"https://github.com/o/r/releases/tag/v1.2.3"}`)
	default:
		t.Errorf("неожиданный запрос %s", entry)
		w.WriteHeader(http.StatusNotFound)
	}
}

func assetFiles(t *testing.T) []Asset {
	t.Helper()
	d := t.TempDir()
	var assets []Asset
	for name, body := range map[string]string{"a_linux": "AAA", "checksums.txt": "sums", "empty": ""} {
		p := filepath.Join(d, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256([]byte(body))
		assets = append(assets, Asset{Name: name, Path: p, SHA256: hex.EncodeToString(sum[:])})
	}
	slices.SortFunc(assets, func(a, b Asset) int { return strings.Compare(a.Name, b.Name) })
	return assets
}

func TestCreateReleaseWithAssets(t *testing.T) {
	f := &fakeReleases{t: t, list: `[{"id":3,"tag_name":"v1.2.2","draft":false}]`, uploaded: map[string]string{}}
	g := server(t, f.handler)
	u, err := g.CreateRelease(context.Background(), "v1.2.3", "abc", "notes", assetFiles(t))
	if err != nil || u != "https://github.com/o/r/releases/tag/v1.2.3" {
		t.Fatalf("%q %v", u, err)
	}
	want := []string{
		"GET /repos/o/r/releases?per_page=100",
		"POST /repos/o/r/releases",
		"POST /upload/repos/o/r/releases/7/assets?name=a_linux",
		"POST /upload/repos/o/r/releases/7/assets?name=checksums.txt",
		"POST /upload/repos/o/r/releases/7/assets?name=empty",
		"PATCH /repos/o/r/releases/7",
	}
	if !slices.Equal(f.log, want) {
		t.Fatalf("запросы:\n%s\nwant:\n%s", strings.Join(f.log, "\n"), strings.Join(want, "\n"))
	}
	if f.uploaded["a_linux"] != "AAA" || f.uploaded["checksums.txt"] != "sums" || f.uploaded["empty"] != "" {
		t.Fatalf("загружено %v", f.uploaded)
	}
}

func TestCreateReleaseRemovesStaleDraft(t *testing.T) {
	f := &fakeReleases{
		t: t, uploaded: map[string]string{},
		list: `[{"id":5,"tag_name":"v1.2.3","draft":true},{"id":4,"tag_name":"v1.2.2","draft":true},{"id":3,"tag_name":"v1.2.3","draft":false}]`,
	}
	g := server(t, f.handler)
	if _, err := g.CreateRelease(context.Background(), "v1.2.3", "abc", "notes", assetFiles(t)); err != nil {
		t.Fatal(err)
	}
	// Удаляется только черновик с тем же тегом; опубликованный выпуск и чужой черновик не трогаются.
	if len(f.log) < 3 || f.log[1] != "DELETE /repos/o/r/releases/5" || f.log[2] != "POST /repos/o/r/releases" {
		t.Fatalf("запросы %q", f.log)
	}
	for _, e := range f.log {
		if e == "DELETE /repos/o/r/releases/3" || e == "DELETE /repos/o/r/releases/4" {
			t.Fatalf("удалён чужой выпуск: %q", f.log)
		}
	}
}

func TestCreateReleaseUploadFailDeletesDraft(t *testing.T) {
	for _, failOn := range []string{"POST /upload/", "PATCH /repos/o/r/releases/7"} {
		t.Run(failOn, func(t *testing.T) {
			f := &fakeReleases{t: t, list: `[]`, failOn: failOn, uploaded: map[string]string{}}
			g := server(t, f.handler)
			_, err := g.CreateRelease(context.Background(), "v1.2.3", "abc", "notes", assetFiles(t))
			if err == nil || !strings.Contains(err.Error(), "HTTP 500") {
				t.Fatalf("ошибка %v", err)
			}
			if strings.Contains(err.Error(), token) {
				t.Fatalf("токен в ошибке: %v", err)
			}
			if last := f.log[len(f.log)-1]; last != "DELETE /repos/o/r/releases/7" {
				t.Fatalf("черновик не удалён: %q", f.log)
			}
			// После сбоя PATCH черновик удаляется только после перечитывания состояния (draft: true).
			if strings.HasPrefix(failOn, "PATCH") && f.log[len(f.log)-2] != "GET /repos/o/r/releases/7" {
				t.Fatalf("удаление без проверки состояния: %q", f.log)
			}
			for _, e := range f.log {
				if strings.HasPrefix(e, "PATCH") && failOn != "PATCH /repos/o/r/releases/7" {
					t.Fatalf("публикация после сбоя загрузки: %q", f.log)
				}
			}
		})
	}
}

func TestCreateReleaseDraftDeleteFails(t *testing.T) {
	f := &fakeReleases{t: t, list: `[]`, failOn: "POST /upload/", uploaded: map[string]string{}}
	g := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			f.log = append(f.log, "DELETE "+r.URL.Path)
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `{"message":"no `+r.Header.Get("Authorization")+`"}`)
			return
		}
		f.handler(w, r)
	})
	_, err := g.CreateRelease(context.Background(), "v1.2.3", "abc", "notes", assetFiles(t))
	if err == nil || !strings.Contains(err.Error(), "HTTP 500") || !strings.Contains(err.Error(), "черновик") ||
		!strings.Contains(err.Error(), "HTTP 403") || strings.Contains(err.Error(), token) {
		t.Fatalf("ошибка %v", err)
	}
}

func TestCreateReleaseMissingAssetFile(t *testing.T) {
	f := &fakeReleases{t: t, list: `[]`, uploaded: map[string]string{}}
	g := server(t, f.handler)
	_, err := g.CreateRelease(context.Background(), "v1.2.3", "abc", "notes",
		[]Asset{{Name: "x", Path: filepath.Join(t.TempDir(), "nope"), SHA256: strings.Repeat("0", 64)}})
	if err == nil || f.log[len(f.log)-1] != "DELETE /repos/o/r/releases/7" {
		t.Fatalf("ошибка %v, запросы %q", err, f.log)
	}
}

func TestErrorsHideToken(t *testing.T) {
	for _, code := range []int{401, 404, 422, 500} {
		g := server(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(code)
			// Сервер повторяет заголовок авторизации в ответе — токен всё равно не должен попасть в ошибку.
			_, _ = io.WriteString(w, `{"message":"bad credentials: `+r.Header.Get("Authorization")+`"}`)
		})
		_, err := g.CreateRelease(context.Background(), "v1.0.0", "abc", "n", nil)
		if err == nil {
			t.Fatalf("HTTP %d: ошибки нет", code)
		}
		if strings.Contains(err.Error(), token) || strings.Contains(err.Error(), "Bearer ghs") {
			t.Fatalf("токен в ошибке: %v", err)
		}
		if !strings.Contains(err.Error(), "HTTP ") {
			t.Fatalf("нет кода в ошибке: %v", err)
		}
	}
}

func TestErrorTruncationScrubsToken(t *testing.T) {
	// Токен пересекает границу в 200 символов; перед ним кириллица (2 байта на руну).
	body := strings.Repeat("ж", 195) + token + strings.Repeat("я", 50)
	g := server(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(500)
		_, _ = io.WriteString(w, body)
	})
	_, err := g.CIStatus(context.Background(), "abc", "main", "ci.yml")
	if err == nil {
		t.Fatal("ошибки нет")
	}
	msg := err.Error()
	if !utf8.ValidString(msg) {
		t.Fatalf("невалидный UTF-8: %q", msg)
	}
	for i := 0; i+8 <= len(token); i++ {
		if strings.Contains(msg, token[i:i+8]) {
			t.Fatalf("фрагмент токена %q в ошибке: %s", token[i:i+8], msg)
		}
	}
}

func TestTimeout(t *testing.T) {
	g := server(t, func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(3 * time.Second):
		case <-r.Context().Done():
		}
	})
	g.Client.Timeout = 100 * time.Millisecond
	if _, err := g.CIStatus(context.Background(), "a", "main", "ci.yml"); err == nil || strings.Contains(err.Error(), token) {
		t.Fatalf("таймаут: %v", err)
	}
}

func TestNew(t *testing.T) {
	env := map[string]string{"GITHUB_TOKEN": "t", "GITHUB_API_URL": "https://api.example.com/"}
	get := func(k string) string { return env[k] }
	f, err := New(cienv.Env{Host: "github", Repository: "o/r"}, get, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if g := f.(*GitHub); g.API != "https://api.example.com" || g.Repo != "o/r" || g.Token != "t" {
		t.Fatalf("%+v", g)
	}
	env["GITHUB_API_URL"] = ""
	f, _ = New(cienv.Env{Host: "github", Repository: "o/r", ServerURL: "https://ghe.example.com"}, get, Options{})
	if g := f.(*GitHub); g.API != "https://ghe.example.com/api/v3" {
		t.Fatalf("GHES: %s", g.API)
	}
	f, _ = New(cienv.Env{Host: "local"}, get, Options{Kind: "github", Repo: "x/y"})
	if g := f.(*GitHub); g.API != "https://api.github.com" || g.Repo != "x/y" {
		t.Fatalf("локально: %+v", g)
	}
	env["GH_TOKEN"] = "gh"
	f, _ = New(cienv.Env{Host: "github", Repository: "o/r"}, get, Options{})
	if f.(*GitHub).Token != "gh" {
		t.Fatal("GH_TOKEN должен быть первым")
	}
	for name, c := range map[string]struct {
		e cienv.Env
		o Options
		g func(string) string
	}{
		"вне CI":          {cienv.Env{Host: "local"}, Options{}, get},
		"неизвестный":     {cienv.Env{Host: "local"}, Options{Kind: "gitea"}, get},
		"без токена":      {cienv.Env{Host: "github", Repository: "o/r"}, Options{}, func(string) string { return "" }},
		"без репозитория": {cienv.Env{Host: "github"}, Options{}, get},
	} {
		if _, err := New(c.e, c.g, c.o); err == nil {
			t.Errorf("%s: ошибки нет", name)
		}
	}
}

// TestCreateReleasePatchFailAfterPublish — сбой PATCH после того, как сервер уже опубликовал выпуск:
// выпуск не удаляется, ошибка просит проверить вручную.
func TestCreateReleasePatchFailAfterPublish(t *testing.T) {
	for _, mode := range []string{"500-after-publish", "timeout-after-publish"} {
		t.Run(mode, func(t *testing.T) {
			f := &fakeReleases{t: t, list: `[]`, patch: mode, uploaded: map[string]string{}}
			g := server(t, f.handler)
			g.Client.Timeout = 300 * time.Millisecond
			_, err := g.CreateRelease(context.Background(), "v1.2.3", "abc", "notes", assetFiles(t))
			if err == nil || !strings.Contains(err.Error(), "выпуск v1.2.3 мог быть опубликован, проверьте вручную") {
				t.Fatalf("ошибка %v", err)
			}
			for _, e := range f.log {
				if strings.HasPrefix(e, "DELETE") {
					t.Fatalf("опубликованный выпуск удалён: %q", f.log)
				}
			}
			if last := f.log[len(f.log)-1]; last != "GET /repos/o/r/releases/7" {
				t.Fatalf("состояние не перечитано: %q", f.log)
			}
		})
	}
}

// TestCreateReleasePatchFailStateUnknown — состояние после сбоя PATCH не прочитано: без удаления.
func TestCreateReleasePatchFailStateUnknown(t *testing.T) {
	f := &fakeReleases{t: t, list: `[]`, failOn: "PATCH /repos/o/r/releases/7", uploaded: map[string]string{}}
	g := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/repos/o/r/releases/7" {
			f.log = append(f.log, "GET "+r.URL.Path)
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		f.handler(w, r)
	})
	_, err := g.CreateRelease(context.Background(), "v1.2.3", "abc", "notes", assetFiles(t))
	if err == nil || !strings.Contains(err.Error(), "мог быть опубликован") || !strings.Contains(err.Error(), "HTTP 502") {
		t.Fatalf("ошибка %v", err)
	}
	for _, e := range f.log {
		if strings.HasPrefix(e, "DELETE") {
			t.Fatalf("выпуск удалён при неизвестном состоянии: %q", f.log)
		}
	}
}

// TestCreateReleaseUploadHashMismatch — файл изменился после проверки: загрузка прерывается, черновик удаляется.
func TestCreateReleaseUploadHashMismatch(t *testing.T) {
	f := &fakeReleases{t: t, list: `[]`, uploaded: map[string]string{}}
	g := server(t, f.handler)
	assets := assetFiles(t)
	if err := os.WriteFile(assets[0].Path, []byte("подменён"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := g.CreateRelease(context.Background(), "v1.2.3", "abc", "notes", assets)
	if err == nil || !strings.Contains(err.Error(), "файл изменился после проверки") {
		t.Fatalf("ошибка %v", err)
	}
	if last := f.log[len(f.log)-1]; last != "DELETE /repos/o/r/releases/7" {
		t.Fatalf("черновик не удалён: %q", f.log)
	}
	for _, e := range f.log {
		if strings.HasPrefix(e, "PATCH") {
			t.Fatalf("публикация после подмены: %q", f.log)
		}
	}
}

// TestCreateReleaseBadAssetHash — неверная сумма вложения: ошибка до любого запроса, черновик не создаётся.
func TestCreateReleaseBadAssetHash(t *testing.T) {
	for _, sum := range []string{"", "abc", strings.Repeat("A", 64), strings.Repeat("0", 63) + "g"} {
		f := &fakeReleases{t: t, list: `[]`, uploaded: map[string]string{}}
		g := server(t, f.handler)
		assets := assetFiles(t)
		assets[1].SHA256 = sum
		_, err := g.CreateRelease(context.Background(), "v1.2.3", "abc", "notes", assets)
		if err == nil || !strings.Contains(err.Error(), "не 64 символа hex") || len(f.log) != 0 {
			t.Fatalf("%q: ошибка %v, запросы %q", sum, err, f.log)
		}
	}
}

func TestVisibilityGitHub(t *testing.T) {
	cases := []struct{ body, want, err string }{
		{`{"visibility":"private","private":true}`, "private", ""},
		{`{"visibility":"public","private":false}`, "public", ""},
		{`{"private":true}`, "private", ""},
		{`{"visibility":"odd"}`, "", "неизвестная видимость"},
	}
	for _, c := range cases {
		g := server(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.URL.Path != "/repos/o/r" || r.Header.Get("Authorization") != "Bearer "+token {
				t.Errorf("запрос %s %s %v", r.Method, r.URL.Path, r.Header)
			}
			_, _ = io.WriteString(w, c.body)
		})
		got, err := g.Visibility(context.Background())
		if got != c.want || (c.err == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), c.err)) {
			t.Errorf("%s: %q, %v", c.body, got, err)
		}
	}
	g := server(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"message":"Resource not accessible by integration `+token+`"}`, http.StatusForbidden)
	})
	_, err := g.Visibility(context.Background())
	if err == nil || strings.Contains(err.Error(), token) || !strings.Contains(err.Error(), "HTTP 403") {
		t.Fatalf("ошибка %v", err)
	}
}
