// Package drumkit is the default drum notation: which General MIDI key is which kit piece, how
// each piece is written on the five-line percussion staff, which limb plays it, and the drum
// articulations (ghost, accent, flam, choke) every exporter and the revision API share.
//
// Score notes on a drum track keep the GM percussion key in Pitch. Per-user remapping of
// detected keys stays in instrumentsettings.Instrument.DrumMap and is applied at transcription
// time; this package only describes the kit that the mapped keys land on.
package drumkit

import (
	"slices"

	"bandscribe/internal/layout"
	"bandscribe/internal/rat"
	"bandscribe/internal/score"
)

type Limb string

const (
	Hand Limb = "hand"
	Foot Limb = "foot"
)

// Piece is one playable sound of the default kit.
type Piece struct {
	ID    string `json:"id"`
	Pitch int    `json:"pitch"` // GM percussion key stored in score notes
	Name  string `json:"name"`  // Traditional Chinese label for the UI
	Group string `json:"group"` // kick, snare, hihat, tom, cymbal (the transcription classes)
	Limb  Limb   `json:"limb"`
	// StaffLine is Guitar Pro 7's percussion staff position: 0 is the top line (F5) and each
	// step down is one diatonic step lower. MusicXML display positions derive from it.
	StaffLine int    `json:"staff_line"`
	Notehead  string `json:"notehead"`           // MusicXML notehead, "" = normal
	ChokeID   int    `json:"choke_id,omitempty"` // Guitar Pro articulation for a choked hit, 0 = cannot choke
}

// Kit is the default GM drum kit in display order. The staff lines and choke articulations
// are the ones of Guitar Pro 7's "Drums" instrument set (internal/export/gp tables).
var Kit = []Piece{
	{ID: "kick", Pitch: 36, Name: "大鼓", Group: "kick", Limb: Foot, StaffLine: 7},
	{ID: "kick_2", Pitch: 35, Name: "第二大鼓", Group: "kick", Limb: Foot, StaffLine: 8},
	{ID: "snare", Pitch: 38, Name: "小鼓", Group: "snare", Limb: Hand, StaffLine: 3},
	{ID: "side_stick", Pitch: 37, Name: "小鼓邊擊", Group: "snare", Limb: Hand, StaffLine: 3, Notehead: "x"},
	{ID: "hihat_closed", Pitch: 42, Name: "閉合 Hi-hat", Group: "hihat", Limb: Hand, StaffLine: -1, Notehead: "x"},
	{ID: "hihat_open", Pitch: 46, Name: "開放 Hi-hat", Group: "hihat", Limb: Hand, StaffLine: -1, Notehead: "circle-x"},
	{ID: "hihat_pedal", Pitch: 44, Name: "踩鈸（腳踏 Hi-hat）", Group: "hihat", Limb: Foot, StaffLine: 9, Notehead: "x"},
	{ID: "tom_high", Pitch: 50, Name: "高音通鼓", Group: "tom", Limb: Hand, StaffLine: 1},
	{ID: "tom_high_mid", Pitch: 48, Name: "中高音通鼓", Group: "tom", Limb: Hand, StaffLine: 2},
	{ID: "tom_mid", Pitch: 47, Name: "中音通鼓", Group: "tom", Limb: Hand, StaffLine: 4},
	{ID: "tom_low", Pitch: 45, Name: "低音通鼓", Group: "tom", Limb: Hand, StaffLine: 5},
	{ID: "tom_floor", Pitch: 43, Name: "落地通鼓", Group: "tom", Limb: Hand, StaffLine: 6},
	{ID: "crash", Pitch: 49, Name: "碎音鈸", Group: "cymbal", Limb: Hand, StaffLine: -2, Notehead: "x", ChokeID: 97},
	{ID: "crash_2", Pitch: 57, Name: "第二碎音鈸", Group: "cymbal", Limb: Hand, StaffLine: -1, Notehead: "x", ChokeID: 98},
	{ID: "ride", Pitch: 51, Name: "疊音鈸", Group: "cymbal", Limb: Hand, StaffLine: 0, Notehead: "x", ChokeID: 94},
	{ID: "ride_bell", Pitch: 53, Name: "疊音鈸鈴", Group: "cymbal", Limb: Hand, StaffLine: 0, Notehead: "diamond"},
	{ID: "china", Pitch: 52, Name: "中國鈸", Group: "cymbal", Limb: Hand, StaffLine: -3, Notehead: "x", ChokeID: 96},
	{ID: "splash", Pitch: 55, Name: "水鈸", Group: "cymbal", Limb: Hand, StaffLine: -2, Notehead: "x", ChokeID: 95},
}

