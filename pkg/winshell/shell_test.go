package winshell

import (
	"strings"
	"testing"
	"unicode/utf16"
)

func TestTruncateTooltip(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		maxUnits int
		wantLen  int
		wantText string
	}{
		{
			name:     "short ascii",
			input:    "Ducke",
			maxUnits: 127,
			wantLen:  5,
			wantText: "Ducke",
		},
		{
			name:     "cyrillic within limit",
			input:    "Ducke — Загрузка 42%",
			maxUnits: 127,
			wantLen:  len(utf16.Encode([]rune("Ducke — Загрузка 42%"))),
			wantText: "Ducke — Загрузка 42%",
		},
		{
			name:     "exact boundary",
			input:    strings.Repeat("a", 127),
			maxUnits: 127,
			wantLen:  127,
			wantText: strings.Repeat("a", 127),
		},
		{
			name:     "over boundary truncated",
			input:    strings.Repeat("Ж", 200),
			maxUnits: 127,
			wantLen:  127,
			wantText: strings.Repeat("Ж", 127),
		},
		{
			name:     "zero limit",
			input:    "Ducke",
			maxUnits: 0,
			wantLen:  0,
			wantText: "",
		},
		{
			name:     "emoji surrogate pair not split",
			input:    "ab🎮c",
			maxUnits: 3,
			wantLen:  2,
			wantText: "ab",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := truncateTooltip(tc.input, tc.maxUnits)
			gotUnits := len(utf16.Encode([]rune(got)))
			if gotUnits > tc.maxUnits {
				t.Errorf("truncateTooltip(%q, %d) produced %d UTF-16 units (> %d)", tc.input, tc.maxUnits, gotUnits, tc.maxUnits)
			}
			if got != tc.wantText {
				t.Errorf("truncateTooltip(%q, %d) = %q; want %q", tc.input, tc.maxUnits, got, tc.wantText)
			}
			if gotUnits != tc.wantLen {
				t.Errorf("truncateTooltip(%q, %d) UTF-16 len = %d; want %d", tc.input, tc.maxUnits, gotUnits, tc.wantLen)
			}
		})
	}
}
