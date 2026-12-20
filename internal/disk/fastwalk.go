package disk

import (
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	findExInfoBasic       = 1
	findExSearchNameMatch = 0
	findFirstExLargeFetch = 2
)

var (
	modKernel32          = windows.NewLazySystemDLL("kernel32.dll")
	procFindFirstFileExW = modKernel32.NewProc("FindFirstFileExW")
)

type fastEntry struct {
	Name      string
	IsDir     bool
	IsReparse bool
	Size      int64
	ModTime   time.Time
}

// readDirFast enumerates dir using Win32 FindFirstFileExW with FindExInfoBasic and LARGE_FETCH.
// It returns name, directory flag, reparse flag, exact byte size, and modification time
// without issuing any secondary Stat/GetFileAttributes syscalls.
func readDirFast(dir string) ([]fastEntry, error) {
	pattern := filepath.Join(dir, "*")
	if len(pattern) >= 248 && filepath.IsAbs(pattern) && !strings.HasPrefix(pattern, `\\?\`) {
		if strings.HasPrefix(pattern, `\\`) {
			pattern = `\\?\UNC\` + strings.TrimPrefix(pattern, `\\`)
		} else {
			pattern = `\\?\` + pattern
		}
	}
	patPtr, err := windows.UTF16PtrFromString(pattern)
	if err != nil {
		return nil, err
	}

	var data windows.Win32finddata
	h, _, callErr := procFindFirstFileExW.Call(
		uintptr(unsafe.Pointer(patPtr)),
		findExInfoBasic,
		uintptr(unsafe.Pointer(&data)),
		findExSearchNameMatch,
		0,
		findFirstExLargeFetch,
	)
	if windows.Handle(h) == windows.InvalidHandle {
		// Fallback with flags=0 for virtual/network/FAT filesystems that reject LARGE_FETCH
		if callErr == windows.ERROR_INVALID_PARAMETER || callErr == windows.ERROR_NOT_SUPPORTED {
			h, _, callErr = procFindFirstFileExW.Call(
				uintptr(unsafe.Pointer(patPtr)),
				findExInfoBasic,
				uintptr(unsafe.Pointer(&data)),
				findExSearchNameMatch,
				0,
				0,
			)
		}
		if windows.Handle(h) == windows.InvalidHandle {
			if callErr == windows.ERROR_FILE_NOT_FOUND || callErr == windows.ERROR_NO_MORE_FILES {
				return []fastEntry{}, nil
			}
			return nil, callErr
		}
	}
	defer windows.FindClose(windows.Handle(h))

	entries := make([]fastEntry, 0, 32)
	for {
		name := syscall.UTF16ToString(data.FileName[:])
		if name != "." && name != ".." {
			attrs := data.FileAttributes
			isDir := attrs&windows.FILE_ATTRIBUTE_DIRECTORY != 0
			isReparse := attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
			var sz int64
			if !isDir {
				sz = (int64(data.FileSizeHigh) << 32) | int64(data.FileSizeLow)
			}
			modTime := time.Unix(0, data.LastWriteTime.Nanoseconds())
			entries = append(entries, fastEntry{
				Name:      name,
				IsDir:     isDir,
				IsReparse: isReparse,
				Size:      sz,
				ModTime:   modTime,
			})
		}
		if err := windows.FindNextFile(windows.Handle(h), &data); err != nil {
			break
		}
	}
	return entries, nil
}
