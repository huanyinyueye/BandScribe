package transcription

type drumKey struct {
	canonical int
	class     string
	foot      bool
}

var drumKeys = map[int]drumKey{
	35: {36, "kick", true}, 36: {36, "kick", true},
	37: {38, "snare", false}, 38: {38, "snare", false}, 40: {38, "snare", false},
	42: {42, "hihat", false}, 44: {44, "hihat", true}, 46: {46, "hihat", false},
	41: {43, "tom", false}, 43: {43, "tom", false},
	45: {47, "tom", false}, 47: {47, "tom", false},
	48: {50, "tom", false}, 50: {50, "tom", false},
	49: {49, "cymbal", false}, 57: {49, "cymbal", false},
	51: {51, "cymbal", false}, 53: {51, "cymbal", false}, 59: {51, "cymbal", false},
	52: {52, "cymbal", false}, 55: {55, "cymbal", false},
}

func CanonicalDrum(note Note) (Note, bool) {
	key, exists := drumKeys[note.Pitch]
	if exists {
		note.Pitch = key.canonical
		note.Instrument = "drums"
	}
	return note, exists
}

func cleanDrums(notes []Note) []Note {
	if notes == nil {
		return nil
	}
	out := make([]Note, 0, len(notes))
	for _, note := range notes {
		if canonical, valid := CanonicalDrum(note); valid {
			out = append(out, canonical)
		}
	}
	return out
}

func VoteDrums(detailed, coarse []Note, tolerance float64, dropUnconfirmed bool) ([]Note, ConsensusStats, int) {
	primary, secondary := cleanDrums(detailed), cleanDrums(coarse)
	discarded := len(detailed) + len(coarse) - len(primary) - len(secondary)
	if primary == nil {
		out, stats := singleOpinion(secondary)
		return out, stats, discarded
	}
	if secondary == nil {
		out, stats := singleOpinion(primary)
		return out, stats, discarded
	}
	pairs := match(primary, secondary, tolerance, func(first, second Note) bool {
		return drumKeys[first.Pitch].class == drumKeys[second.Pitch].class
	}, true)
	out, stats := combine(primary, secondary, pairs, tolerance, dropUnconfirmed, true, ConsensusOptions{})
	return out, stats, discarded
}

func FlagLimbOverload(notes []Note, window float64) []Note {
	out := make([]Note, len(notes))
	copy(out, notes)
	Sort(out)
	for start, end := 0, 0; start < len(out); start = end {
		end = start + 1
		for end < len(out) && out[end].Onset-out[start].Onset <= window {
			end++
		}
		feet := 0
		for _, note := range out[start:end] {
			if drumKeys[note.Pitch].foot {
				feet++
			}
		}
		if feet > 2 || end-start-feet > 2 {
			for index := start; index < end; index++ {
				out[index] = out[index].Flagged("limb-overload")
			}
		}
	}
	return out
}
