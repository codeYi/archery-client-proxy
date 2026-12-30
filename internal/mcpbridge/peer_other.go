//go:build !linux && !darwin && !windows

package mcpbridge

func sameUser(int) bool { return false }
