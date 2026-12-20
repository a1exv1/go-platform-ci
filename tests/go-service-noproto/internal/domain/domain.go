// Package domain — доменный слой фикстуры; не зависит от app (.go-arch-lint.platform.yml).
package domain

// Build описывает сборку сервиса.
type Build struct {
	Version string
	Commit  string
}
