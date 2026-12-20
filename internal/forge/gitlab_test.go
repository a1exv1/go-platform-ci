package forge

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/a1exv1/go-platform-ci/internal/cienv"
)

const glToken = "glpat_secret_token_value"

func glServer(t *testing.T, header string, h http.HandlerFunc) *GitLab {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return &GitLab{
		API: s.URL, Project: "a1exv1/go-platform-ci", Token: glToken, TokenHeader: header,
		Client: &http.Client{Timeout: 2 * time.Second},
	}
}

func TestGitLabCIStatus(t *testing.T) {
	cases := map[string]string{
		"success": StateSuccess,
		"failed":  StateFailure, "canceled": StateFailure, "skipped": StateFailure,
		"created": StatePending, "waiting_for_resource": StatePending, "preparing": StatePending,
		"waiting_for_callback": StatePending, "pending": StatePending, "running": StatePending,
		"scheduled": StatePending, "manual": StatePending, "canceling": StatePending,
	}
	for status, want := range cases {
		t.Run(status, func(t *testing.T) {
			g := glServer(t, "PRIVATE-TOKEN", func(w http.ResponseWriter, r *http.Request) {
				if got := r.URL.EscapedPath(); got != "/projects/a1exv1%2Fgo-platform-ci/pipelines" {
					t.Errorf("путь %s", got)
				}
				q := r.URL.Query()
				if q.Get("sha") != "abc" || q.Get("ref") != "main" || q.Get("per_page") != "100" ||
					q.Get("order_by") != "id" || q.Get("sort") != "desc" {
					t.Errorf("query %s", r.URL.RawQuery)
				}
				if r.Header.Get("PRIVATE-TOKEN") != glToken {
					t.Errorf("заголовки %v", r.Header)
				}
				_, _ = io.WriteString(w, `[{"status":"`+status+`","web_url":"https://gl/p/1"}]`)
			})
			st, err := g.CIStatus(context.Background(), "abc", "main", "ignored.yml")
			if err != nil || st.State != want || st.URL != "https://gl/p/1" {
				t.Fatalf("%+v %v, want %s", st, err, want)
			}
		})
	}
	// Несколько пайплайнов на одном sha: итог — по всем, упавший — отказ сразу.
	for name, c := range map[string]struct{ body, want, url string }{
		"успех и идёт":   {`[{"status":"running","web_url":"a"},{"status":"success","web_url":"b"}]`, StatePending, "a"},
		"идёт и провал":  {`[{"status":"running","web_url":"a"},{"status":"failed","web_url":"b"}]`, StateFailure, "b"},
		"оба успешны":    {`[{"status":"success","web_url":"a"},{"status":"success","web_url":"b"}]`, StateSuccess, "a"},
		"провал и успех": {`[{"status":"success","web_url":"a"},{"status":"canceled","web_url":"b"}]`, StateFailure, "b"},
	} {
		t.Run("несколько: "+name, func(t *testing.T) {
			g := glServer(t, "JOB-TOKEN", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, c.body) })
			st, err := g.CIStatus(context.Background(), "abc", "main", "")
			if err != nil || st.State != c.want || st.URL != c.url {
				t.Fatalf("%+v %v, want %s %s", st, err, c.want, c.url)
			}
		})
	}
	t.Run("пусто", func(t *testing.T) {
		g := glServer(t, "JOB-TOKEN", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `[]`) })
		st, err := g.CIStatus(context.Background(), "abc", "main", "")
		if err != nil || st.State != StateNone || st.URL != "" {
			t.Fatalf("%+v %v", st, err)
		}
	})
	t.Run("неизвестный статус", func(t *testing.T) {
		g := glServer(t, "JOB-TOKEN", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `[{"status":"новый","web_url":"u"}]`)
		})
		if _, err := g.CIStatus(context.Background(), "abc", "main", ""); err == nil {
			t.Fatal("ошибки нет")
		}
	})
}

func TestGitLabCreateRelease(t *testing.T) {
	for _, header := range []string{"JOB-TOKEN", "PRIVATE-TOKEN"} {
		t.Run(header, func(t *testing.T) {
			g := glServer(t, header, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.EscapedPath() != "/projects/a1exv1%2Fgo-platform-ci/releases" {
					t.Errorf("%s %s", r.Method, r.URL.EscapedPath())
				}
				if r.Header.Get(header) != glToken {
					t.Errorf("заголовок %s: %v", header, r.Header)
				}
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				if len(body) != 4 || body["tag_name"] != "v1.2.3" || body["ref"] != "abc" ||
					body["name"] != "v1.2.3" || body["description"] != "notes" {
					t.Errorf("тело %v", body)
				}
				w.WriteHeader(http.StatusCreated)
				_, _ = io.WriteString(w, `{"_links":{"self":"https://gitlab.com/a1exv1/go-platform-ci/-/releases/v1.2.3"}}`)
			})
			u, err := g.CreateRelease(context.Background(), "v1.2.3", "abc", "notes", nil)
			if err != nil || u != "https://gitlab.com/a1exv1/go-platform-ci/-/releases/v1.2.3" {
				t.Fatalf("%q %v", u, err)
			}
		})
	}
}

