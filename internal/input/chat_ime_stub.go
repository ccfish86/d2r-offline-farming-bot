//go:build !windows

package input

// imeState is the non-Windows counterpart of the Windows IMM suspend state;
// no IME backend exists on other platforms.
type imeState struct{}

var (
	suspendIME = func(_ uintptr) (imeState, bool) { return imeState{}, false }
	resumeIME  = func(_ uintptr, _ imeState) {}
)
