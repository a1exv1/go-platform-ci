// Package testreport строит отчёты задачи test для адаптеров CI: сводку Markdown из JUnit gotestsum
// и покрытие в формате Cobertura из профиля Go (без внешних инструментов).
package testreport

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// block — блок профиля покрытия Go: file:startLine.startCol,endLine.endCol numStmt count.
type block struct {
	startLine, startCol, endLine, endCol int
	numStmt, count                       int
}

// Profile — профиль покрытия: файлы в порядке появления и их блоки без повторов.
// Повторы одного блока (профили нескольких пакетов, -coverpkg) сливаются: count — максимум,
// как в go tool cover.
type Profile struct {
	files  []string
	blocks map[string]map[[4]int]*block
}

// ParseProfile разбирает профиль покрытия Go (вывод -coverprofile).
func ParseProfile(b []byte) (*Profile, error) {
	p := &Profile{blocks: map[string]map[[4]int]*block{}}
	lines := strings.Split(strings.ReplaceAll(string(b), "\r", ""), "\n")
	if len(lines) == 0 || !strings.HasPrefix(lines[0], "mode: ") {
		return nil, fmt.Errorf("профиль покрытия должен начинаться со строки «mode: …»")
	}
	for i, l := range lines[1:] {
		if strings.TrimSpace(l) == "" {
			continue
		}
		bl, file, err := parseLine(l)
		if err != nil {
			return nil, fmt.Errorf("строка %d: %w", i+2, err)
		}
		m, ok := p.blocks[file]
		if !ok {
			m = map[[4]int]*block{}
			p.blocks[file] = m
			p.files = append(p.files, file)
		}
		key := [4]int{bl.startLine, bl.startCol, bl.endLine, bl.endCol}
		if old, ok := m[key]; ok {
			old.count = max(old.count, bl.count)
			continue
		}
		m[key] = &bl
	}
	return p, nil
}

func parseLine(l string) (block, string, error) {
	var bl block
	colon := strings.LastIndex(l, ":")
	if colon < 0 {
		return bl, "", fmt.Errorf("нет «:» в %q", l)
	}
	file := l[:colon]
	f := strings.Fields(l[colon+1:])
	if len(f) != 3 {
		return bl, "", fmt.Errorf("ожидалось «старт,конец операторов счётчик» в %q", l)
	}
	start, end, ok := strings.Cut(f[0], ",")
	if !ok {
		return bl, "", fmt.Errorf("нет «,» в позиции %q", f[0])
	}
	var err error
	if bl.startLine, bl.startCol, err = pos(start); err != nil {
		return bl, "", err
	}
	if bl.endLine, bl.endCol, err = pos(end); err != nil {
		return bl, "", err
	}
	if bl.numStmt, err = strconv.Atoi(f[1]); err != nil {
		return bl, "", fmt.Errorf("число операторов %q: %w", f[1], err)
	}
	if bl.count, err = strconv.Atoi(f[2]); err != nil {
		return bl, "", fmt.Errorf("счётчик %q: %w", f[2], err)
	}
	return bl, file, nil
}

func pos(s string) (int, int, error) {
	l, c, ok := strings.Cut(s, ".")
	if !ok {
		return 0, 0, fmt.Errorf("позиция %q не вида строка.столбец", s)
	}
	ln, err1 := strconv.Atoi(l)
	col, err2 := strconv.Atoi(c)
	if err1 != nil || err2 != nil {
		return 0, 0, fmt.Errorf("позиция %q не вида строка.столбец", s)
	}
	return ln, col, nil
}

// Statements — покрыто операторов и всего, как строка total: у go tool cover -func.
func (p *Profile) Statements() (covered, total int) {
	for _, m := range p.blocks {
		for _, b := range m {
			total += b.numStmt
			if b.count > 0 {
				covered += b.numStmt
			}
		}
	}
	return covered, total
}

// Percent — покрытие операторов в процентах (0, если операторов нет).
func (p *Profile) Percent() float64 {
	c, t := p.Statements()
	if t == 0 {
		return 0
	}
	return 100 * float64(c) / float64(t)
}

// lineHits — для каждой строки файла, где начинается или проходит блок с операторами, — максимум счётчиков.
func (p *Profile) lineHits(file string) (lines []int, hits map[int]int) {
	hits = map[int]int{}
	for _, b := range p.blocks[file] {
		if b.numStmt == 0 {
			continue
		}
		for l := b.startLine; l <= b.endLine; l++ {
			if h, ok := hits[l]; !ok || b.count > h {
				hits[l] = b.count
			}
		}
	}
	for l := range hits {
		lines = append(lines, l)
	}
	sort.Ints(lines)
	return lines, hits
}
