package winapi

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	dwmapi   = windows.NewLazySystemDLL("dwmapi.dll")

	procSHFileOperationW   = shell32.NewProc("SHFileOperationW")
	procSHQueryRecycleBinW = shell32.NewProc("SHQueryRecycleBinW")
	procSHEmptyRecycleBinW = shell32.NewProc("SHEmptyRecycleBinW")

	procDwmSetWindowAttribute = dwmapi.NewProc("DwmSetWindowAttribute")

	procFindWindowW               = user32.NewProc("FindWindowW")
	procShowWindow                = user32.NewProc("ShowWindow")
	procSetForegroundWindow       = user32.NewProc("SetForegroundWindow")
	procCreateIconFromResourceEx  = user32.NewProc("CreateIconFromResourceEx")
	procSendMessageW              = user32.NewProc("SendMessageW")
	procGetWindowLongPtrW         = user32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW         = user32.NewProc("SetWindowLongPtrW")
	procCallWindowProcW           = user32.NewProc("CallWindowProcW")
	procIsIconic                  = user32.NewProc("IsIconic")

	procGlobalMemoryStatusEx  = kernel32.NewProc("GlobalMemoryStatusEx")
	procSetProcessInformation = kernel32.NewProc("SetProcessInformation")
	procK32EmptyWorkingSet    = kernel32.NewProc("K32EmptyWorkingSet")
	procK32GetProcessMemInfo  = kernel32.NewProc("K32GetProcessMemoryInfo")
	procGetSystemTimes        = kernel32.NewProc("GetSystemTimes")
	procGetDriveTypeW         = kernel32.NewProc("GetDriveTypeW")
	procGetVolumeInformationW = kernel32.NewProc("GetVolumeInformationW")
	procGetDiskFreeSpaceExW   = kernel32.NewProc("GetDiskFreeSpaceExW")
)

const (
	foDelete          = 3
	fofSilence        = 0x0004
	fofNoConfirmation = 0x0010
	fofAllowUndo      = 0x0040
	fofNoErrorUI      = 0x0400

	sherNoConfirmation = 0x00000001
	sherNoProgressUI   = 0x00000002
	sherNoSound        = 0x00000004

	swHide    = 0
	swShow    = 5
	swRestore = 9

	wmClose   = 0x0010
	wmSetIcon = 0x0080
	iconSmall = 0
	iconBig   = 1

	gwlWndProc = ^uintptr(3) // -4 as uintptr

	dwmwaUseImmersiveDarkMode = 20
	dwmwaCaptionColor         = 35

	processPowerThrottling    = 4
	powerThrottlingVersion    = 1
	powerThrottlingEcoMask    = 0x1
	idlePriorityClass         = 0x00000040
	normalPriorityClass       = 0x00000020
	belowNormalPriorityClass  = 0x00004000

	driveFixed     = 3
	driveRemovable = 2
	driveRemote    = 4
)

// DriveInfo describes a mounted local filesystem drive.
type DriveInfo struct {
	Letter      string  `json:"letter"`
	Root        string  `json:"root"`
	Label       string  `json:"label"`
	FileSystem  string  `json:"fileSystem"`
	DriveType   string  `json:"driveType"`
	TotalBytes  uint64  `json:"totalBytes"`
	FreeBytes   uint64  `json:"freeBytes"`
	UsedBytes   uint64  `json:"usedBytes"`
	UsedPercent float64 `json:"usedPercent"`
}

// IsAdmin checks whether the current process has elevated Administrator privileges.
func IsAdmin() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

// RelaunchAsAdmin starts a new elevated instance of the current executable via UAC prompt.
func RelaunchAsAdmin() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	verb, _ := windows.UTF16PtrFromString("runas")
	file, _ := windows.UTF16PtrFromString(exe)
	args, _ := windows.UTF16PtrFromString("--elevated")
	dir, _ := windows.UTF16PtrFromString(filepath.Dir(exe))
	return windows.ShellExecute(0, verb, file, args, dir, swShow)
}

