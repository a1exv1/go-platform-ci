// Package buildinfo хранит версию и коммит сборки фикстуры. Значения
// подставляет задача image через -ldflags -X (BUILDINFO_PACKAGE).
package buildinfo

var (
	version = "dev"
	commit  = "unknown"
)

// Version возвращает версию сборки.
func Version() string { return version }

// Commit возвращает коммит сборки.
func Commit() string { return commit }
