package app

import (
	"testing"

	"github.com/a1exv1/go-platform-ci/tests/go-service-noproto/internal/domain"
)

func TestDescribe(t *testing.T) {
	got := Describe(domain.Build{Version: "v1.2.3", Commit: "abc"})
	if want := "version=v1.2.3 commit=abc"; got != want {
		t.Fatalf("Describe() = %q, want %q", got, want)
	}
}