type shFileOpStructW struct {
	hwnd                  uintptr
	wFunc                 uint32
	pFrom                 *uint16
	pTo                   *uint16
	fFlags                uint16
	fAnyOperationsAborted int32
	hNameMappings         uintptr
	lpszProgressTitle     *uint16
}

// MoveToRecycleBin sends a file or folder to the Windows Recycle Bin safely.
func MoveToRecycleBin(path string) error {
	clean := filepath.Clean(path)
	u16, err := windows.UTF16FromString(clean)
	if err != nil {
		return err
	}
	// SHFileOperationW requires double-null-terminated string list.
	u16 = append(u16, 0)
	op := shFileOpStructW{
		wFunc:  foDelete,
		pFrom:  &u16[0],
		fFlags: fofSilence | fofNoConfirmation | fofAllowUndo | fofNoErrorUI,
	}
	ret, _, _ := procSHFileOperationW.Call(uintptr(unsafe.Pointer(&op)))
	if ret != 0 {
		return fmt.Errorf("Geri Dönüşüm Kutusu'na taşınamadı (kod: %d)", ret)
	}
	if op.fAnyOperationsAborted != 0 {
		return errors.New("işlem iptal edildi")
	}
	return nil
}

type shQueryRBInfo struct {
	cbSize      uint32
	i64Size     int64
	i64NumItems int64
}

// QueryRecycleBin returns total bytes and item count across all local Recycle Bins.
func QueryRecycleBin() (int64, int64, error) {
	info := shQueryRBInfo{cbSize: uint32(unsafe.Sizeof(shQueryRBInfo{}))}
	hr, _, _ := procSHQueryRecycleBinW.Call(0, uintptr(unsafe.Pointer(&info)))
	if hr != 0 {
		return 0, 0, fmt.Errorf("SHQueryRecycleBinW hata: 0x%x", hr)
	}
	return info.i64Size, info.i64NumItems, nil
}

// EmptyRecycleBin empties the Recycle Bin silently.
func EmptyRecycleBin() error {
	hr, _, _ := procSHEmptyRecycleBinW.Call(0, 0, sherNoConfirmation|sherNoProgressUI|sherNoSound)
	// E_UNEXPECTED (0x8000FFFF) is returned when the Recycle Bin is already empty.
	if hr != 0 && uint32(hr) != 0x8000FFFF {
		return fmt.Errorf("Geri Dönüşüm Kutusu boşaltılamadı (0x%x)", uint32(hr))
	}
	return nil
}

