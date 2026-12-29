//go:build !windows

package winshell

// Controller is a no-op stub on non-Windows platforms.
type Controller struct{}

// NewController creates a no-op shell controller on non-Windows platforms.
func NewController(_ string, _ []byte, _ TrayCallbacks) *Controller {
	return &Controller{}
}

func (c *Controller) Start() error                                      { return nil }
func (c *Controller) IsTrayActive() bool                                { return false }
func (c *Controller) SetMainWindowHWND(_ uintptr)                       {}
func (c *Controller) ApplyWindowIcon(_ uintptr)                         {}
func (c *Controller) BindMainWindow()                                   {}
func (c *Controller) BringMainWindowToFront()                           {}
func (c *Controller) SetTooltip(_ string)                               {}
func (c *Controller) SetTaskbarProgress(_ ProgressState, _, _ uint64) {}
func (c *Controller) SetWindowTheme(_ uintptr, _ string)                {}
func (c *Controller) Close()                                            {}
