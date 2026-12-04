// Package stereo reads how the guitars of a stereo guitar stem sit across the
// stereo field, and pulls the left and right parts apart with pan masks.
//
// Rock recordings place guitars three ways. One guitar in the middle: both
// channels carry the same signal. A double-tracked guitar: the same part is
// played twice and the takes are panned hard left and right, so the sides hold
// the same notes at the same moments. Two different guitars, for example a
// rhythm part on one side and a lead part on the other: the sides hold
// unrelated notes. Analyze tells these apart from the short-time spectrum
// (docs/e2e/2026-12-04-dual-guitar), and Parts gives the two sides of the
// third case as separate signals, so each can be transcribed on its own.
package stereo

import (
	"math"
	"runtime"
	"sync"

	"bandscribe/internal/audio"
)

// Layout kinds.
const (
	Centered = "centered" // one guitar, or the guitars sit in the middle
	Doubled  = "doubled"  // the same part on both sides: one part
	Split    = "split"    // different parts on the two sides
)

const (
	fftSize = 4096
	hop     = fftSize / 4
	lowHz   = 70
	highHz  = 5000
	// A time-frequency bin belongs to a side when its pan index, (|R|−|L|)/(|R|+|L|),
	// is beyond ±sidePan.
	sidePan = 0.4
	// A side is present in a frame when it holds at least presentShare of the frame's
	// energy, and in the song when that is true in at least presentFrames of the
	// active frames. A lone middle guitar scores 0; the quiet lead of a rhythm/lead
	// pair about 0.3 (docs/e2e/2026-12-04-dual-guitar).
	presentShare  = 0.1
	presentFrames = 0.15
	// Doubled takes start their notes together: the onset envelopes of the two sides
	// correlate at 0.58–0.83 on five double-tracked songs, and at −0.01 for a rhythm
	// part against a lead part.
	doubledOnsets = 0.3
)

// Layout is what Analyze found.
type Layout struct {
	Kind string `json:"kind"`
	// Share of the active frames in which each side is present.
	Left  float64 `json:"left"`
	Right float64 `json:"right"`
	// Correlation of the two sides' onset envelopes (spectral flux).
	Onsets float64 `json:"onset_correlation"`
}

// Analyze classifies a guitar stem. A mono stem is Centered.
func Analyze(samples audio.Samples) Layout {
	if samples.Channels != 2 || samples.Frames() < fftSize {
		return Layout{Kind: Centered}
	}
	lowBin, highBin := bin(lowHz, samples.Rate), bin(highHz, samples.Rate)
	width := highBin - lowBin
	frames := (samples.Frames()-fftSize)/hop + 1
	total := make([]float64, frames)
	sides := [2][]float64{make([]float64, frames), make([]float64, frames)}
	// Side magnitudes, for the onset envelopes.
	mags := [2][]float32{make([]float32, frames*width), make([]float32, frames*width)}
	scale := 100 / windowSum()
	forFrames(samples, frames, func(frame int, spectra [2][]complex128) {
		for k := lowBin; k < highBin; k++ {
			l, r := cabs(spectra[0][k]), cabs(spectra[1][k])
			energy := l*l + r*r
			total[frame] += energy
			if l+r == 0 {
				continue
			}
			pan := (r - l) / (r + l)
			if pan < -sidePan {
				sides[0][frame] += energy
			} else if pan > sidePan {
				sides[1][frame] += energy
			}
			middle := (l + r) / 2
			mags[0][frame*width+k-lowBin] = float32(math.Log1p(scale * max(0, -pan) * middle))
			mags[1][frame*width+k-lowBin] = float32(math.Log1p(scale * max(0, pan) * middle))
		}
	})
	loudest := 0.0
	for _, energy := range total {
		loudest = max(loudest, energy)
	}
	active, present := 0, [2]int{}
	for frame, energy := range total {
		if energy <= loudest*1e-4 {
			continue
		}
		active++
		for side := range 2 {
			if sides[side][frame] >= presentShare*energy {
				present[side]++
			}
		}
	}
	layout := Layout{Kind: Centered}
	if active == 0 {
		return layout
	}
	layout.Left, layout.Right = float64(present[0])/float64(active), float64(present[1])/float64(active)
	if max(layout.Left, layout.Right) < presentFrames {
		return layout
	}
	flux := [2][]float64{make([]float64, frames), make([]float64, frames)}
	for side := range 2 {
		for frame := 1; frame < frames; frame++ {
			current, previous := mags[side][frame*width:(frame+1)*width], mags[side][(frame-1)*width:frame*width]
			for k := range current {
				flux[side][frame] += float64(max(0, current[k]-previous[k]))
			}
		}
	}
	layout.Onsets = correlation(flux[0], flux[1])
	switch {
	case layout.Onsets >= doubledOnsets:
		layout.Kind = Doubled
	case min(layout.Left, layout.Right) >= presentFrames:
		layout.Kind = Split
	}
	return layout
}

