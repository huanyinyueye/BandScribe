package scoreops

import "bandscribe/internal/score"

// SongChords infers the chords of the whole song for a target track (developer tools and the
// chord benchmark). sources limits the tracks read; empty means every pitched track.
func SongChords(sheet *score.Score, trackID string, sources []string) ([]ChordSuggestion, error) {
	track, err := songTrack(sheet, trackID)
	if err != nil {
		return nil, err
	}
	return inferChords(sheet, track, sources, 0, len(sheet.Bars)-1), nil
}
