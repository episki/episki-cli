package resources

import (
	"strings"
	"testing"
)

func TestStackLabel(t *testing.T) {
	for _, ok := range []string{"prod", "prod/network", "a.b_c-d/e", strings.Repeat("a", 100)} {
		if !stackLabelRe.MatchString(ok) {
			t.Errorf("%q rejected, want accepted", ok)
		}
	}
	for _, bad := range []string{"", "/prod", "-x", "prod:net", "has space", strings.Repeat("a", 101)} {
		if stackLabelRe.MatchString(bad) {
			t.Errorf("%q accepted, want rejected", bad)
		}
	}
}

func TestReadStateFileFromStdin(t *testing.T) {
	data, err := readStateFile("-", strings.NewReader(`{"format_version":"1.0"}`))
	if err != nil || len(data) == 0 {
		t.Fatalf("readStateFile(stdin) = %q, %v", data, err)
	}
	if _, err := readStateFile("-", strings.NewReader("")); err == nil {
		t.Error("empty stdin accepted")
	}
	if _, err := readStateFile("-", strings.NewReader("resource \"x\" {}")); err == nil {
		t.Error("non-JSON accepted")
	}
}
