package mirror

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

const (
	sha1    = "1111111111111111111111111111111111111111"
	sha2    = "2222222222222222222222222222222222222222"
	testKey = "-----BEGIN OPENSSH PRIVATE KEY-----\nSECRETLINEAAAAAAAA\n-----END OPENSSH PRIVATE KEY-----"
)

type call struct {
	env  []string
	args []string
}

// fake — подмена git: rev-parse отдаёт local, ls-remote — remote (пусто — ref нет), push — pushErr.
type fake struct {
	local, remote string
	pushErr       error
	calls         []call
	keyFile       string
	keyMode       os.FileMode
	keyBody       string
	hostsBody     string
}

func (f *fake) run(_ context.Context, env []string, args ...string) ([]byte, error) {
	f.calls = append(f.calls, call{env, args})
	switch args[0] {
	case "rev-parse":
		return []byte(f.local + "\n"), nil
	case "ls-remote":
		if f.remote == "" {
			return nil, nil
		}
		return []byte(f.remote + "\t" + args[len(args)-1] + "\n"), nil
	case "push":
		for _, e := range env {
			if v, ok := strings.CutPrefix(e, "GIT_SSH_COMMAND="); ok {
				opts := sshOptions(v)
				f.keyFile = opts["-i"]
				st, err := os.Stat(f.keyFile)
				if err != nil {
					return nil, err
				}
				f.keyMode = st.Mode().Perm()
				b, _ := os.ReadFile(f.keyFile)
				f.keyBody = string(b)
				hosts := "UserKnownHostsFile=" + opts["UserKnownHostsFile"]
				hb, _ := os.ReadFile(strings.TrimPrefix(hosts, "UserKnownHostsFile="))
				f.hostsBody = string(hb)
			}
		}
		return nil, f.pushErr
	}
	return nil, errors.New("неожиданная команда")
}

func deps(f *fake, dir string) Deps {
	return Deps{
		Run:     f.run,
		Getenv:  func(k string) string { return map[string]string{KeyEnv: testKey}[k] },
		TempDir: dir,
	}
}

func (f *fake) pushCalls() []call {
	var out []call
	for _, c := range f.calls {
		if c.args[0] == "push" {
			out = append(out, c)
		}
	}
	return out
}

func TestPushBuildsCommandWithoutForce(t *testing.T) {
	dir := t.TempDir()
	f := &fake{local: sha1}
	if err := Push(context.Background(), deps(f, dir), "git@gitlab.com:a1exv1/go-platform-ci.git", "refs/heads/main"); err != nil {
		t.Fatal(err)
	}
	pc := f.pushCalls()
	if len(pc) != 1 {
		t.Fatalf("push вызван %d раз, want 1", len(pc))
	}
	want := "push git@gitlab.com:a1exv1/go-platform-ci.git refs/heads/main:refs/heads/main"
	if got := strings.Join(pc[0].args, " "); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	for _, c := range f.calls {
		for _, a := range c.args {
			if strings.Contains(a, "force") || strings.HasPrefix(a, "-f") || strings.HasPrefix(a, "+") {
				t.Errorf("force в argv: %v", c.args)
			}
		}
	}
}

func TestPushKeyFileHandling(t *testing.T) {
	dir := t.TempDir()
	f := &fake{local: sha1}
	if err := Push(context.Background(), deps(f, dir), "u", "refs/heads/main"); err != nil {
		t.Fatal(err)
	}
	if f.keyMode != 0o600 {
		t.Errorf("права ключа %o, want 600", f.keyMode)
	}
	if !strings.HasPrefix(f.keyBody, testKey) || !strings.HasSuffix(f.keyBody, "\n") {
		t.Errorf("ключ записан неверно: %q", f.keyBody)
	}
	if f.hostsBody != KnownHosts || !strings.HasPrefix(f.hostsBody, "gitlab.com ssh-ed25519 ") {
		t.Errorf("known_hosts: %q", f.hostsBody)
	}
	if !strings.HasPrefix(f.keyFile, dir) {
		t.Errorf("ключ не в TempDir: %s", f.keyFile)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Errorf("временные файлы не удалены: %v", ents)
	}
	sshCmd := ""
	for _, e := range f.pushCalls()[0].env {
		sshCmd += e
	}
	for _, w := range []string{"IdentitiesOnly=yes", "StrictHostKeyChecking=yes", "UserKnownHostsFile="} {
		if !strings.Contains(sshCmd, w) {
			t.Errorf("нет %s в %s", w, sshCmd)
		}
	}
	for _, c := range f.calls {
		all := strings.Join(c.args, " ") + strings.Join(c.env, " ")
		if strings.Contains(all, "SECRETLINE") || strings.Contains(all, "BEGIN OPENSSH") {
			t.Errorf("ключ в argv/env: %v", c)
		}
	}
}

func TestPushRunnerTempFallback(t *testing.T) {
	dir := t.TempDir()
	f := &fake{local: sha1}
	d := deps(f, "")
	d.Getenv = func(k string) string { return map[string]string{KeyEnv: testKey, "RUNNER_TEMP": dir}[k] }
	if err := Push(context.Background(), d, "u", "refs/heads/main"); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(f.keyFile, dir) {
		t.Errorf("ключ не в RUNNER_TEMP: %s", f.keyFile)
	}
}

