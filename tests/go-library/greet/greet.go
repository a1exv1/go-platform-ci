// Package greet — минимальная библиотека-фикстура для проверки общих задач Go.
package greet

//go:generate go run ../internal/gen/main.go -out greet_gen.go

// Hello возвращает приветствие для name; для пустого имени — для мира.
func Hello(name string) string {
	if name == "" {
		name = World
	}
	return Prefix + ", " + name + "!"
}
