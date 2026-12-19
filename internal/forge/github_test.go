package forge

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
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
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g := server(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/repos/o/r/actions/workflows/ci.yml/runs" {
					t.Errorf("путь %s", r.URL.Path)
				}
				q := r.URL.Query()
				if q.Get("head_sha") != "abc" || q.Get("branch") != "main" || q.Get("event") != "push" || q.Get("per_page") != "1" {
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
		})
	}
}

func TestCreateRelease(t *testing.T) {
	g := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/repos/o/r/releases" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["tag_name"] != "v1.2.3" || body["target_commitish"] != "abc" || body["name"] != "v1.2.3" || body["body"] != "notes" {
			t.Errorf("тело %v", body)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"html_url":"https://github.com/o/r/releases/tag/v1.2.3"}`)
	})
	u, err := g.CreateRelease(context.Background(), "v1.2.3", "abc", "notes")
	if err != nil || u != "https://github.com/o/r/releases/tag/v1.2.3" {
		t.Fatalf("%q %v", u, err)
	}
}

func TestErrorsHideToken(t *testing.T) {
	for _, code := range []int{401, 404, 422, 500} {
		g := server(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(code)
			// Сервер повторяет заголовок авторизации в ответе — токен всё равно не должен попасть в ошибку.
			_, _ = io.WriteString(w, `{"message":"bad credentials: `+r.Header.Get("Authorization")+`"}`)
		})
		_, err := g.CreateRelease(context.Background(), "v1.0.0", "abc", "n")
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