func TestCreateReleaseAssetsUnsupported(t *testing.T) {
	requests := 0
	g := glServer(t, "PRIVATE-TOKEN", func(http.ResponseWriter, *http.Request) { requests++ })
	_, err := g.CreateRelease(context.Background(), "v1.2.3", "abc", "notes", []Asset{{Name: "a", Path: "a"}})
	if !errors.Is(err, ErrAssetsUnsupported) || requests != 0 {
		t.Fatalf("ошибка %v, запросов %d", err, requests)
	}
}

func TestGitLabErrorsHideToken(t *testing.T) {
	for _, code := range []int{401, 500} {
		g := glServer(t, "PRIVATE-TOKEN", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(code)
			_, _ = io.WriteString(w, `{"message":"bad: `+r.Header.Get("PRIVATE-TOKEN")+`"}`)
		})
		_, err := g.CreateRelease(context.Background(), "v1.0.0", "abc", "n", nil)
		if err == nil || strings.Contains(err.Error(), glToken) || !strings.Contains(err.Error(), "HTTP ") {
			t.Fatalf("HTTP %d: %v", code, err)
		}
		_, err = g.CIStatus(context.Background(), "abc", "main", "")
		if err == nil || strings.Contains(err.Error(), glToken) {
			t.Fatalf("HTTP %d: %v", code, err)
		}
	}
}

func TestGitLabErrorTruncationScrubsToken(t *testing.T) {
	// Токен пересекает границу в 200 символов; перед ним кириллица (2 байта на руну).
	body := strings.Repeat("ж", 195) + glToken + strings.Repeat("я", 50)
	g := glServer(t, "PRIVATE-TOKEN", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(500)
		_, _ = io.WriteString(w, body)
	})
	_, err := g.CIStatus(context.Background(), "abc", "main", "")
	if err == nil {
		t.Fatal("ошибки нет")
	}
	msg := err.Error()
	if !utf8.ValidString(msg) {
		t.Fatalf("невалидный UTF-8: %q", msg)
	}
	for i := 0; i+8 <= len(glToken); i++ {
		if strings.Contains(msg, glToken[i:i+8]) {
			t.Fatalf("фрагмент токена %q в ошибке: %s", glToken[i:i+8], msg)
		}
	}
}

func TestNewGitLab(t *testing.T) {
	env := map[string]string{"CI_JOB_TOKEN": "job", "CI_API_V4_URL": "https://gl.example.com/api/v4/"}
	get := func(k string) string { return env[k] }
	f, err := New(cienv.Env{Host: "gitlab", Repository: "g/p"}, get, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if g := f.(*GitLab); g.API != "https://gl.example.com/api/v4" || g.Project != "g/p" || g.Token != "job" || g.TokenHeader != "JOB-TOKEN" {
		t.Fatalf("%+v", g)
	}
	env["GITLAB_TOKEN"] = "pat"
	f, _ = New(cienv.Env{Host: "gitlab", Repository: "g/p"}, get, Options{})
	if g := f.(*GitLab); g.Token != "pat" || g.TokenHeader != "PRIVATE-TOKEN" {
		t.Fatalf("GITLAB_TOKEN должен быть первым: %+v", g)
	}
	env["CI_API_V4_URL"] = ""
	f, _ = New(cienv.Env{Host: "gitlab", Repository: "g/p", ServerURL: "https://gl.corp/"}, get, Options{})
	if g := f.(*GitLab); g.API != "https://gl.corp/api/v4" {
		t.Fatalf("из сервера: %s", g.API)
	}
	f, _ = New(cienv.Env{Host: "local"}, get, Options{Kind: "gitlab", Repo: "x/y", APIURL: "https://o.example/api/v4"})
	if g := f.(*GitLab); g.API != "https://o.example/api/v4" || g.Project != "x/y" {
		t.Fatalf("локально: %+v", g)
	}
	f, _ = New(cienv.Env{Host: "local"}, get, Options{Kind: "gitlab", Repo: "x/y"})
	if g := f.(*GitLab); g.API != "https://gitlab.com/api/v4" {
		t.Fatalf("по умолчанию: %s", g.API)
	}
	if _, err := New(cienv.Env{Host: "gitlab"}, get, Options{}); err == nil {
		t.Error("без проекта: ошибки нет")
	}
}

func TestNewGitLabAnonymous(t *testing.T) {
	none := func(string) string { return "" }
	e := cienv.Env{Host: "gitlab", Repository: "g/p"}
	_, err := New(e, none, Options{})
	if err == nil || err.Error() != "нет токена GitLab: задайте GITLAB_TOKEN или CI_JOB_TOKEN" {
		t.Fatalf("%v", err)
	}
	f, err := New(e, none, Options{AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	if g := f.(*GitLab); g.Token != "" || g.TokenHeader != "" {
		t.Fatalf("%+v", g)
	}
}

func TestVisibilityGitLab(t *testing.T) {
	g := glServer(t, "JOB-TOKEN", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.EscapedPath() != "/projects/a1exv1%2Fgo-platform-ci" {
			t.Errorf("путь %s", r.URL.EscapedPath())
		}
		_, _ = io.WriteString(w, `{"visibility":"internal"}`)
	})
	if got, err := g.Visibility(context.Background()); err != nil || got != "internal" {
		t.Fatalf("%q, %v", got, err)
	}
}
