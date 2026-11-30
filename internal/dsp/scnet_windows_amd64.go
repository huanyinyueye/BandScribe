package dsp

import (
	"fmt"
	"runtime"
	"unsafe"
)

const (
	SCNetChunk    = 485100
	SCNetBins     = 2049
	SCNetTimes    = 476
	SCNetPlanes   = 4
	scnetFeatures = SCNetPlanes * SCNetBins * SCNetTimes
)

func (dsp *Runtime) SCNetFeatures(input []float32) ([]float32, error) {
	if len(input) != 2*SCNetChunk {
		return nil, fmt.Errorf("invalid SCNet audio chunk")
	}
	output := make([]float32, scnetFeatures)
	var pin runtime.Pinner
	pin.Pin(&input[0])
	pin.Pin(&output[0])
	defer pin.Unpin()
	_, err := dsp.call(dsp.scnetFeatures, uintptr(unsafe.Pointer(&input[0])), uintptr(unsafe.Pointer(&output[0])))
	return output, err
}

func (dsp *Runtime) SCNetSynthesize(_ []float32, spectrum []float32, output []float32) error {
	if len(spectrum) != scnetFeatures || len(output) != 2*SCNetChunk {
		return fmt.Errorf("invalid SCNet synthesis dimensions")
	}
	var pin runtime.Pinner
	pin.Pin(&spectrum[0])
	pin.Pin(&output[0])
	defer pin.Unpin()
	_, err := dsp.call(dsp.scnetSynthesize, uintptr(unsafe.Pointer(&spectrum[0])), uintptr(unsafe.Pointer(&output[0])))
	return err
}
