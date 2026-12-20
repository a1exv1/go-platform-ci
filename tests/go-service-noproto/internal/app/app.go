// Package app — прикладной слой фикстуры; зависит от domain.
package app

import "github.com/a1exv1/go-platform-ci/tests/go-service-noproto/internal/domain"

// Describe возвращает строку вида "version=<v> commit=<c>".
func Describe(b domain.Build) string {
	return "version=" + b.Version + " commit=" + b.Commit
}
