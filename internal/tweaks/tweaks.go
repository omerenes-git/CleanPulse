package tweaks

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"cleanpulse/internal/safety"
	"cleanpulse/internal/winapi"

	winreg "golang.org/x/sys/windows/registry"
)

// TweakItem describes one reversible Windows 11 privacy or performance tweak.
type TweakItem struct {
	ID            string `json:"id"`
	Category      string `json:"category"`
	Name          string `json:"name"`
	Description   string `json:"description"`
	RegistryPath  string `json:"registryPath"`
	Risk          string `json:"risk"` // "safe" or "caution"
	RequiresAdmin bool   `json:"requiresAdmin"`
	Applied       bool   `json:"applied"`
	DefaultNote   string `json:"defaultNote"`
}

// AppxItem describes an optional pre-installed Microsoft Store app allowed to be removed.
type AppxItem struct {
	Name            string `json:"name"`
	PackageFullName string `json:"packageFullName"`
	Version         string `json:"version"`
	Publisher       string `json:"publisher"`
	Label           string `json:"label"`
}

type tweakSpec struct {
	item       TweakItem
	hive       winreg.Key
	keyPath    string
	valueName  string
	appliedVal uint32
	defaultVal uint32
}

func specs() []tweakSpec {
	return []tweakSpec{
		{
			item: TweakItem{
				ID:           "start_suggestions",
				Category:     "Öneriler ve Reklamlar",
				Name:         "Başlat menüsü önerileri ve sessiz uygulama kurulumlarını kapat",
				Description:  "Başlat menüsünde önerilen sponsorlu uygulama ve sessiz ön yükleme davranışını devre dışı bırakır.",
				RegistryPath: `HKCU\Software\Microsoft\Windows\CurrentVersion\ContentDeliveryManager\SilentInstalledAppsEnabled`,
				Risk:         "safe",
				DefaultNote:  "Varsayılan: Açık (1)",
			},
			hive:       winreg.CURRENT_USER,
			keyPath:    `Software\Microsoft\Windows\CurrentVersion\ContentDeliveryManager`,
			valueName:  "SilentInstalledAppsEnabled",
			appliedVal: 0,
			defaultVal: 1,
		},
		{
			item: TweakItem{
				ID:           "settings_ads",
				Category:     "Öneriler ve Reklamlar",
				Name:         "Ayarlar uygulamasındaki önerilen içerikleri kapat",
				Description:  "Windows Ayarlar sayfalarındaki promosyon ve öneri kartlarını gizler.",
				RegistryPath: `HKCU\Software\Microsoft\Windows\CurrentVersion\ContentDeliveryManager\SubscribedContent-338393Enabled`,
				Risk:         "safe",
				DefaultNote:  "Varsayılan: Açık (1)",
			},
			hive:       winreg.CURRENT_USER,
			keyPath:    `Software\Microsoft\Windows\CurrentVersion\ContentDeliveryManager`,
			valueName:  "SubscribedContent-338393Enabled",
			appliedVal: 0,
			defaultVal: 1,
		},
		{
			item: TweakItem{
				ID:           "lockscreen_tips",
				Category:     "Öneriler ve Reklamlar",
				Name:         "Kilit ekranı ipuçları ve eğlence bildirimlerini kapat",
				Description:  "Kilit ekranında çıkan Windows ipuçları ve tanıtım metinlerini kapatır.",
				RegistryPath: `HKCU\Software\Microsoft\Windows\CurrentVersion\ContentDeliveryManager\RotatingLockScreenOverlayEnabled`,
				Risk:         "safe",
				DefaultNote:  "Varsayılan: Açık (1)",
			},
			hive:       winreg.CURRENT_USER,
			keyPath:    `Software\Microsoft\Windows\CurrentVersion\ContentDeliveryManager`,
			valueName:  "RotatingLockScreenOverlayEnabled",
			appliedVal: 0,
			defaultVal: 1,
		},
		{
			item: TweakItem{
				ID:           "search_bing",
				Category:     "Gizlilik",
				Name:         "Windows Arama'da Bing web önerilerini kapat",
				Description:  "Görev çubuğu aramasını yalnızca yerel dosya ve uygulamalarla sınırlar (arama hızlanır).",
				RegistryPath: `HKCU\Software\Policies\Microsoft\Windows\Explorer\DisableSearchBoxSuggestions`,
				Risk:         "safe",
				DefaultNote:  "Varsayılan: Web arama açık (0)",
			},
			hive:       winreg.CURRENT_USER,
			keyPath:    `Software\Policies\Microsoft\Windows\Explorer`,
			valueName:  "DisableSearchBoxSuggestions",
			appliedVal: 1,
			defaultVal: 0,
		},
		{
			item: TweakItem{
				ID:           "advertising_id",
				Category:     "Gizlilik",
				Name:         "Windows reklam kimliğini (Advertising ID) kapat",
				Description:  "Uygulamaların reklam kişiselleştirme amacıyla cihaz reklam kimliğinizi okumasını engeller.",
				RegistryPath: `HKCU\Software\Microsoft\Windows\CurrentVersion\AdvertisingInfo\Enabled`,
				Risk:         "safe",
				DefaultNote:  "Varsayılan: Açık (1)",
			},
			hive:       winreg.CURRENT_USER,
			keyPath:    `Software\Microsoft\Windows\CurrentVersion\AdvertisingInfo`,
			valueName:  "Enabled",
			appliedVal: 0,
			defaultVal: 1,
		},
		{
			item: TweakItem{
				ID:           "tailored_exp",
				Category:     "Gizlilik",
				Name:         "Kişiselleştirilmiş deneyimleri kapat",
				Description:  "Microsoft'un tanılama verilerinizi öneri ve reklam metinleri için kullanmasını durdurur.",
				RegistryPath: `HKCU\Software\Microsoft\Windows\CurrentVersion\Privacy\TailoredExperiencesWithDiagnosticDataEnabled`,
				Risk:         "safe",
				DefaultNote:  "Varsayılan: Açık (1)",
			},
			hive:       winreg.CURRENT_USER,
			keyPath:    `Software\Microsoft\Windows\CurrentVersion\Privacy`,
			valueName:  "TailoredExperiencesWithDiagnosticDataEnabled",
			appliedVal: 0,
			defaultVal: 1,
		},
		{
			item: TweakItem{
				ID:           "game_dvr",
				Category:     "Performans",
				Name:         "Arka plan Oyun DVR kaydını kapat",
				Description:  "Oyunlarda arka planda sürekli video kaydını kapatarak CPU/GPU yükünü azaltır.",
				RegistryPath: `HKCU\System\GameConfigStore\GameDVR_Enabled`,
				Risk:         "safe",
				DefaultNote:  "Varsayılan: Açık (1)",
			},
			hive:       winreg.CURRENT_USER,
			keyPath:    `System\GameConfigStore`,
			valueName:  "GameDVR_Enabled",
			appliedVal: 0,
			defaultVal: 1,
		},
		{
			item: TweakItem{
				ID:            "telemetry_min",
				Category:      "Gizlilik",
				Name:          "Windows telemetrisini en düşük düzeye indir",
				Description:   "AllowTelemetry değerini 0/minimum seviyesine ayarlar (Home sürümlerinde kısmen uygulanır).",
				RegistryPath:  `HKLM\SOFTWARE\Policies\Microsoft\Windows\DataCollection\AllowTelemetry`,
				Risk:          "caution",
				RequiresAdmin: true,
				DefaultNote:   "Varsayılan: Gerekli/Tam (1 veya 3)",
			},
			hive:       winreg.LOCAL_MACHINE,
			keyPath:    `SOFTWARE\Policies\Microsoft\Windows\DataCollection`,
			valueName:  "AllowTelemetry",
			appliedVal: 0,
			defaultVal: 1,
		},
	}
}

