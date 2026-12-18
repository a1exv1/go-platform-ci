package testreport

import (
	"encoding/xml"
	"fmt"
	"path"
	"sort"
	"strings"
)

// Cobertura строит отчёт покрытия Cobertura (coverage-04.dtd) из профиля Go.
// Пути файлов — от корня репозитория: путь файла в профиле (путь пакета + имя) минус путь модуля
// module, плюс prefix (git rev-parse --show-prefix каталога модуля, например «tests/m/»).
// Иначе GitLab не сопоставит файлы отчёта с файлами репозитория. Покрытие — по строкам; ветвлений
// в профиле Go нет, branch-rate всегда 0. timestamp — 0, чтобы отчёт был воспроизводимым.
func Cobertura(p *Profile, module, prefix string) ([]byte, error) {
	type pkgAcc struct {
		classes        []xmlClass
		covered, valid int
	}
	pkgs := map[string]*pkgAcc{}
	var allCovered, allValid int
	for _, file := range p.files {
		lines, hits := p.lineHits(file)
		cls := xmlClass{Name: path.Base(file), Filename: repoPath(file, module, prefix), Methods: &struct{}{}}
		var covered int
		for _, l := range lines {
			cls.Lines = append(cls.Lines, xmlLine{Number: l, Hits: hits[l]})
			if hits[l] > 0 {
				covered++
			}
		}
		cls.LineRate = rate(covered, len(lines))
		pk := path.Dir(file)
		acc, ok := pkgs[pk]
		if !ok {
			acc = &pkgAcc{}
			pkgs[pk] = acc
		}
		acc.classes = append(acc.classes, cls)
		acc.covered += covered
		acc.valid += len(lines)
		allCovered += covered
		allValid += len(lines)
	}
	names := make([]string, 0, len(pkgs))
	for n := range pkgs {
		names = append(names, n)
	}
	sort.Strings(names)
	c := xmlCoverage{
		LineRate: rate(allCovered, allValid), BranchRate: "0", LinesCovered: allCovered, LinesValid: allValid,
		Version: "platform-ci", Sources: []string{"."},
	}
	for _, n := range names {
		acc := pkgs[n]
		sort.Slice(acc.classes, func(i, j int) bool { return acc.classes[i].Filename < acc.classes[j].Filename })
		c.Packages = append(c.Packages, xmlPackage{Name: n, LineRate: rate(acc.covered, acc.valid), Classes: acc.classes})
	}
	out, err := xml.MarshalIndent(c, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("Cobertura XML: %w", err)
	}
	head := xml.Header + `<!DOCTYPE coverage SYSTEM "http://cobertura.sourceforge.net/xml/coverage-04.dtd">` + "\n"
	return append([]byte(head), append(out, '\n')...), nil
}

func repoPath(file, module, prefix string) string {
	rel, ok := strings.CutPrefix(file, module+"/")
	if !ok {
		return file
	}
	return path.Join(prefix, rel)
}

func rate(covered, valid int) string {
	if valid == 0 {
		return "0"
	}
	return fmt.Sprintf("%.4f", float64(covered)/float64(valid))
}

type xmlCoverage struct {
	XMLName         xml.Name     `xml:"coverage"`
	LineRate        string       `xml:"line-rate,attr"`
	BranchRate      string       `xml:"branch-rate,attr"`
	LinesCovered    int          `xml:"lines-covered,attr"`
	LinesValid      int          `xml:"lines-valid,attr"`
	BranchesCovered int          `xml:"branches-covered,attr"`
	BranchesValid   int          `xml:"branches-valid,attr"`
	Complexity      int          `xml:"complexity,attr"`
	Version         string       `xml:"version,attr"`
	Timestamp       int          `xml:"timestamp,attr"`
	Sources         []string     `xml:"sources>source"`
	Packages        []xmlPackage `xml:"packages>package"`
}

type xmlPackage struct {
	Name       string     `xml:"name,attr"`
	LineRate   string     `xml:"line-rate,attr"`
	BranchRate int        `xml:"branch-rate,attr"`
	Complexity int        `xml:"complexity,attr"`
	Classes    []xmlClass `xml:"classes>class"`
}

type xmlClass struct {
	Name       string    `xml:"name,attr"`
	Filename   string    `xml:"filename,attr"`
	LineRate   string    `xml:"line-rate,attr"`
	BranchRate int       `xml:"branch-rate,attr"`
	Complexity int       `xml:"complexity,attr"`
	Methods    *struct{} `xml:"methods"`
	Lines      []xmlLine `xml:"lines>line"`
}

type xmlLine struct {
	Number int `xml:"number,attr"`
	Hits   int `xml:"hits,attr"`
}
