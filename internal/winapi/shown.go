package winapi

// A janela está à vista na tela? Serve para saber se a pessoa pode estar assistindo a uma
// transmissão mesmo com outro programa em foco (o app na segunda tela, por exemplo).

import (
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	procGetWindow             = user32.NewProc("GetWindow")
	procMonitorFromPoint      = user32.NewProc("MonitorFromPoint")
	procOpenInputDesktop      = user32.NewProc("OpenInputDesktop")
	procCloseDesktop          = user32.NewProc("CloseDesktop")
	procDwmGetWindowAttribute = windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmGetWindowAttribute")
)

const (
	gwHwndPrev               = 3
	wsExTransparent          = 0x20
	wsExLayered              = 0x80000
	dwmwaExtendedFrameBounds = 9
	dwmwaCloaked             = 14

	shownGrid = 12   // pontos conferidos em cada direção
	shownMin  = 0.10 // fração da janela à vista para contar como visível
)

// WindowShown diz se dá para ver a janela: aberta (nem minimizada, nem na bandeja, nem em
// outra área de trabalho), com o PC desbloqueado, e sem outras janelas cobrindo quase tudo.
// Não precisa estar em foco.
func WindowShown(hwnd uintptr) bool {
	if !onScreen(hwnd) || locked() {
		return false
	}
	var above []Rect
	h := hwnd
	for i := 0; i < 2000; i++ { // da nossa janela até a que está mais na frente
		if h, _, _ = procGetWindow.Call(h, gwHwndPrev); h == 0 {
			break
		}
		if covers(h) {
			above = append(above, frameRect(h))
		}
	}
	return shownFraction(frameRect(hwnd), above, onAnyMonitor) >= shownMin
}

// shownFraction é a parte de w que está em algum monitor e fora das janelas da frente.
func shownFraction(w Rect, above []Rect, onMonitor func(x, y int32) bool) float64 {
	if w.R <= w.L || w.B <= w.T {
		return 0
	}
	seen := 0
	for i := int32(0); i < shownGrid; i++ {
	points:
		for j := int32(0); j < shownGrid; j++ {
			x := w.L + (w.R-w.L)*(2*i+1)/(2*shownGrid)
			y := w.T + (w.B-w.T)*(2*j+1)/(2*shownGrid)
			if !onMonitor(x, y) {
				continue
			}
			for _, r := range above {
				if x >= r.L && x < r.R && y >= r.T && y < r.B {
					continue points
				}
			}
			seen++
		}
	}
	return float64(seen) / (shownGrid * shownGrid)
}

// onScreen: aberta e nesta área de trabalho ("cloaked" = o Windows não a desenha).
func onScreen(hwnd uintptr) bool {
	if v, _, _ := procIsWindowVisible.Call(hwnd); v == 0 {
		return false
	}
	if ic, _, _ := procIsIconic.Call(hwnd); ic != 0 {
		return false
	}
	var cloaked uint32
	procDwmGetWindowAttribute.Call(hwnd, dwmwaCloaked, uintptr(unsafe.Pointer(&cloaked)), 4)
	return cloaked == 0
}

// covers diz se a janela esconde o que está atrás. Janelas em camadas ou que deixam o
// mouse passar costumam ser transparentes (overlay do Discord, da placa de vídeo).
func covers(hwnd uintptr) bool {
	if !onScreen(hwnd) {
		return false
	}
	const gwlExStyle = ^uintptr(19) // -20
	if ex, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlExStyle); ex&(wsExTransparent|wsExLayered) != 0 {
		return false
	}
	var pid uint32
	windows.GetWindowThreadProcessId(windows.HWND(hwnd), &pid)
	return pid != uint32(os.Getpid())
}

// frameRect é o retângulo que se vê (sem a borda invisível de redimensionar).
func frameRect(hwnd uintptr) Rect {
	var r Rect
	if hr, _, _ := procDwmGetWindowAttribute.Call(hwnd, dwmwaExtendedFrameBounds, uintptr(unsafe.Pointer(&r)), unsafe.Sizeof(r)); hr != 0 {
		procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	}
	return r
}

func onAnyMonitor(x, y int32) bool {
	// POINT vai por valor: x nos 32 bits de baixo, y nos de cima
	m, _, _ := procMonitorFromPoint.Call(uintptr(uint32(x))|uintptr(uint32(y))<<32, 0)
	return m != 0
}

// locked: com o PC bloqueado, a área de trabalho em uso é a do Windows e não abre.
func locked() bool {
	const desktopReadObjects = 1
	d, _, _ := procOpenInputDesktop.Call(0, 0, desktopReadObjects)
	if d == 0 {
		return true
	}
	procCloseDesktop.Call(d)
	return false
}
