package greet_test

import (
	"fmt"
	"testing"

	"github.com/a1exv1/go-platform-ci/tests/go-library/greet"
)

func TestHello(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"named", "Go", "Hello, Go!"},
		{"empty", "", "Hello, world!"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := greet.Hello(c.in); got != c.want {
				t.Fatalf("Hello(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

func ExampleHello() {
	fmt.Println(greet.Hello("Go"))
	// Output: Hello, Go!
}
