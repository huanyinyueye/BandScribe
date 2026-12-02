package score

// SplitPitch is the lowest pitch (G3) of the upper guitar part: the rhythm
// guitar's power chords and palm-muted riffs sit under it, riffs over the
// chords and lead lines above it.
const SplitPitch = 55

// SplitRegister divides the notes of a combined guitar part between a low
// part and an upper part by register, beat by beat. In a chord the notes
// more than a fifth above its lowest note and at or above SplitPitch go up,
// and a chord whose lowest note is well above SplitPitch goes up whole; a
// single note goes by its own pitch. On three Roselia recordings with Guitar
// Pro references this put 88–93% of the correctly transcribed notes in the
// right part (docs/e2e/2026-12-02-guitar-split). It cannot tell two guitars
// in the same register apart, and it splits a single guitar that plays both
// chords and high lines, so callers only split on request.
func SplitRegister(notes []Note) (low, high []Note) {
	type beat struct {
		bar int
		pos string
	}
	lowest := map[beat]int{}
	size := map[beat]int{}
	for _, note := range notes {
		key := beat{note.Bar, note.PosQ.String()}
		if current, seen := lowest[key]; !seen || note.Pitch < current {
			lowest[key] = note.Pitch
		}
		size[key]++
	}
	for _, note := range notes {
		key := beat{note.Bar, note.PosQ.String()}
		bottom := lowest[key]
		upper := note.Pitch >= SplitPitch
		if size[key] > 1 {
			upper = (note.Pitch > bottom+7 && note.Pitch >= SplitPitch) || bottom >= SplitPitch+5
		}
		if upper {
			high = append(high, note)
		} else {
			low = append(low, note)
		}
	}
	return low, high
}
