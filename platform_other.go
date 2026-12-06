//go:build !darwin

package main

func setUpPlatform() {}

func platformArgs(args []string) []string { return args }
