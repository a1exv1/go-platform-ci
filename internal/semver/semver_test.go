package semver

import "testing"

func TestValidLess(t *testing.T) {
	for _, v := range []string{"v0.2.0", "v10.0.1"} {
		if !Valid(v) {
			t.Errorf("Valid(%q) = false", v)
		}
	}
	for _, v := range []string{"", "0.2.0", "v0.02.0", "v0.2.0-rc.1", "v0.2"} {
		if Valid(v) {
			t.Errorf("Valid(%q) = true", v)
		}
	}
	if !Less("v0.9.0", "v0.10.0") || Less("v0.10.0", "v0.9.0") || Less("v1.0.0", "v1.0.0") {
		t.Error("Less: неверное числовое сравнение")
	}
}
