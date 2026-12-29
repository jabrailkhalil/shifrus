package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/png"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// Served as a same-origin script only on the explicit --smoke path. This
// watches rendering, opens Settings, and never presses a protection control.
const panelSmokeJS = `(()=>{
    const send = message => window.chrome.webview.postMessage("smoke:"+message);
    addEventListener("error",()=>send("error"));
    addEventListener("unhandledrejection",()=>send("error"));
    const visible = el => !!el && el.getBoundingClientRect().width>0;
    let step = "home";
    window.chrome.webview.addEventListener("message",event=>{
        if(event.data==="open-settings" && step==="captured"){
            step="settings";
            document.getElementById("pcButton").click();
        }
    });
    const check = setInterval(()=>{
        const data = document.documentElement.dataset;
        const el = id=>document.getElementById(id);
        if(step==="home" && data.platform==="windows" && data.ready==="yes"
            && visible(el("caption")) && visible(el("protection")) && visible(el("protect"))
            && el("basicTitle").textContent.trim() && !el("pcButton").disabled) {
            step="captured";
            setTimeout(()=>send("home"),400);
        }
        if(step==="settings" && visible(el("privacyChoice")) && visible(el("follow-ads"))
            && !el("follow-ads").disabled){
            clearInterval(check);
            setTimeout(()=>send("settings"),400);
        }
    },150);
})();`

func addPanelSmokeProbe(mux *http.ServeMux, html []byte) []byte {
	mux.HandleFunc("/panel-smoke.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		_, _ = w.Write([]byte(panelSmokeJS))
	})
	return bytes.Replace(html, []byte("</head>"), []byte("<script src=\"/panel-smoke.js\"></script></head>"), 1)
}

var panelSmokeResult = make(chan error, 1)

func panelSmokeFailed(stage string) {
	select {
	case panelSmokeResult <- errors.New(stage):
	default:
	}
}

func beneath(path, root string) bool {
	if !filepath.IsAbs(root) || !filepath.IsAbs(path) {
		return false
	}
	relative, err := filepath.Rel(root, path)
	return err == nil && relative != "." && filepath.IsLocal(relative)
}

func validatePanelSmoke() error {
	root := os.Getenv("RUNNER_TEMP")
	cwd, err := os.Getwd()
	if err != nil || !beneath(cwd, root) || !beneath(os.Getenv("APPDATA"), root) ||
		!beneath(os.Getenv("LOCALAPPDATA"), root) {
		return errors.New("use a disposable working directory, APPDATA and LOCALAPPDATA under RUNNER_TEMP")
	}
	for _, key := range []string{"WEBVIEW2_BROWSER_EXECUTABLE_FOLDER", "WEBVIEW2_USER_DATA_FOLDER", "WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS"} {
		if os.Getenv(key) != "" {
			return fmt.Errorf("unexpected WebView2 override: %s", key)
		}
	}
	return nil
}

func runPanelSmoke(ctx context.Context, url string, access *panelAccess) error {
	if err := validatePanelSmoke(); err != nil {
		return err
	}
	// No browser fallback, instance credentials, launcher or exit mutations.
	done := launchNativePanel(url, access)
	if done == nil {
		return errors.New("WebView2 controller did not open")
	}
	defer closeNativePanel()
	select {
	case err := <-panelSmokeResult:
		return err
	case <-done:
		return errors.New("panel closed before the checks completed")
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(45 * time.Second):
		return errors.New("timed out waiting for the two WebView2 pages")
	}
}

func runtimeUnderProgramFiles(path string, programFiles ...string) bool {
	if !strings.EqualFold(filepath.Base(path), "msedgewebview2.exe") {
		return false
	}
	for _, base := range programFiles {
		if base != "" && beneath(path, filepath.Join(base, "Microsoft", "EdgeWebView", "Application")) {
			return true
		}
	}
	return false
}

