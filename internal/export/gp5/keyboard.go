package gp5

import "bandscribe/internal/score"

// splitHands writes each grand-staff track as two GP5 tracks, since GP5 has one staff per track.
// GP5 has no sustain pedal or display transposition, so those stay in the .gp and MusicXML files.
func splitHands(s *score.Score) *score.Score {
	split, grand := score.SplitGrandStaves(s)
	for _, index := range grand {
		split.Tracks[index].Name += " RH"
		split.Tracks[index+1].Name += " LH"
	}
	return split
}
