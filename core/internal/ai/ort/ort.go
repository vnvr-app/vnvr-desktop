// Package ort is a small binding to the ONNX Runtime C API, loaded at run
// time from the shared library (libonnxruntime.dylib / onnxruntime.dll) with
// purego, so the sidecar builds with CGO_ENABLED=0 like vnvr-core.
//
// Only what vnvr-ai needs is bound: create a session from model bytes, run it
// on float32 tensors, read float32 outputs. Function pointers come from the
// OrtApi table; their positions are fixed by the C API's ABI promise (new
// functions are only ever appended), and apiIndex lists the ones used.
package ort

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// APIVersion is the ORT_API_VERSION this binding asks for: ONNX Runtime 1.22.
// Any later runtime also serves it.
const APIVersion = 22

// Positions in struct OrtApi (onnxruntime_c_api.h, v1.22.0), counted from 0.
const (
	idxGetErrorMessage                = 2
	idxCreateEnv                      = 3
	idxDisableTelemetryEvents         = 6
	idxCreateSessionFromArray         = 8
	idxRun                            = 9
	idxCreateSessionOptions           = 10
	idxSetSessionGraphOptimization    = 23
	idxSetIntraOpNumThreads           = 24
	idxSetInterOpNumThreads           = 25
	idxSessionGetInputCount           = 30
	idxSessionGetOutputCount          = 31
	idxSessionGetInputName            = 36
	idxSessionGetOutputName           = 37
	idxCreateTensorWithDataAsOrtValue = 49
	idxGetTensorMutableData           = 51
	idxGetDimensionsCount             = 61
	idxGetDimensions                  = 62
	idxGetTensorShapeElementCount     = 64
	idxGetTensorTypeAndShape          = 65
	idxCreateCpuMemoryInfo            = 69
	idxAllocatorFree                  = 76
	idxGetAllocatorWithDefaultOptions = 78
	idxReleaseEnv                     = 92
	idxReleaseStatus                  = 93
	idxReleaseMemoryInfo              = 94
	idxReleaseSession                 = 95
	idxReleaseValue                   = 96
	idxReleaseTensorTypeAndShapeInfo  = 99
	idxReleaseSessionOptions          = 100
	apiLen                            = 101 // highest index used + 1
)

const (
	logError           = 3  // ORT_LOGGING_LEVEL_ERROR
	elemFloat          = 1  // ONNX_TENSOR_ELEMENT_DATA_TYPE_FLOAT
	elemUint8          = 2  // ONNX_TENSOR_ELEMENT_DATA_TYPE_UINT8
	allocatorDevice    = 0  // OrtDeviceAllocator
	memTypeDefault     = 0  // OrtMemTypeDefault
	graphOptimizeAll   = 99 // ORT_ENABLE_ALL
	coremlFlagNone     = 0
	coremlFlagCPUAndNE = 0x004 // COREML_FLAG_ONLY_ENABLE_DEVICE_WITH_ANE
)

// Runtime is a loaded ONNX Runtime with one OrtEnv.
type Runtime struct {
	lib     uintptr
	api     []uintptr
	env     uintptr
	mem     uintptr // CPU memory info
	alloc   uintptr // default allocator (not owned)
	coreml  uintptr // OrtSessionOptionsAppendExecutionProvider_CoreML, or 0
	version string
	mu      sync.Mutex
	closed  bool
}

// Load opens the shared library at path and creates the environment.
func Load(path string) (*Runtime, error) {
	lib, err := openLibrary(path)
	if err != nil {
		return nil, fmt.Errorf("onnxruntime: %w", err)
	}
	base, err := symbol(lib, "OrtGetApiBase")
	if err != nil {
		return nil, fmt.Errorf("onnxruntime: %w", err)
	}
	baseTable, _, _ := purego.SyscallN(base)
	if baseTable == 0 {
		return nil, errors.New("onnxruntime: OrtGetApiBase returned nothing")
	}
	// struct OrtApiBase { GetApi(uint32), GetVersionString() }
	baseFns := unsafe.Slice((*uintptr)(ptr(baseTable)), 2)
	r := &Runtime{lib: lib}
	if v, _, _ := purego.SyscallN(baseFns[1]); v != 0 {
		r.version = goString(v)
	}
	apiPtr, _, _ := purego.SyscallN(baseFns[0], APIVersion)
	if apiPtr == 0 {
		return nil, fmt.Errorf("onnxruntime %s does not serve API version %d", r.version, APIVersion)
	}
	r.api = unsafe.Slice((*uintptr)(ptr(apiPtr)), apiLen)
	if fn, err := symbol(lib, "OrtSessionOptionsAppendExecutionProvider_CoreML"); err == nil {
		r.coreml = fn
	}

	logid := cString("vnvr-ai")
	if err := r.call(idxCreateEnv, logError, uintptr(unsafe.Pointer(&logid[0])), uintptr(unsafe.Pointer(&r.env))); err != nil {
		return nil, err
	}
	runtime.KeepAlive(logid)
	_ = r.call(idxDisableTelemetryEvents, r.env)
	if err := r.call(idxCreateCpuMemoryInfo, allocatorDevice, memTypeDefault, uintptr(unsafe.Pointer(&r.mem))); err != nil {
		r.Close()
		return nil, err
	}
	if err := r.call(idxGetAllocatorWithDefaultOptions, uintptr(unsafe.Pointer(&r.alloc))); err != nil {
		r.Close()
		return nil, err
	}
	return r, nil
}

