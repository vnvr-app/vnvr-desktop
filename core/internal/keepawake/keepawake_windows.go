package keepawake

import (
	"runtime"
	"syscall"
)

// Windows: SetThreadExecutionState with ES_CONTINUOUS holds for as long as
// the calling thread lives, so one locked goroutine owns the request.
const (
	esContinuous     = 0x80000000
	esSystemRequired = 0x00000001
)

var setThreadExecutionState = syscall.NewLazyDLL("kernel32.dll").NewProc("SetThreadExecutionState")

type execState struct{ stop chan struct{} }

func newSystem() holder { return &execState{} }

func (e *execState) acquire() error {
	if err := setThreadExecutionState.Find(); err != nil {
		return err
	}
	stop := make(chan struct{})
	ready := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		setThreadExecutionState.Call(esContinuous | esSystemRequired)
		close(ready)
		<-stop
		setThreadExecutionState.Call(esContinuous)
	}()
	<-ready
	e.stop = stop
	return nil
}

func (e *execState) release() {
	if e.stop != nil {
		close(e.stop)
		e.stop = nil
	}
}
