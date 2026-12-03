package governance

import "testing"

func TestSafeCSVPrefixesFormulaValues(t *testing.T) {
	for _, value := range []string{"=1+1", " +cmd", "\t@ref", "-3"} {
		if got := safeCSV(value); got != "'"+value {
			t.Errorf("safeCSV(%q) = %q, want formula-prefixed value", value, got)
		}
	}
	if got := safeCSV("ordinary cohort"); got != "ordinary cohort" {
		t.Fatalf("safeCSV changed ordinary text: %q", got)
	}
}
