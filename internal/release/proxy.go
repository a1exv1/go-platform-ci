package release

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"strings"
)

// IsPrivate сообщает, подпадает ли модуль под список шаблонов через запятую
// (GOPRIVATE, GONOPROXY, GONOSUMDB): как в «go help private», шаблон сравнивается
// с префиксом пути модуля из того же числа элементов, по правилам path.Match.
func IsPrivate(module, patterns string) bool {
	elems := strings.Split(module, "/")
	for _, p := range strings.Split(patterns, ",") {
		p = strings.Trim(strings.TrimSpace(p), "/")
		if p == "" {
			continue
		}
		n := strings.Count(p, "/") + 1
		if n > len(elems) {
			continue
		}
		if ok, _ := path.Match(p, strings.Join(elems[:n], "/")); ok {
			return true
		}
	}
	return false
}

// ProxyCheck проверяет, что proxy.golang.org отдаёт модуль по SHA коммита и что сумма есть
// в sum.golang.org. Модуль под GOPRIVATE, GONOPROXY или GONOSUMDB не проверяется (skipped=true),
// и запроса вовне нет: иначе путь приватного модуля ушёл бы на публичные серверы.
func ProxyCheck(ctx context.Context, module, sha string, getenv func(string) string,
	download func(ctx context.Context, module, sha string) error,
) (skipped bool, err error) {
	for _, v := range []string{"GOPRIVATE", "GONOPROXY", "GONOSUMDB"} {
		if IsPrivate(module, getenv(v)) {
			return true, nil
		}
	}
	if err := download(ctx, module, sha); err != nil {
		return false, fmt.Errorf("proxy.golang.org не отдаёт %s@%s: %w. Тег с такой версией потребители не смогут скачать. "+
			"Частая причина — в корневом модуле нет Go-кода (весь код во вложенных модулях); см. ADR 0003 go-platform-ci", module, sha, err)
	}
	return false, nil
}

// Download загружает модуль через proxy.golang.org с проверкой по sum.golang.org
// (go mod download во временном каталоге, вне модуля потребителя).
func Download(ctx context.Context, module, sha string) error {
	dir, err := os.MkdirTemp("", "platform-ci-proxy-")
	if err != nil {
		return fmt.Errorf("временный каталог: %w", err)
	}
	defer os.RemoveAll(dir)
	//nolint:gosec // исполняемый файл фиксирован, модуль и SHA — аргументы go, а не команда оболочки
	cmd := exec.CommandContext(ctx, "go", "mod", "download", "-json", module+"@"+sha)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GOPROXY=https://proxy.golang.org", "GOSUMDB=sum.golang.org",
		"GOPRIVATE=", "GONOPROXY=", "GONOSUMDB=", "GOFLAGS=-mod=mod", "GO111MODULE=on")
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		// go mod download -json пишет ошибку в поле Error.
		var res struct{ Error string }
		if json.Unmarshal([]byte(stdout.String()), &res) == nil && res.Error != "" {
			return errors.New(res.Error)
		}
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return errors.New(msg)
		}
		return fmt.Errorf("go mod download: %w", err)
	}
	return nil
}