// OpenInExplorer opens Windows Explorer highlighting a file or opening a folder.
func OpenInExplorer(path string) error {
	clean := filepath.Clean(strings.TrimSpace(path))
	if !filepath.IsAbs(clean) || strings.ContainsAny(clean, "\"\r\n") {
		return errors.New("geçersiz dosya yolu")
	}
	st, err := os.Stat(clean)
	var cmdLine string
	if err == nil && st.IsDir() {
		cmdLine = fmt.Sprintf(`explorer.exe "%s"`, clean)
	} else {
		cmdLine = fmt.Sprintf(`explorer.exe /select,"%s"`, clean)
	}
	cmd := exec.Command("explorer.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: cmdLine}
	return cmd.Start()
}

// LaunchProcess starts an executable with optional arguments directly via ShellExecute (no cmd.exe shell parsing).
func LaunchProcess(exe, args string) error {
	exe = strings.TrimSpace(exe)
	if exe == "" {
		return errors.New("boş çalıştırılabilir dosya yolu")
	}
	verb, _ := windows.UTF16PtrFromString("open")
	filePtr, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	var argsPtr *uint16
	if strings.TrimSpace(args) != "" {
		argsPtr, err = windows.UTF16PtrFromString(args)
		if err != nil {
			return err
		}
	}
	return windows.ShellExecute(0, verb, filePtr, argsPtr, nil, swShow)
}

// OpenURL opens an external URL or Windows settings URI (e.g. ms-settings:windowsupdate).
func OpenURL(uri string) error {
	verb, _ := windows.UTF16PtrFromString("open")
	target, _ := windows.UTF16PtrFromString(uri)
	return windows.ShellExecute(0, verb, target, nil, nil, swShow)
}

// PickFolder opens a native Windows folder selection dialog via hidden STA PowerShell.
func PickFolder(ctx context.Context, title string) (string, error) {
	safeTitle := strings.ReplaceAll(title, `'`, `''`)
	script := fmt.Sprintf(`[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
Add-Type -AssemblyName System.Windows.Forms
[System.Windows.Forms.Application]::EnableVisualStyles()
$dlg = New-Object System.Windows.Forms.FolderBrowserDialog
$dlg.Description = '%s'
$dlg.UseDescriptionForTitle = $true
$dlg.ShowNewFolderButton = $false
$owner = New-Object System.Windows.Forms.Form
$owner.TopMost = $true
$res = $dlg.ShowDialog($owner)
$owner.Dispose()
if ($res -eq [System.Windows.Forms.DialogResult]::OK) { Write-Output $dlg.SelectedPath }
`, safeTitle)
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-STA", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(bytes.TrimPrefix(out, []byte{0xEF, 0xBB, 0xBF}))), nil
}

// PickFiles opens a native multi-select Windows file dialog.
func PickFiles(ctx context.Context, title string) ([]string, error) {
	safeTitle := strings.ReplaceAll(title, `'`, `''`)
	script := fmt.Sprintf(`[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
Add-Type -AssemblyName System.Windows.Forms
[System.Windows.Forms.Application]::EnableVisualStyles()
$dlg = New-Object System.Windows.Forms.OpenFileDialog
$dlg.Title = '%s'
$dlg.Multiselect = $true
$owner = New-Object System.Windows.Forms.Form
$owner.TopMost = $true
$res = $dlg.ShowDialog($owner)
$owner.Dispose()
if ($res -eq [System.Windows.Forms.DialogResult]::OK) { $dlg.FileNames | ForEach-Object { Write-Output $_ } }
`, safeTitle)
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-STA", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	raw := strings.TrimSpace(string(bytes.TrimPrefix(out, []byte{0xEF, 0xBB, 0xBF})))
	if raw == "" {
		return []string{}, nil
	}
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	var files []string
	for _, l := range lines {
		if t := strings.TrimSpace(l); t != "" {
			files = append(files, t)
		}
	}
	return files, nil
}

// SetWindowTheme applies Windows 11 dark/light DWM titlebar styling.
func SetWindowTheme(hwnd uintptr, dark bool, captionBGR uint32) {
	if hwnd == 0 {
		return
	}
	var darkVal int32
	if dark {
		darkVal = 1
	}
	_, _, _ = procDwmSetWindowAttribute.Call(hwnd, dwmwaUseImmersiveDarkMode, uintptr(unsafe.Pointer(&darkVal)), unsafe.Sizeof(darkVal))
	_, _, _ = procDwmSetWindowAttribute.Call(hwnd, dwmwaCaptionColor, uintptr(unsafe.Pointer(&captionBGR)), unsafe.Sizeof(captionBGR))
}

// SetWindowIcon sets the Win32 small (16x16) and big (32x32/48x48) window icons from embedded multi-size .ico bytes.
func SetWindowIcon(hwnd uintptr, icoBytes []byte) {
	if hwnd == 0 || len(icoBytes) < 22 {
		return
	}
	count := int(binary.LittleEndian.Uint16(icoBytes[4:6]))
	if count == 0 || 6+count*16 > len(icoBytes) {
		return
	}
	var smallIcon, bigIcon, firstIcon uintptr
	var bestBigW int32
	for i := 0; i < count; i++ {
		off := 6 + i*16
		w := int32(icoBytes[off])
		if w == 0 {
			w = 256
		}
		h := int32(icoBytes[off+1])
		if h == 0 {
			h = 256
		}
		size := binary.LittleEndian.Uint32(icoBytes[off+8 : off+12])
		offset := binary.LittleEndian.Uint32(icoBytes[off+12 : off+16])
		if size == 0 || uint64(offset)+uint64(size) > uint64(len(icoBytes)) {
			continue
		}
		payload := icoBytes[offset : offset+size]
		hIcon, _, _ := procCreateIconFromResourceEx.Call(
			uintptr(unsafe.Pointer(&payload[0])),
			uintptr(size),
			1,
			0x00030000,
			uintptr(w),
			uintptr(h),
			0,
		)
		if hIcon == 0 {
			continue
		}
		if firstIcon == 0 {
			firstIcon = hIcon
		}
		if w == 16 && smallIcon == 0 {
			smallIcon = hIcon
		}
		if (w == 32 || w == 48) && w >= bestBigW {
			bigIcon = hIcon
			bestBigW = w
		} else if bestBigW == 0 && w <= 64 {
			bigIcon = hIcon
			bestBigW = w
		}
	}
	if smallIcon == 0 {
		smallIcon = firstIcon
	}
	if bigIcon == 0 {
		bigIcon = firstIcon
	}
	if smallIcon != 0 {
		_, _, _ = procSendMessageW.Call(hwnd, wmSetIcon, iconSmall, smallIcon)
	}
	if bigIcon != 0 {
		_, _, _ = procSendMessageW.Call(hwnd, wmSetIcon, iconBig, bigIcon)
	}
}

// FindWindowByTitle locates a top-level Win32 window by exact title.
func FindWindowByTitle(title string) uintptr {
	ptr, err := windows.UTF16PtrFromString(title)
	if err != nil {
		return 0
	}
	hwnd, _, _ := procFindWindowW.Call(0, uintptr(unsafe.Pointer(ptr)))
	return hwnd
}

// ShowAndFocusWindow restores and brings a window to the foreground.
func ShowAndFocusWindow(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	iconic, _, _ := procIsIconic.Call(hwnd)
	if iconic != 0 {
		_, _, _ = procShowWindow.Call(hwnd, swRestore)
	} else {
		_, _, _ = procShowWindow.Call(hwnd, swShow)
	}
	_, _, _ = procSetForegroundWindow.Call(hwnd)
}

// HideWindow hides a window (used for minimize-to-tray).
func HideWindow(hwnd uintptr) {
	if hwnd != 0 {
		_, _, _ = procShowWindow.Call(hwnd, swHide)
	}
}

// HookCloseToHide intercepts WM_CLOSE on hwnd when shouldHide() returns true and calls onHide().
func HookCloseToHide(hwnd uintptr, shouldHide func() bool, onHide func()) {
	if hwnd == 0 {
		return
	}
	var oldWndProc uintptr
	cb := syscall.NewCallback(func(h uintptr, msg uint32, wParam, lParam uintptr) uintptr {
		if msg == wmClose && shouldHide != nil && shouldHide() {
			if onHide != nil {
				onHide()
			}
			return 0
		}
		ret, _, _ := procCallWindowProcW.Call(oldWndProc, h, uintptr(msg), wParam, lParam)
		return ret
	})
	oldWndProc, _, _ = procSetWindowLongPtrW.Call(hwnd, gwlWndProc, cb)
}

// AcquireSingleInstance tries to obtain a named Win32 mutex; returns (handle, alreadyExists).
func AcquireSingleInstance(name string) (windows.Handle, bool) {
	ptr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return 0, false
	}
	h, err := windows.CreateMutex(nil, false, ptr)
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		return h, true
	}
	return h, false
}

