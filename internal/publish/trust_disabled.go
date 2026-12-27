//go:build !darwin || !cgo || !workngn_draft

package publish

func signedProcess(int, string, string) bool { return false }
