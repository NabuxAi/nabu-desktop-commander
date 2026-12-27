package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

func accessDialog(message string, confirm bool) bool {
	title, _ := syscall.UTF16PtrFromString("Nabu Commander | Windows Access")
	line, err := syscall.UTF16PtrFromString(message)
	if err != nil {
		return false
	}
	style := uintptr(0x40 | 0x10000 | 0x80000 | 0x100000)
	if confirm {
		style |= 4 | 0x100
	}
	answer, _, _ := syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(line)), uintptr(unsafe.Pointer(title)), style)
	return answer == 6
}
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
	// Retain the legacy columns and add process I/O rates alongside memory.
	// Process I/O includes network traffic. Disk queue rates come from the drive counters.
	var script string
	switch key {
	case "processes":
		script = `$rates = @{}
Get-CimInstance Win32_PerfFormattedData_PerfProc_Process -ErrorAction SilentlyContinue |
    Where-Object { $_.IDProcess -gt 0 } |
    ForEach-Object { $rates[[int]$_.IDProcess] = $_ }
Get-Process | ForEach-Object {
    $io = $rates[$_.Id]
    [pscustomobject]@{
        Id = $_.Id
        ProcessName = $_.ProcessName
        WorkingSet64 = $_.WorkingSet64
        IODataOperationsPersec = $io.IODataOperationsPersec
        IOReadOperationsPersec = $io.IOReadOperationsPersec
        IOWriteOperationsPersec = $io.IOWriteOperationsPersec
        IOReadBytesPersec = $io.IOReadBytesPersec
        IOWriteBytesPersec = $io.IOWriteBytesPersec
    }
} | Sort-Object IODataOperationsPersec,WorkingSet64 -Descending | Select-Object -First 120 | ConvertTo-Json -Compress`
	case "disks":
		script = `$rates = @{}
Get-CimInstance Win32_PerfFormattedData_PerfDisk_LogicalDisk -ErrorAction SilentlyContinue |
    ForEach-Object { $rates[$_.Name] = $_ }
Get-CimInstance Win32_LogicalDisk -Filter 'DriveType=3' | ForEach-Object {
    $disk = $rates[$_.DeviceID]
    [pscustomobject]@{
        DeviceID = $_.DeviceID
        Size = $_.Size
        FreeSpace = $_.FreeSpace
        DiskReadsPerSec = $disk.DiskReadsPerSec
        DiskWritesPerSec = $disk.DiskWritesPerSec
        DiskReadBytesPerSec = $disk.DiskReadBytesPerSec
        DiskWriteBytesPerSec = $disk.DiskWriteBytesPerSec
        CurrentDiskQueueLength = $disk.CurrentDiskQueueLength
    }
} | ConvertTo-Json -Compress`
	case "system":
		script = `Get-CimInstance Win32_OperatingSystem | Select-Object Caption,Version,OSArchitecture,TotalVisibleMemorySize,FreePhysicalMemory | ConvertTo-Json -Compress`
	default:
		return accessFail("expected system, disks, or processes")
	}
	exe, e := checkPowerShell()
	if e != nil {
		return accessFail("Windows PowerShell unavailable")
	}
	b, e := runTool(ctx, nil, exe, "-NoProfile", "-NonInteractive", "-Command", "[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; "+script)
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

