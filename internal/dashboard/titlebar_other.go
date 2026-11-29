//go:build !darwin

package dashboard

import "fyne.io/fyne/v2"

// setWindowStatus appends the status to the window title where no native
// title-bar accessory is available.
func setWindowStatus(w fyne.Window, text, _ string) {
	w.SetTitle(windowTitle + " — " + text)
}