// Parts returns the left and the right part of a stereo stem as mono signals.
// Each is its own channel weighted by a soft pan mask, so a hard-panned guitar
// comes through whole and anything in the middle goes half to each part.
func Parts(samples audio.Samples) [2]audio.Samples {
	frames := (samples.Frames()-fftSize)/hop + 1
	length := samples.Frames()
	out := [2][]float64{make([]float64, length), make([]float64, length)}
	window := hann()
	var lock sync.Mutex
	forFramesChunked(samples, frames, func(first, last int, spectrum func(int) [2][]complex128) {
		start := first * hop
		local := [2][]float64{make([]float64, (last-first)*hop+fftSize), make([]float64, (last-first)*hop+fftSize)}
		re, im := make([]float64, fftSize), make([]float64, fftSize)
		for frame := first; frame < last; frame++ {
			spectra := spectrum(frame)
			for side := range 2 {
				for k := range fftSize {
					var mask float64
					if k <= fftSize/2 {
						mask = sideMask(spectra[0][k], spectra[1][k], side)
					} else {
						mask = sideMask(spectra[0][fftSize-k], spectra[1][fftSize-k], side)
					}
					value := spectra[side][k] * complex(mask, 0)
					// Inverse transform by conjugating around the forward one.
					re[k], im[k] = real(value), -imag(value)
				}
				fft(re, im)
				offset := frame*hop - start
				for n := range fftSize {
					local[side][offset+n] += re[n] / fftSize * window[n]
				}
			}
		}
		lock.Lock()
		for side := range 2 {
			for n, value := range local[side] {
				if start+n < length {
					out[side][start+n] += value
				}
			}
		}
		lock.Unlock()
	})
	// Overlap-add normalisation: the sum of the squared windows over the frames
	// covering each sample.
	norm := make([]float64, length)
	for frame := range frames {
		for n := range fftSize {
			norm[frame*hop+n] += window[n] * window[n]
		}
	}
	var parts [2]audio.Samples
	for side := range 2 {
		data := make([]float32, length)
		for n, value := range out[side] {
			if norm[n] > 1e-3 {
				data[n] = float32(value / norm[n])
			}
		}
		parts[side] = audio.Samples{Rate: samples.Rate, Channels: 1, Data: data}
	}
	return parts
}

// sideMask is the weight of a bin in the left (0) or right (1) part: a steep
// logistic of the pan index, 0.5 in the middle.
func sideMask(left, right complex128, side int) float64 {
	l, r := cabs(left), cabs(right)
	if l+r == 0 {
		return 0.5
	}
	pan := (r - l) / (r + l)
	if side == 0 {
		pan = -pan
	}
	return 1 / (1 + math.Exp(-8*pan))
}

// forFrames runs visit for every analysis frame, in parallel, with the spectra
// of both channels (bins 0..fftSize/2 are meaningful).
func forFrames(samples audio.Samples, frames int, visit func(int, [2][]complex128)) {
	forFramesChunked(samples, frames, func(first, last int, spectrum func(int) [2][]complex128) {
		for frame := first; frame < last; frame++ {
			visit(frame, spectrum(frame))
		}
	})
}

// forFramesChunked splits the frames into one contiguous run per core; each run
// gets its own buffers through spectrum.
func forFramesChunked(samples audio.Samples, frames int, run func(first, last int, spectrum func(int) [2][]complex128)) {
	workers := max(1, min(runtime.NumCPU(), frames/64))
	window := hann()
	var group sync.WaitGroup
	for worker := range workers {
		first, last := frames*worker/workers, frames*(worker+1)/workers
		group.Go(func() {
			re, im := make([]float64, fftSize), make([]float64, fftSize)
			spectra := [2][]complex128{make([]complex128, fftSize), make([]complex128, fftSize)}
			spectrum := func(frame int) [2][]complex128 {
				for channel := range 2 {
					for n := range fftSize {
						re[n] = float64(samples.Data[(frame*hop+n)*2+channel]) * window[n]
						im[n] = 0
					}
					fft(re, im)
					for k := range fftSize {
						spectra[channel][k] = complex(re[k], im[k])
					}
				}
				return spectra
			}
			run(first, last, spectrum)
		})
	}
	group.Wait()
}

func bin(hz float64, rate int) int { return int(math.Round(hz * fftSize / float64(rate))) }

func cabs(value complex128) float64 { return math.Hypot(real(value), imag(value)) }

func hann() []float64 {
	window := make([]float64, fftSize)
	for n := range window {
		window[n] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(n)/fftSize)
	}
	return window
}

func windowSum() float64 {
	sum := 0.0
	for _, value := range hann() {
		sum += value
	}
	return sum
}

func correlation(a, b []float64) float64 {
	n := float64(len(a))
	if n < 2 {
		return 0
	}
	var meanA, meanB float64
	for i := range a {
		meanA += a[i]
		meanB += b[i]
	}
	meanA, meanB = meanA/n, meanB/n
	var covariance, varianceA, varianceB float64
	for i := range a {
		da, db := a[i]-meanA, b[i]-meanB
		covariance += da * db
		varianceA += da * da
		varianceB += db * db
	}
	if varianceA == 0 || varianceB == 0 {
		return 0
	}
	return covariance / math.Sqrt(varianceA*varianceB)
}

// fft is an in-place iterative radix-2 transform; len must be a power of two.
func fft(re, im []float64) {
	n := len(re)
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			re[i], re[j] = re[j], re[i]
			im[i], im[j] = im[j], im[i]
		}
	}
	for size := 2; size <= n; size <<= 1 {
		angle := -2 * math.Pi / float64(size)
		wr, wi := math.Cos(angle), math.Sin(angle)
		for start := 0; start < n; start += size {
			cr, ci := 1.0, 0.0
			for k := range size / 2 {
				a, b := start+k, start+k+size/2
				tr := re[b]*cr - im[b]*ci
				ti := re[b]*ci + im[b]*cr
				re[b], im[b] = re[a]-tr, im[a]-ti
				re[a], im[a] = re[a]+tr, im[a]+ti
				cr, ci = cr*wr-ci*wi, cr*wi+ci*wr
			}
		}
	}
}