// aliases are GM keys that have no piece of their own in the default kit.
var aliases = map[int]int{40: 38, 41: 43, 59: 51}

// ByPitch returns the kit piece a GM key is written as.
func ByPitch(pitch int) (Piece, bool) {
	if alias, ok := aliases[pitch]; ok {
		pitch = alias
	}
	index := slices.IndexFunc(Kit, func(piece Piece) bool { return piece.Pitch == pitch })
	if index < 0 {
		return Piece{}, false
	}
	return Kit[index], true
}

// ByID returns the kit piece with this ID.
func ByID(id string) (Piece, bool) {
	index := slices.IndexFunc(Kit, func(piece Piece) bool { return piece.ID == id })
	if index < 0 {
		return Piece{}, false
	}
	return Kit[index], true
}

var diatonic = [7]string{"C", "D", "E", "F", "G", "A", "B"}

// Display is the MusicXML display step and octave of a piece on the percussion clef.
func (piece Piece) Display() (string, int) {
	index := 5*7 + 3 - piece.StaffLine // F5 is the top line
	return diatonic[index%7], index / 7
}

// Voice is the notation voice of a piece: hands in voice 1 (stems up), feet in voice 2.
func (piece Piece) Voice() int {
	if piece.Limb == Foot {
		return 2
	}
	return 1
}

const (
	flamFlag  = "flam"
	chokeFlag = "choke"
)

// Marks are the drum articulations of one hit.
type Marks struct {
	Ghost  bool         `json:"ghost"`
	Accent score.Accent `json:"accent"`
	Flam   bool         `json:"flam"`
	Choke  bool         `json:"choke"`
}

// MarksOf reads the drum articulations of a note. Ghost is the shared ghost_note technique and
// accent the shared articulation flags, so other editors and exporters see the same marks.
func MarksOf(note *score.Note) Marks {
	return Marks{
		Ghost: slices.ContainsFunc(note.Techniques, func(tech score.Technique) bool {
			return tech.Kind == score.GhostNote
		}),
		Accent: note.Articulations().Accent,
		Flam:   slices.Contains(note.Flags, flamFlag),
		Choke:  slices.Contains(note.Flags, chokeFlag),
	}
}

// SetMarks replaces the drum articulations of a note and keeps every other flag and technique.
func SetMarks(note *score.Note, marks Marks) {
	techniques := slices.DeleteFunc(slices.Clone(note.Techniques), func(tech score.Technique) bool {
		return tech.Kind == score.GhostNote
	})
	if marks.Ghost {
		techniques = append(techniques, score.Technique{Kind: score.GhostNote})
	}
	note.Techniques = nil
	if len(techniques) != 0 {
		note.Techniques = techniques
	}
	articulations := note.Articulations()
	articulations.Accent = marks.Accent
	note.SetArticulations(articulations)
	note.Flags = slices.DeleteFunc(note.Flags, func(flag string) bool { return flag == flamFlag || flag == chokeFlag })
	if marks.Flam {
		note.Flags = append(note.Flags, flamFlag)
	}
	if marks.Choke {
		note.Flags = append(note.Flags, chokeFlag)
	}
}

