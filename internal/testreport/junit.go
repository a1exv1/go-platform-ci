package testreport

import (
	"encoding/xml"
	"fmt"
	"strings"
)

// Counts — итог JUnit: атрибуты корневого <testsuites> gotestsum.
type Counts struct {
	Tests, Failures, Errors, Skipped int
}

// ParseJUnit читает корневой <testsuites>; если корень — один <testsuite>, берёт его атрибуты.
// Пропущенные тесты считаются по <skipped/> в <testcase>: gotestsum не пишет skipped в корень.
func ParseJUnit(b []byte) (Counts, error) {
	var root struct {
		XMLName  xml.Name
		Tests    int `xml:"tests,attr"`
		Failures int `xml:"failures,attr"`
		Errors   int `xml:"errors,attr"`
		Suites   []struct {
			Cases []struct {
				Skipped *struct{} `xml:"skipped"`
			} `xml:"testcase"`
		} `xml:"testsuite"`
		Cases []struct {
			Skipped *struct{} `xml:"skipped"`
		} `xml:"testcase"`
	}
	if err := xml.Unmarshal(b, &root); err != nil {
		return Counts{}, fmt.Errorf("JUnit: %w", err)
	}
	if n := root.XMLName.Local; n != "testsuites" && n != "testsuite" {
		return Counts{}, fmt.Errorf("JUnit: корневой элемент <%s>, ожидался <testsuites>", strings.TrimSpace(n))
	}
	c := Counts{Tests: root.Tests, Failures: root.Failures, Errors: root.Errors}
	for _, s := range root.Suites {
		for _, tc := range s.Cases {
			if tc.Skipped != nil {
				c.Skipped++
			}
		}
	}
	for _, tc := range root.Cases {
		if tc.Skipped != nil {
			c.Skipped++
		}
	}
	return c, nil
}