func TestPushRejectedHasRetryAndNoKey(t *testing.T) {
	dir := t.TempDir()
	f := &fake{local: sha1, pushErr: errors.New("git push: rejected (non-fast-forward) SECRETLINEAAAAAAAA")}
	err := Push(context.Background(), deps(f, dir), "u", "refs/tags/v0.4.0")
	if err == nil {
		t.Fatal("want error")
	}
	if !strings.Contains(err.Error(), "task mirror-push REF=refs/tags/v0.4.0") {
		t.Errorf("нет команды повтора: %v", err)
	}
	if strings.Contains(err.Error(), "SECRETLINE") {
		t.Errorf("ключ в ошибке: %v", err)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Errorf("файлы не удалены после ошибки: %v", ents)
	}
}

func TestPushIdempotentSameSHA(t *testing.T) {
	f := &fake{local: sha1, remote: sha1}
	if err := Push(context.Background(), deps(f, t.TempDir()), "u", "refs/tags/v0.4.0"); err != nil {
		t.Fatal(err)
	}
	if n := len(f.pushCalls()); n != 0 {
		t.Errorf("push вызван %d раз при том же SHA", n)
	}
}

func TestPushDifferentRemoteSHAPushesAndReportsRejection(t *testing.T) {
	f := &fake{local: sha1, remote: sha2, pushErr: errors.New("rejected: tag already exists")}
	err := Push(context.Background(), deps(f, t.TempDir()), "u", "refs/tags/v0.4.0")
	if err == nil || !strings.Contains(err.Error(), "task mirror-push REF=refs/tags/v0.4.0") {
		t.Fatalf("want ошибку с повтором, got %v", err)
	}
}

func TestPushValidation(t *testing.T) {
	f := &fake{local: sha1}
	for _, ref := range []string{"refs/heads/dev", "refs/tags/latest", "main", "refs/heads/main:x"} {
		if err := Push(context.Background(), deps(f, t.TempDir()), "u", ref); err == nil {
			t.Errorf("%s: want error", ref)
		}
	}
	d := deps(f, t.TempDir())
	d.Getenv = func(string) string { return "" }
	if err := Push(context.Background(), d, "u", "refs/heads/main"); err == nil || !strings.Contains(err.Error(), KeyEnv) {
		t.Errorf("без ключа: %v", err)
	}
	if len(f.calls) != 0 {
		t.Errorf("git вызван при ошибке проверки: %v", f.calls)
	}
}

func TestVerify(t *testing.T) {
	byURL := func(m map[string]string) func(context.Context, []string, ...string) ([]byte, error) {
		return func(_ context.Context, _ []string, args ...string) ([]byte, error) {
			sha := m[args[1]]
			if sha == "" {
				return nil, nil
			}
			return []byte(sha + "\t" + args[2] + "\n"), nil
		}
	}
	ctx := context.Background()
	if err := Verify(ctx, byURL(map[string]string{"gh": sha1, "gl": sha1}), "v0.4.0", "gh", "gl"); err != nil {
		t.Errorf("равные SHA: %v", err)
	}
	err := Verify(ctx, byURL(map[string]string{"gh": sha1, "gl": sha2}), "v0.4.0", "gh", "gl")
	if err == nil || !strings.Contains(err.Error(), sha1) || !strings.Contains(err.Error(), sha2) {
		t.Errorf("разные SHA: %v", err)
	}
	err = Verify(ctx, byURL(map[string]string{"gh": sha1}), "v0.4.0", "gh", "gl")
	if err == nil || !strings.Contains(err.Error(), sha1) {
		t.Errorf("тега нет в зеркале: %v", err)
	}
	if err := Verify(ctx, byURL(nil), "v0.4.0", "gh", "gl"); err == nil {
		t.Error("тега нет нигде: want error")
	}
	if err := Verify(ctx, byURL(nil), "main", "gh", "gl"); err == nil {
		t.Error("плохой тег: want error")
	}
}

// sshOptions разбирает GIT_SSH_COMMAND как оболочка (одинарные кавычки) и возвращает значения
// `-i` и `-o ключ=значение`.
func sshOptions(cmd string) map[string]string {
	var words []string
	var cur strings.Builder
	quoted, in := false, false
	for _, r := range cmd {
		switch {
		case r == '\'':
			quoted, in = !quoted, true
		case r == ' ' && !quoted:
			if in {
				words = append(words, cur.String())
				cur.Reset()
				in = false
			}
		default:
			cur.WriteRune(r)
			in = true
		}
	}
	if in {
		words = append(words, cur.String())
	}
	opts := map[string]string{}
	for i := 0; i+1 < len(words); i++ {
		switch words[i] {
		case "-i":
			opts["-i"] = words[i+1]
		case "-o":
			k, v, _ := strings.Cut(words[i+1], "=")
			opts[k] = v
		}
	}
	return opts
}

func TestPushTempDirWithSpace(t *testing.T) {
	dir := t.TempDir() + "/with space"
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	f := &fake{local: sha1}
	if err := Push(context.Background(), deps(f, dir), "u", "refs/heads/main"); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(f.keyFile, dir) || f.keyMode != 0o600 || f.hostsBody != KnownHosts {
		t.Errorf("путь с пробелом разобран неверно: %q mode %o", f.keyFile, f.keyMode)
	}
}

func TestPushTempDirWithQuoteRejected(t *testing.T) {
	dir := t.TempDir() + "/it's"
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	f := &fake{local: sha1}
	if err := Push(context.Background(), deps(f, dir), "u", "refs/heads/main"); err == nil {
		t.Fatal("want error")
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Errorf("файлы не удалены: %v", ents)
	}
}
