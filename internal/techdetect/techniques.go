package techdetect

import (
	"math"
	"sort"

	"bandscribe/internal/score"
)

type contourPoint struct {
	position   float64
	pitch      float64
	confidence float64
}

func (evidence *Evidence) Candidates(track score.Track, audioStart float64) [][]score.TechniqueCandidate {
	candidates := make([][]score.TechniqueCandidate, len(track.Notes))
	if evidence == nil || track.Kind != "tab" || (track.Family != "guitar" && track.Family != "bass") {
		return candidates
	}
	order := make([]int, len(track.Notes))
	for index := range order {
		order[index] = index
	}
	sort.SliceStable(order, func(left, right int) bool {
		return track.Notes[order[left]].Onset < track.Notes[order[right]].Onset
	})
	for position, index := range order {
		note := track.Notes[index]
		start, end := note.Onset-audioStart, note.Offset-audioStart
		if note.Pitch < firstPitch || note.Pitch >= firstPitch+pitchBins || end <= 0 || end-start < .045 {
			continue
		}
		if mark, ok := evidence.dampedNote(note.Pitch, start, end); ok {
			candidates[index] = append(candidates[index], mark)
		}
		next := followingNote(track.Notes, order, position)
		if slide, ok := evidence.slide(note, next, audioStart); ok {
			candidates[index] = append(candidates[index], slide)
			continue
		}
		if technique, ok := inflection(evidence.ridge(start+.014, end, note.Pitch-2, note.Pitch+4, float64(note.Pitch)), note.Pitch); ok {
			candidates[index] = append(candidates[index], technique)
		}
		if next != nil && next.Pitch != note.Pitch && sameString(note, *next) && math.Abs(next.Onset-note.Offset) <= .065 {
			first, second := evidence.onset(note.Pitch, start), evidence.onset(next.Pitch, next.Onset-audioStart)
			interval := math.Abs(float64(next.Pitch - note.Pitch))
			target := evidence.ridge(next.Onset-audioStart, min(next.Offset, next.Onset+.09)-audioStart,
				next.Pitch-1, next.Pitch+1, float64(next.Pitch))
			if interval <= 4 && first >= .38 && second <= .27 && len(target) >= 4 &&
				math.Abs(meanPitch(target)-float64(next.Pitch)) <= .35 {
				kind := score.HammerOn
				if next.Pitch < note.Pitch {
					kind = score.PullOff
				}
				candidates[index] = append(candidates[index], candidate(kind, 0, .40+.4*(first-second)))
			}
		}
	}
	return candidates
}

func (evidence *Evidence) dampedNote(pitch int, start, end float64) (score.TechniqueCandidate, bool) {
	if end-start > .22 || evidence.onset(pitch, start) < .45 {
		return score.TechniqueCandidate{}, false
	}
	bin := binsPerNote * (pitch - firstPitch)
	power := func(from, to float64) (peak float64) {
		for frame, last := evidence.frame(start+from), evidence.frame(start+to); frame < last; frame++ {
			for offset := max(0, bin-1); offset <= min(contourBins-1, bin+1); offset++ {
				peak = max(peak, float64(evidence.contour[frame*contourBins+offset]))
			}
		}
		return peak
	}
	attack, decay := power(.02, .065), power(.085, .12)
	if attack < .37 || decay >= attack*.58 {
		return score.TechniqueCandidate{}, false
	}
	return candidate(score.PalmMute, 0, .23+.30*(1-decay/attack)), true
}

func followingNote(notes []score.Note, order []int, position int) *score.Note {
	current := notes[order[position]]
	for nextPosition := position + 1; nextPosition < len(order); nextPosition++ {
		next := &notes[order[nextPosition]]
		if next.Onset > current.Offset+.14 {
			break
		}
		if next.Onset-current.Onset < .028 {
			continue
		}
		if sameString(current, *next) {
			return next
		}
	}
	return nil
}

func sameString(first, second score.Note) bool {
	return first.String != nil && second.String != nil && *first.String == *second.String
}

func candidate(kind score.TechniqueKind, amount int, confidence float64) score.TechniqueCandidate {
	return score.TechniqueCandidate{
		Technique:  score.Technique{Kind: kind, QuarterTones: amount},
		Confidence: math.Round(min(.99, max(0, confidence))*1000) / 1000,
		Source:     Source,
	}
}

func (evidence *Evidence) ridge(start, end float64, low, high int, initial float64) []contourPoint {
	lowBin := max(1, binsPerNote*(low-firstPitch))
	highBin := min(contourBins-2, binsPerNote*(high-firstPitch))
	center := (initial - firstPitch) * binsPerNote
	points := make([]contourPoint, 0, max(0, evidence.frame(end)-evidence.frame(start)))
	for frame, last := evidence.frame(start), evidence.frame(end); frame < last; frame++ {
		contour := evidence.contour[frame*contourBins : (frame+1)*contourBins]
		bestBin, best := 0, float64(0)
		for bin := lowBin; bin <= highBin; bin++ {
			value := float64(contour[bin])
			if value < .18 || contour[bin] < contour[bin-1] || contour[bin] < contour[bin+1] {
				continue
			}
			continuity := value / (1 + .17*math.Abs(float64(bin)-center))
			if continuity > best {
				bestBin, best = bin, continuity
			}
		}
		if bestBin == 0 {
			continue
		}
		left, peak, right := float64(contour[bestBin-1]), float64(contour[bestBin]), float64(contour[bestBin+1])
		center = float64(bestBin)
		if curvature := 2*peak - left - right; curvature > 0 {
			center += (right - left) / (2 * curvature)
		}
		points = append(points, contourPoint{
			position:   float64(evidence.positions[frame]) / SampleRate,
			pitch:      firstPitch + center/binsPerNote,
			confidence: peak,
		})
	}
	return points
}

