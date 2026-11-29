//go:build !windows

package audio

import "os/exec"

func hideDecoderWindow(*exec.Cmd) {}