func checkPanelRuntime(core *webObject) bool {
	var pid uint32
	if !core.call(37, uintptr(unsafe.Pointer(&pid))) || pid == 0 {
		return false
	}
	handle, err := syscall.OpenProcess(0x1000, false, pid)
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(handle)
	var buf [32768]uint16
	n := uint32(len(buf))
	ok, _, _ := panelKernel.NewProc("QueryFullProcessImageNameW").Call(uintptr(handle), 0,
		uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
	if ok == 0 || n >= uint32(len(buf)) {
		return false
	}
	path, err := filepath.EvalSymlinks(syscall.UTF16ToString(buf[:n]))
	if err != nil || !runtimeUnderProgramFiles(path, os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)")) {
		return false
	}
	log.Printf("WebView2 runtime %s", path)
	return true
}

func (p *nativePanel) onSmokeMessage(msg uintptr) {
	if !p.shown || p.controller == nil {
		panelSmokeFailed("controller not ready")
		return
	}
	switch msg {
	case panelSmokeHome:
		if p.smokePhase != 0 {
			return
		}
		core := p.controller.get(25)
		defer core.release()
		if core == nil || !checkPanelRuntime(core) {
			panelSmokeFailed("expected WebView2 Runtime under Program Files")
			return
		}
		p.smokePhase = 1
		p.capturePage("shifrus-win-smoke.png", func() {
			view := p.controller.get(25)
			defer view.release()
			command := syscall.StringToUTF16Ptr("open-settings")
			p.smokePhase = 2
			if !view.call(33, uintptr(unsafe.Pointer(command))) {
				panelSmokeFailed("opening settings")
			}
		})
	case panelSmokeSettings:
		if p.smokePhase != 2 {
			return
		}
		p.smokePhase = 3
		p.capturePage("shifrus-win-settings.png", func() {
			p.smokePhase = 4
			p.post(panelMinimize)
			p.post(panelRestore)
			p.post(panelSmokeRestore)
		})
	case panelSmokeRestore:
		visible, _, _ := isWindowVisible.Call(p.hwnd)
		minimized, _, _ := isIconic.Call(p.hwnd)
		if p.smokePhase != 4 || visible == 0 || minimized != 0 {
			panelSmokeFailed("panel did not restore")
			return
		}
		log.Print("WebView2 home, settings and restore passed")
		select {
		case panelSmokeResult <- nil:
		default:
		}
	}
}

// CapturePreview operates on this WebView only. It never reads the desktop
// or other windows. Its COM completion callback takes just an HRESULT.
var captureHandlerTable = [4]uintptr{
	webHandlerTable[0], webHandlerTable[1], webHandlerTable[2],
	syscall.NewCallback(func(h *webHandler, hr uintptr) uintptr { h.invoke(hr, nil); return 0 }),
}

func (p *nativePanel) capturePage(name string, next func()) {
	var stream *webObject
	result, _, _ := panelOLE.NewProc("CreateStreamOnHGlobal").Call(0, 1, uintptr(unsafe.Pointer(&stream)))
	if int32(result) < 0 || stream == nil {
		panelSmokeFailed("creating screenshot stream")
		return
	}
	handler := webCallback("697e05e9-3d8f-45fa-96f4-8ffe1ededaf5", func(hr uintptr, _ *webObject) {
		defer stream.release()
		if p.closed {
			return
		}
		if int32(hr) < 0 || !savePreview(stream, name) {
			panelSmokeFailed("WebView2 preview " + name)
			return
		}
		next()
	})
	handler.table = &captureHandlerTable
	defer webRelease(handler)
	core := p.controller.get(25)
	defer core.release()
	if !core.call(30, 0, uintptr(unsafe.Pointer(stream)), uintptr(unsafe.Pointer(handler))) {
		stream.release()
		panelSmokeFailed("CapturePreview")
	}
}

func savePreview(stream *webObject, name string) bool {
	if !stream.call(5, 0, 0, 0) {
		return false
	}
	var data bytes.Buffer
	var buffer [32768]byte
	for data.Len() <= 16<<20 {
		var count uint32
		if !stream.call(3, uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer)), uintptr(unsafe.Pointer(&count))) || count > uint32(len(buffer)) {
			return false
		}
		data.Write(buffer[:count])
		if count < uint32(len(buffer)) {
			break
		}
	}
	size, err := png.DecodeConfig(bytes.NewReader(data.Bytes()))
	if err != nil || size.Width < 280 || size.Height < 320 || data.Len() > 16<<20 {
		return false
	}
	file, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return false
	}
	_, err = file.Write(data.Bytes())
	return file.Close() == nil && err == nil
}
