//go:build !darwin

package ui

func watchMenus() {}

func menuOpen() bool { return false }