type memoryStatusEx struct {
	dwLength                uint32
	dwMemoryLoad            uint32
	ullTotalPhys            uint64
	ullAvailPhys            uint64
	ullTotalPageFile        uint64
	ullAvailPageFile        uint64
	ullTotalVirtual         uint64
	ullAvailVirtual         uint64
	ullAvailExtendedVirtual uint64
}

// GetMemoryStatus returns total physical RAM, used RAM, and usage percent.
func GetMemoryStatus() (total uint64, used uint64, percent float64) {
	var st memoryStatusEx
	st.dwLength = uint32(unsafe.Sizeof(st))
	ok, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&st)))
	if ok == 0 {
		return 0, 0, 0
	}
	total = st.ullTotalPhys
	if st.ullTotalPhys >= st.ullAvailPhys {
		used = st.ullTotalPhys - st.ullAvailPhys
	}
	percent = float64(st.dwMemoryLoad)
	return total, used, percent
}

// GetSystemTimes returns idle, kernel, and user CPU time counters in 100ns units.
func GetSystemTimes() (idle, kernel, user uint64, err error) {
	var ftIdle, ftKernel, ftUser windows.Filetime
	ok, _, callErr := procGetSystemTimes.Call(
		uintptr(unsafe.Pointer(&ftIdle)),
		uintptr(unsafe.Pointer(&ftKernel)),
		uintptr(unsafe.Pointer(&ftUser)),
	)
	if ok == 0 {
		return 0, 0, 0, callErr
	}
	toU64 := func(ft windows.Filetime) uint64 {
		return (uint64(ft.HighDateTime) << 32) | uint64(ft.LowDateTime)
	}
	return toU64(ftIdle), toU64(ftKernel), toU64(ftUser), nil
}