func accessWindows() error {
	u, err := url.Parse(accessOrigin)
	if err != nil || u.Scheme != "https" || !strings.HasSuffix(u.Hostname(), ".chatgpt.site") || u.User != nil || u.Port() != "" || accessOrigin != "https://"+u.Hostname() {
		return errors.New("a private Nabu site must be configured at build time")
	}
	sysDir := filepath.Join(os.Getenv("SystemRoot"), "System32")
	if !filepath.IsAbs(sysDir) || os.Chdir(sysDir) != nil {
		return errors.New("system directory unavailable")
	}
	dir, e := os.UserCacheDir()
	if e != nil {
		return e
	}
	base := filepath.Join(dir, "NabuCommander", "Access")
	grant := filepath.Join(base, "standalone-approval.json")
	if len(os.Args) > 2 && os.Args[2] == "revoke" {
		if err := os.Remove(grant); err != nil && !os.IsNotExist(err) {
			return err
		}
		fmt.Println("Access revoked.")
		return nil
	}
	self, e := os.Executable()
	if e != nil {
		return e
	}
	menu, e := os.UserConfigDir()
	if e != nil {
		return e
	}
	programs := filepath.Join(menu, "Microsoft", "Windows", "Start Menu", "Programs")
	target := filepath.Join(programs, "Nabu Windows Access.exe")
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	data := accessWindowsData()
	host, _ := os.Hostname()
	bridge := &accessBridge{origin: accessOrigin, key: token(), grantFile: grant, local: data, cancel: cancel, used: make(map[string]time.Time)}
	// Never inherit the standalone permissions from a scoped panel grant.
	bridge.grants = panelAccess{Files: true, Screen: true, Input: true, Apps: true}
	bridge.report = func(event, detail string) {
		fmt.Printf("%s   %s %s\n", time.Now().Format("15:04:05"), event, detail)
	}
	bridge.approve = func(account string) bool {
		msg := "نصب نابو برای همین کاربر و ذخیرهٔ مجوز برای حساب خصوصی بازشده؟\n\n" + host + "\n" + accessOrigin + "\n" + account[:10] + "\n\nتا وقتی برنامه و صفحهٔ اتصال باز هستند، این حساب می‌تواند بدون تأیید مجدد درایوهای ثابت را بررسی کند، فایل‌های متنی را بخواند و ویرایش کند، برنامه‌ها را باز کند، تصویر نمایشگر اصلی را ببیند و ماوس، صفحه‌کلید و صدا را کنترل کند و وضعیت سیستم و پردازش‌ها را بخواند. کنترل صفحه‌کلید می‌تواند به اجرای برنامه‌ها منجر شود.\n\nدر اولین اتصال فهرست نام و نوع موارد Downloads به فضای خصوصی این حساب می‌رود. برنامه در منوی Start نصب می‌شود و خودکار در ورود اجرا نمی‌شود. با بستن این پنجره اتصال قطع و با گزینهٔ «لغو مجوز» در صفحه اجازهٔ ذخیره‌شده حذف می‌شود. فقط اگر این حساب مال خودت است اجازه بده."
		if !accessDialog(msg, true) {
			return false
		}
		if os.MkdirAll(base, 0700) != nil || os.MkdirAll(programs, 0700) != nil || installAccessFile(self, target) != nil {
			accessDialog("ثبت برنامه در منوی Start انجام نشد. مجوز ذخیره نشد.", false)
			return false
		}
		fmt.Println("Approved. Nabu Windows Access installed in Start. Close this window to disconnect.")
		return true
	}
	if _, err := os.Stat(grant); err == nil {
		fmt.Println("Saved permission found. Use the original account or revoke this grant.")
	}
	fmt.Println("NABU WINDOWS ACCESS  |  " + accessVersion + "\nComputer: " + host + "\nPrivate connection: " + accessOrigin + "\nKeep this window and the Nabu page open. Close this window to stop.\nType REVOKE and press Enter to forget permission and disconnect.")
	go func() {
		var line string
		for {
			if _, e := fmt.Scanln(&line); e != nil {
				return
			}
			if strings.EqualFold(line, "revoke") {
				if e := os.Remove(grant); e != nil && !os.IsNotExist(e) {
					fmt.Println("Could not remove grant.")
				}
				cancel()
				return
			}
		}
	}()
	return serveAccess(ctx, bridge, func(link string) error {
		for _, key := range []string{"chrome", "edge"} {
			if exe, ok := data.apps[key]; ok {
				c := exec.Command(exe, link)
				if err := c.Start(); err == nil {
					go c.Wait()
					return nil
				}
			}
		}
		return openLink(link)
	})
}
func runAccess() error {
	err := accessWindows()
	if err != nil {
		accessDialog("اتصال برقرار نشد.\n"+err.Error(), false)
	}
	return err
}
