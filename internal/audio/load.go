package audio

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/mewkiz/flac"
)

const Rate = 44100

type Input struct {
	Samples
	Path             string
	SHA256           string
	OriginalRate     int
	OriginalChannels int
	Gain             float64
}

type Resampler func(input []float32, channels, from, to int) ([]float32, error)

func Load(ctx context.Context, path string, normalize bool, resample Resampler, ffmpeg string) (Input, error) {
	var (
		samples Samples
		err     error
	)
	switch strings.ToLower(filepath.Ext(path)) {
	case ".wav":
		samples, err = ReadWAV(path)
	case ".flac":
		samples, err = readFLAC(ctx, path)
	case ".mp3":
		samples, err = readMP3(ctx, path, ffmpeg)
	default:
		err = fmt.Errorf("unsupported format %q; use MP3, WAV or FLAC", filepath.Ext(path))
	}
	if err != nil {
		return Input{}, fmt.Errorf("decode %s: %w", path, err)
	}
	if samples.Frames() == 0 {
		return Input{}, fmt.Errorf("%s: decoded to zero samples", path)
	}
	input := Input{Path: path, OriginalRate: samples.Rate, OriginalChannels: samples.Channels, Gain: 1}
	if samples, err = stereo(samples, strings.EqualFold(filepath.Ext(path), ".flac")); err != nil {
		return Input{}, fmt.Errorf("decode %s: %w", path, err)
	}
	if samples.Rate != Rate {
		if resample == nil {
			return Input{}, fmt.Errorf("no resampler for %d Hz input", samples.Rate)
		}
		data, err := resample(samples.Data, samples.Channels, samples.Rate, Rate)
		if err != nil {
			return Input{}, err
		}
		samples.Data, samples.Rate = data, Rate
	}
	if normalize {
		var peak float32
		for _, sample := range samples.Data {
			peak = max(peak, sample, -sample)
		}
		if peak > 0 {
			const target = 0.8912509381337456
			input.Gain = target / float64(peak)
			for index := range samples.Data {
				samples.Data[index] *= float32(input.Gain)
			}
		}
	}
	input.Samples = samples
	input.SHA256, err = hashFile(ctx, path)
	return input, err
}

func (samples Samples) Duration() float64 {
	return float64(samples.Frames()) / float64(samples.Rate)
}

func (samples Samples) Mono() []float32 {
	if samples.Channels == 1 {
		return samples.Data
	}
	result := make([]float32, samples.Frames())
	for index := range result {
		for _, sample := range samples.Data[index*samples.Channels : (index+1)*samples.Channels] {
			result[index] += sample
		}
		result[index] /= float32(samples.Channels)
	}
	return result
}

func stereo(samples Samples, isFLAC bool) (Samples, error) {
	if samples.Channels == 2 {
		return samples, nil
	}
	const halfPower = math.Sqrt2 / 2
	weights := map[int][][2]float32{
		1: {{halfPower, halfPower}},
		3: {{1, 0}, {0, 1}, {halfPower, halfPower}},
		4: {{1, 0}, {0, 1}, {halfPower, halfPower}, {0.5, 0.5}},
		5: {{1, 0}, {0, 1}, {halfPower, halfPower}, {halfPower, 0}, {0, halfPower}},
		6: {{1, 0}, {0, 1}, {halfPower, halfPower}, {0, 0}, {halfPower, 0}, {0, halfPower}},
		7: {{1, 0}, {0, 1}, {halfPower, halfPower}, {0, 0}, {0.5, 0.5}, {halfPower, 0}, {0, halfPower}},
		8: {{1, 0}, {0, 1}, {halfPower, halfPower}, {0, 0}, {halfPower, 0}, {0, halfPower}, {halfPower, 0}, {0, halfPower}},
	}[samples.Channels]
	if samples.Channels == 4 && isFLAC {
		weights = [][2]float32{{1, 0}, {0, 1}, {halfPower, 0}, {0, halfPower}}
	}
	if len(weights) == 0 {
		return Samples{}, fmt.Errorf("cannot downmix %d input channels", samples.Channels)
	}
	var leftSum, rightSum float32
	for _, weight := range weights {
		leftSum += weight[0]
		rightSum += weight[1]
	}
	scale := max(1, leftSum, rightSum)
	result := Samples{Rate: samples.Rate, Channels: 2, Data: make([]float32, samples.Frames()*2)}
	for index := range samples.Frames() {
		for channel, weight := range weights {
			value := samples.Data[index*samples.Channels+channel]
			result.Data[2*index] += value * (weight[0] / scale)
			result.Data[2*index+1] += value * (weight[1] / scale)
		}
	}
	return result, nil
}

func readFLAC(ctx context.Context, path string) (Samples, error) {
	file, err := os.Open(path)
	if err != nil {
		return Samples{}, err
	}
	defer file.Close()
	stream, err := flac.New(file)
	if err != nil {
		return Samples{}, err
	}
	info := stream.Info
	if info.NChannels == 0 || info.SampleRate == 0 || info.BitsPerSample == 0 || info.BitsPerSample > 32 {
		return Samples{}, fmt.Errorf("invalid FLAC stream metadata")
	}
	samples := Samples{Rate: int(info.SampleRate), Channels: int(info.NChannels)}
	scale := float32(math.Ldexp(1, 1-int(info.BitsPerSample)))
	for ctx.Err() == nil {
		frame, err := stream.ParseNext()
		if err == io.EOF {
			return samples, nil
		}
		if err != nil {
			return Samples{}, err
		}
		if len(frame.Subframes) != samples.Channels {
			return Samples{}, fmt.Errorf("FLAC channel count changes between frames")
		}
		for index := range frame.Subframes[0].Samples {
			for _, channel := range frame.Subframes {
				if len(channel.Samples) <= index {
					return Samples{}, fmt.Errorf("misaligned FLAC channels")
				}
				samples.Data = append(samples.Data, float32(channel.Samples[index])*scale)
			}
		}
	}
	return Samples{}, ctx.Err()
}

func hashFile(ctx context.Context, path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	digest := sha256.New()
	buffer := make([]byte, 1<<20)
	for ctx.Err() == nil {
		count, err := file.Read(buffer)
		digest.Write(buffer[:count])
		if err == io.EOF {
			return fmt.Sprintf("%x", digest.Sum(nil)), nil
		}
		if err != nil {
			return "", err
		}
	}
	return "", ctx.Err()
}
