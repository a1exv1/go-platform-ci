package progress

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// clock — управляемые часы: каждый вызов now возвращает текущее значение.
type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func (c *clock) add(d time.Duration) { c.t = c.t.Add(d) }

func newClock() *clock { return &clock{t: time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)} }

func TestPlainKnownSize(t *testing.T) {
	var out bytes.Buffer
	c := newClock()
	r := Start(&out, Options{Name: "golangci-lint", Version: "v2.16.0", Total: 40 << 20, Now: c.now})
	chunk := make([]byte, 1<<20)
	for range 40 {
		c.add(100 * time.Millisecond)
		if _, err := r.Write(chunk); err != nil {
			t.Fatal(err)
		}
	}
	r.Done()
	want := "platform-ci tool: скачиваю golangci-lint v2.16.0, 40.0 МБ\n" +
		"platform-ci tool: golangci-lint v2.16.0 — скачан и проверен, 40.0 МБ, 4.0 с\n"
	if out.String() != want {
		t.Fatalf("вывод:\n%q\nожидалось:\n%q", out.String(), want)
	}
}

func TestPlainUnknownSize(t *testing.T) {
	var out bytes.Buffer
	c := newClock()
	r := Start(&out, Options{Name: "x", Version: "v1.0.0", Total: -1, Now: c.now})
	_, _ = r.Write(make([]byte, 3<<19))
	c.add(1500 * time.Millisecond)
	r.Done()
	want := "platform-ci tool: скачиваю x v1.0.0\n" +
		"platform-ci tool: x v1.0.0 — скачан и проверен, 1.5 МБ, 1.5 с\n"
	if out.String() != want {
		t.Fatalf("вывод:\n%q\nожидалось:\n%q", out.String(), want)
	}
}

func TestPlainAbortPrintsNothing(t *testing.T) {
	var out bytes.Buffer
	r := Start(&out, Options{Name: "x", Version: "v1.0.0", Total: 10, Now: newClock().now})
	_, _ = r.Write([]byte("abc"))
	r.Abort()
	if want := "platform-ci tool: скачиваю x v1.0.0, 0.0 МБ\n"; out.String() != want {
		t.Fatalf("вывод %q, ожидалось %q", out.String(), want)
	}
}

func TestTTYBarAndDone(t *testing.T) {
	var out bytes.Buffer
	c := newClock()
	r := Start(&out, Options{Name: "golangci-lint", Version: "v2.16.0", Total: 4 << 20, TTY: true, Now: c.now})
	// Первая строка рисуется сразу.
	if got := out.String(); got != "\r\x1b[Kgolangci-lint v2.16.0  0.0/4.0 МБ   0%" {
		t.Fatalf("начало %q", got)
	}
	out.Reset()
	// Чаще interval строка не перерисовывается.
	_, _ = r.Write(make([]byte, 1<<20))
	if out.Len() != 0 {
		t.Fatalf("перерисовка раньше интервала: %q", out.String())
	}
	c.add(interval)
	_, _ = r.Write(make([]byte, 1<<20))
	if got := out.String(); got != "\r\x1b[Kgolangci-lint v2.16.0  2.0/4.0 МБ  50%" {
		t.Fatalf("середина %q", got)
	}
	out.Reset()
	_, _ = r.Write(make([]byte, 2<<20))
	c.add(2 * time.Second)
	r.Done()
	if got, want := out.String(), "\r\x1b[Kplatform-ci tool: golangci-lint v2.16.0 — скачан и проверен, 4.0 МБ, 2.1 с\n"; got != want {
		t.Fatalf("итог %q, ожидалось %q", got, want)
	}
}

func TestTTYUnknownSize(t *testing.T) {
	var out bytes.Buffer
	c := newClock()
	r := Start(&out, Options{Name: "x", Version: "v1", Total: -1, TTY: true, Now: c.now})
	c.add(interval)
	_, _ = r.Write(make([]byte, 5<<20))
	if !strings.HasSuffix(out.String(), "\r\x1b[Kx v1  5.0 МБ") {
		t.Fatalf("вывод %q", out.String())
	}
	if strings.Contains(out.String(), "%") {
		t.Fatalf("проценты без размера: %q", out.String())
	}
}

func TestTTYAbortClearsLine(t *testing.T) {
	var out bytes.Buffer
	r := Start(&out, Options{Name: "x", Version: "v1", Total: 10, TTY: true, Now: newClock().now})
	out.Reset()
	r.Abort()
	if out.String() != "\r\x1b[K" {
		t.Fatalf("обрыв: %q", out.String())
	}
	// Повторный Abort и Done после Abort ничего не пишут.
	out.Reset()
	r.Abort()
	r.Done()
	if out.Len() != 0 {
		t.Fatalf("после Abort: %q", out.String())
	}
}

func TestRestartResetsCounter(t *testing.T) {
	var out bytes.Buffer
	c := newClock()
	r := Start(&out, Options{Name: "x", Version: "v1", Total: 2 << 20, Now: c.now})
	_, _ = r.Write(make([]byte, 1<<20))
	r.Restart(2 << 20)
	_, _ = r.Write(make([]byte, 2<<20))
	r.Done()
	if !strings.Contains(out.String(), "скачан и проверен, 2.0 МБ") {
		t.Fatalf("повтор попытки считает заново: %q", out.String())
	}
	if strings.Count(out.String(), "скачиваю") != 1 {
		t.Fatalf("строка начала при повторе: %q", out.String())
	}
}

func TestSourceLine(t *testing.T) {
	var out bytes.Buffer
	Source(&out, "govulncheck", "v1.11.0")
	if want := "platform-ci tool: собираю govulncheck v1.11.0 из исходников, это займёт минуты\n"; out.String() != want {
		t.Fatalf("вывод %q", out.String())
	}
}

func TestIsTerminal(t *testing.T) {
	env := func(kv map[string]string) func(string) string { return func(k string) string { return kv[k] } }
	var buf bytes.Buffer
	if IsTerminal(&buf, env(nil)) {
		t.Fatal("буфер — не терминал")
	}
	f, err := os.Create(filepath.Join(t.TempDir(), "f"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if IsTerminal(f, env(nil)) {
		t.Fatal("файл — не терминал")
	}
	null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	if IsTerminal(null, env(nil)) {
		t.Fatal("/dev/null — не терминал")
	}
}

func TestIsTerminalEnvOverrides(t *testing.T) {
	isChar := func(io.Writer) bool { return true }
	for _, kv := range []map[string]string{{"CI": "true"}, {"NO_COLOR": "1"}, {"TERM": "dumb"}} {
		if terminal(nil, func(k string) string { return kv[k] }, isChar) {
			t.Fatalf("%v: ожидался не терминал", kv)
		}
	}
	if !terminal(nil, func(string) string { return "" }, isChar) {
		t.Fatal("без переменных и с устройством — терминал")
	}
}
