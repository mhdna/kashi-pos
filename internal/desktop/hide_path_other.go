//go:build !windows

package desktop

// hidePath is a no-op off Windows: the leading dot already hides the folder.
func HidePath(string) {}
