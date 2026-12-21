//go:build windows

package main

import "golang.org/x/sys/windows"

func setupConsole() {
	windows.SetConsoleOutputCP(65001)
}
