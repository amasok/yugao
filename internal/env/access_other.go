//go:build !unix

package env

// canRun: the bits (or the extension on windows) decide.
func canRun(string) error { return nil }
