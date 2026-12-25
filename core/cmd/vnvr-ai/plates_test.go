package main

import "testing"

func TestPlateInputSide(t *testing.T) {
	for file, want := range map[string]int{
		"vnvr_plate_yolox_nano_416.onnx": 416,
		"vnvr_plate_yolox_nano_320.onnx": 320,
		"/x/y/plate_640.onnx":            640,
		"plate.onnx":                     416,
		"plate_v2.onnx":                  416,
		"plate_333.onnx":                 416, // not a multiple of 32
	} {
		if got := plateInputSide(file); got != want {
			t.Errorf("%s: %d, want %d", file, got, want)
		}
	}
}
