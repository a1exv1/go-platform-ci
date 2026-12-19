package versioncheck

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

// Options — входные данные сверки.
type Options struct {
	// WorkflowRef — <репозиторий>/<путь файла адаптера>@<ref>. ref: refs/tags/vX.Y.Z, refs/heads/<ветка>
	// (job.workflow_ref на GitHub) или литерал из include компонента GitLab: голый тег vX.Y.Z, SHA, имя ветки.
	WorkflowRef string
	// WorkflowSHA — коммит вызванного адаптера.
	WorkflowSHA string
	// AllowedRepos — адреса репозитория ci (https://<хост>/<путь>), с которых можно подключать Taskfile.
	AllowedRepos []string
	// CallerRepoURL — адрес репозитория потребителя; локальный include допустим, только если он из AllowedRepos.
	CallerRepoURL string
	// Taskfile — содержимое Taskfile.yml потребителя.
	Taskfile []byte
	// LsRemote выполняет git ls-remote <url> <refs...> и возвращает вывод.
	LsRemote func(ctx context.Context, url string, refs ...string) (string, error)
}

var (
	shaRe = regexp.MustCompile(`^[0-9a-f]{40}$`)
	// semverTagRe: тег — только vX.Y.Z[-pre][+build]; всё остальное — SHA или ветка.
	// semverTagRe — голый тег vX.Y.Z (компонент GitLab передаёт ref без refs/tags/).
	semverTagRe = regexp.MustCompile(`^v\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$`)
)

// Check сверяет версии. Коды: 0 — совпадают или проверка пропущена; 1 — расхождение;
// 2 — include не найден, без ref или не разбирается.
func Check(ctx context.Context, o Options) (string, int) {
	raw, err := findIncludes(o.Taskfile)
	if err != nil {
		return err.Error(), 2
	}
	if len(raw) == 0 {
		return "include taskfiles/go.yml или taskfiles/service.yml в Taskfile не найден", 2
	}
	allowed := map[string]bool{}
	var allowedList []string
	for _, a := range o.AllowedRepos {
		allowed[repoKey(a)] = true
		allowedList = append(allowedList, a)
	}
	var first *Include
	firstRaw := ""
	locals := 0
	for _, r := range raw {
		inc, err := ParseInclude(r)
		if err != nil {
			return err.Error(), 2
		}
		if inc.Local {
			locals++
			continue
		}
		if inc.Ref == "" {
			return fmt.Sprintf("в include нет ref (%s): укажите ?ref=vX.Y.Z", r), 2
		}
		if first == nil {
			first, firstRaw = &inc, r
		} else if inc.Key() != first.Key() || inc.Ref != first.Ref {
			return fmt.Sprintf("include общих Taskfile расходятся: %s и %s — укажите один репозиторий и один ref", firstRaw, r), 1
		}
	}
	if first == nil {
		if allowed[repoKey(o.CallerRepoURL)] {
			return fmt.Sprintf("локальный include, проверка пропущена (%s — репозиторий ci)", o.CallerRepoURL), 0
		}
		return fmt.Sprintf("локальный include допустим только в репозитории ci (%s), а вызов из %s; подключите <адрес ci>.git//taskfiles/<файл>.yml?ref=<версия>",
			strings.Join(allowedList, ", "), o.CallerRepoURL), 1
	}
	if locals > 0 {
		return "в Taskfile смешаны локальный и удалённый include общих Taskfile", 1
	}
	if !allowed[first.Key()] {
		return fmt.Sprintf("Taskfile подключает %s, а допустимые адреса репозитория ci: %s", first.Key(), strings.Join(allowedList, ", ")), 1
	}

	_, wfAt, _ := strings.Cut(o.WorkflowRef, "@")
	tag, ok := strings.CutPrefix(wfAt, "refs/tags/")
	if !ok && semverTagRe.MatchString(wfAt) {
		tag, ok = wfAt, true
	}
	if ok {
		if tag == first.Ref {
			return fmt.Sprintf("версии совпадают (%s)", tag), 0
		}
		return fmt.Sprintf("версии расходятся: адаптер %s, Taskfile ref=%s — поднимите обе ссылки на go-platform-ci вместе", tag, first.Ref), 1
	}

	// Вызов по SHA или ветке: сравниваются коммиты.
	refSHA := first.Ref
	if !shaRe.MatchString(refSHA) {
		url := first.HTTPSURL()
		out, err := o.LsRemote(ctx, url, "refs/tags/"+first.Ref, "refs/tags/"+first.Ref+"^{}", "refs/heads/"+first.Ref)
		if err != nil {
			return fmt.Sprintf("git ls-remote %s не выполнился: %v", url, err), 1
		}
		pick := func(ref string) string {
			for _, l := range strings.Split(out, "\n") {
				if sha, name, ok := strings.Cut(l, "\t"); ok && name == ref {
					return sha
				}
			}
			return ""
		}
		refSHA = pick("refs/tags/" + first.Ref + "^{}")
		if refSHA == "" {
			refSHA = pick("refs/tags/" + first.Ref)
		}
		if refSHA == "" {
			refSHA = pick("refs/heads/" + first.Ref)
		}
		if refSHA == "" {
			return fmt.Sprintf("ref=%s не найден в %s (адаптер %s, %s)", first.Ref, url, wfAt, o.WorkflowSHA), 1
		}
	}
	if refSHA == o.WorkflowSHA {
		return fmt.Sprintf("версии совпадают (ref=%s, %s)", first.Ref, refSHA), 0
	}
	return fmt.Sprintf("версии расходятся: адаптер %s (%s), Taskfile ref=%s (%s)", wfAt, o.WorkflowSHA, first.Ref, refSHA), 1
}
