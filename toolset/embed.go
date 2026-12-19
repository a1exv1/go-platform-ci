// Package toolset — манифест инструментов platform-ci: версии, хеши файлов сумм
// и правила имён вложений выпусков. Манифест встроен в CLI; потребитель может
// дополнить его файлом .platform-tools.yaml.
package toolset

import _ "embed"

// manifestYAML — встроенный манифест (toolset/manifest.yaml).
//
//go:embed manifest.yaml
var manifestYAML []byte
