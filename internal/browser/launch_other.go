//go:build !darwin

package browser

func platformAvailable(Browser) bool { return true }

func startBrowserProcess(b Browser, args []string, tz string) (*Process, error) {
	return startDirectProcess(b, args, tz)
}
