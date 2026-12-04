// Package spectrum draws a recording as a log-frequency picture, a third of a semitone per row,
// for the piano roll's background: the notes a listener hears show up as bright ridges on the
// rows of their pitches. It is a constant-Q-like view built from a few FFT sizes, each pitch
// read from the shortest FFT that still separates neighbouring semitones there.
package spectrum

import (
	"math"
	"runtime"
	"sync"
)

const (
	// LowMIDI is the pitch of row 0; rows climb by a third of a semitone up to C8 and a bit.
	LowMIDI     = 24
	PerSemitone = 3
	Rows        = 255
	FPS         = 50
	// Levels are dB below the loudest point, floor at FloorDB, scaled to 0..255.
	FloorDB = -72.0
)

// Spectrum is Frames×Rows levels, frame-major: Data[frame*Rows+row].
type Spectrum struct {
	Frames int
	Data   []byte
}

// RowMIDI is the (fractional) pitch of a row's centre.
func RowMIDI(row int) float64 { return LowMIDI + float64(row)/PerSemitone }

// Channel picks what is analysed from a stereo file: both channels mixed, one of them, or the
// difference (L−R), which keeps what is panned off-centre and drops what sits in the middle.
type Channel string

const (
	Mix   Channel = "mix"
	Left  Channel = "left"
	Right Channel = "right"
	Side  Channel = "side"
)

// Pick returns the mono signal for a channel of interleaved samples.
func Pick(data []float32, channels int, channel Channel) []float64 {
	if channels < 1 {
		return nil
	}
	frames := len(data) / channels
	out := make([]float64, frames)
	for i := range frames {
		frame := data[i*channels : (i+1)*channels]
		switch {
		case channels == 1:
			out[i] = float64(frame[0])
		case channel == Left:
			out[i] = float64(frame[0])
		case channel == Right:
			out[i] = float64(frame[1])
		case channel == Side:
			out[i] = float64(frame[0]-frame[1]) / 2
		default:
			sum := 0.0
			for _, v := range frame {
				sum += float64(v)
			}
			out[i] = sum / float64(channels)
		}
	}
	return out
}

type resolution struct {
	size   int
	window []float64
	norm   float64
	rows   []int     // rows read from this size
	lo, hi []float64 // FFT bin range (fractional) each row covers
}

// Compute analyses mono at rate. Work is spread over the CPU cores; a four-minute song takes
// well under a second on a desktop.
func Compute(mono []float64, rate int) Spectrum {
	frames := int(float64(len(mono)) * FPS / float64(rate))
	if frames <= 0 || rate <= 0 {
		return Spectrum{}
	}
	resolutions := plan(rate)
	levels := make([]float64, frames*Rows)
	workers := max(1, runtime.GOMAXPROCS(0))
	var wg sync.WaitGroup
	next := make(chan int, workers)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			bufs := make([]struct{ re, im []float64 }, len(resolutions))
			for i, res := range resolutions {
				bufs[i].re, bufs[i].im = make([]float64, res.size), make([]float64, res.size)
			}
			for frame := range next {
				center := int(math.Round(float64(frame) * float64(rate) / FPS))
				out := levels[frame*Rows : (frame+1)*Rows]
				for i, res := range resolutions {
					re, im := bufs[i].re, bufs[i].im
					begin := center - res.size/2
					for k := range re {
						v := 0.0
						if at := begin + k; at >= 0 && at < len(mono) {
							v = mono[at]
						}
						re[k], im[k] = v*res.window[k], 0
					}
					fft(re, im)
					for j, row := range res.rows {
						a, b := int(math.Floor(res.lo[j])), int(math.Ceil(res.hi[j]))
						peak := 0.0
						for k := max(1, a); k <= min(res.size/2-1, b); k++ {
							peak = max(peak, re[k]*re[k]+im[k]*im[k])
						}
						out[row] = peak * res.norm
					}
				}
			}
		}()
	}
	for frame := range frames {
		next <- frame
	}
	close(next)
	wg.Wait()

	top := 0.0
	for _, v := range levels {
		top = max(top, v)
	}
	data := make([]byte, len(levels))
	if top <= 0 {
		return Spectrum{Frames: frames, Data: data}
	}
	for i, v := range levels {
		db := 10 * math.Log10(v/top+1e-20)
		data[i] = byte(math.Round(255 * (max(FloorDB, db) - FloorDB) / -FloorDB))
	}
	return Spectrum{Frames: frames, Data: data}
}

// plan assigns every row to the shortest power-of-two FFT whose bin spacing is at most half a
// semitone there (capped at 16384 samples): long windows separate bass notes but smear them in
// time, so each pitch gets the shortest one that still tells it from its neighbours.
func plan(rate int) []resolution {
	bySize := map[int]*resolution{}
	var order []int
	for row := range Rows {
		freq := 440 * math.Pow(2, (RowMIDI(row)-69)/12)
		want := freq * (math.Pow(2, 1.0/12) - 1) / 2
		size := 1024
		for size < 16384 && float64(rate)/float64(size) > want {
			size *= 2
		}
		res := bySize[size]
		if res == nil {
			res = &resolution{size: size, window: make([]float64, size)}
			sum := 0.0
			for k := range size {
				res.window[k] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(k)/float64(size))
				sum += res.window[k]
			}
			res.norm = 4 / (sum * sum)
			bySize[size] = res
			order = append(order, size)
		}
		half := math.Pow(2, 1.0/(12*PerSemitone*2))
		res.rows = append(res.rows, row)
		res.lo = append(res.lo, freq/half*float64(size)/float64(rate))
		res.hi = append(res.hi, freq*half*float64(size)/float64(rate))
	}
	out := make([]resolution, 0, len(order))
	for _, size := range order {
		out = append(out, *bySize[size])
	}
	return out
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
