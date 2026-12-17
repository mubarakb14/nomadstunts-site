//go:build !unix

package main

// lockFile is a no-op where flock is unavailable. CGI mode is only used on Unix hosting;
// the long-running server is a single process and is guarded by in-memory mutexes.
func lockFile(string) (func(), error) { return func() {}, nil }
