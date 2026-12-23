//go:build !unix

package sandbox

// Left says whether dir holds something Own is for. Containers here keep no user of their own on the machine's files.
func Left(string, int) bool { return false }
