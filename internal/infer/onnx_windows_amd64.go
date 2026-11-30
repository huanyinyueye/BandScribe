package infer

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"
)

type Runtime struct {
	dll            *syscall.DLL
	open           *syscall.Proc
	close          *syscall.Proc
	newOptions     *syscall.Proc
	terminate      *syscall.Proc
	releaseOptions *syscall.Proc
	run            *syscall.Proc
	output         *syscall.Proc
	releaseResult  *syscall.Proc
	lastError      *syscall.Proc
}

type Session struct {
	rt    *Runtime
	model uintptr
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
	loader := syscall.NewLazyDLL("kernel32.dll").NewProc("LoadLibraryExW")
	const searchDLLLoadDirAndSystem32 = 0x100 | 0x800
	handle, _, callErr := loader.Call(uintptr(unsafe.Pointer(name)), 0, searchDLLLoadDirAndSystem32)
	if handle == 0 {
		return nil, fmt.Errorf("load %s: %w", path, callErr)
	}
	dll := &syscall.DLL{Name: path, Handle: syscall.Handle(handle)}
	rt := &Runtime{dll: dll}
	for _, entry := range []struct {
		name string
		proc **syscall.Proc
	}{
		{"open", &rt.open}, {"close", &rt.close}, {"run_options", &rt.newOptions},
		{"terminate", &rt.terminate}, {"release_options", &rt.releaseOptions},
		{"run", &rt.run}, {"output", &rt.output}, {"release_result", &rt.releaseResult},
		{"error", &rt.lastError},
	} {
		*entry.proc, err = dll.FindProc("bsinfer_" + entry.name)
		if err != nil {
			dll.Release()
			return nil, err
		}
	}
	return rt, nil
}

func (rt *Runtime) Close() error {
	return rt.dll.Release()
}

func (rt *Runtime) Session(path string, directML bool) (*Session, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	model, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	var handle, provider uintptr
	if directML {
		provider = 1
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if status, _, _ := rt.open.Call(uintptr(unsafe.Pointer(model)), provider, uintptr(unsafe.Pointer(&handle))); int32(status) < 0 {
		return nil, rt.error("open ONNX model " + path)
	}
	return &Session{rt: rt, model: handle}, nil
}

func (session *Session) Close() {
	session.rt.close.Call(session.model)
}

func (session *Session) Run(ctx context.Context, name string, data []float32, shape []int64, outputs ...string) ([][]float32, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(outputs) < 1 || len(outputs) > 2 || len(shape) == 0 {
		return nil, fmt.Errorf("ONNX needs a ranked input and one or two outputs")
	}
	length := int64(1)
	for _, dimension := range shape {
		if dimension <= 0 || length > math.MaxInt64/dimension {
			return nil, fmt.Errorf("invalid ONNX input shape %v", shape)
		}
		length *= dimension
	}
	if length != int64(len(data)) {
		return nil, fmt.Errorf("ONNX input shape %v does not match %d samples", shape, len(data))
	}
	inputName, err := syscall.BytePtrFromString(name)
	if err != nil {
		return nil, err
	}
	var outputNames [2]*byte
	for index, name := range outputs {
		outputNames[index], err = syscall.BytePtrFromString(name)
		if err != nil {
			return nil, err
		}
	}
	rt := session.rt
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var options uintptr
	if status, _, _ := rt.newOptions.Call(uintptr(unsafe.Pointer(&options))); int32(status) < 0 {
		return nil, rt.error("create ONNX run options")
	}
	defer rt.releaseOptions.Call(options)
	cancelled := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		rt.terminate.Call(options)
		close(cancelled)
	})
	var result uintptr
	status, _, _ := rt.run.Call(session.model, options, uintptr(unsafe.Pointer(inputName)),
		uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), uintptr(unsafe.Pointer(&shape[0])),
		uintptr(len(shape)), uintptr(unsafe.Pointer(outputNames[0])), uintptr(unsafe.Pointer(outputNames[1])),
		uintptr(unsafe.Pointer(&result)))
	if !stop() {
		<-cancelled
	}
	if result != 0 {
		defer rt.releaseResult.Call(result)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if int32(status) < 0 {
		return nil, rt.error("run ONNX model")
	}
	values := make([][]float32, len(outputs))
	for index := range values {
		var data *float32
		var length uintptr
		status, _, _ := rt.output.Call(result, uintptr(index), uintptr(unsafe.Pointer(&data)), uintptr(unsafe.Pointer(&length)))
		if int32(status) < 0 {
			return nil, rt.error("read ONNX output")
		}
		values[index] = append([]float32{}, unsafe.Slice(data, length)...)
	}
	return values, nil
}

func (rt *Runtime) error(operation string) error {
	var message [2048]byte
	length, _, _ := rt.lastError.Call(uintptr(unsafe.Pointer(&message[0])), uintptr(len(message)))
	return fmt.Errorf("%s: %s", operation, message[:min(length, uintptr(len(message)))])
}
