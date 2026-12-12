//go:build !windows

package browser

// На других системах окно Chrome не прячем и не показываем.
func (c *Chrome) showBrowserWindow() bool { return false }

func (c *Chrome) parkBrowserWindow() {}
