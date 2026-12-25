package bot

import (
	"strings"
	"testing"
)

func TestSplitText(t *testing.T) {
	text := strings.Repeat("слово ", 100) + "\n\n" + strings.Repeat("ю", 250) + "\nконец"
	parts := splitText(text, 200)
	joined := 0
	for _, p := range parts {
		if n := len([]rune(p)); n == 0 || n > 200 {
			t.Errorf("part of %d characters", n)
		}
		joined += strings.Count(p, "ю")
	}
	if joined != 250 || !strings.HasSuffix(parts[len(parts)-1], "конец") {
		t.Errorf("text lost: %d letters, last part %q", joined, parts[len(parts)-1])
	}
	if got := splitText("a\nb", 100); len(got) != 1 || got[0] != "a\nb" {
		t.Errorf("short text: %q", got)
	}
}
