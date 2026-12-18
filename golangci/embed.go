// Package golangci — эталон конфигурации golangci-lint платформы в двух слоях,
// встроенный в CLI platform-ci (подкоманда lint-config).
package golangci

import _ "embed"

// Hygiene — слой «гигиена»: линтеры, исключения, форматтеры, правило depguard hygiene.
//
//go:embed hygiene.yml
var Hygiene []byte

// GoldenPath — слой «профиль золотого пути»: правила depguard golden-*.
//
//go:embed golden-path.yml
var GoldenPath []byte
