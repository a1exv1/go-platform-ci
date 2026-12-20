// Command hello — пример использования библиотеки-фикстуры из модуля examples/ (свой go.mod с replace ../).
package main

import (
	"fmt"

	"github.com/a1exv1/go-platform-ci/tests/go-library/greet"
)

func main() {
	fmt.Println(greet.Hello(""))
}
