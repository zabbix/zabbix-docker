//go:build !windows

package secrets

import (
	"os"
	"os/exec"
)

func rehashDirectory(targetDir string) error {
	command := exec.Command("openssl", "rehash", targetDir)
	command.Stderr = os.Stderr
	return command.Run()
}
