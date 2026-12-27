package main

import (
	"context"
	"errors"

	"net/url"
	"os"
	"os/exec"

	"path/filepath"
	"strings"
	"syscall"

	"unsafe"
)

func accessWindowsData() localAccess {
	a := localAccess{map[string]string{}, sysDesktop{}, map[string]string{}}
	if dir, e := windowsDownloads(); e == nil {
		a.roots["Downloads"] = dir
	}
	if home, e := os.UserHomeDir(); e == nil {
		for _, k := range []string{"Desktop", "Documents", "Pictures", "Music", "Videos"} {
			dir := filepath.Join(home, k)
			if st, e := os.Lstat(dir); e == nil && st.IsDir() && st.Mode()&os.ModeSymlink == 0 {
				a.roots[k] = dir
			}
		}
	}
	drive := syscall.NewLazyDLL("kernel32.dll").NewProc("GetDriveTypeW")
	for l := 'A'; l <= 'Z'; l++ {
		dir := string(l) + ":\\"
		p, _ := syscall.UTF16PtrFromString(dir)
		k, _, _ := drive.Call(uintptr(unsafe.Pointer(p)))
		if k == 3 {
			a.roots[string(l)] = dir
		}
	}
	win := os.Getenv("SystemRoot")
	if filepath.IsAbs(win) {
		for _, item := range []string{"notepad", "calc", "mspaint", "taskmgr"} {
			path := filepath.Join(win, "System32", item+".exe")
			if info, e := os.Stat(path); e == nil && info.Mode().IsRegular() {
				a.apps[item] = path
			}
		}
	}
	for _, dir := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("LOCALAPPDATA")} {
		if !filepath.IsAbs(dir) {
			continue
		}
		for name, path := range map[string]string{"chrome": "Google/Chrome/Application/chrome.exe", "edge": "Microsoft/Edge/Application/msedge.exe", "firefox": "Mozilla Firefox/firefox.exe", "vlc": "VideoLAN/VLC/vlc.exe", "telegram": "Programs/Telegram Desktop/Telegram.exe"} {
			exe := filepath.Join(dir, filepath.FromSlash(path))
			if info, e := os.Stat(exe); e == nil && info.Mode().IsRegular() && a.apps[name] == "" {
				a.apps[name] = exe
			}
		}
	}
	return a
}
func accessDiagnostics(ctx context.Context, key string) accessOutput {
	var args []string
	switch key {
	case "processes":
		args = []string{"Get-Process | Sort-Object WorkingSet64 -Descending | Select-Object -First 120 Id,ProcessName,WorkingSet64 | ConvertTo-Json -Compress"}
	case "disks":
		args = []string{"Get-CimInstance Win32_LogicalDisk -Filter 'DriveType=3' | Select-Object DeviceID,Size,FreeSpace | ConvertTo-Json -Compress"}
	case "system":
		args = []string{"Get-CimInstance Win32_OperatingSystem | Select-Object Caption,Version,OSArchitecture,TotalVisibleMemorySize,FreePhysicalMemory | ConvertTo-Json -Compress"}
	default:
		return accessFail("expected system, disks, or processes")
	}
	exe := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	b, e := runTool(ctx, nil, exe, "-NoProfile", "-NonInteractive", "-Command", "[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; "+args[0])
	if e != nil || len(b) > accessLimit {
		return accessFail("diagnostics unavailable")
	}
	return accessOutput{"diagnostic": strings.TrimSpace(string(b))}
}

func runPanelAccess() error {
	u, err := url.Parse(accessOrigin)
	if err != nil || u.Scheme != "https" || !strings.HasSuffix(u.Hostname(), ".chatgpt.site") || u.User != nil || u.Port() != "" || accessOrigin != "https://"+u.Hostname() {
		panelEvent("unconfigured", "")
		return errors.New("no configured private site")
	}
	if len(os.Args) != 2 {
		return errors.New("no arguments supported")
	}
	system := filepath.Join(os.Getenv("SystemRoot"), "System32")
	if !filepath.IsAbs(system) || os.Chdir(system) != nil {
		return errors.New("system directory unavailable")
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	base := filepath.Join(dir, "NabuCommander", "Access")
	if os.MkdirAll(base, 0700) != nil {
		return errors.New("cannot access approval folder")
	}
	data := accessWindowsData()
	return panelAccessSession(os.Stdin, filepath.Join(base, "approval.json"), data, func(link string) error {
		for _, name := range []string{"chrome", "edge"} {
			if exe, ok := data.apps[name]; ok {
				c := exec.Command(exe, link)
				if c.Start() == nil {
					go c.Wait()
					return nil
				}
			}
		}
		return openLink(link)
	})
}
