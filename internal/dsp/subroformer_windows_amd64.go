package dsp

import (
	"fmt"
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

const (
	SubRoformerChunk    = 96000
	SubRoformerDims     = 128
	SubRoformerTimes    = 201
	SubRoformerBands    = 128
	subRoformerFeatures = SubRoformerDims * SubRoformerTimes * SubRoformerBands
)

type subRoformerProcs struct {
	open, close, features, synthesize *syscall.Proc
}

type SubRoformer struct {
	rt     *Runtime
	handle uintptr
}

func (dsp *Runtime) OpenSubRoformer(path string) (*SubRoformer, error) {
	filters, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(filters) != 2*(128*48000+12000+128) {
		return nil, fmt.Errorf("invalid SubRoformer filter size: %d", len(filters))
	}
	model := &SubRoformer{rt: dsp}
	var pin runtime.Pinner
	pin.Pin(&filters[0])
	pin.Pin(&model.handle)
	defer pin.Unpin()
	_, err = dsp.call(dsp.subRoformer.open, uintptr(unsafe.Pointer(&filters[0])),
		uintptr(len(filters)/2), uintptr(unsafe.Pointer(&model.handle)))
	if err != nil {
		return nil, err
	}
	return model, nil
}

func (model *SubRoformer) Close() {
	model.rt.subRoformer.close.Call(model.handle)
}

func (model *SubRoformer) Features(input []float32) ([]float32, error) {
	if len(input) != 2*SubRoformerChunk {
		return nil, fmt.Errorf("invalid SubRoformer audio chunk")
	}
	output := make([]float32, subRoformerFeatures)
	var pin runtime.Pinner
	pin.Pin(&input[0])
	pin.Pin(&output[0])
	defer pin.Unpin()
	_, err := model.rt.call(model.rt.subRoformer.features, model.handle,
		uintptr(unsafe.Pointer(&input[0])), uintptr(unsafe.Pointer(&output[0])))
	return output, err
}

func (model *SubRoformer) Synthesize(features, mask []float32, output []float32) error {
	if len(features) != subRoformerFeatures || len(mask) != subRoformerFeatures || len(output) != 2*SubRoformerChunk {
		return fmt.Errorf("invalid SubRoformer synthesis dimensions")
	}
	var pin runtime.Pinner
	pin.Pin(&features[0])
	pin.Pin(&mask[0])
	pin.Pin(&output[0])
	defer pin.Unpin()
	_, err := model.rt.call(model.rt.subRoformer.synthesize, model.handle, uintptr(unsafe.Pointer(&features[0])),
		uintptr(unsafe.Pointer(&mask[0])), uintptr(unsafe.Pointer(&output[0])))
	return err
}
