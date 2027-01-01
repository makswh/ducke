package community

import "testing"

func TestSanitizeShareRelPath_ExtendedCases(t *testing.T) {
	cases := []struct {
		in      string
		wantOK  bool
		wantOut string
	}{
		{"game/setup.exe", true, "game/setup.exe"},
		{"Фильмы/Одиссея 2026.mkv", true, "Фильмы/Одиссея 2026.mkv"},
		{"dir/sub.v1/file.tar.gz", true, "dir/sub.v1/file.tar.gz"},
		{"", false, ""},
		{"/etc/passwd", false, ""},
		{`dir\file.txt`, false, ""},
		{"../secret", false, ""},
		{"dir/../secret", false, ""},
		{"dir/./file", false, ""},
		{"dir//file", false, ""},
		{"C:/Windows/win.ini", false, ""},
		{"sub/C:/file.txt", false, ""},
		{"sub/file.txt:ads:$DATA", false, ""},
		{"file\x00.txt", false, ""},
		{"file.txt ", false, ""},
		{"file.txt.", false, ""},
		{"CON", false, ""},
		{"con.txt", false, ""},
		{"CON.tar.gz", false, ""},
		{"NUL.a.b", false, ""},
		{"dir/LPT1 .log", false, ""},
		{"dir/bad<name>.txt", false, ""},
		{"dir/bad*name?.txt", false, ""},
		{"dir/bad|name.txt", false, ""},
		{"dir/bad\"name.txt", false, ""},
		{"dir/bad\nname.txt", false, ""},
	}

	for _, tc := range cases {
		got, err := SanitizeShareRelPath(tc.in)
		if tc.wantOK {
			if err != nil {
				t.Errorf("SanitizeShareRelPath(%q) unexpected error: %v", tc.in, err)
			} else if got != tc.wantOut {
				t.Errorf("SanitizeShareRelPath(%q) = %q, want %q", tc.in, got, tc.wantOut)
			}
		} else {
			if err == nil {
				t.Errorf("SanitizeShareRelPath(%q) expected error, got %q", tc.in, got)
			}
		}
	}
}
