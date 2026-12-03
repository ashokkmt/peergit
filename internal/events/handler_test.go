package events

import "testing"

func TestCSVProtectsSpreadsheetFormulas(t *testing.T) {
	for _, input := range []string{"=SUM(A1:A2)", "+cmd", "-1+2", "@A1"} {
		got := csv(input)
		if got[1] != '\'' {
			t.Errorf("csv(%q) did not neutralize formula prefix: %q", input, got)
		}
	}
	if got := csv("team, \"one\""); got != `"team, ""one"""` {
		t.Fatalf("CSV quoting mismatch: %q", got)
	}
}
