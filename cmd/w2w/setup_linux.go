//go:build !windows

package main

import "fmt"

func setupWindows(port int, scope string, autoStart bool) error {
	return fmt.Errorf("setup-windows is only available on Windows")
}
