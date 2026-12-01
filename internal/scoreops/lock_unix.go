//go:build unix

package scoreops

import (
	"os"

	"golang.org/x/sys/unix"
)

func lockRevisions(file *os.File) error {
	return unix.Flock(int(file.Fd()), unix.LOCK_EX)
}

func replaceRevision(source, target string) error {
	return os.Rename(source, target)
}
