package audio

import (
	"os/exec"
	"syscall"
)

func hideDecoderWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}
