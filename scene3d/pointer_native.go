//go:build !js

package scene3d

// Desktop input is read from core.InputSnapshot in driver.input.
func (a *App) bindBrowser() (func(), error) { return func() {}, nil }
