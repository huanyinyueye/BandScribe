package audio

type Samples struct {
	Rate     int
	Channels int
	Data     []float32
}

func (samples Samples) Frames() int {
	if samples.Channels == 0 {
		return 0
	}
	return len(samples.Data) / samples.Channels
}

func (samples Samples) LocalPower(onset float64) float64 {
	first := max(0, int((onset-0.02)*float64(samples.Rate)))
	last := min(samples.Frames(), int((onset+0.15)*float64(samples.Rate)))
	if first >= last {
		return 0
	}
	segment := samples.Data[first*samples.Channels : last*samples.Channels]
	var power float64
	for _, value := range segment {
		sample := float64(value)
		power += sample * sample
	}
	return power / float64(len(segment))
}
