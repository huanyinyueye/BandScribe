package scoreops

import (
	"slices"

	"bandscribe/internal/rat"
	"bandscribe/internal/score"
)

// handSpan is how many frets a fretting hand reaches without shifting position.
const handSpan = 4

type noteSpan struct {
	index      int
	start, end rat.Q
}

// separateStrings keeps a new fingering playable: tab.Assign groups notes by onset only, so a
// note can land on a string where an earlier, different note still rings, which Guitar Pro
// cannot hold (one note per string per beat). Such a note moves to the nearest free string that
// reaches it; when none does, the ringing note ends where the new one starts, as a fresh pick on
// the same string stops it. Same-pitch re-attacks stay as they are.
func separateStrings(track *score.Track, bars []score.Bar, tuning []int, maxFret int) {
	var spans []noteSpan
	for index, note := range track.Notes {
		if note.String != nil && note.Fret != nil {
			start := bars[note.Bar].StartQ.Add(note.PosQ)
			spans = append(spans, noteSpan{index, start, start.Add(note.DurQ)})
		}
	}
	slices.SortStableFunc(spans, func(left, right noteSpan) int { return left.start.Cmp(right.start) })
	// Every note still sounding on each string; a re-attack of the same pitch does not end the
	// earlier note, so one string can hold several.
	ringing := make(map[int][]*noteSpan, len(tuning))
	for position := range spans {
		current := &spans[position]
		note := &track.Notes[current.index]
		conflicts := func(string int) []*noteSpan {
			var found []*noteSpan
			for _, other := range ringing[string] {
				if current.start.Less(other.end) && track.Notes[other.index].Pitch != note.Pitch {
					found = append(found, other)
				}
			}
			return found
		}
		if blocking := conflicts(*note.String); len(blocking) > 0 {
			best, bestDistance := 0, 0
			for candidate := 1; candidate <= len(tuning); candidate++ {
				fret := note.Pitch - tuning[candidate-1]
				if fret < 0 || fret > maxFret || len(conflicts(candidate)) > 0 || stringTaken(track, spans, position, candidate) {
					continue
				}
				if distance := absInt(fret - *note.Fret); best == 0 || distance < bestDistance {
					best, bestDistance = candidate, distance
				}
			}
			// A player keeps the hand where it is: switch strings only within reach, otherwise
			// pick the new note on the same string and let it cut the ringing one.
			earlier := slices.ContainsFunc(blocking, func(previous *noteSpan) bool { return previous.start.Less(current.start) })
			if best != 0 && earlier && bestDistance > handSpan {
				best = 0
			}
			if best != 0 {
				note.String, note.Fret = new(best), new(note.Pitch-tuning[best-1])
			} else if !slices.ContainsFunc(blocking, func(previous *noteSpan) bool { return previous.start.Less(current.start) }) {
				// Struck together with a note that needs the same string and no other string
				// reaches it: move it by an octave onto a free string and leave it for review.
				for _, shift := range []int{12, -12, 24, -24} {
					pitch := note.Pitch + shift
					for candidate := 1; candidate <= len(tuning) && best == 0; candidate++ {
						if fret := pitch - tuning[candidate-1]; fret >= 0 && fret <= maxFret &&
							!stringTaken(track, spans, position, candidate) && len(conflicts(candidate)) == 0 {
							best = candidate
						}
					}
					if best != 0 {
						note.Pitch, note.String, note.Fret = pitch, new(best), new(pitch-tuning[best-1])
						note.LowConf, note.Conf = true, min(note.Conf, 0.2)
						break
					}
				}
			} else {
				for _, previous := range blocking {
					if previous.start.Less(current.start) {
						track.Notes[previous.index].DurQ = current.start.Sub(previous.start)
						previous.end = current.start
					}
				}
			}
		}
		active := ringing[*note.String][:0]
		for _, other := range ringing[*note.String] {
			if current.start.Less(other.end) {
				active = append(active, other)
			}
		}
		ringing[*note.String] = append(active, current)
	}
}

// stringTaken reports whether another note with the same onset as spans[position] uses the string.
func stringTaken(track *score.Track, spans []noteSpan, position, string int) bool {
	for _, step := range []int{-1, 1} {
		for index := position + step; index >= 0 && index < len(spans) && spans[index].start.Equal(spans[position].start); index += step {
			if note := track.Notes[spans[index].index]; note.String != nil && *note.String == string {
				return true
			}
		}
	}
	return false
}
