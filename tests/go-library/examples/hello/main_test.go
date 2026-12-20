package main

import (
	"testing"

	"github.com/a1exv1/go-platform-ci/tests/go-library/greet"
)

func TestHello(t *testing.T) {
	if got := greet.Hello("examples"); got != "Hello, examples!" {
		t.Fatalf("greet.Hello: %q", got)
	}
}
