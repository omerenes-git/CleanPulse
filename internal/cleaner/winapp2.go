package cleaner

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"cleanpulse/internal/safety"

	winreg "golang.org/x/sys/windows/registry"
)

// Winapp2URL points to the official community-maintained Winapp2.ini repository.
const Winapp2URL = "https://raw.githubusercontent.com/MoscaDotTo/Winapp2/master/Winapp2.ini"

// Winapp2Status reports local status of the optional community rules file.
type Winapp2Status struct {
	Installed     bool   `json:"installed"`
	UpdatedAt     string `json:"updatedAt,omitempty"`
	TotalSections int    `json:"totalSections"`
	DetectedRules int    `json:"detectedRules"`
	FileSize      int64  `json:"fileSize"`
}

var sensitiveWinapp2Tokens = []string{
	"login data",
	"bookmarks",
	"logins.json",
	"key4.db",
	"key3.db",
	"places.sqlite",
	"web data",
	"wallet",
	".kdbx",
	"id_rsa",
	"id_ed25519",
	"cookies.sqlite",
}

// expandWinapp2Env expands standard Winapp2 environment variables cleanly.
func expandWinapp2Env(p string) string {
	s := strings.TrimSpace(p)
	if s == "" {
		return ""
	}
	repl := []struct {
		k string
		v string
	}{
		{"%LocalAppData%", os.Getenv("LOCALAPPDATA")},
		{"%AppData%", os.Getenv("APPDATA")},
		{"%ProgramData%", os.Getenv("ProgramData")},
		{"%UserProfile%", os.Getenv("USERPROFILE")},
		{"%ProgramFiles(x86)%", os.Getenv("ProgramFiles(x86)")},
		{"%ProgramFiles%", os.Getenv("ProgramFiles")},
		{"%CommonProgramFiles%", os.Getenv("CommonProgramFiles")},
		{"%WinDir%", os.Getenv("SystemRoot")},
		{"%SystemRoot%", os.Getenv("SystemRoot")},
		{"%SystemDrive%", os.Getenv("SystemDrive")},
		{"%Public%", os.Getenv("PUBLIC")},
		{"%Temp%", os.Getenv("TEMP")},
	}
	low := strings.ToLower(s)
	for _, r := range repl {
		if r.v == "" {
			continue
		}
		keyLow := strings.ToLower(r.k)
		for idx := strings.Index(low, keyLow); idx >= 0; idx = strings.Index(low, keyLow) {
			s = s[:idx] + r.v + s[idx+len(r.k):]
			low = strings.ToLower(s)
		}
	}
	return filepath.Clean(s)
}

func isSensitiveWinapp2Text(s string) bool {
	low := strings.ToLower(s)
	for _, tok := range sensitiveWinapp2Tokens {
		if strings.Contains(low, tok) {
			return true
		}
	}
	return false
}

func winapp2RegExists(spec string) bool {
	s := strings.TrimSpace(spec)
	if s == "" {
		return false
	}
	var root winreg.Key
	var rel string
	up := strings.ToUpper(s)
	switch {
	case strings.HasPrefix(up, "HKCU\\"):
		root, rel = winreg.CURRENT_USER, s[5:]
	case strings.HasPrefix(up, "HKEY_CURRENT_USER\\"):
		root, rel = winreg.CURRENT_USER, s[18:]
	case strings.HasPrefix(up, "HKLM\\"):
		root, rel = winreg.LOCAL_MACHINE, s[5:]
	case strings.HasPrefix(up, "HKEY_LOCAL_MACHINE\\"):
		root, rel = winreg.LOCAL_MACHINE, s[19:]
	default:
		return false
	}
	k, err := winreg.OpenKey(root, rel, winreg.READ)
	if err != nil {
		return false
	}
	_ = k.Close()
	return true
}

func winapp2FileExists(spec string) bool {
	exp := expandWinapp2Env(spec)
	if exp == "" || strings.Contains(exp, "%") {
		return false
	}
	if strings.ContainsAny(exp, "*?") {
		matches, err := filepath.Glob(exp)
		return err == nil && len(matches) > 0
	}
	_, err := os.Stat(exp)
	return err == nil
}

