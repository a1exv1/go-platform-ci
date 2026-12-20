package gitremote

import (
	"context"
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/a1exv1/go-platform-ci/internal/cienv"
)

const lsOut = "aaa\trefs/heads/main\n" +
	"t01\trefs/tags/v0.1.0\n" +
	"c01\trefs/tags/v0.1.0^{}\n" +
	"c02\trefs/tags/v0.2.0\n" +
	"c10\trefs/tags/v0.10.0\n" +
	"crc\trefs/tags/v0.11.0-rc1\n" +
	"cxx\trefs/tags/vnext\n"

func fake(out string, err error, calls *[][]string) Runner {
	return func(_ context.Context, env []string, args ...string) ([]byte, error) {
		*calls = append(*calls, append(append([]string{}, env...), args...))
		return []byte(out), err
	}
}

func TestTagsLatestCommit(t *testing.T) {
	var calls [][]string
	r := Remote{URL: "https://example.com/o/r.git", Run: fake(lsOut, nil, &calls)}
	tags, err := r.Tags(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(tags)
	if want := []string{"v0.1.0", "v0.10.0", "v0.2.0"}; !slices.Equal(tags, want) {
		t.Fatalf("теги %v, want %v", tags, want)
	}
	if got := calls[0]; !slices.Equal(got, []string{"ls-remote", "https://example.com/o/r.git", "refs/tags/v*"}) {
		t.Fatalf("вызов %v", got)
	}
	latest, _ := r.Latest(context.Background())
	if latest != "v0.10.0" {
		t.Fatalf("latest %q", latest)
	}
	sha, found, _ := r.Commit(context.Background(), "refs/tags/v0.1.0")
	if !found || sha != "c01" {
		t.Fatalf("аннотированный тег не разыменован: %q %v", sha, found)
	}
	if _, found, _ := r.Commit(context.Background(), "refs/tags/v9.9.9"); found {
		t.Fatal("несуществующий ref найден")
	}
}

func TestLatestNoTags(t *testing.T) {
	var calls [][]string
	r := Remote{URL: "u", Run: fake("", nil, &calls)}
	if latest, err := r.Latest(context.Background()); err != nil || latest != "" {
		t.Fatalf("%q %v", latest, err)
	}
	r.Run = fake("", errors.New("boom"), &calls)
	if _, err := r.Latest(context.Background()); err == nil {
		t.Fatal("ошибка git проглочена")
	}
}

func TestAuth(t *testing.T) {
	gh := cienv.Env{Host: "github", ServerURL: "https://github.com"}
	env := map[string]string{"GITHUB_TOKEN": "secret-token"}
	get := func(k string) string { return env[k] }

	got := Auth(gh, get, "https://github.com/o/r.git")
	if len(got) != 3 || got[0] != "GIT_CONFIG_COUNT=1" || got[1] != "GIT_CONFIG_KEY_0=http.https://github.com/.extraheader" {
		t.Fatalf("%q", got)
	}
	want := "GIT_CONFIG_VALUE_0=AUTHORIZATION: basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:secret-token"))
	if got[2] != want {
		t.Fatalf("%q", got[2])
	}
	if a := Auth(gh, get, "https://gitlab.com/o/r.git"); a != nil {
		t.Fatalf("токен ушёл на чужой хост: %q", a)
	}
	if a := Auth(gh, func(string) string { return "" }, "https://github.com/o/r.git"); a != nil {
		t.Fatalf("без токена: %q", a)
	}
	if a := Auth(cienv.Env{Host: "local"}, get, "https://github.com/o/r.git"); a != nil {
		t.Fatalf("вне CI: %q", a)
	}
}

func TestTokenNotInArgs(t *testing.T) {
	var calls [][]string
	gh := cienv.Env{Host: "github", ServerURL: "https://github.com"}
	r := Remote{
		URL: "https://github.com/o/r.git", Auth: Auth(gh, func(string) string { return "secret-token" }, "https://github.com/o/r.git"),
		Run: func(_ context.Context, _ []string, args ...string) ([]byte, error) {
			calls = append(calls, args)
			return nil, nil
		},
	}
	_, _ = r.Tags(context.Background())
	for _, a := range calls[0] {
		if strings.Contains(a, "secret") || strings.Contains(a, base64.StdEncoding.EncodeToString([]byte("x-access-token:secret-token"))) {
			t.Fatalf("токен в argv: %q", calls[0])
		}
	}
}

// Пары GIT_CONFIG_* окружения (помощник учётных данных из адаптера) не затираются: своя пара — следующим номером.
func TestAuthKeepsEnvGitConfig(t *testing.T) {
	gh := cienv.Env{Host: "github", ServerURL: "https://github.com"}
	env := map[string]string{"GITHUB_TOKEN": "secret-token", "GIT_CONFIG_COUNT": "1"}
	got := Auth(gh, func(k string) string { return env[k] }, "https://github.com/o/r.git")
	if len(got) != 3 || got[0] != "GIT_CONFIG_COUNT=2" || got[1] != "GIT_CONFIG_KEY_1=http.https://github.com/.extraheader" ||
		!strings.HasPrefix(got[2], "GIT_CONFIG_VALUE_1=AUTHORIZATION: basic ") {
		t.Fatalf("%q", got)
	}
	env["GIT_CONFIG_COUNT"] = "мусор"
	if got := Auth(gh, func(k string) string { return env[k] }, "https://github.com/o/r.git"); got[0] != "GIT_CONFIG_COUNT=1" {
		t.Fatalf("%q", got)
	}
}
