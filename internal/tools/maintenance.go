package tools

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"cleanpulse/internal/safety"
	"cleanpulse/internal/winapi"
)

// RestorePoint describes a Windows System Restore Point.
type RestorePoint struct {
	SequenceNumber int    `json:"sequenceNumber"`
	Description    string `json:"description"`
	CreationTime   string `json:"creationTime"`
}

// CloudDrive describes a detected cloud sync folder on this PC.
type CloudDrive struct {
	Provider string `json:"provider"`
	Path     string `json:"path"`
	Warning  string `json:"warning"`
}

// SystemInfo summarizes hardware, OS, and disk health details.
type SystemInfo struct {
	OSCaption    string `json:"osCaption"`
	OSVersion    string `json:"osVersion"`
	Architecture string `json:"architecture"`
	CPU          string `json:"cpu"`
	Cores        int    `json:"cores"`
	Motherboard  string `json:"motherboard"`
	GPU          string `json:"gpu"`
	RAMTotalGB   string `json:"ramTotalGB"`
	Uptime       string `json:"uptime"`
	Disks        []struct {
		FriendlyName string `json:"friendlyName"`
		MediaType    string `json:"mediaType"`
		HealthStatus string `json:"healthStatus"`
		SizeGB       string `json:"sizeGB"`
	} `json:"disks"`
}

// RunMaintenance executes safe system maintenance commands streaming lines via logFn.
func RunMaintenance(ctx context.Context, action string, logFn func(line string)) error {
	var cmd *exec.Cmd
	switch action {
	case "flushdns":
		cmd = exec.CommandContext(ctx, "ipconfig", "/flushdns")
	case "dism":
		if !winapi.IsAdmin() {
			return errors.New("DISM bileşen temizliği için Yönetici izni gereklidir")
		}
		cmd = exec.CommandContext(ctx, "dism.exe", "/Online", "/Cleanup-Image", "/StartComponentCleanup")
	case "sfc":
		if !winapi.IsAdmin() {
			return errors.New("SFC sistem dosyası doğrulaması için Yönetici izni gereklidir")
		}
		cmd = exec.CommandContext(ctx, "sfc.exe", "/verifyonly")
	default:
		return fmt.Errorf("bilinmeyen bakım eylemi: %s", action)
	}

	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return err
	}
	sc := bufio.NewScanner(stdout)
	for sc.Scan() {
		line := strings.TrimSpace(strings.ReplaceAll(sc.Text(), "\x00", ""))
		if line != "" && logFn != nil {
			logFn(line)
		}
	}
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("komut hata ile sonlandı: %w", err)
	}
	return nil
}

// ListRestorePoints lists existing System Restore Points.
func ListRestorePoints(ctx context.Context) ([]RestorePoint, error) {
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	script := `Get-ComputerRestorePoint -ErrorAction SilentlyContinue | Select-Object SequenceNumber, Description, @{N='CreationTime';E={ try { ([Management.ManagementDateTimeConverter]::ToDateTime($_.CreationTime)).ToString('yyyy-MM-dd HH:mm') } catch { [string]$_.CreationTime } }} | ConvertTo-Json -Compress`
	raw, err := safety.RunPowerShellJSON(cctx, script)
	if err != nil {
		return []RestorePoint{}, nil
	}
	res, err := safety.DecodePSArray[RestorePoint](raw)
	if err != nil {
		return []RestorePoint{}, nil
	}
	return res, nil
}

// CreateRestorePoint creates a Windows System Restore Point (requires Administrator).
func CreateRestorePoint(ctx context.Context, desc string) error {
	if !winapi.IsAdmin() {
		return errors.New("Sistem Geri Yükleme Noktası oluşturmak için Yönetici izni gereklidir")
	}
	if strings.TrimSpace(desc) == "" {
		desc = "CleanPulse Bakım Öncesi"
	}
	safeDesc := strings.ReplaceAll(desc, `'`, `''`)
	cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	script := fmt.Sprintf(`Checkpoint-Computer -Description '%s' -RestorePointType 'MODIFY_SETTINGS'`, safeDesc)
	_, err := safety.RunPowerShellJSON(cctx, script)
	return err
}

// DetectCloudDrives locates installed cloud storage folders (never modifies files automatically).
func DetectCloudDrives() []CloudDrive {
	up := os.Getenv("USERPROFILE")
	candidates := []CloudDrive{
		{Provider: "Microsoft OneDrive", Path: os.Getenv("OneDrive")},
		{Provider: "Microsoft OneDrive", Path: filepath.Join(up, "OneDrive")},
		{Provider: "Google Drive", Path: `G:\Drive'ım`},
		{Provider: "Google Drive", Path: `G:\My Drive`},
		{Provider: "Google Drive", Path: filepath.Join(up, "Google Drive")},
		{Provider: "Dropbox", Path: filepath.Join(up, "Dropbox")},
		{Provider: "iCloud Drive", Path: filepath.Join(up, "iCloudDrive")},
	}
	seen := make(map[string]bool)
	var found []CloudDrive
	for _, c := range candidates {
		if c.Path == "" {
			continue
		}
		norm := safety.NormalizePath(c.Path)
		if seen[norm] {
			continue
		}
		if st, err := os.Stat(c.Path); err == nil && st.IsDir() {
			seen[norm] = true
			c.Warning = "Buradan sildiğiniz dosyalar bulut hesabınızla eşitlenebilir; yalnızca Disk Analizi / Kopya Bulucu ile inceleyin."
			found = append(found, c)
		}
	}
	if found == nil {
		found = []CloudDrive{}
	}
	return found
}

// GetSystemInfo gathers CPU, GPU, Motherboard, OS, and Physical Disk health info.
func GetSystemInfo(ctx context.Context) (*SystemInfo, error) {
	cctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	script := `
$os = Get-CimInstance Win32_OperatingSystem
$cpu = Get-CimInstance Win32_Processor | Select-Object -First 1
$board = Get-CimInstance Win32_BaseBoard | Select-Object -First 1
$gpus = (Get-CimInstance Win32_VideoController | ForEach-Object { $_.Name }) -join ', '
$ramGB = [math]::Round((Get-CimInstance Win32_ComputerSystem).TotalPhysicalMemory / 1GB, 1)
$up = (Get-Date) - $os.LastBootUpTime
$upStr = "{0} gün {1} saat {2} dk" -f $up.Days, $up.Hours, $up.Minutes
$disks = @(Get-PhysicalDisk -ErrorAction SilentlyContinue | ForEach-Object {
  [PSCustomObject]@{
    friendlyName = $_.FriendlyName
    mediaType = [string]$_.MediaType
    healthStatus = [string]$_.HealthStatus
    sizeGB = ("{0} GB" -f [math]::Round($_.Size / 1GB, 0))
  }
})
[PSCustomObject]@{
  osCaption = $os.Caption
  osVersion = $os.Version
  architecture = $os.OSArchitecture
  cpu = $cpu.Name
  cores = [int]$cpu.NumberOfLogicalProcessors
  motherboard = ("{0} {1}" -f $board.Manufacturer, $board.Product).Trim()
  gpu = $gpus
  ramTotalGB = ("{0} GB" -f $ramGB)
  uptime = $upStr
  disks = $disks
} | ConvertTo-Json -Depth 4 -Compress`

	raw, err := safety.RunPowerShellJSON(cctx, script)
	if err != nil {
		return nil, err
	}
	items, err := safety.DecodePSArray[SystemInfo](raw)
	if err != nil || len(items) == 0 {
		return nil, fmt.Errorf("donanım bilgisi okunamadı: %v", err)
	}
	return &items[0], nil
}