type processPowerThrottlingState struct {
	Version     uint32
	ControlMask uint32
	StateMask   uint32
}

// SetProcessEcoMode toggles Windows 11 Efficiency Mode (EcoQoS + below-normal/idle priority) for a PID.
func SetProcessEcoMode(pid uint32, enable bool) error {
	h, err := windows.OpenProcess(windows.PROCESS_SET_INFORMATION, false, pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)

	prio := uint32(normalPriorityClass)
	state := processPowerThrottlingState{
		Version:     powerThrottlingVersion,
		ControlMask: powerThrottlingEcoMask,
		StateMask:   0,
	}
	if enable {
		prio = belowNormalPriorityClass
		state.StateMask = powerThrottlingEcoMask
	}
	if err := windows.SetPriorityClass(h, prio); err != nil {
		return err
	}
	ok, _, callErr := procSetProcessInformation.Call(
		uintptr(h),
		processPowerThrottling,
		uintptr(unsafe.Pointer(&state)),
		unsafe.Sizeof(state),
	)
	if ok == 0 {
		return callErr
	}
	return nil
}

// TrimWorkingSet asks Windows to page out unused memory pages of a process.
func TrimWorkingSet(pid uint32) error {
	h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	ok, _, callErr := procK32EmptyWorkingSet.Call(uintptr(h))
	if ok == 0 {
		return callErr
	}
	return nil
}

type processMemoryCounters struct {
	cb                         uint32
	pageFaultCount             uint32
	peakWorkingSetSize         uintptr
	workingSetSize             uintptr
	quotaPeakPagedPoolUsage    uintptr
	quotaPagedPoolUsage        uintptr
	quotaPeakNonPagedPoolUsage uintptr
	quotaNonPagedPoolUsage     uintptr
	pagefileUsage              uintptr
	peakPagefileUsage          uintptr
}

// GetProcessWorkingSet returns the working set bytes for a PID if accessible.
func GetProcessWorkingSet(pid uint32) (uint64, bool) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return 0, false
	}
	defer windows.CloseHandle(h)
	var pmc processMemoryCounters
	pmc.cb = uint32(unsafe.Sizeof(pmc))
	ok, _, _ := procK32GetProcessMemInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&pmc)), uintptr(pmc.cb))
	if ok == 0 {
		return 0, false
	}
	return uint64(pmc.workingSetSize), true
}