// Voiced returns the drum track with hands in voice 1 and feet in voice 2. Other tracks, and
// drums imported from a reference score (which carry their own voices), come back unchanged.
//
// A drum hit has no length of its own, so each one is written up to the next hit of its voice,
// cut to a note value its beat's grid can show. Without this a hit snapped forward from a
// triplet beat onto a straight beat kept its 1/3 length and overfilled the bar.
func Voiced(track *score.Track, bars []score.Bar) *score.Track {
	if track.Kind != "drums" || track.Info["imported_drums"] == true {
		return track
	}
	out := *track
	out.Notes = slices.Clone(track.Notes)
	starts := make([]rat.Q, len(out.Notes))
	order := make([]int, len(out.Notes))
	for index := range out.Notes {
		note := &out.Notes[index]
		note.Voice = 1
		if piece, ok := ByPitch(note.Pitch); ok {
			note.Voice = piece.Voice()
		}
		order[index] = index
		if note.Bar >= 0 && note.Bar < len(bars) {
			starts[index] = bars[note.Bar].StartQ.Add(note.PosQ)
		}
	}
	if len(bars) == 0 {
		return &out
	}
	slices.SortStableFunc(order, func(a, b int) int { return starts[a].Cmp(starts[b]) })
	end := bars[len(bars)-1].EndQ()
	for _, voice := range []int{1, 2} {
		following, group := end, end // the next later hit of this voice, and the current hit time
		for position := len(order) - 1; position >= 0; position-- {
			index := order[position]
			note := &out.Notes[index]
			if note.Voice != voice || note.Bar < 0 || note.Bar >= len(bars) {
				continue
			}
			start := starts[index]
			if start.Less(group) {
				following, group = group, start
			}
			if start.Less(following) {
				bar := bars[note.Bar]
				cell := note.PosQ.Div(bar.BeatQ()).Floor()
				cellEnd := bar.StartQ.Add(rat.Int(cell + 1).Mul(bar.BeatQ()))
				grid, ok := track.Grid[[2]int{bar.Index, int(cell)}]
				if !ok {
					grid = layout.DefaultGrid(bar.Denominator)
				}
				unit := rat.New(1, 8) // the straight-beat resolution of internal/layout
				if grid == 3 || grid == 6 {
					unit = bar.BeatQ().Div(rat.Int(int64(grid)))
				}
				length := rat.Min(rat.Min(note.DurQ, following.Sub(start)), cellEnd.Sub(start))
				if snapped := rat.Int(length.Div(unit).Floor()).Mul(unit); snapped.N > 0 {
					length = snapped
				}
				note.DurQ = length
			}
		}
	}
	return &out
}

// GPArticulation is the Guitar Pro 7 articulation (input MIDI number) of a drum hit.
func GPArticulation(note *score.Note) int {
	piece, ok := ByPitch(note.Pitch)
	if !ok {
		return note.Pitch
	}
	if piece.ChokeID != 0 && slices.Contains(note.Flags, chokeFlag) {
		return piece.ChokeID
	}
	return piece.Pitch
}

// HasFlam reports whether a drum hit is played as a flam (one grace stroke before it).
func HasFlam(note *score.Note) bool {
	return slices.Contains(note.Flags, flamFlag)
}

// Count is the number of hits per piece (and per articulation) on a drum track.
type Count struct {
	Piece
	Hits   int `json:"hits"`
	Ghost  int `json:"ghost"`
	Accent int `json:"accent"`
	Flam   int `json:"flam"`
	Choke  int `json:"choke"`
	Low    int `json:"low_confidence"`
}

// Counts lists every kit piece with its hits on the track, then any unknown GM keys.
func Counts(track *score.Track) []Count {
	counts := make([]Count, len(Kit))
	for index, piece := range Kit {
		counts[index].Piece = piece
	}
	for index := range track.Notes {
		note := &track.Notes[index]
		piece, ok := ByPitch(note.Pitch)
		if !ok {
			piece = Piece{ID: "unknown", Pitch: note.Pitch, Name: "其他打擊音", Limb: Hand, StaffLine: 3}
		}
		at := slices.IndexFunc(counts, func(count Count) bool { return count.ID == piece.ID && count.Pitch == piece.Pitch })
		if at < 0 {
			counts = append(counts, Count{Piece: piece})
			at = len(counts) - 1
		}
		count := &counts[at]
		marks := MarksOf(note)
		count.Hits++
		count.Ghost += boolInt(marks.Ghost)
		count.Accent += boolInt(marks.Accent != score.NoAccent)
		count.Flam += boolInt(marks.Flam)
		count.Choke += boolInt(marks.Choke)
		count.Low += boolInt(note.LowConf)
	}
	return counts
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}
