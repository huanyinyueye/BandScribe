package gp5

import (
	"bandscribe/internal/layout"
	"bandscribe/internal/score"
)

func beatTap(beat *layout.Beat) bool {
	for _, note := range beat.Notes {
		if beat.IsTied(note) {
			continue
		}
		for _, tech := range note.Techniques {
			if tech.Kind == score.Tap {
				return true
			}
		}
	}
	return false
}

type noteEffects struct {
	primary, secondary byte
	ghost, dead        bool
	bend               []score.BendPoint
	slides             byte
	harmonic           score.TechniqueKind
	grace              []byte // GP5 grace-note record, see graceEffect
}

func effectsFor(beat *layout.Beat, note *score.Note) noteEffects {
	var effects noteEffects
	if beat.IsTied(note) {
		return effects
	}
	if beat.Articulations(note).Staccato {
		effects.secondary |= 1
	}
	for _, tech := range note.Techniques {
		effects.slides |= tech.SlideOutFlags()
		switch tech.Kind {
		case score.Bend, score.BendRelease, score.PreBend, score.PreBendRelease:
			effects.primary |= 1
			effects.bend = tech.BendPoints()
		case score.HammerOn, score.PullOff:
			effects.primary |= 2
		case score.LetRing:
			effects.primary |= 8
		case score.PalmMute:
			effects.secondary |= 2
		case score.NaturalHarmonic, score.ArtificialHarmonic:
			effects.secondary |= 16
			effects.harmonic = tech.Kind
		case score.Vibrato:
			effects.secondary |= 64
		case score.GhostNote:
			effects.ghost = true
		case score.DeadNote:
			effects.dead = true
		}
	}
	if effects.slides != 0 {
		effects.secondary |= 8
	}
	return effects
}

func (w *writer) writeNoteEffects(effects noteEffects, pitch int) {
	w.raw([]byte{effects.primary, effects.secondary})
	if len(effects.bend) != 0 {
		kind := byte(1)
		if len(effects.bend) == 3 {
			kind = 2
		} else if effects.bend[0].QuarterTones != 0 {
			kind = 4
			if effects.bend[1].QuarterTones == 0 {
				kind = 5
			}
		}
		w.raw([]byte{kind})
		peak := 0
		for _, point := range effects.bend {
			peak = max(peak, point.QuarterTones)
		}
		w.i32(int64(peak * 25))
		w.i32(int64(len(effects.bend)))
		for _, point := range effects.bend {
			w.i32(int64(point.Position))
			w.i32(int64(point.QuarterTones * 25))
			w.raw([]byte{0})
		}
	}
	w.raw(effects.grace)
	if effects.slides != 0 {
		w.raw([]byte{effects.slides})
	}
	switch effects.harmonic {
	case score.NaturalHarmonic:
		w.raw([]byte{1})
	case score.ArtificialHarmonic:
		w.raw([]byte{2, byte(pitch % 12), 0, 1})
	}
}
