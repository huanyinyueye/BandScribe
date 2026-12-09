package shared

import (
	"encoding/json"
	"math"
	"math/rand/v2"
	"testing"

	"bandscribe/internal/rat"
	"bandscribe/internal/score"
)

// Failure modes covered: a shifted recording aligned with the wrong sign or
// frame; unrelated audio judged the same; malformed note rows from the server
// accepted; segments landing on the wrong bar, meter or guitar; counts of one
// variant not merged; "apply what most agree on" taking a single vote or a tie.

func TestMatchFindsShiftAndRejectsOtherAudio(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	reference := make([]uint32, 900)
	for index := range reference {
		reference[index] = random.Uint32()
	}
	// The other recording starts 40 frames into the reference, with a few bits flipped.
	other := append([]uint32{}, reference[40:]...)
	for index := range other {
		if random.IntN(10) == 0 {
			other[index] ^= 1 << random.IntN(32)
		}
	}
	alignment := Match(reference, other)
	if !alignment.Same() || math.Abs(alignment.Offset-40*FrameSeconds) > FrameSeconds/2 {
		t.Fatalf("shifted copy: %+v, want offset %.3f", alignment, 40*FrameSeconds)
	}
	unrelated := make([]uint32, 900)
	for index := range unrelated {
		unrelated[index] = random.Uint32()
	}
	if alignment := Match(reference, unrelated); alignment.Same() {
		t.Fatalf("unrelated audio matched: %+v", alignment)
	}
}

func TestNoteRowsFromServerAreChecked(t *testing.T) {
	bad := []string{
		`["0/1","1/2",128,null,null,1,[],[]]`,           // pitch
		`["0/1","1/2",60,3,null,1,[],[]]`,               // string without fret
		`["0/1","0/1",60,null,null,1,[],[]]`,            // zero length
		`["0/1","1/99999",60,null,null,1,[],[]]`,        // off any grid
		`["-1/2","1/2",60,null,null,1,[],[]]`,           // before the bar
		`["0/1","1/2",60,null,null,3,[],[]]`,            // voice
		`["0/1","1/2",60,null,null,1,["teleport"],[]]`,  // technique
		`["0/1","1/2",60,null,null,1,[],["sforzando"]]`, // mark
		`["0/1","1/2",60,null,null,1,[]]`,               // short row
		`["0/1","1/2",60,1,40,1,[],[]]`,                 // fret
	}
	for _, row := range bad {
		var note Note
		if err := json.Unmarshal([]byte(row), &note); err == nil {
			t.Errorf("accepted %s", row)
		}
	}
	good := `["3/2","1/4",62,2,3,2,["bend:4","palm_mute"],["staccato","marcato"]]`
	var note Note
	if err := json.Unmarshal([]byte(good), &note); err != nil {
		t.Fatal(err)
	}
	if again, _ := json.Marshal(note); string(again) != good {
		t.Fatalf("round trip: %s", again)
	}
}

func bar(index int, start, end float64) score.Bar {
	return score.Bar{Index: index, Numerator: 4, Denominator: 4, StartTime: start, EndTime: end, BPM: 120}
}

func note(barIndex, pitch int, pos rat.Q) score.Note {
	return score.Note{Bar: barIndex, Pitch: pitch, PosQ: pos, DurQ: rat.New(1, 1), Voice: 1}
}

func testScores() (*score.Score, *score.Score) {
	bars := []score.Bar{bar(0, 0, 2), bar(1, 2, 4), bar(2, 4, 6)}
	guitars := []score.Track{
		{ID: "g1", Family: "guitar", Kind: "tab", Tuning: []int{64, 59, 55, 50, 45, 40},
			Notes: []score.Note{note(1, 52, rat.Int(0)), note(1, 55, rat.Int(1))}},
		{ID: "g2", Family: "guitar", Kind: "tab", Tuning: []int{64, 59, 55, 50, 45, 40},
			Notes: []score.Note{note(1, 64, rat.Int(0)), note(1, 67, rat.Int(2))}},
	}
	model := &score.Score{Bars: bars, Tracks: guitars}
	edited := &score.Score{Bars: bars, Tracks: append([]score.Track{}, guitars...)}
	return model, edited
}

func group(start float64, model, corrected []Note, count int) Group {
	track := TrackInfo{Family: "guitar", Kind: "tab", Tuning: []int{64, 59, 55, 50, 45, 40}}
	return Group{IDs: []string{"x"}, Count: count, Segment: Segment{Schema: Schema, OffsetRef: [2]float64{start, start + 2},
		Numerator: 4, Denominator: 4, Track: track, Variant: Variant(track, corrected), Model: model, Corrected: corrected}}
}

func TestAlignPlacesSegmentsOnBarAndGuitar(t *testing.T) {
	model, edited := testScores()
	g2Model := barNotes(&model.Tracks[1], 1)
	fixed := []Note{{Pos: rat.Int(0), Dur: rat.New(1, 1), Pitch: 65, Voice: 1}}
	other := []Note{{Pos: rat.Int(0), Dur: rat.New(1, 1), Pitch: 66, Voice: 1}}
	const offset = 0.5 // reference = local + 0.5
	tampered := group(2.5, g2Model, fixed, 1)
	tampered.Segment.Corrected = other
	groups := []Group{
		group(2.53, g2Model, fixed, 1), // bar 1, 30 ms off: fine
		group(2.5, g2Model, fixed, 2),  // same variant: counts merge
		group(2.5, g2Model, other, 1),  // another variant of the same bar
		group(2.6, g2Model, fixed, 1),  // 100 ms off: no bar
		tampered,                       // variant does not match its notes
	}
	wrongMeter := group(2.5, g2Model, fixed, 1)
	wrongMeter.Segment.Numerator = 3
	groups = append(groups, wrongMeter)
	bars, unaligned := Align(model, edited, groups, offset)
	if unaligned != 3 || len(bars) != 1 {
		t.Fatalf("unaligned %d, bars %+v", unaligned, bars)
	}
	got := bars[0]
	if got.Track != "g2" || got.Bar != 1 || len(got.Options) != 2 || got.Options[0].Count != 3 || got.Options[1].Count != 1 {
		t.Fatalf("got %+v", got)
	}
	if got.Options[0].ModelDiffers || got.Options[0].Applied || got.Options[0].Retune {
		t.Fatalf("flags %+v", got.Options[0])
	}
	// No model overlap with either guitar: ambiguous, so hidden.
	stray := group(2.5, []Note{{Pos: rat.Int(3), Dur: rat.New(1, 1), Pitch: 30, Voice: 1}}, fixed, 1)
	if bars, unaligned := Align(model, edited, []Group{stray}, offset); len(bars) != 0 || unaligned != 1 {
		t.Fatalf("stray segment placed: %+v", bars)
	}
}

func TestMajorityNeedsTwoAndAClearLead(t *testing.T) {
	option := func(variant string, count int) Option { return Option{Variant: variant, Count: count} }
	bars := []BarOptions{
		{Track: "g", Bar: 0, Options: []Option{option("a", 1)}},
		{Track: "g", Bar: 1, Options: []Option{option("a", 2), option("b", 2)}},
		{Track: "g", Bar: 2, Options: []Option{option("a", 3), option("b", 1)}},
		{Track: "g", Bar: 3, Options: []Option{{Variant: "a", Count: 4, Applied: true}}},
	}
	picks := Majority(bars)
	if len(picks) != 1 || picks[0].Bar != 2 || picks[0].Options[0].Variant != "a" {
		t.Fatalf("picks %+v", picks)
	}
}
