package dsp

import (
	"fmt"
	"math"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"
)

const (
	ResampleHQ  = 4
	ResampleVHQ = 6
)

type Runtime struct {
	handle          *syscall.DLL
	resample        *syscall.Proc
	pitch           *syscall.Proc
	mel             *syscall.Proc
	beatMel         *syscall.Proc
	chroma          *syscall.Proc
	cqt             *syscall.Proc
	lastErr         *syscall.Proc
	subRoformer     subRoformerProcs
	scnetFeatures   *syscall.Proc
	scnetSynthesize *syscall.Proc
}

func Open(path string) (*Runtime, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	kernel := syscall.NewLazyDLL("kernel32.dll")
	loader := kernel.NewProc("LoadLibraryExW")
	const searchDLLLoadDirAndSystem32 = 0x100 | 0x800
	handle, _, callErr := loader.Call(uintptr(unsafe.Pointer(name)), 0, searchDLLLoadDirAndSystem32)
	if handle == 0 {
		return nil, fmt.Errorf("load %s: %w", path, callErr)
	}
	dll := &syscall.DLL{Name: path, Handle: syscall.Handle(handle)}
	dsp := &Runtime{handle: dll}
	for _, entry := range []struct {
		name string
		proc **syscall.Proc
	}{
		{"bsdsp_resample", &dsp.resample},
		{"bsdsp_pitch_shift", &dsp.pitch},
		{"bsdsp_melspectrogram", &dsp.mel},
		{"bsdsp_beat_log_mel", &dsp.beatMel},
		{"bsdsp_chroma_stft", &dsp.chroma},
		{"bsdsp_chroma_cqt", &dsp.cqt},
		{"bsdsp_error_copy", &dsp.lastErr},
		{"bsdsp_subroformer_open", &dsp.subRoformer.open},
		{"bsdsp_subroformer_close", &dsp.subRoformer.close},
		{"bsdsp_subroformer_features", &dsp.subRoformer.features},
		{"bsdsp_subroformer_synthesize", &dsp.subRoformer.synthesize},
		{"bsdsp_scnet_features", &dsp.scnetFeatures},
		{"bsdsp_scnet_synthesize", &dsp.scnetSynthesize},
	} {
		*entry.proc, err = dll.FindProc(entry.name)
		if err != nil {
			dll.Release()
			return nil, err
		}
	}
	return dsp, nil
}

func (dsp *Runtime) Close() error {
	return dsp.handle.Release()
}

func (dsp *Runtime) call(proc *syscall.Proc, args ...uintptr) (int, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	result, _, _ := proc.Call(args...)
	if int(result) >= 0 && int32(result) >= 0 {
		return int(result), nil
	}
	var buffer [1024]byte
	size, _, _ := dsp.lastErr.Call(uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer)))
	return 0, fmt.Errorf("%s: %s", proc.Name, buffer[:min(size, uintptr(len(buffer)))])
}

func (dsp *Runtime) Resample(input []float32, channels, from, to, quality int) ([]float32, error) {
	if channels <= 0 || len(input) == 0 || len(input)%channels != 0 || from <= 0 || to <= 0 {
		return nil, fmt.Errorf("invalid resampling input")
	}
	if from == to {
		return append([]float32(nil), input...), nil
	}
	frames := len(input) / channels
	capacity := int(float64(frames)*float64(to)/float64(from) + 1)
	output := make([]float32, capacity*channels)
	var pin runtime.Pinner
	pin.Pin(&input[0])
	pin.Pin(&output[0])
	defer pin.Unpin()
	written, err := dsp.call(dsp.resample, uintptr(unsafe.Pointer(&input[0])), uintptr(frames), uintptr(channels),
		uintptr(math.Float64bits(float64(from))), uintptr(math.Float64bits(float64(to))), uintptr(quality),
		uintptr(unsafe.Pointer(&output[0])), uintptr(capacity))
	if err != nil {
		return nil, err
	}
	if written > capacity {
		return nil, fmt.Errorf("bsdsp_resample returned %d frames for capacity %d", written, capacity)
	}
	return output[:written*channels], nil
}

func (dsp *Runtime) PitchShift(input []float32, rate, semitones int) ([]float32, error) {
	return dsp.signal(dsp.pitch, input, rate, len(input), uintptr(math.Float64bits(float64(semitones))))
}

func (dsp *Runtime) Mel(input []float32, rate, fft, hop, bins int) ([]float32, error) {
	if hop <= 0 || bins <= 0 {
		return nil, fmt.Errorf("invalid mel spectrogram dimensions")
	}
	return dsp.signal(dsp.mel, input, rate, bins*(1+len(input)/hop), uintptr(fft), uintptr(hop), uintptr(bins))
}

func (dsp *Runtime) BeatLogMel(input []float32) ([]float32, error) {
	if len(input) == 0 {
		return nil, fmt.Errorf("empty Beat This! audio")
	}
	output := make([]float32, 128*(1+len(input)/441))
	var pin runtime.Pinner
	pin.Pin(&input[0])
	pin.Pin(&output[0])
	defer pin.Unpin()
	_, err := dsp.call(dsp.beatMel, uintptr(unsafe.Pointer(&input[0])), uintptr(len(input)),
		uintptr(unsafe.Pointer(&output[0])))
	return output, err
}

func (dsp *Runtime) Chroma(input []float32, rate, fft, hop int) ([]float32, error) {
	if hop <= 0 {
		return nil, fmt.Errorf("invalid chroma hop")
	}
	return dsp.signal(dsp.chroma, input, rate, 12*(1+len(input)/hop), uintptr(fft), uintptr(hop))
}

func (dsp *Runtime) ChromaCQT(input []float32, rate, hop int) ([]float32, error) {
	if hop <= 0 {
		return nil, fmt.Errorf("invalid CQT hop")
	}
	return dsp.signal(dsp.cqt, input, rate, 12*(1+len(input)/hop), uintptr(hop))
}

func (dsp *Runtime) signal(proc *syscall.Proc, input []float32, rate, length int, settings ...uintptr) ([]float32, error) {
	if len(input) == 0 || rate <= 0 || length <= 0 {
		return nil, fmt.Errorf("invalid DSP input")
	}
	output := make([]float32, length)
	var pin runtime.Pinner
	pin.Pin(&input[0])
	pin.Pin(&output[0])
	defer pin.Unpin()
	args := []uintptr{uintptr(unsafe.Pointer(&input[0])), uintptr(len(input)), uintptr(math.Float64bits(float64(rate)))}
	args = append(args, settings...)
	args = append(args, uintptr(unsafe.Pointer(&output[0])))
	written, err := dsp.call(proc, args...)
	if err != nil {
		return nil, err
	}
	if written != 0 {
		return nil, fmt.Errorf("%s returned unexpected status %d", proc.Name, written)
	}
	return output, nil
}
