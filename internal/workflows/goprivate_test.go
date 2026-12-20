package workflows

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// gitServer — сервер git по HTTP: без Authorization отвечает 401 (git спрашивает помощника учётных
// данных), с ним — 404. Запоминает присланные заголовки Authorization.
type gitServer struct {
	*httptest.Server
	mu    sync.Mutex
	auths []string
}

func newGitServer(t *testing.T) *gitServer {
	t.Helper()
	s := &gitServer{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a := r.Header.Get("Authorization")
		if a == "" {
			w.Header().Set("WWW-Authenticate", `Basic realm="git"`)
			http.Error(w, "auth", http.StatusUnauthorized)
			return
		}
		s.mu.Lock()
		s.auths = append(s.auths, a)
		s.mu.Unlock()
		http.NotFound(w, r)
	}))
	t.Cleanup(s.Close)
	return s
}

// lsRemote — git ls-remote url с окружением env поверх чистого (без пользовательских и системных
// настроек git и их помощников). Возвращает объединённый вывод.
func lsRemote(t *testing.T, url string, env map[string]string) string {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("нет git")
	}
	cmd := exec.Command(git, "ls-remote", url)
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=" + filepath.Join(t.TempDir(), "none"), "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=", "SSH_ASKPASS=",
	}
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	out, _ := cmd.CombinedOutput() // 404 — ожидаемая ошибка
	return string(out)
}

func basic(user, pass string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass))
}

// githubGitEnv — env приватных модулей workflow GitHub с подставленными выражениями.
func githubGitEnv(serverURL, token string) map[string]string {
	count := "0"
	if token != "" {
		count = "1"
	}
	return map[string]string{
		"PLATFORM_CI_GO_PRIVATE_TOKEN": token,
		"GIT_CONFIG_COUNT":             count,
		"GIT_CONFIG_KEY_0":             strings.Replace(goPrivateEnv["GIT_CONFIG_KEY_0"], "${{ github.server_url }}", serverURL, 1),
		"GIT_CONFIG_VALUE_0":           goPrivateEnv["GIT_CONFIG_VALUE_0"],
	}
}

const secretToken = "github_pat_SECRET_value_42"

func TestGoPrivateHelperGitHub(t *testing.T) {
	s := newGitServer(t)
	// Свой сервер (127.0.0.1): токен отдан git, в выводе его нет.
	out := lsRemote(t, s.URL+"/o/private.git", githubGitEnv(s.URL, secretToken))
	if strings.Contains(out, secretToken) {
		t.Fatalf("токен в выводе git:\n%s", out)
	}
	if len(s.auths) != 1 || s.auths[0] != basic("x-access-token", secretToken) {
		t.Fatalf("Authorization %q", s.auths)
	}
	// Другой хост того же сервера (localhost вместо 127.0.0.1): помощник не спрашивается.
	other := strings.Replace(s.URL, "127.0.0.1", "localhost", 1)
	lsRemote(t, other+"/o/private.git", githubGitEnv(s.URL, secretToken))
	// Секрета нет: GIT_CONFIG_COUNT=0, помощника нет.
	lsRemote(t, s.URL+"/o/private.git", githubGitEnv(s.URL, ""))
	if len(s.auths) != 1 {
		t.Fatalf("токен ушёл чужому хосту или без секрета: %q", s.auths)
	}
}

// gitlabHelperEnv — переменные .platform-ci-go компонента go-library (одинаковы во всех компонентах)
// с подставленным CI_SERVER_URL.
func gitlabHelperEnv(t *testing.T, serverURL string) map[string]string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(templatesDir, "go-library.yml"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := parseComponent(string(b))
	if err != nil {
		t.Fatal(err)
	}
	vars := c.Body[".platform-ci-go"].(map[string]any)["variables"].(map[string]any)
	val, ok := vars["GIT_CONFIG_VALUE_0"].(map[string]any)
	if !ok || val["expand"] != false {
		t.Fatalf("GIT_CONFIG_VALUE_0 без expand: false: %v", vars["GIT_CONFIG_VALUE_0"])
	}
	return map[string]string{
		"GIT_CONFIG_COUNT":   fmt.Sprint(vars["GIT_CONFIG_COUNT"]),
		"GIT_CONFIG_KEY_0":   strings.Replace(fmt.Sprint(vars["GIT_CONFIG_KEY_0"]), "$CI_SERVER_URL", serverURL, 1),
		"GIT_CONFIG_VALUE_0": fmt.Sprint(val["value"]),
	}
}

func TestGoPrivateHelperGitLab(t *testing.T) {
	s := newGitServer(t)
	cases := []struct {
		name, token, jobToken, want string
	}{
		{"PAT", secretToken, "job-tok", basic("oauth2", secretToken)},
		{"job token", "", "job-tok", basic("gitlab-ci-token", "job-tok")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s.mu.Lock()
			s.auths = nil
			s.mu.Unlock()
			env := gitlabHelperEnv(t, s.URL)
			env["PLATFORM_CI_GO_PRIVATE_TOKEN"], env["CI_JOB_TOKEN"] = c.token, c.jobToken
			out := lsRemote(t, s.URL+"/g/private.git", env)
			if strings.Contains(out, secretToken) || strings.Contains(out, "job-tok") {
				t.Fatalf("токен в выводе git:\n%s", out)
			}
			lsRemote(t, strings.Replace(s.URL, "127.0.0.1", "localhost", 1)+"/g/private.git", env)
			if len(s.auths) != 1 || s.auths[0] != c.want {
				t.Fatalf("Authorization %q, ожидалось %q", s.auths, c.want)
			}
		})
	}
}
