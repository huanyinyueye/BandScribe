package pipeline

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"bandscribe/internal/audio"
	"bandscribe/internal/dsp"
)

type onnxSeparator struct {
	id, input, output string
	shape             []int64
	chunk             int
	directML          bool
	names             []string
	features          func([]float32) ([]float32, error)
	synthesize        func([]float32, []float32, []float32) error
}

func (run *run) separateSubRoformer(mix audio.Samples, modelIndex, modelCount int) (map[string]audio.Samples, map[string]string, map[string]any, error) {
	path, filters, files, err := run.registry.PrepareSubRoformer(run.ctx, run.assets)
	if err != nil {
		return nil, nil, nil, err
	}
	transform, err := run.dsp.OpenSubRoformer(filters)
	if err != nil {
		return nil, nil, nil, err
	}
	defer transform.Close()
	separator := onnxSeparator{
		id: "subroformer", input: "features", output: "masks",
		shape: []int64{1, dsp.SubRoformerDims, dsp.SubRoformerTimes, dsp.SubRoformerBands},
		chunk: dsp.SubRoformerChunk, directML: true, names: []string{"vocals", "bass", "drums", "other"},
		features: transform.Features, synthesize: transform.Synthesize,
	}
	stems, info, err := run.separateONNX(mix, path, separator, modelIndex, modelCount)
	return stems, hashes(files), info, err
}

func (run *run) separateSCNet(mix audio.Samples, modelIndex, modelCount int) (map[string]audio.Samples, map[string]string, map[string]any, error) {
	path, files, err := run.registry.PrepareSCNet(run.ctx, run.assets)
	if err != nil {
		return nil, nil, nil, err
	}
	separator := onnxSeparator{
		id: "scnet_xl_ihf", input: "spectrum", output: "stems",
		shape: []int64{1, dsp.SCNetPlanes, dsp.SCNetBins, dsp.SCNetTimes},
		chunk: dsp.SCNetChunk, names: []string{"drums", "bass", "other", "vocals"},
		features: run.dsp.SCNetFeatures, synthesize: run.dsp.SCNetSynthesize,
	}
	stems, info, err := run.separateONNX(mix, path, separator, modelIndex, modelCount)
	return stems, hashes(files), info, err
}

func (run *run) separateONNX(mix audio.Samples, path string, separator onnxSeparator, modelIndex, modelCount int) (map[string]audio.Samples, map[string]any, error) {
	if mix.Rate != audio.Rate || mix.Channels != 2 || mix.Frames() == 0 {
		return nil, nil, fmt.Errorf("%s expects nonempty stereo audio at %d Hz", separator.id, audio.Rate)
	}
	started := time.Now()
	chunk := separator.chunk
	directML := separator.directML
	notes := []string{}
	session, err := run.onnx.Session(path, directML)
	if err != nil && directML {
		notes = append(notes, "DirectML initialization: "+err.Error())
		directML = false
		session, err = run.onnx.Session(path, false)
	}
	if err != nil {
		return nil, nil, err
	}
	defer func() { session.Close() }()
	names := separator.names
	estimates := make([][]float32, len(names))
	stems := make(map[string]audio.Samples, len(names))
	for index, name := range names {
		estimates[index] = make([]float32, chunk*2)
		stems[name] = audio.Samples{Rate: mix.Rate, Channels: 2, Data: make([]float32, len(mix.Data))}
	}
	input := make([]float32, chunk*2)
	frames := mix.Frames()
	step := chunk / 4
	fade := chunk / 10
	border := 0
	if frames > 2*(chunk-step) {
		border = chunk - step
	}
	total := frames + 2*border
	counter := make([]float32, frames)
	for start := 0; start < frames+border; start += step {
		if err := run.ctx.Err(); err != nil {
			return nil, nil, err
		}
		valid := min(chunk, total-start)
		clear(input)
		for offset := 0; offset < chunk; offset++ {
			index := start + offset
			if offset >= valid {
				if valid <= chunk/2 {
					break
				}
				index = 2*(total-1) - index
			}
			index -= border
			if index < 0 {
				index = -index
			} else if index >= frames {
				index = 2*(frames-1) - index
			}
			copy(input[2*offset:2*offset+2], mix.Data[2*index:2*index+2])
		}
		features, err := separator.features(input)
		if err != nil {
			return nil, nil, err
		}
		values, err := session.Run(run.ctx, separator.input, features, separator.shape, separator.output)
		if err != nil && directML && run.ctx.Err() == nil {
			cpu, openErr := run.onnx.Session(path, false)
			if openErr != nil {
				return nil, nil, errors.Join(err, openErr)
			}
			notes = append(notes, "DirectML inference: "+err.Error())
			session.Close()
			session = cpu
			directML = false
			values, err = session.Run(run.ctx, separator.input, features, separator.shape, separator.output)
		}
		if err != nil {
			return nil, nil, err
		}
		if len(values[0]) != len(names)*len(features) {
			return nil, nil, fmt.Errorf("invalid %s output size: %d", separator.id, len(values[0]))
		}
		var group sync.WaitGroup
		synthesisErrors := make([]error, len(names))
		for index := range names {
			group.Go(func() {
				mask := values[0][index*len(features) : (index+1)*len(features)]
				synthesisErrors[index] = separator.synthesize(features, mask, estimates[index])
			})
		}
		group.Wait()
		if err := errors.Join(synthesisErrors...); err != nil {
			return nil, nil, err
		}
		weights := counter[max(0, start-border):min(frames, start+valid-border)]
		begin := max(0, border-start)
		for index := range weights {
			offset := begin + index
			weight := float32(1)
			if offset < fade && start != 0 {
				weight = float32(offset) / float32(fade-1)
			} else if offset >= chunk-fade && start+step < total {
				weight = float32(chunk-1-offset) / float32(fade-1)
			}
			weights[index] += weight
			frame := start + offset - border
			for stemIndex, name := range names {
				stem := stems[name].Data
				stem[frame*2] += estimates[stemIndex][offset*2] * weight
				stem[frame*2+1] += estimates[stemIndex][offset*2+1] * weight
			}
		}
		progress := min(1, float64(start+step)/float64(total))
		run.report((float64(modelIndex)+progress)/float64(modelCount), "separating with "+separator.id)
	}
	for _, stem := range stems {
		for frame, weight := range counter {
			denominator := max(weight, 1e-8)
			stem.Data[frame*2] /= denominator
			stem.Data[frame*2+1] /= denominator
		}
	}
	device := "CPU (ONNX Runtime)"
	if directML {
		device = "DirectML (ONNX Runtime)"
	}
	return stems, map[string]any{"device": device, "batch_size": 1,
		"chunk_size": chunk, "peak_vram_gb": 0, "seconds": time.Since(started).Seconds(),
		"oom_retries": len(notes), "notes": notes}, nil
}