func (evidence *Evidence) slide(note score.Note, next *score.Note, audioStart float64) (score.TechniqueCandidate, bool) {
	if next == nil || math.Abs(next.Onset-note.Offset) > .14 {
		return score.TechniqueCandidate{}, false
	}
	interval := next.Pitch - note.Pitch
	distance := math.Abs(float64(interval))
	if distance < 2 || distance > 8 {
		return score.TechniqueCandidate{}, false
	}
	start := max(note.Onset+.014, next.Onset-.16) - audioStart
	points := evidence.ridge(start, min(next.Onset+.09, next.Offset)-audioStart,
		min(note.Pitch, next.Pitch)-1, max(note.Pitch, next.Pitch)+1, float64(note.Pitch))
	var anchor *contourPoint
	inside := make([]contourPoint, 0, len(points))
	direction := math.Copysign(1, float64(interval))
	for _, point := range points {
		progress := (point.pitch - float64(note.Pitch)) * direction
		switch {
		case math.Abs(progress) < .4 && point.confidence >= .25:
			anchor, inside = &point, inside[:0]
		case anchor != nil && progress >= .4 && progress <= distance-.4:
			inside = append(inside, point)
		case anchor != nil && math.Abs(progress-distance) < .4:
			if len(inside) < 2 || point.position-anchor.position > .18 ||
				math.Abs(inside[0].pitch-inside[len(inside)-1].pitch) < min(1, distance*.35) {
				continue
			}
			previous := *anchor
			smooth := true
			for _, current := range inside {
				step := (current.pitch - previous.pitch) * direction
				smooth = smooth && step >= -.23 && step <= 2.2 && current.position-previous.position <= .038
				previous = current
			}
			if !smooth || point.position-previous.position > .038 || math.Abs(point.pitch-previous.pitch) > 2.2 {
				continue
			}
			kind := score.SlideUp
			if interval < 0 {
				kind = score.SlideDown
			}
			confidence := .40 + .38*confidenceMean(inside)
			if sameString(note, *next) {
				confidence += .07
			}
			return candidate(kind, 0, confidence), true
		}
	}
	return score.TechniqueCandidate{}, false
}

func inflection(points []contourPoint, pitch int) (score.TechniqueCandidate, bool) {
	if len(points) < 8 || points[len(points)-1].position-points[0].position < .09 {
		return score.TechniqueCandidate{}, false
	}
	for index, point := range points[1:] {
		if point.position-points[index].position > .045 || math.Abs(point.pitch-points[index].pitch) > .82 {
			return score.TechniqueCandidate{}, false
		}
	}
	first := meanPitch(points[:3]) - float64(pitch)
	last := meanPitch(points[len(points)-3:]) - float64(pitch)
	peak := first
	for index := 1; index+2 < len(points); index++ {
		peak = max(peak, meanPitch(points[index:index+3])-float64(pitch))
	}
	confidence := confidenceMean(points)
	switch {
	case math.Abs(first) <= .35 && peak >= .66:
		kind := score.Bend
		if math.Abs(last) <= .35 {
			kind = score.BendRelease
		} else if last < peak-.45 {
			return score.TechniqueCandidate{}, false
		}
		return candidate(kind, min(16, int(math.Round(peak*2))), .43+.46*confidence), true
	case first >= .66 && first >= peak-.35 && math.Abs(last) <= .35:
		return candidate(score.PreBendRelease, min(16, int(math.Round(peak*2))), .36+.48*confidence), true
	case len(points) >= 23 && math.Abs(first) <= .35 && math.Abs(last) <= .50:
		if vibrato(points) {
			return candidate(score.Vibrato, 0, .42+.45*confidence), true
		}
	}
	return score.TechniqueCandidate{}, false
}

func meanPitch(points []contourPoint) float64 {
	total := 0.0
	for _, point := range points {
		total += point.pitch
	}
	return total / float64(len(points))
}

func confidenceMean(points []contourPoint) float64 {
	total := 0.0
	for _, point := range points {
		total += point.confidence
	}
	return total / float64(len(points))
}

func vibrato(points []contourPoint) bool {
	center := meanPitch(points)
	lastDirection, reversals := 0.0, 0
	var lastChange float64
	for index := 1; index+1 < len(points); index++ {
		deviation := meanPitch(points[index-1:index+2]) - center
		if math.Abs(deviation) < .13 {
			continue
		}
		direction := math.Copysign(1, deviation)
		if direction == lastDirection {
			continue
		}
		interval := points[index].position - lastChange
		if lastDirection == 0 || interval < .04 || interval > .145 {
			reversals = 0
		} else {
			reversals++
			if reversals >= 4 {
				return true
			}
		}
		lastDirection, lastChange = direction, points[index].position
	}
	return false
}
