//go:build !unix

package study

// lock is a no-op where flock isn't available.
func lock(string) (func(), error) { return func() {}, nil }
