package notedoc

import "testing"

func TestGraphemeBoundsAfterASCII(t *testing.T) {
	for _, test := range []struct {
		text           string
		at, start, end int
	}{
		{"qa中文", 2, 2, 2},
		{"q👩‍💻", 1, 1, 1},
		{"q́中文", 1, 0, len("q́")},
		{"\u0600q́中文", len("\u0600q"), 0, len("\u0600q́")},
		{"q\u200d👩", 1, 0, len("q\u200d")},
		{"q\u093e文", 1, 0, len("q\u093e")},
	} {
		if start, end := graphemeBounds(test.text, test.at); start != test.start || end != test.end {
			t.Errorf("%q at %d: grapheme %d..%d, want %d..%d", test.text, test.at, start, end, test.start, test.end)
		}
	}
}
