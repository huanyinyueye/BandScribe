//go:build !windows

package practice

import "os/exec"

func hideConsole(*exec.Cmd) {}
