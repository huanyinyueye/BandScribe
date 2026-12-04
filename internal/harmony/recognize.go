// Package harmony names chords from weighted pitch classes and relates them to a key.
//
// Recognition scores every root and quality in score.ChordQualities against a 12-bin
// pitch-class profile: the energy a chord explains minus the energy it leaves unexplained,
// with penalties for missing chord tones (the fifth is cheap to omit) and for complexity.
// A bass pitch class, when known, decides inversions and slash chords.
package harmony

import (
	"cmp"
	"slices"

	"bandscribe/internal/score"
)

// Profile is the weight of each pitch class (index 0 = C) and the bass pitch class
// (-1 when unknown) over one stretch of music.
type Profile struct {
	Weights [12]float64
	Bass    int
}

func (profile *Profile) Add(other Profile) {
	for index := range profile.Weights {
		profile.Weights[index] += other.Weights[index]
	}
}

func (profile Profile) Total() float64 {
	total := 0.0
	for _, weight := range profile.Weights {
		total += weight
	}
	return total
}

// Candidate is one way to name a profile. Score is roughly 0–1 (1 = every sounding pitch class
// is a chord tone and every chord tone sounds).
type Candidate struct {
	Name    string  `json:"name"`
	Root    int     `json:"root"`
	Suffix  string  `json:"suffix"`
	Bass    int     `json:"bass"`
	Score   float64 `json:"score"`
	Tones   []int   `json:"tones"`
	Roman   string  `json:"roman,omitempty"`
	quality int
}

const (
	presentShare = 0.06 // a chord tone with less than this share of the profile counts as missing
	missingTone  = 0.16
	missingFifth = 0.04
	// Each chord tone beyond a power chord must earn its place: naming a tone gains twice its
	// share (explained instead of unexplained), so a tone needs about toneCost/2 of the profile.
	toneCost       = 0.14
	rootInBass     = 0.15
	rootStrength   = 0.1
	foreignBass    = 0.30 // naming a bass note that is not a chord tone (C/D)
	unexplainedPay = 1.0
)

// Recognize returns up to limit candidates, best first. flats spells roots with flats.
func Recognize(profile Profile, limit int, flats bool) []Candidate {
	total := profile.Total()
	if total <= 0 {
		return nil
	}
	var share [12]float64
	for index, weight := range profile.Weights {
		share[index] = weight / total
	}
	bass := profile.Bass
	if bass >= 0 && share[bass] < presentShare/2 {
		bass = -1
	}
	var candidates []Candidate
	for root := range 12 {
		for qualityIndex, quality := range score.ChordQualities {
			mask := 0
			for _, interval := range quality.Intervals {
				mask |= 1 << ((root + interval) % 12)
			}
			explained, missing := 0.0, 0.0
			for _, interval := range quality.Intervals {
				weight := share[(root+interval)%12]
				explained += weight
				if weight < presentShare {
					if interval == 7 {
						missing += missingFifth
					} else {
						missing += missingTone
					}
				}
			}
			if share[root] < presentShare {
				continue // a chord whose root does not sound is never a guess
			}
			// The strongest pitch class is usually the root (doubled in octaves), which separates
			// C6 from Am7 when the bass is unknown.
			base := explained - unexplainedPay*(1-explained) - missing -
				toneCost*float64(len(quality.Intervals)-2) + rootStrength*share[root]
			candidate := Candidate{Root: root, Suffix: quality.Suffix, Bass: root, quality: qualityIndex}
			for _, interval := range quality.Intervals {
				candidate.Tones = append(candidate.Tones, (root+interval)%12)
			}
			switch {
			case bass < 0 || bass == root:
				candidate.Score = base
				if bass == root {
					candidate.Score += rootInBass
				}
			case mask&(1<<bass) != 0:
				candidate.Bass, candidate.Score = bass, base
			default:
				// Over a foreign bass the bass note is explained by the slash, not the chord.
				candidate.Bass = bass
				candidate.Score = base + 2*unexplainedPay*share[bass] - foreignBass
			}
			candidate.Name = Name(root, quality.Suffix, candidate.Bass, flats)
			candidates = append(candidates, candidate)
		}
	}
	slices.SortStableFunc(candidates, func(left, right Candidate) int {
		return cmp.Or(cmp.Compare(right.Score, left.Score), cmp.Compare(left.quality, right.quality))
	})
	return candidates[:min(limit, len(candidates))]
}

// Name spells root+suffix, adding "/bass" when the bass is not the root.
func Name(root int, suffix string, bass int, flats bool) string {
	name := score.PitchClassName(root, flats) + suffix
	if bass >= 0 && bass != root {
		name += "/" + score.PitchClassName(bass, flats)
	}
	return name
}

// Confidence turns the best two scores into 0–1: a clear, well-explained winner is near 1.
func Confidence(candidates []Candidate) float64 {
	if len(candidates) == 0 {
		return 0
	}
	top := max(0, min(1, candidates[0].Score))
	margin := 1.0
	for _, other := range candidates[1:] {
		if other.Suffix != candidates[0].Suffix || other.Root != candidates[0].Root {
			margin = min(1, (candidates[0].Score-other.Score)/0.15)
			break
		}
	}
	return top * (0.5 + 0.5*max(0, margin))
}
