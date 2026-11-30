//go:build !windows

package desktop

func ConfigureWebView() error {
	return nil
}

func WebviewUserDataPath() string {
	return ""
}
