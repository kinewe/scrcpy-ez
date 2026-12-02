//go:build !windows

package app

var windowPosVisible = func(x, y, w, h int) bool { return true }