func isBlockedWinapp2Dir(dir, appDir, dataDir string) bool {
	if safety.IsProtectedPath(dir, appDir, dataDir) {
		return true
	}
	sysDrive := os.Getenv("SystemDrive")
	if sysDrive == "" {
		sysDrive = "C:"
	}
	winDir := os.Getenv("SystemRoot")
	if winDir == "" {
		winDir = sysDrive + `\Windows`
	}
	blockedTrees := []string{
		filepath.Join(winDir, "System32"),
		filepath.Join(winDir, "SysWOW64"),
		filepath.Join(winDir, "WinSxS"),
		filepath.Join(winDir, "Boot"),
		sysDrive + `\Program Files`,
		sysDrive + `\Program Files (x86)`,
		sysDrive + `\Recovery`,
		sysDrive + `\System Volume Information`,
	}
	for _, tree := range blockedTrees {
		if safety.IsUnderDir(dir, tree) {
			return true
		}
	}
	return false
}

type winapp2Section struct {
	name        string
	warning     string
	detectRegs  []string
	detectFiles []string
	fileKeys    []string
	excludeKeys []string
}

// ParseWinapp2 parses a Winapp2.ini payload and returns safe, detected community rules for this PC.
func ParseWinapp2(raw string, appDir, dataDir string) ([]Rule, int) {
	raw = strings.TrimPrefix(raw, "\xEF\xBB\xBF")
	var sections []winapp2Section
	var cur *winapp2Section

	sc := bufio.NewScanner(strings.NewReader(raw))
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			if cur != nil {
				sections = append(sections, *cur)
			}
			name := strings.TrimSpace(strings.TrimSuffix(line[1:len(line)-1], "*"))
			cur = &winapp2Section{name: name}
			continue
		}
		if cur == nil {
			continue
		}
		eq := strings.Index(line, "=")
		if eq <= 0 {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(line[:eq]))
		v := strings.TrimSpace(line[eq+1:])
		switch {
		case k == "warning":
			cur.warning = v
		case strings.HasPrefix(k, "detectfile"):
			cur.detectFiles = append(cur.detectFiles, v)
		case strings.HasPrefix(k, "detect") && !strings.HasPrefix(k, "detectos"):
			cur.detectRegs = append(cur.detectRegs, v)
		case strings.HasPrefix(k, "filekey"):
			cur.fileKeys = append(cur.fileKeys, v)
		case strings.HasPrefix(k, "excludekey"):
			cur.excludeKeys = append(cur.excludeKeys, v)
		// RegKey* directives are intentionally ignored for safety.
		}
	}
	if cur != nil {
		sections = append(sections, *cur)
	}

	var rules []Rule
	seenIDs := make(map[string]int)
	for _, sec := range sections {
		if sec.name == "" || len(sec.fileKeys) == 0 {
			continue
		}
		// Only emit if explicitly detected on this PC
		if len(sec.detectFiles) == 0 && len(sec.detectRegs) == 0 {
			continue
		}
		detected := false
		for _, df := range sec.detectFiles {
			if winapp2FileExists(df) {
				detected = true
				break
			}
		}
		if !detected {
			for _, dr := range sec.detectRegs {
				if winapp2RegExists(dr) {
					detected = true
					break
				}
			}
		}
		if !detected {
			continue
		}

		var targets []RuleTarget
		var roots []string
		rootSeen := make(map[string]bool)

		for _, fk := range sec.fileKeys {
			parts := strings.Split(fk, "|")
			if len(parts) < 2 {
				continue
			}
			rawDir := expandWinapp2Env(parts[0])
			if rawDir == "" || strings.Contains(rawDir, "%") {
				continue
			}
			patRaw := strings.TrimSpace(parts[1])
			if patRaw == "" || isSensitiveWinapp2Text(rawDir) || isSensitiveWinapp2Text(patRaw) {
				continue
			}
			recursive := false
			if len(parts) >= 3 {
				flag := strings.ToUpper(strings.TrimSpace(parts[2]))
				if flag == "RECURSE" || flag == "REMOVESELF" {
					recursive = true
				}
			}

			var matchedDirs []string
			if strings.ContainsAny(rawDir, "*?") {
				if globs, err := filepath.Glob(rawDir); err == nil {
					for _, g := range globs {
						if st, err := os.Stat(g); err == nil && st.IsDir() {
							matchedDirs = append(matchedDirs, g)
						}
					}
				}
			} else if st, err := os.Stat(rawDir); err == nil && st.IsDir() {
				matchedDirs = append(matchedDirs, rawDir)
			}

			pats := strings.Split(patRaw, ";")
			for _, md := range matchedDirs {
				if isBlockedWinapp2Dir(md, appDir, dataDir) {
					continue
				}
				normRoot := safety.NormalizePath(md)
				if !rootSeen[normRoot] {
					rootSeen[normRoot] = true
					roots = append(roots, md)
				}
				for _, pat := range pats {
					p := strings.TrimSpace(pat)
					if p == "" || p == "*.*" {
						p = "*"
					}
					targets = append(targets, RuleTarget{
						Dir:          md,
						Pattern:      p,
						NonRecursive: !recursive,
					})
				}
			}
		}

		if len(targets) == 0 {
			continue
		}
		var excludePats []string
		for _, ek := range sec.excludeKeys {
			parts := strings.Split(ek, "|")
			if len(parts) < 2 {
				continue
			}
			kind := strings.ToUpper(strings.TrimSpace(parts[0]))
			if kind != "FILE" && kind != "PATH" {
				continue
			}
			exDir := expandWinapp2Env(parts[1])
			if exDir == "" || strings.Contains(exDir, "%") {
				continue
			}
			if len(parts) >= 3 && strings.TrimSpace(parts[2]) != "" {
				for _, pat := range strings.Split(parts[2], ";") {
					p := strings.TrimSpace(pat)
					if p == "" || p == "*.*" || p == "*" {
						excludePats = append(excludePats, exDir)
					} else {
						excludePats = append(excludePats, filepath.Join(exDir, p))
					}
				}
			} else {
				excludePats = append(excludePats, exDir)
			}
		}
		h := sha1.Sum([]byte(sec.name))
		id := "winapp2_" + hex.EncodeToString(h[:6])
		seenIDs[id]++
		if seenIDs[id] > 1 {
			id = fmt.Sprintf("%s_%d", id, seenIDs[id])
		}
		warn := sec.warning
		if warn == "" {
			warn = "Topluluk kuralı (Winapp2.ini); silmeden önce İncele ile dosyaları kontrol edin."
		}
		rules = append(rules, Rule{
			ID:              id,
			Category:        "Topluluk (Winapp2)",
			Name:            sec.name,
			Description:     fmt.Sprintf("Winapp2.ini topluluk kuralı (%d hedef).", len(targets)),
			Warning:         warn,
			Risk:            RiskCaution,
			DefaultChecked:  false,
			Targets:         targets,
			AllowedRoots:    roots,
			ExcludePatterns: excludePats,
		})
	}
	return rules, len(sections)
}

