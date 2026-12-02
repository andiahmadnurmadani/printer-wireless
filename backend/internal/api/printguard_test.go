package api

import (
	"strings"
	"testing"
)

func TestPrintingAlert(t *testing.T) {
	cases := []struct {
		reasons []string
		want    string // substring; "" means no alert
	}{
		{[]string{"media-empty-error"}, "Kertas habis"},
		{[]string{"media-needed-warning"}, "Kertas habis"},
		{[]string{"media-jam-error"}, "Kertas macet"},
		{[]string{"cover-open-error"}, "Tutup printer"},
		{[]string{"none"}, ""},
		{nil, ""},
		{[]string{"marker-supply-low-warning"}, ""},
	}
	for _, c := range cases {
		got := printingAlert(c.reasons)
		if c.want == "" && got != "" {
			t.Errorf("%v: want no alert, got %q", c.reasons, got)
		}
		if c.want != "" && !strings.Contains(got, c.want) {
			t.Errorf("%v: want %q in %q", c.reasons, c.want, got)
		}
	}
}

func TestAbortedJobMessageKeepsReasons(t *testing.T) {
	if m := abortedJobMessage("job-aborted-by-system"); !strings.Contains(m, "job-aborted-by-system") || !strings.Contains(m, "Page Range") {
		t.Fatalf("unexpected message: %q", m)
	}
}
