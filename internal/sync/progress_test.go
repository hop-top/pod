package sync

import (
	"testing"
	"time"
)

func TestParseStats(t *testing.T) {
	output := []byte(`
Number of files: 200
Number of regular files transferred: 142
Total transferred file size: 2,300,000,000 bytes
Total file size: 2,400,000,000 bytes
`)
	elapsed := 48 * time.Second
	st := parseStats(output, elapsed)

	if st.Files != 142 {
		t.Errorf("files = %d; want 142", st.Files)
	}
	if st.Bytes != 2_300_000_000 {
		t.Errorf("bytes = %d; want 2300000000", st.Bytes)
	}
	if st.Elapsed != elapsed {
		t.Errorf("elapsed = %v; want %v", st.Elapsed, elapsed)
	}
}

func TestParseStats_Empty(t *testing.T) {
	st := parseStats(nil, time.Second)
	if st.Files != 0 || st.Bytes != 0 {
		t.Errorf("expected zero stats; got %+v", st)
	}
}

func TestStripCommas(t *testing.T) {
	cases := []struct{ in, want string }{
		{"1,000", "1000"},
		{"2,300,000,000", "2300000000"},
		{"42", "42"},
	}
	for _, tc := range cases {
		got := stripCommas(tc.in)
		if got != tc.want {
			t.Errorf(
				"stripCommas(%q) = %q; want %q",
				tc.in, got, tc.want,
			)
		}
	}
}