func readDWORD(hive winreg.Key, keyPath, valueName string) (uint32, bool) {
	k, err := winreg.OpenKey(hive, keyPath, winreg.READ)
	if err != nil {
		return 0, false
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue(valueName)
	if err != nil {
		return 0, false
	}
	return uint32(v), true
}

// ListTweaks returns all reversible Windows 11 privacy/performance tweaks with live registry state.
func ListTweaks() []TweakItem {
	list := specs()
	isAdmin := winapi.IsAdmin()
	out := make([]TweakItem, 0, len(list))
	for _, s := range list {
		it := s.item
		if v, ok := readDWORD(s.hive, s.keyPath, s.valueName); ok {
			it.Applied = (v == s.appliedVal)
		}
		if it.RequiresAdmin && !isAdmin {
			it.RequiresAdmin = true
		} else {
			it.RequiresAdmin = false
		}
		out = append(out, it)
	}
	return out
}

// ApplyTweak applies or reverts a tweak cleanly in the Windows Registry.
func ApplyTweak(id string, enable bool) (TweakItem, error) {
	for _, s := range specs() {
		if s.item.ID != id {
			continue
		}
		if s.item.RequiresAdmin && !winapi.IsAdmin() {
			return s.item, errors.New("bu ayar için Yönetici izni gereklidir")
		}
		k, _, err := winreg.CreateKey(s.hive, s.keyPath, winreg.SET_VALUE|winreg.QUERY_VALUE)
		if err != nil {
			return s.item, fmt.Errorf("kayıt defteri yazılamadı: %w", err)
		}
		target := s.defaultVal
		if enable {
			target = s.appliedVal
		}
		err = k.SetDWordValue(s.valueName, target)
		_ = k.Close()
		if err != nil {
			return s.item, err
		}
		it := s.item
		it.Applied = enable
		it.RequiresAdmin = s.item.RequiresAdmin && !winapi.IsAdmin()
		return it, nil
	}
	return TweakItem{}, errors.New("bilinmeyen ince ayar kimliği")
}

// Strict allowlist of optional pre-installed Store apps safe to uninstall (reinstallable from Microsoft Store).
// Core apps (Store, Edge, Terminal, Photos, Calculator, Notepad, DesktopAppInstaller/Winget, Security) are NEVER included.
var removableAppxAllowlist = map[string]string{
	"Clipchamp.Clipchamp":                  "Microsoft Clipchamp (Video Düzenleyici)",
	"Microsoft.BingNews":                   "Microsoft Haberler",
	"Microsoft.BingWeather":                "MSN Hava Durumu",
	"Microsoft.BingSearch":                 "Microsoft Bing Arama",
	"Microsoft.MicrosoftSolitaireCollection": "Solitaire Koleksiyonu",
	"Microsoft.Getstarted":                 "Windows İpuçları",
	"Microsoft.GetHelp":                    "Yardım Alın",
	"Microsoft.People":                     "Kişiler",
	"Microsoft.WindowsFeedbackHub":         "Geri Bildirim Merkezi",
	"Microsoft.ZuneMusic":                  "Medya Oynatıcı (Eski Groove)",
	"Microsoft.ZuneVideo":                  "Filmler ve TV",
	"Microsoft.Todos":                      "Microsoft To Do",
	"Microsoft.PowerAutomateDesktop":       "Power Automate Desktop",
	"Microsoft.549981C3F5F10":              "Cortana (Eski)",
	"Microsoft.MicrosoftOfficeHub":         "Microsoft 365 (Office) Kısayolu",
	"Microsoft.GamingApp":                  "Xbox Uygulaması",
	"Microsoft.XboxGameOverlay":            "Xbox Game Overlay",
	"Microsoft.XboxGamingOverlay":          "Xbox Game Bar",
	"Microsoft.YourPhone":                  "Telefon Bağlantısı",
	"MSTeams":                              "Microsoft Teams (Kişisel)",
	"Microsoft.WindowsMaps":                "Windows Haritalar",
	"Microsoft.WindowsSoundRecorder":       "Ses Kaydedici",
}

// IsRemovableAppxAllowed returns true only for explicitly allowlisted optional apps.
func IsRemovableAppxAllowed(appName string) bool {
	_, ok := removableAppxAllowlist[strings.TrimSpace(appName)]
	return ok
}

// ListRemovableAppx enumerates installed optional Microsoft Store apps matching the strict allowlist.
func ListRemovableAppx(ctx context.Context) ([]AppxItem, error) {
	cctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	names := make([]string, 0, len(removableAppxAllowlist))
	for k := range removableAppxAllowlist {
		names = append(names, fmt.Sprintf("'%s'", k))
	}
	script := fmt.Sprintf(`$allow = @(%s)
Get-AppxPackage | Where-Object { $allow -contains $_.Name } | Select-Object Name, PackageFullName, Version, Publisher | ConvertTo-Json -Compress`, strings.Join(names, ","))

	raw, err := safety.RunPowerShellJSON(cctx, script)
	if err != nil {
		return nil, err
	}
	items, err := safety.DecodePSArray[AppxItem](raw)
	if err != nil {
		return nil, err
	}
	for i := range items {
		items[i].Label = removableAppxAllowlist[items[i].Name]
	}
	return items, nil
}

// RemoveAppx uninstalls an allowlisted Appx package for the current user.
func RemoveAppx(ctx context.Context, pkgFullName, name string) error {
	if !IsRemovableAppxAllowed(name) {
		return errors.New("bu sistem uygulaması güvenlik nedeniyle kaldırılamaz")
	}
	if strings.TrimSpace(pkgFullName) == "" || strings.ContainsAny(pkgFullName, " ;|&'\"$") {
		return errors.New("geçersiz paket adı")
	}
	cctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	script := fmt.Sprintf(`Remove-AppxPackage -Package '%s'`, pkgFullName)
	_, err := safety.RunPowerShellJSON(cctx, script)
	return err
}
