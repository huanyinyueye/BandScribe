package harmony

import "testing"

func profile(bass int, classes ...int) Profile {
	result := Profile{Bass: bass}
	for _, class := range classes {
		result.Weights[class%12]++
	}
	return result
}

func TestRecognize(t *testing.T) {
	cases := []struct {
		profile Profile
		want    string
	}{
		{profile(0, 0, 4, 7), "C"},
		{profile(9, 9, 0, 4, 7), "Am7"},
		{profile(0, 0, 4, 7, 9), "C6"},
		{profile(4, 0, 4, 7), "C/E"},         // inversion
		{profile(6, 6, 0, 4, 7), "C/F#"},     // foreign bass
		{profile(0, 0, 4, 10), "C7"},         // fifth omitted
		{profile(4, 4, 11, 4, 11), "E5"},     // power chord
		{profile(7, 7, 0, 2, 5), "G7sus4"},   // missing fifth, sus
		{profile(-1, 2, 5, 9, 0, 4), "Dm9"},  // no bass: strongest-free tie goes to the simpler spelling
		{profile(5, 5, 9, 0, 4, 7), "Fmaj9"}, // extension
		{profile(11, 11, 2, 5, 9), "Bm7b5"},
	}
	for _, test := range cases {
		got := Recognize(test.profile, 1, false)
		if len(got) == 0 || got[0].Name != test.want {
			t.Errorf("Recognize(%v) = %v, want %s", test.profile, got, test.want)
		}
	}
}

func TestRoman(t *testing.T) {
	c, a := Key{0, "major"}, Key{9, "minor"}
	cases := []struct {
		name string
		key  Key
		want string
	}{
		{"C", c, "I"}, {"Dm7", c, "ii7"}, {"G7", c, "V7"}, {"Bm7b5", c, "viiø7"},
		{"D7", c, "V7/V"}, {"E", c, "V/vi"}, {"A7", c, "V7/ii"}, {"Bb", c, "♭VII"}, {"Ab", c, "♭VI"},
		{"Fm", c, "iv"}, {"C/E", c, "I"},
		{"Am", a, "i"}, {"E7", a, "V7"}, {"G", a, "VII"}, {"F", a, "VI"}, {"Bdim", a, "ii°"},
		{"C", a, "III"}, {"B7", a, "V7/V"},
	}
	for _, test := range cases {
		if got := Roman(test.name, test.key); got != test.want {
			t.Errorf("Roman(%q, %v) = %q, want %q", test.name, test.key, got, test.want)
		}
	}
}
