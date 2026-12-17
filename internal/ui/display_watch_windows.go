//go:build windows

package ui

import (
	"time"
	"unsafe"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver"
	"golang.org/x/sys/windows"
)

var (
	procGetSystemMetrics      = modUser32.NewProc("GetSystemMetrics")
	procIsWindowVisible       = modUser32.NewProc("IsWindowVisible")
	procMonitorFromWindow     = modUser32.NewProc("MonitorFromWindow")
	procGetMonitorInfoW       = modUser32.NewProc("GetMonitorInfoW")
	procSetWindowPos          = modUser32.NewProc("SetWindowPos")
	procSystemParametersInfoW = modUser32.NewProc("SystemParametersInfoW")
	modShcore                 = windows.NewLazySystemDLL("shcore.dll")
	procGetDpiForMonitor      = modShcore.NewProc("GetDpiForMonitor")
)

const (
	smXVirtualScreen  = 76
	smYVirtualScreen  = 77
	smCXVirtualScreen = 78
	smCYVirtualScreen = 79
	smCMonitors       = 80

	// Target window size (logical) from NewMainWindow, and the room to leave
	// for the title bar / borders (physical px) when shrinking to the work area.
	defaultW, defaultH = 1040, 780
	chromeW, chromeH   = 16, 48

	// Default content floor (see newMinSizeWrap in main_window.go).
	defaultFloorW, defaultFloorH = 1000, 720

	spiGetWorkArea = 0x0030

	monitorDefaultToNearest = 2 // MONITOR_DEFAULTTONEAREST
	mdtEffectiveDPI         = 0 // MDT_EFFECTIVE_DPI
	swpNoSize               = 0x0001
	swpNoZOrder             = 0x0004
	swpNoActivate           = 0x0010
)

type winRect struct{ left, top, right, bottom int32 }

type monitorInfo struct {
	cbSize    uint32
	rcMonitor winRect
	rcWork    winRect
	dwFlags   uint32
}

// displaySig identifies the desktop geometry plus the window monitor's
// effective DPI: a reconnect at the same resolution but a different DPI
// (common with RDP) must still trigger a refit.
func displaySig(hwnd uintptr) (sig [6]int32, ok bool) {
	for i, m := range [...]uintptr{smXVirtualScreen, smYVirtualScreen, smCXVirtualScreen, smCYVirtualScreen, smCMonitors} {
		v, _, _ := procGetSystemMetrics.Call(m)
		sig[i] = int32(v)
	}
	if hwnd == 0 {
		return sig, false
	}
	hmon, _, _ := procMonitorFromWindow.Call(hwnd, monitorDefaultToNearest)
	if hmon == 0 {
		return sig, false
	}
	var xDPI, yDPI uint32
	if r, _, _ := procGetDpiForMonitor.Call(hmon, mdtEffectiveDPI, uintptr(unsafe.Pointer(&xDPI)), uintptr(unsafe.Pointer(&yDPI))); r == 0 {
		sig[5] = int32(xDPI)
	}
	return sig, true
}

// WatchDisplayChanges re-fits the window after the desktop geometry changes
// (RDP connect/disconnect, resolution or monitor change). Fyne only re-detects
// its scale when the window is moved and never re-fits the size, so after such
// a change the window keeps a stale scale/size and can end up bigger than the
// screen. We poll (no message loop is exposed by Fyne) and apply the fix once
// the signature is stable for three polls and the window is actually visible,
// so a window hidden in the tray is fixed on Show. The stability wait matters:
// an RDP mode switch settles over several steps, and refitting against an
// intermediate mode would leave the window sized for a display that is already
// gone.
func WatchDisplayChanges(a fyne.App, w fyne.Window) {
	go func() {
		tr := &displayTracker{}
		for range time.Tick(time.Second) {
			fyne.Do(func() {
				// HWND first: the DPI half of the signature needs it. Without a
				// window yet there is nothing to compare against.
				hwnd := windowHWND(w)
				if hwnd == 0 {
					return
				}
				sig, ok := displaySig(hwnd)
				if !ok {
					return
				}
				if tr.poll(sig, isWindowVisible(hwnd)) {
					refit(a, w, hwnd)
				}
			})
		}
	}()
}

// windowHWND returns the native window handle, or 0 if unavailable.
func windowHWND(w fyne.Window) uintptr {
	nw, ok := w.(driver.NativeWindow)
	if !ok {
		return 0
	}
	var hwnd uintptr
	nw.RunNative(func(c any) {
		if ctx, ok := c.(driver.WindowsWindowContext); ok {
			hwnd = ctx.HWND
		}
	})
	return hwnd
}

func isWindowVisible(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	r, _, _ := procIsWindowVisible.Call(hwnd)
	return r != 0
}

// windowWorkArea returns the work area (physical px) of the monitor the window
// is on — the primary monitor only when no HWND is available.
func windowWorkArea(hwnd uintptr) (winRect, bool) {
	var mi monitorInfo
	mi.cbSize = uint32(unsafe.Sizeof(mi))
	if hwnd != 0 {
		hmon, _, _ := procMonitorFromWindow.Call(hwnd, monitorDefaultToNearest)
		if hmon != 0 {
			if r, _, _ := procGetMonitorInfoW.Call(hmon, uintptr(unsafe.Pointer(&mi))); r != 0 {
				return mi.rcWork, true
			}
		}
	}
	// shortcut: no HWND (window not created yet) — fall back to the primary work area.
	r, _, _ := procSystemParametersInfoW.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&mi.rcWork)), 0)
	if r == 0 {
		return winRect{}, false
	}
	return mi.rcWork, true
}

func refit(a fyne.App, w fyne.Window, hwnd uintptr) {
	// Re-applying the theme makes Fyne recompute the DPI scale for the new monitor mode.
	a.Settings().SetTheme(a.Settings().Theme())

	wa, ok := windowWorkArea(hwnd)
	if !ok {
		return
	}
	s := w.Canvas().Scale()
	if s <= 0 {
		s = 1
	}
	workW := float32(wa.right-wa.left-chromeW) / s
	workH := float32(wa.bottom-wa.top-chromeH) / s

	size := fyne.NewSize(
		min(defaultW, workW),
		min(defaultH, workH),
	)

	// Fyne's Resize never goes below the content MinSize, so on a small screen
	// the floor must come down with the window or the clamp silently loses.
	// On a big screen the floor goes back up to its default.
	if contentWrap != nil {
		contentWrap.setFloor(fyne.NewSize(
			min(defaultFloorW, workW),
			min(defaultFloorH, workH),
		))
	}

	w.Resize(size)

	// Fyne's CenterOnScreen uses the window's cached physical size/position,
	// which can be stale right after a mode switch; snap the HWND to the
	// work-area center directly so the window cannot land off-screen.
	centeredX := (wa.left+wa.right)/2 - (int32(size.Width*s)+chromeW)/2
	centeredY := (wa.top+wa.bottom)/2 - (int32(size.Height*s)+chromeH)/2
	const hwndTop = 0
	_, _, _ = procSetWindowPos.Call(
		hwnd, hwndTop,
		uintptr(centeredX), uintptr(centeredY), 0, 0,
		swpNoSize|swpNoZOrder|swpNoActivate,
	)
	// Fyne learns the new position from the GLFW move event this triggers.
}
