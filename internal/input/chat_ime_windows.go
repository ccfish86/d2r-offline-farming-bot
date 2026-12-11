//go:build windows

package input

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows IMM conversion-mode flags (imm.h). IMECF_MODE is the 0x3 mask of the
// conversion mode itself: 0 = ALPHANUMERIC (direct English), 3 = NATIVE (the
// active IME composes input). IMECF_OPEN (0x4) only controls window visibility
// and must be preserved.
const (
	imeCmodeModeMask uint32 = 0x00000003
)

var (
	modImm32                   = windows.NewLazySystemDLL("imm32.dll")
	procImmGetContext          = modImm32.NewProc("ImmGetContext")
	procImmReleaseContext      = modImm32.NewProc("ImmReleaseContext")
	procImmGetConversionStatus = modImm32.NewProc("ImmGetConversionStatus")
	procImmSetConversionStatus = modImm32.NewProc("ImmSetConversionStatus")
	suspendIME                 = suspendGameIME
	resumeIME                  = resumeGameIME
)

// imeState carries the exact conversion and sentence status of the bound game
// window so the chat input can restore it unchanged. Only the IMECF_MODE bits
// (0x3) of conversion are rewritten while typing; the saved full masks also
// hold open/sentence/implicit-layout flags which must never be clobbered.
type imeState struct {
	handle     uintptr // HIMC; zero when no IME context existed.
	conversion uint32
	sentence   uint32
}

// suspendGameIME disables IME conversion on the bound D2R window for the
// calling thread. A Chinese input method would otherwise swallow the raw
// virtual keys of the chat command into a pinyin composition window: the
// submit Enter commits the composition instead of sending the command, the
// chat box stays open, and every later gameplay key is typed into it.
func suspendGameIME(hwnd uintptr) (imeState, bool) {
	if hwnd == 0 {
		return imeState{}, false
	}
	himc, _, _ := procImmGetContext.Call(hwnd)
	if himc == 0 {
		return imeState{}, false
	}
	var conversion, sentence uint32
	if ret, _, _ := procImmGetConversionStatus.Call(
		himc,
		uintptr(unsafe.Pointer(&conversion)),
		uintptr(unsafe.Pointer(&sentence)),
	); ret == 0 {
		procImmReleaseContext.Call(hwnd, himc)
		return imeState{}, false
	}
	if conversion&imeCmodeModeMask == 0 {
		// Already alphanumeric (direct English) conversion; nothing to suspend.
		procImmReleaseContext.Call(hwnd, himc)
		return imeState{}, false
	}
	// Clearing the mode bits selects IMECF_ALPHANUMERIC: the IME stays loaded
	// but passes raw virtual keys through uncomposed while the command is typed.
	procImmSetConversionStatus.Call(himc, uintptr(conversion&^imeCmodeModeMask), uintptr(sentence))
	return imeState{handle: himc, conversion: conversion, sentence: sentence}, true
}

// resumeGameIME restores the saved conversion and sentence status and releases
// the context.
func resumeGameIME(hwnd uintptr, state imeState) {
	if hwnd == 0 || state.handle == 0 {
		return
	}
	procImmSetConversionStatus.Call(state.handle, uintptr(state.conversion), uintptr(state.sentence))
	procImmReleaseContext.Call(hwnd, state.handle)
}
