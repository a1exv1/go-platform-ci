package release

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestIsPrivate(t *testing.T) {
	tests := []struct {
		module, patterns string
		want             bool
	}{
		{"github.com/a1exv1/go-platform-core", "github.com/a1exv1/*", true},
		{"github.com/a1exv1/go-platform-core/sub", "github.com/a1exv1", true},
		{"example.com/x/y", "*.corp, example.com/x", true},
		{"example.com/xy", "*.corp,example.com/x", false},
		{"git.corp/a", "*.corp", true},
		{"github.com/a1exv1/go-platform-ci", "", false},
		{"github.com/a1exv1/go-platform-ci", ",,", false},
	}
	for _, tt := range tests {
		if got := IsPrivate(tt.module, tt.patterns); got != tt.want {
			t.Errorf("IsPrivate(%q, %q) = %v", tt.module, tt.patterns, got)
		}
	}
}

func TestProxyCheck(t *testing.T) {
	const mod, sha = "github.com/a1exv1/go-platform-ci", "0123456789abcdef0123456789abcdef01234567"
	for _, v := range []string{"GOPRIVATE", "GONOPROXY", "GONOSUMDB"} {
		t.Run("приватный по "+v, func(t *testing.T) {
			called := false
			skipped, err := ProxyCheck(context.Background(), mod, sha,
				func(k string) string {
					if k == v {
						return "github.com/a1exv1/*"
					}
					return ""
				},
				func(context.Context, string, string) error { called = true; return nil })
			if !skipped || err != nil || called {
				t.Fatalf("skipped=%v err=%v called=%v", skipped, err, called)
			}
		})
	}
	t.Run("публичный, прокси отдаёт", func(t *testing.T) {
		var got string
		skipped, err := ProxyCheck(context.Background(), mod, sha, func(string) string { return "" },
			func(_ context.Context, m, s string) error { got = m + "@" + s; return nil })
		if skipped || err != nil || got != mod+"@"+sha {
			t.Fatalf("skipped=%v err=%v got=%q", skipped, err, got)
		}
	})
	t.Run("публичный, прокси не отдаёт", func(t *testing.T) {
		_, err := ProxyCheck(context.Background(), mod, sha, func(string) string { return "" },
			func(context.Context, string, string) error { return errors.New("404 Not Found") })
		if err == nil || !strings.Contains(err.Error(), "proxy.golang.org") || !strings.Contains(err.Error(), "Go-код") {
			t.Fatalf("err = %v", err)
		}
	})
}
