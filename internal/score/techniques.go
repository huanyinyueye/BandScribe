package score

import (
	"fmt"
	"math"
)

type TechniqueKind string

const (
	Bend               TechniqueKind = "bend"
	BendRelease        TechniqueKind = "bend_release"
	PreBend            TechniqueKind = "pre_bend"
	PreBendRelease     TechniqueKind = "pre_bend_release"
	SlideUp            TechniqueKind = "slide_up"
	SlideDown          TechniqueKind = "slide_down"
	SlideInBelow       TechniqueKind = "slide_in_below"
	SlideInAbove       TechniqueKind = "slide_in_above"
	SlideOutUp         TechniqueKind = "slide_out_up"
	SlideOutDown       TechniqueKind = "slide_out_down"
	HammerOn           TechniqueKind = "hammer_on"
	PullOff            TechniqueKind = "pull_off"
	NaturalHarmonic    TechniqueKind = "natural_harmonic"
	ArtificialHarmonic TechniqueKind = "artificial_harmonic"
	Vibrato            TechniqueKind = "vibrato"
	WideVibrato        TechniqueKind = "wide_vibrato"
	PalmMute           TechniqueKind = "palm_mute"
	GhostNote          TechniqueKind = "ghost_note"
	LetRing            TechniqueKind = "let_ring"
	DeadNote           TechniqueKind = "dead_note"
	Tap                TechniqueKind = "tap"
)

type Technique struct {
	Kind         TechniqueKind `json:"kind"`
	QuarterTones int           `json:"quarter_tones,omitempty"`
}

type TechniqueCandidate struct {
	Technique
	Confidence float64 `json:"confidence"`
	Source     string  `json:"source"`
}

type BendPoint struct {
	Position     int
	QuarterTones int
}

func (tech Technique) BendPoints() []BendPoint {
	switch tech.Kind {
	case Bend:
		return []BendPoint{{0, 0}, {60, tech.QuarterTones}}
	case BendRelease:
		return []BendPoint{{0, 0}, {30, tech.QuarterTones}, {60, 0}}
	case PreBend:
		return []BendPoint{{0, tech.QuarterTones}, {60, tech.QuarterTones}}
	case PreBendRelease:
		return []BendPoint{{0, tech.QuarterTones}, {60, 0}}
	}
	return nil
}

func (kind TechniqueKind) group() string {
	switch kind {
	case Bend, BendRelease, PreBend, PreBendRelease:
		return "bend"
	case SlideUp, SlideDown, SlideOutUp, SlideOutDown:
		return "outgoing slide"
	case SlideInBelow, SlideInAbove:
		return "incoming slide"
	case HammerOn, PullOff:
		return "hammer-on or pull-off"
	case NaturalHarmonic, ArtificialHarmonic:
		return "harmonic"
	case Vibrato, WideVibrato:
		return "vibrato"
	case PalmMute, GhostNote, LetRing, DeadNote, Tap:
		return string(kind)
	}
	return ""
}

func (kind TechniqueKind) SupportsTrack(track *Track) bool {
	return kind == GhostNote || kind == DeadNote && track.Kind != "drums" ||
		(kind == Vibrato || kind == WideVibrato) && track.Kind != "drums" || kind.group() != "" && track.Kind == "tab"
}

func ValidateTechniques(techniques []Technique) error {
	groups := make(map[string]bool, len(techniques))
	for _, tech := range techniques {
		group := tech.Kind.group()
		if group == "" {
			return fmt.Errorf("unknown technique %q", tech.Kind)
		}
		if groups[group] {
			return fmt.Errorf("only one %s technique is allowed per note", group)
		}
		groups[group] = true
		if group == "bend" {
			if tech.QuarterTones < 1 || tech.QuarterTones > 16 {
				return fmt.Errorf("bend quarter_tones must be between 1 and 16")
			}
		} else if tech.QuarterTones != 0 {
			return fmt.Errorf("quarter_tones is only valid for a bend")
		}
	}
	return nil
}

func ValidateTechniqueCandidates(candidates []TechniqueCandidate) error {
	for _, candidate := range candidates {
		if err := ValidateTechniques([]Technique{candidate.Technique}); err != nil {
			return err
		}
		if math.IsNaN(candidate.Confidence) || candidate.Confidence < 0 || candidate.Confidence > 1 || candidate.Source == "" {
			return fmt.Errorf("technique candidate requires a source and confidence between 0 and 1")
		}
	}
	return nil
}

func (tech Technique) SlideOutFlags() byte {
	switch tech.Kind {
	case SlideUp, SlideDown:
		return 2
	case SlideOutDown:
		return 4
	case SlideOutUp:
		return 8
	case SlideInBelow:
		return 16
	case SlideInAbove:
		return 32
	}
	return 0
}
