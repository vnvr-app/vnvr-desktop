//go:build windows

package ort

import "golang.org/x/sys/windows"

func openLibrary(path string) (uintptr, error) {
	// Search the DLL's own folder for its dependencies (DirectML.dll).
	h, err := windows.LoadLibraryEx(path, 0, windows.LOAD_WITH_ALTERED_SEARCH_PATH)
	return uintptr(h), err
}

func symbol(lib uintptr, name string) (uintptr, error) {
	return windows.GetProcAddress(windows.Handle(lib), name)
}
