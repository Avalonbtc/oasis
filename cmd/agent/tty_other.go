//go:build !linux

package main

func enterRawMode() func() {
	return func() {}
}
