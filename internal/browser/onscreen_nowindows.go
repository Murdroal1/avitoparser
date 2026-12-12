//go:build !windows

package browser

import "os/exec"

// На не-Windows окно открывается там, где просит система.
func bringOnScreen(cmd *exec.Cmd) {}