// Version is the runtime's version string, e.g. "1.22.0".
func (r *Runtime) Version() string { return r.version }

// HasCoreML reports whether the CoreML execution provider is built in.
func (r *Runtime) HasCoreML() bool { return r.coreml != 0 }

// Close releases the environment. Sessions must be closed first.
func (r *Runtime) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return
	}
	r.closed = true
	if r.mem != 0 {
		r.release(idxReleaseMemoryInfo, r.mem)
	}
	if r.env != 0 {
		r.release(idxReleaseEnv, r.env)
	}
}

// call runs an OrtApi function that returns OrtStatus* and turns a status
// into an error. Pointer arguments must be written as
// uintptr(unsafe.Pointer(&x)) in the call itself: go:uintptrescapes then
// moves x to the heap, where it cannot move during the C call.
//
//go:uintptrescapes
func (r *Runtime) call(idx int, args ...uintptr) error {
	st, _, _ := purego.SyscallN(r.api[idx], args...)
	if st == 0 {
		return nil
	}
	msgPtr, _, _ := purego.SyscallN(r.api[idxGetErrorMessage], st)
	msg := goString(msgPtr)
	purego.SyscallN(r.api[idxReleaseStatus], st)
	return fmt.Errorf("onnxruntime: %s", msg)
}

func (r *Runtime) release(idx int, obj uintptr) {
	purego.SyscallN(r.api[idx], obj)
}

// Options configure a session.
type Options struct {
	// Threads is the intra-op thread count; 0 lets ONNX Runtime choose.
	Threads int
	// Accelerate adds the platform's execution provider when there is one
	// (CoreML on macOS). Unsupported nodes fall back to the CPU.
	Accelerate bool
}

// Session is one loaded model. Run may be called from several goroutines.
type Session struct {
	r       *Runtime
	h       uintptr
	inputs  []string
	outputs []string
	inC     [][]byte
	outC    [][]byte
	// Provider is "coreml" or "cpu".
	Provider string
}

// NewSession loads a model from its bytes.
func (r *Runtime) NewSession(model []byte, o Options) (*Session, error) {
	if len(model) == 0 {
		return nil, errors.New("onnxruntime: empty model")
	}
	var so uintptr
	if err := r.call(idxCreateSessionOptions, uintptr(unsafe.Pointer(&so))); err != nil {
		return nil, err
	}
	defer r.release(idxReleaseSessionOptions, so)
	_ = r.call(idxSetSessionGraphOptimization, so, graphOptimizeAll)
	if o.Threads > 0 {
		_ = r.call(idxSetIntraOpNumThreads, so, uintptr(o.Threads))
		_ = r.call(idxSetInterOpNumThreads, so, 1)
	}
	provider := "cpu"
	if o.Accelerate && r.coreml != 0 {
		st, _, _ := purego.SyscallN(r.coreml, so, coremlFlagNone)
		if st == 0 {
			provider = "coreml"
		} else {
			purego.SyscallN(r.api[idxReleaseStatus], st)
		}
	}
	s := &Session{r: r, Provider: provider}
	if err := r.call(idxCreateSessionFromArray, r.env, uintptr(unsafe.Pointer(&model[0])), uintptr(len(model)), so, uintptr(unsafe.Pointer(&s.h))); err != nil {
		return nil, err
	}
	runtime.KeepAlive(model)
	var err error
	if s.inputs, err = s.names(idxSessionGetInputCount, idxSessionGetInputName); err != nil {
		s.Close()
		return nil, err
	}
	if s.outputs, err = s.names(idxSessionGetOutputCount, idxSessionGetOutputName); err != nil {
		s.Close()
		return nil, err
	}
	for _, n := range s.inputs {
		s.inC = append(s.inC, cString(n))
	}
	for _, n := range s.outputs {
		s.outC = append(s.outC, cString(n))
	}
	return s, nil
}

func (s *Session) names(countIdx, nameIdx int) ([]string, error) {
	var n uintptr
	if err := s.r.call(countIdx, s.h, uintptr(unsafe.Pointer(&n))); err != nil {
		return nil, err
	}
	out := make([]string, 0, n)
	for i := uintptr(0); i < n; i++ {
		var p uintptr
		if err := s.r.call(nameIdx, s.h, i, s.r.alloc, uintptr(unsafe.Pointer(&p))); err != nil {
			return nil, err
		}
		out = append(out, goString(p))
		_ = s.r.call(idxAllocatorFree, s.r.alloc, p)
	}
	return out, nil
}

// Inputs and Outputs are the model's tensor names, in order.
func (s *Session) Inputs() []string  { return s.inputs }
func (s *Session) Outputs() []string { return s.outputs }

