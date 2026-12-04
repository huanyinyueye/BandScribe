package transcription

import (
	"cmp"
	"slices"
)

type Note struct {
	Onset      float64  `json:"onset"`
	Offset     float64  `json:"offset"`
	Pitch      int      `json:"pitch"`
	Velocity   int      `json:"velocity"`
	Confidence float64  `json:"conf"`
	Sources    []string `json:"sources"`
	Instrument string   `json:"instrument"`
	String     *int     `json:"string"`
	Fret       *int     `json:"fret"`
	Flags      []string `json:"flags"`
	// Part is 1 or 2 when the guitar stem was split into its left and right
	// parts (internal/stereo) and the note was transcribed from that part.
	Part int `json:"part,omitempty"`
}

func (note Note) Duration() float64 {
	return note.Offset - note.Onset
}

func (note Note) WithConfidence(confidence float64) Note {
	note.Confidence = min(1, max(0, confidence))
	return note
}

func (note Note) Flagged(flags ...string) Note {
	note.Flags = appendUnique(note.Flags, flags)
	return note
}

func appendUnique(existing, extra []string) []string {
	result := make([]string, 0, len(existing)+len(extra))
	for _, flag := range existing {
		if !slices.Contains(result, flag) {
			result = append(result, flag)
		}
	}
	for _, flag := range extra {
		if !slices.Contains(result, flag) {
			result = append(result, flag)
		}
	}
	return result
}

func compareOnset(first, second Note) int {
	return cmp.Compare(first.Onset, second.Onset)
}

func Sort(notes []Note) {
	slices.SortStableFunc(notes, func(first, second Note) int {
		return cmp.Or(compareOnset(first, second), cmp.Compare(first.Pitch, second.Pitch),
			cmp.Compare(first.Offset, second.Offset))
	})
}
