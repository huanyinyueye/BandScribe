package instrumentsettings

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// Decode is the one parser for documents typed by users and agents (CLI
// `config set`, HTTP PUT); it must refuse anything a job could misread.
func TestDecode(t *testing.T) {
	valid, err := json.Marshal(Defaults())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Decode(bytes.NewReader(valid)); err != nil {
		t.Fatalf("defaults rejected: %v", err)
	}
	edit := func(change func(*Settings)) string {
		s := Defaults()
		change(&s)
		data, _ := json.Marshal(s)
		return string(data)
	}
	family := func(s *Settings, name string) *Instrument {
		for i := range s.Instruments {
			if s.Instruments[i].Family == name {
				return &s.Instruments[i]
			}
		}
		t.Fatalf("no %s", name)
		return nil
	}
	cases := map[string]string{
		"unknown field":   strings.Replace(string(valid), `"version":1`, `"version":1,"extra":true`, 1),
		"trailing value":  string(valid) + "{}",
		"missing family":  edit(func(s *Settings) { s.Instruments = s.Instruments[1:] }),
		"5-string guitar": edit(func(s *Settings) { g := family(s, "guitar"); g.Tuning, g.Strings = "custom", []int{64, 59, 55, 50, 45} }),
		"7-string bass": edit(func(s *Settings) {
			b := family(s, "bass")
			b.Tuning, b.Strings = "custom", []int{48, 43, 38, 33, 28, 23, 18}
		}),
		"ascending strings":     edit(func(s *Settings) { b := family(s, "bass"); b.Tuning, b.Strings = "custom", []int{28, 33, 38, 43} }),
		"strings w/o custom":    edit(func(s *Settings) { family(s, "bass").Strings = []int{43, 38, 33, 28} }),
		"guitar slap":           edit(func(s *Settings) { family(s, "guitar").Techniques["slap"] = Technique{true, 0.5} }),
		"threshold above one":   edit(func(s *Settings) { family(s, "bass").Techniques["slap"] = Technique{true, 1.5} }),
		"bass preset on guitar": edit(func(s *Settings) { family(s, "guitar").Tuning = "bass5_standard" }),
		"capo on drums":         edit(func(s *Settings) { family(s, "drums").Capo = 2 }),
		"drum map on piano":     edit(func(s *Settings) { family(s, "piano").DrumMap = map[string]int{"36": 35} }),
		"drum map key 036":      edit(func(s *Settings) { family(s, "drums").DrumMap["036"] = 36 }),
		"split point on bass":   edit(func(s *Settings) { v := 60; family(s, "bass").SplitPoint = &v }),
	}
	for name, document := range cases {
		if _, err := Decode(strings.NewReader(document)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	fiveString := edit(func(s *Settings) { family(s, "bass").Tuning = "bass5_standard" })
	if _, err := Decode(strings.NewReader(fiveString)); err != nil {
		t.Errorf("5-string bass preset rejected: %v", err)
	}
}