// Tensor is a float32 tensor, or a uint8 one when U8 is set (inputs only:
// outputs are always read as float32).
type Tensor struct {
	Shape []int64
	Data  []float32
	U8    []byte
}

// Run feeds one tensor per model input (in Inputs order) and returns every
// output, copied into Go memory. Old exports list their weights as inputs
// after the real ones: those may be left out, and keep their stored values
// (ONNX Runtime fails when a real one is missing).
func (s *Session) Run(in ...Tensor) ([]Tensor, error) {
	if len(in) == 0 || len(in) > len(s.inputs) {
		return nil, fmt.Errorf("onnxruntime: model wants %d inputs, got %d", len(s.inputs), len(in))
	}
	vals := make([]uintptr, len(in))
	defer func() {
		for _, v := range vals {
			if v != 0 {
				s.r.release(idxReleaseValue, v)
			}
		}
	}()
	for i, t := range in {
		n := int64(1)
		for _, d := range t.Shape {
			n *= d
		}
		data, size, elem, count := unsafe.Pointer(nil), 0, uintptr(elemFloat), len(t.Data)
		if t.U8 != nil {
			count, elem = len(t.U8), elemUint8
		}
		if n != int64(count) || n == 0 {
			return nil, fmt.Errorf("onnxruntime: input %d: shape %v does not match %d values", i, t.Shape, count)
		}
		if t.U8 != nil {
			data, size = unsafe.Pointer(&t.U8[0]), len(t.U8)
		} else {
			data, size = unsafe.Pointer(&t.Data[0]), len(t.Data)*4
		}
		if err := s.r.call(idxCreateTensorWithDataAsOrtValue, s.r.mem,
			uintptr(data), uintptr(size),
			uintptr(unsafe.Pointer(&t.Shape[0])), uintptr(len(t.Shape)), elem, uintptr(unsafe.Pointer(&vals[i]))); err != nil {
			return nil, err
		}
	}
	inNames := make([]uintptr, len(s.inC))
	for i, c := range s.inC {
		inNames[i] = uintptr(unsafe.Pointer(&c[0]))
	}
	outNames := make([]uintptr, len(s.outC))
	for i, c := range s.outC {
		outNames[i] = uintptr(unsafe.Pointer(&c[0]))
	}
	outs := make([]uintptr, len(s.outC))
	err := s.r.call(idxRun, s.h, 0, uintptr(unsafe.Pointer(&inNames[0])), uintptr(unsafe.Pointer(&vals[0])), uintptr(len(vals)),
		uintptr(unsafe.Pointer(&outNames[0])), uintptr(len(outNames)), uintptr(unsafe.Pointer(&outs[0])))
	runtime.KeepAlive(in)
	runtime.KeepAlive(s.inC)
	runtime.KeepAlive(s.outC)
	defer func() {
		for _, v := range outs {
			if v != 0 {
				s.r.release(idxReleaseValue, v)
			}
		}
	}()
	if err != nil {
		return nil, err
	}
	res := make([]Tensor, len(outs))
	for i, v := range outs {
		t, err := s.read(v)
		if err != nil {
			return nil, err
		}
		res[i] = t
	}
	return res, nil
}

func (s *Session) read(v uintptr) (Tensor, error) {
	var info uintptr
	if err := s.r.call(idxGetTensorTypeAndShape, v, uintptr(unsafe.Pointer(&info))); err != nil {
		return Tensor{}, err
	}
	defer s.r.release(idxReleaseTensorTypeAndShapeInfo, info)
	var nd uintptr
	if err := s.r.call(idxGetDimensionsCount, info, uintptr(unsafe.Pointer(&nd))); err != nil {
		return Tensor{}, err
	}
	shape := make([]int64, nd)
	if nd > 0 {
		if err := s.r.call(idxGetDimensions, info, uintptr(unsafe.Pointer(&shape[0])), nd); err != nil {
			return Tensor{}, err
		}
	}
	var count uintptr
	if err := s.r.call(idxGetTensorShapeElementCount, info, uintptr(unsafe.Pointer(&count))); err != nil {
		return Tensor{}, err
	}
	var data uintptr
	if err := s.r.call(idxGetTensorMutableData, v, uintptr(unsafe.Pointer(&data))); err != nil {
		return Tensor{}, err
	}
	out := make([]float32, count)
	if count > 0 {
		copy(out, unsafe.Slice((*float32)(ptr(data)), count))
	}
	return Tensor{Shape: shape, Data: out}, nil
}

// Close releases the session.
func (s *Session) Close() {
	if s.h != 0 {
		s.r.release(idxReleaseSession, s.h)
		s.h = 0
	}
}

// ---- helpers ----

func cString(s string) []byte {
	b := make([]byte, len(s)+1)
	copy(b, s)
	return b
}

// ptr turns an address returned by C into a pointer (C memory, not Go's).
func ptr(a uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&a))
}

func goString(p uintptr) string {
	if p == 0 {
		return ""
	}
	n := 0
	for *(*byte)(unsafe.Add(ptr(p), n)) != 0 {
		n++
	}
	return string(unsafe.Slice((*byte)(ptr(p)), n))
}
