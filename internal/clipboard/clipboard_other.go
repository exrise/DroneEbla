//go:build !windows

package clipboard

// read — буфер обмена вне Windows не поддерживается (игра рассчитана на Windows).
func read() string { return "" }