// SyncWinapp2 downloads the latest Winapp2.ini from GitHub and saves it atomically to dstPath.
func SyncWinapp2(ctx context.Context, dstPath, appDir, dataDir string) (Winapp2Status, error) {
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(cctx, http.MethodGet, Winapp2URL, nil)
	if err != nil {
		return Winapp2Status{}, err
	}
	req.Header.Set("User-Agent", "CleanPulse/2.0")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return Winapp2Status{}, fmt.Errorf("Winapp2.ini indirilemedi: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return Winapp2Status{}, fmt.Errorf("sunucu HTTP %d döndürdü", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 15*1024*1024))
	if err != nil {
		return Winapp2Status{}, err
	}
	text := string(data)
	if !strings.Contains(text, "[") || !strings.Contains(text, "FileKey") {
		return Winapp2Status{}, errors.New("indirilen dosya geçerli bir Winapp2.ini gibi görünmüyor")
	}

	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return Winapp2Status{}, err
	}
	tmp := dstPath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return Winapp2Status{}, err
	}
	if err := os.Rename(tmp, dstPath); err != nil {
		return Winapp2Status{}, err
	}
	return GetWinapp2Status(dstPath, appDir, dataDir), nil
}

// GetWinapp2Status inspects the locally cached Winapp2.ini file.
func GetWinapp2Status(path, appDir, dataDir string) Winapp2Status {
	info, err := os.Stat(path)
	if err != nil {
		return Winapp2Status{Installed: false}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return Winapp2Status{Installed: false}
	}
	rules, total := ParseWinapp2(string(raw), appDir, dataDir)
	return Winapp2Status{
		Installed:     true,
		UpdatedAt:     info.ModTime().Format(time.RFC3339),
		TotalSections: total,
		DetectedRules: len(rules),
		FileSize:      info.Size(),
	}
}

// RemoveWinapp2 deletes the locally cached Winapp2.ini file.
func RemoveWinapp2(path string) error {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// LoadWinapp2Rules loads and parses Winapp2.ini from path if present.
func LoadWinapp2Rules(path, appDir, dataDir string) []Rule {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	rules, _ := ParseWinapp2(string(raw), appDir, dataDir)
	return rules
}