// GetDiskDrives returns mounted local/removable/network drives with free space.
func GetDiskDrives() []DriveInfo {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return nil
	}
	var drives []DriveInfo
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		letter := string(rune('A' + i))
		root := letter + `:\`
		rootPtr, _ := windows.UTF16PtrFromString(root)
		dt, _, _ := procGetDriveTypeW.Call(uintptr(unsafe.Pointer(rootPtr)))
		var typeName string
		switch uint32(dt) {
		case driveFixed:
			typeName = "Yerel Disk"
		case driveRemovable:
			typeName = "Çıkarılabilir"
		case driveRemote:
			typeName = "Ağ / Bulut Sürücüsü"
		default:
			continue
		}

		var freeAvail, totalBytes, totalFree uint64
		ok, _, _ := procGetDiskFreeSpaceExW.Call(
			uintptr(unsafe.Pointer(rootPtr)),
			uintptr(unsafe.Pointer(&freeAvail)),
			uintptr(unsafe.Pointer(&totalBytes)),
			uintptr(unsafe.Pointer(&totalFree)),
		)
		if ok == 0 || totalBytes == 0 {
			continue
		}

		volBuf := make([]uint16, 260)
		fsBuf := make([]uint16, 64)
		_, _, _ = procGetVolumeInformationW.Call(
			uintptr(unsafe.Pointer(rootPtr)),
			uintptr(unsafe.Pointer(&volBuf[0])), uintptr(len(volBuf)),
			0, 0, 0,
			uintptr(unsafe.Pointer(&fsBuf[0])), uintptr(len(fsBuf)),
		)
		label := windows.UTF16ToString(volBuf)
		if label == "" {
			label = typeName
		}
		fs := windows.UTF16ToString(fsBuf)
		used := totalBytes - totalFree
		pct := float64(used) / float64(totalBytes) * 100.0
		drives = append(drives, DriveInfo{
			Letter:      letter,
			Root:        root,
			Label:       label,
			FileSystem:  fs,
			DriveType:   typeName,
			TotalBytes:  totalBytes,
			FreeBytes:   totalFree,
			UsedBytes:   used,
			UsedPercent: pct,
		})
	}
	return drives
}

// GetFixedDriveLetters returns uppercase letters ('C', 'D', ...) of mounted fixed drives.
func GetFixedDriveLetters() map[byte]bool {
	out := make(map[byte]bool)
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return out
	}
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		letter := byte('A' + i)
		rootPtr, _ := windows.UTF16PtrFromString(string(letter) + `:\`)
		dt, _, _ := procGetDriveTypeW.Call(uintptr(unsafe.Pointer(rootPtr)))
		if uint32(dt) == driveFixed {
			out[letter] = true
		}
	}
	return out
}

// ExpandEnv expands Windows environment variables like %ProgramFiles% using Win32 ExpandEnvironmentStrings.
func ExpandEnv(input string) string {
	if !strings.Contains(input, "%") {
		return input
	}
	src, err := windows.UTF16PtrFromString(input)
	if err != nil {
		return input
	}
	buf := make([]uint16, 1024)
	n, err := windows.ExpandEnvironmentStrings(src, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 {
		return input
	}
	if n > uint32(len(buf)) {
		buf = make([]uint16, n)
		n, err = windows.ExpandEnvironmentStrings(src, &buf[0], uint32(len(buf)))
		if err != nil || n == 0 {
			return input
		}
	}
	return windows.UTF16ToString(buf[:n])
}

// FindRunningProcesses returns a lowercase set of currently running executable names (e.g. "chrome.exe").
func FindRunningProcesses() map[string]bool {
	out := make(map[string]bool)
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return out
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if err := windows.Process32First(snap, &pe); err != nil {
		return out
	}
	for {
		name := strings.ToLower(windows.UTF16ToString(pe.ExeFile[:]))
		if name != "" {
			out[name] = true
		}
		if err := windows.Process32Next(snap, &pe); err != nil {
			break
		}
	}
	return out
}

// ListProcessEntries enumerates all running processes with PID and executable name.
type RawProcess struct {
	PID  uint32
	Name string
}

func ListProcessEntries() []RawProcess {
	var out []RawProcess
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return out
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if err := windows.Process32First(snap, &pe); err != nil {
		return out
	}
	for {
		name := windows.UTF16ToString(pe.ExeFile[:])
		if pe.ProcessID > 4 && name != "" {
			out = append(out, RawProcess{PID: pe.ProcessID, Name: name})
		}
		if err := windows.Process32Next(snap, &pe); err != nil {
			break
		}
	}
	return out
}
