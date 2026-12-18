// Package protobreak выбирает, с чем buf breaking сравнивает proto модуля: целевая ветка PR/MR в CI,
// локальная ветка вне CI, явное значение — всегда. Нет .proto в базе — проверка пропускается.
package protobreak

import (
	"fmt"
	"strings"

	"github.com/a1exv1/go-platform-ci/internal/cienv"
)

// Git — нужные сведения из git рабочей копии.
type Git interface {
	// Prefix — путь рабочего каталога от корня репозитория («tests/m/» или "").
	Prefix() (string, error)
	// CdUp — путь от рабочего каталога к корню репозитория («../../» или "").
	CdUp() (string, error)
	// Files — файлы ref в рабочем каталоге (git ls-tree -r --name-only <ref> -- .).
	Files(ref string) ([]string, error)
}

// Against — значение --against для buf breaking или причина пропуска skip (тогда against пуст).
// explicit (BUF_AGAINST) перекрывает всё; в PR/MR база — origin/<целевая ветка>; вне PR/MR в CI —
// пропуск; вне CI — локальная ветка base.
func Against(e cienv.Env, base, explicit string, git Git) (against, skip string, err error) {
	if explicit != "" {
		return explicit, "", nil
	}
	var ref string
	switch {
	case e.IsPR && e.BaseBranch != "":
		ref = "origin/" + e.BaseBranch
	case e.Host != "local":
		return "", "запуск не в PR/MR: сравнивать не с чем", nil
	case base == "":
		return "", "", fmt.Errorf("не задана ветка для сравнения (BASE)")
	default:
		ref = base
	}
	files, err := git.Files(ref)
	if err != nil {
		return "", "", fmt.Errorf("не удалось прочитать %s: %w", ref, err)
	}
	hasProto := false
	for _, f := range files {
		if strings.HasSuffix(f, ".proto") {
			hasProto = true
			break
		}
	}
	if !hasProto {
		return "", fmt.Sprintf("в %s нет .proto в этом каталоге — проверка совместимости пропущена", ref), nil
	}
	cdup, err := git.CdUp()
	if err != nil {
		return "", "", fmt.Errorf("путь к корню репозитория: %w", err)
	}
	prefix, err := git.Prefix()
	if err != nil {
		return "", "", fmt.Errorf("путь модуля в репозитории: %w", err)
	}
	// buf клонирует .git корня репозитория; модуль в подкаталоге задаёт subdir.
	against = cdup + ".git#branch=" + ref
	if p := strings.TrimSuffix(prefix, "/"); p != "" {
		against += ",subdir=" + p
	}
	return against, "", nil
}
