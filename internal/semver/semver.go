// Package semver — версии вида vX.Y.Z без предрелизов и ведущих нулей.
package semver

import (
	"regexp"
	"strconv"
)

var re = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

// Valid сообщает, что v вида vX.Y.Z.
func Valid(v string) bool { return re.MatchString(v) }

// Less сообщает, что a < b при числовом сравнении. Обе версии должны быть Valid.
func Less(a, b string) bool {
	ma, mb := re.FindStringSubmatch(a), re.FindStringSubmatch(b)
	for i := 1; i <= 3; i++ {
		x, _ := strconv.Atoi(ma[i])
		y, _ := strconv.Atoi(mb[i])
		if x != y {
			return x < y
		}
	}
	return false
}
