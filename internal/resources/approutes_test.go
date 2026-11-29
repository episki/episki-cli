package resources

import (
	"strings"
	"testing"
)

func TestCommentBody(t *testing.T) {
	if got, err := commentBody("  looks good  ", nil); err != nil || got != "looks good" {
		t.Errorf("arg: %q, %v", got, err)
	}
	if got, err := commentBody("-", strings.NewReader("from stdin\n")); err != nil || got != "from stdin" {
		t.Errorf("stdin: %q, %v", got, err)
	}
	// Over the limit only once the tail is counted: must be refused, not
	// trimmed down to a prefix that fits and posted without its tail.
	over := strings.Repeat("A", 49999) + "\n\nTAIL"
	if _, err := commentBody("-", strings.NewReader(over)); err == nil {
		t.Error("oversized stdin accepted (would post without its tail)")
	}
	if _, err := commentBody(strings.Repeat("A", 50001), nil); err == nil {
		t.Error("oversized argument accepted")
	}
	if _, err := commentBody("-", strings.NewReader(strings.Repeat("A", 50000))); err != nil {
		t.Errorf("exactly the limit refused: %v", err)
	}
	// The limit is characters, as core counts it, not bytes.
	if _, err := commentBody("-", strings.NewReader(strings.Repeat("é", 50000))); err != nil {
		t.Errorf("50,000 two-byte characters refused: %v", err)
	}
	if _, err := commentBody("-", strings.NewReader(" \n ")); err == nil {
		t.Error("blank comment accepted")
	}
}
