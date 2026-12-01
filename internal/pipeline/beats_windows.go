package pipeline

import (
	"context"
	"errors"
	"fmt"

	"bandscribe/internal/analysis"
	"bandscribe/internal/dsp"
	"bandscribe/internal/infer"
)

var ErrBusy = errors.New("a transcription is running; the GPU is busy")

func (rt *Runtime) QuickAnalysis(ctx context.Context, path string) (map[string]any, error) {
	select {
	case rt.busy <- struct{}{}:
		defer func() { <-rt.busy }()
	default:
		return nil, ErrBusy
	}
	config, err := rt.Config(rt.DefaultProfile())
	if err != nil {
		return nil, err
	}
	audio, err := rt.Decode(ctx, path, true)
	if err != nil {
		return nil, err
	}
	run := &run{Runtime: rt, ctx: ctx, config: config, manifest: manifest{Models: map[string]modelRecord{}}}
	tracker, err := run.openBeats()
	if err != nil {
		return nil, err
	}
	defer tracker.close()
	mono := audio.Mono()
	beats, downbeats, err := tracker.track(mono, audio.Rate)
	if err != nil {
		return nil, err
	}
	tempo, err := analysis.BuildTempoMap(beats)
	if err != nil {
		return nil, err
	}
	meter := analysis.AnalyzeMeter(beats, downbeats, 0.05)
	num, den := meter.Dominant()
	chroma, err := rt.dsp.ChromaCQT(mono, audio.Rate, 512)
	if err != nil {
		return nil, err
	}
	var histogram [12]float64
	frames := len(chroma) / len(histogram)
	for pitch := range histogram {
		for _, value := range chroma[pitch*frames : (pitch+1)*frames] {
			histogram[pitch] += float64(value)
		}
	}
	key := ""
	if estimate := analysis.EstimateChromaKey(histogram); estimate != nil {
		key, _ = estimate["name"].(string)
	}
	return map[string]any{"bpm": tempo.GlobalBPM, "tempo_changes": max(0, len(tempo.Segments)-1),
		"meter": [2]int{num, den}, "meter_changes": max(0, len(meter.Changes)-1), "beats": len(beats),
		"key_guess": key, "key_note": "chroma-based guess; the full run estimates the key from the notes"}, nil
}

type beatTracker struct {
	*run
	model   string
	session *infer.Session
	gpu     bool
}

func (run *run) openBeats() (*beatTracker, error) {
	if run.config.BeatModel != "beat_this" {
		return nil, fmt.Errorf("unsupported beat tracker %q", run.config.BeatModel)
	}
	path, weight, err := run.registry.PrepareBeatThis(run.ctx, run.assets)
	if err != nil {
		return nil, err
	}
	run.model(run.config.BeatModel, weight.SHA256, nil)
	if run.config.Profile != "lightweight" {
		session, err := run.onnx.Session(path, true)
		if err == nil {
			return &beatTracker{run: run, model: path, session: session, gpu: true}, nil
		}
		run.warn("Beat This! could not start DirectML: " + err.Error())
	}
	session, err := run.onnx.Session(path, false)
	if err != nil {
		return nil, err
	}
	return &beatTracker{run: run, model: path, session: session}, nil
}

func (tracker *beatTracker) close() {
	if tracker.session != nil {
		tracker.session.Close()
		tracker.session = nil
	}
}

func (tracker *beatTracker) track(mono []float32, rate int) ([]float64, []float64, error) {
	signal, err := tracker.dsp.Resample(mono, 1, rate, 22050, dsp.ResampleHQ)
	if err != nil {
		return nil, nil, err
	}
	spectrogram, err := tracker.dsp.BeatLogMel(signal)
	if err != nil {
		return nil, nil, err
	}
	beats, downbeats, err := tracker.session.BeatThis(tracker.ctx, spectrogram)
	if err == nil || !tracker.gpu || tracker.ctx.Err() != nil {
		return beats, downbeats, err
	}
	tracker.warn("Beat This! inference failed on DirectML: " + err.Error())
	tracker.close()
	tracker.gpu = false
	session, openErr := tracker.onnx.Session(tracker.model, false)
	if openErr != nil {
		return nil, nil, errors.Join(err, openErr)
	}
	tracker.session = session
	return tracker.session.BeatThis(tracker.ctx, spectrogram)
}

func beatAgreement(first, second []float64) float64 {
	if len(first) == 0 || len(second) == 0 {
		return 0
	}
	matches, next := 0, 0
	for _, time := range first {
		for next < len(second) && second[next] < time-0.07 {
			next++
		}
		if next < len(second) && second[next] <= time+0.07 {
			matches++
			next++
		}
	}
	return 2 * float64(matches) / float64(len(first)+len(second))
}

func (run *run) barFeatures(mono []float32, rate int) func([]analysis.MeterBar) ([][]float64, error) {
	return func(bars []analysis.MeterBar) ([][]float64, error) {
		const hop, fft = 2048, 4096
		if len(bars) == 0 {
			return nil, nil
		}
		chroma, err := run.dsp.Chroma(mono, rate, fft, hop)
		if err != nil {
			return nil, err
		}
		mel, err := run.dsp.Mel(mono, rate, fft, hop, 8)
		if err != nil {
			return nil, err
		}
		return sectionFeatures(chroma, mel, rate, hop, bars), nil
	}
}
