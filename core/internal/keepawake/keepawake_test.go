package keepawake

import (
	"errors"
	"testing"
)

type fakeSys struct {
	acquired, released int
	fail               error
}

func (f *fakeSys) acquire() error {
	if f.fail != nil {
		return f.fail
	}
	f.acquired++
	return nil
}
func (f *fakeSys) release() { f.released++ }

func TestHolder(t *testing.T) {
	f := &fakeSys{}
	h := &Holder{log: nil, sys: f}
	h.log = New(nil).log
	h.Set(true)
	h.Set(true)
	if f.acquired != 1 || !h.On() {
		t.Fatalf("acquired %d", f.acquired)
	}
	h.Set(false)
	h.Set(false)
	if f.released != 1 || h.On() {
		t.Fatalf("released %d", f.released)
	}
	f.fail = errors.New("no")
	h.Set(true)
	if h.On() {
		t.Fatal("on after a failed hold")
	}
}
