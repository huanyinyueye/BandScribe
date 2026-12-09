//go:build !windows

package shared

import "os/exec"

func hideWindow(*exec.Cmd) {}
