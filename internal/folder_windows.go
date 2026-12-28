package desktop

import "golang.org/x/sys/windows"

func openFolder(dir string) error {
	path, e := windows.UTF16PtrFromString(dir)
	if e != nil {
		return e
	}
	verb, _ := windows.UTF16PtrFromString("explore")
	return windows.ShellExecute(0, verb, path, nil, nil, windows.SW_SHOWNORMAL)
}
