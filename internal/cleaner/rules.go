package cleaner

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"cleanpulse/internal/config"
)

// RuleRisk indicates whether a rule is safe by default or needs user caution.
type RuleRisk string

const (
	RiskSafe    RuleRisk = "safe"
	RiskCaution RuleRisk = "caution"
)

// RuleTarget defines a specific directory + filename glob pattern to scan.
type RuleTarget struct {
	Dir          string
	Pattern      string // e.g. "*", "*.log", "thumbcache_*.db"
	NonRecursive bool   // if true, only scan files directly inside Dir
}

// Rule defines one cleanable category item.
type Rule struct {
	ID                 string       `json:"id"`
	Category           string       `json:"category"` // "Windows", "Tarayıcılar", "GPU ve Oyun", "Uygulamalar", "Geliştirici ve Paketler", "Özel Klasörler"
	Name               string       `json:"name"`
	Description        string       `json:"description"`
	Warning            string       `json:"warning,omitempty"`
	Risk               RuleRisk     `json:"risk"`
	DefaultChecked     bool         `json:"defaultChecked"`
	RequiresAdmin      bool         `json:"requiresAdmin"`
	RespectRecentGuard bool         `json:"respectRecentGuard"`
	Special            string       `json:"special,omitempty"` // "recycle_bin"
	ProcessNames       []string     `json:"processNames,omitempty"`
	Targets            []RuleTarget `json:"-"`
	AllowedRoots       []string     `json:"-"`
	ExcludePatterns    []string     `json:"-"`
}

func existingDirs(paths ...string) []string {
	var out []string
	for _, p := range paths {
		if p == "" {
			continue
		}
		if info, err := os.Stat(p); err == nil && info.IsDir() {
			out = append(out, p)
		}
	}
	return out
}

func targetsFromDirs(pattern string, dirs ...string) ([]RuleTarget, []string) {
	var targets []RuleTarget
	var roots []string
	for _, d := range dirs {
		if d == "" {
			continue
		}
		if info, err := os.Stat(d); err == nil && info.IsDir() {
			targets = append(targets, RuleTarget{Dir: d, Pattern: pattern})
			roots = append(roots, d)
		}
	}
	return targets, roots
}

// BuildRules discovers installed browsers, apps, caches, and custom rules on this machine.
func BuildRules(cfg config.Config) []Rule {
	userProfile := os.Getenv("USERPROFILE")
	localAppData := os.Getenv("LOCALAPPDATA")
	appData := os.Getenv("APPDATA")
	sysDrive := os.Getenv("SystemDrive")
	if sysDrive == "" {
		sysDrive = "C:"
	}
	winDir := os.Getenv("SystemRoot")
	if winDir == "" {
		winDir = filepath.Join(sysDrive+`\`, "Windows")
	}
	progData := os.Getenv("ProgramData")
	if progData == "" {
		progData = filepath.Join(sysDrive+`\`, "ProgramData")
	}

	var rules []Rule
	addDirRule := func(id, cat, name, desc, warning string, risk RuleRisk, defCheck, admin, recentGuard bool, pattern string, dirs ...string) {
		targets, roots := targetsFromDirs(pattern, dirs...)
		if len(targets) == 0 {
			return
		}
		rules = append(rules, Rule{
			ID:                 id,
			Category:           cat,
			Name:               name,
			Description:        desc,
			Warning:            warning,
			Risk:               risk,
			DefaultChecked:     defCheck,
			RequiresAdmin:      admin,
			RespectRecentGuard: recentGuard,
			Targets:            targets,
			AllowedRoots:       roots,
		})
	}

	// 1. Windows Rules
	if tempDir := os.Getenv("TEMP"); tempDir != "" {
		addDirRule("win_user_temp", "Windows", "Kullanıcı geçici dosyaları",
			"Uygulamaların %TEMP% klasöründe bıraktığı geçici dosyalar.", "",
			RiskSafe, true, false, true, "*", tempDir)
	}
	addDirRule("win_system_temp", "Windows", "Sistem geçici dosyaları",
		"Windows hizmetlerinin C:\\Windows\\Temp içinde oluşturduğu geçici dosyalar.", "",
		RiskSafe, true, true, true, "*", filepath.Join(winDir, "Temp"))

	rules = append(rules, Rule{
		ID:             "win_recycle_bin",
		Category:       "Windows",
		Name:           "Geri Dönüşüm Kutusu",
		Description:    "Tüm sürücülerdeki Geri Dönüşüm Kutusu öğelerini kalıcı olarak boşaltır.",
		Risk:           RiskSafe,
		DefaultChecked: true,
		Special:        "recycle_bin",
	})

	if localAppData != "" {
		addDirRule("win_thumb_cache", "Windows", "Küçük resim ve simge önbelleği",
			"Windows Gezgini tarafından oluşturulan thumbcache ve iconcache dosyaları.", "",
			RiskSafe, true, false, false, "thumbcache_*.db", filepath.Join(localAppData, "Microsoft", "Windows", "Explorer"))
		addDirRule("win_wer", "Windows", "Windows hata raporları",
			"Çöken uygulamalara ait eski kilitlenme raporları ve kuyruk verileri.", "",
			RiskSafe, true, false, false, "*",
			filepath.Join(localAppData, "Microsoft", "Windows", "WER", "ReportArchive"),
			filepath.Join(localAppData, "Microsoft", "Windows", "WER", "ReportQueue"),
			filepath.Join(progData, "Microsoft", "Windows", "WER", "ReportArchive"),
			filepath.Join(progData, "Microsoft", "Windows", "WER", "ReportQueue"),
		)
	}

	addDirRule("win_crash_dumps", "Windows", "Bellek ve kilitlenme dökümleri",
		"Mavi ekran (Minidump) ve uygulama kilitlenme .dmp dosyaları.", "",
		RiskSafe, true, true, false, "*.dmp",
		filepath.Join(winDir, "Minidump"),
		filepath.Join(localAppData, "CrashDumps"),
	)

	addDirRule("win_delivery_opt", "Windows", "Teslim İyileştirme önbelleği",
		"Windows Update eşler arası güncelleme önbellek parçaları (güvenle yeniden indirilir).", "",
		RiskSafe, true, true, false, "*",
		filepath.Join(progData, "Microsoft", "Windows", "DeliveryOptimization", "Cache"),
	)

	addDirRule("win_update_cache", "Windows", "Windows Güncelleme indirme önbelleği",
		"Tamamlanmış Windows güncellemelerinden kalan SoftwareDistribution\\Download dosyaları.",
		"Etkin güncelleme indiriliyorsa atlayın; Windows Update hizmeti geçici olarak etkilenebilir.",
		RiskCaution, false, true, true, "*",
		filepath.Join(winDir, "SoftwareDistribution", "Download"),
	)

	addDirRule("win_logs", "Windows", "Windows kurulum ve sistem günlükleri",
		"Windows\\Logs ve Panther altındaki eski .log kayıtları.",
		"Sorun giderme günlüklerini siler; son 24 saat dosyaları korunur.",
		RiskCaution, false, true, true, "*.log",
		filepath.Join(winDir, "Logs"),
		filepath.Join(winDir, "Panther"),
	)

	if appData != "" {
		addDirRule("win_recent", "Windows", "Son kullanılan dosya kısayolları",
			"Hızlı Erişim'de görünen son açılan belge kısayolları (.lnk).",
			"Yalnızca kısayolları temizler, gerçek dosyalarınıza dokunmaz.",
			RiskCaution, false, false, false, "*.lnk",
			filepath.Join(appData, "Microsoft", "Windows", "Recent"),
		)
	}

	// 2. Browsers (Chromium + Firefox)
	type chromiumSpec struct {
		id       string
		name     string
		proc     string
		baseDirs []string
	}
	chromiumBrowsers := []chromiumSpec{
		{id: "chrome", name: "Google Chrome", proc: "chrome.exe", baseDirs: []string{filepath.Join(localAppData, "Google", "Chrome", "User Data")}},
		{id: "edge", name: "Microsoft Edge", proc: "msedge.exe", baseDirs: []string{filepath.Join(localAppData, "Microsoft", "Edge", "User Data")}},
		{id: "brave", name: "Brave", proc: "brave.exe", baseDirs: []string{filepath.Join(localAppData, "BraveSoftware", "Brave-Browser", "User Data")}},
		{id: "vivaldi", name: "Vivaldi", proc: "vivaldi.exe", baseDirs: []string{filepath.Join(localAppData, "Vivaldi", "User Data")}},
		{id: "opera", name: "Opera", proc: "opera.exe", baseDirs: []string{filepath.Join(appData, "Opera Software", "Opera Stable"), filepath.Join(localAppData, "Opera Software", "Opera Stable")}},
		{id: "operagx", name: "Opera GX", proc: "opera.exe", baseDirs: []string{filepath.Join(appData, "Opera Software", "Opera GX Stable"), filepath.Join(localAppData, "Opera Software", "Opera GX Stable")}},
		{id: "comet", name: "Perplexity Comet", proc: "comet.exe", baseDirs: []string{filepath.Join(localAppData, "Perplexity", "Comet", "User Data")}},
	}

	for _, b := range chromiumBrowsers {
		profiles := discoverChromiumProfiles(b.baseDirs)
		if len(profiles) == 0 {
			continue
		}
		var cacheDirs, cookieTargets, historyTargets []string
		for _, prof := range profiles {
			cacheDirs = append(cacheDirs,
				filepath.Join(prof, "Cache"),
				filepath.Join(prof, "Code Cache"),
				filepath.Join(prof, "GPUCache"),
				filepath.Join(prof, "DawnGraphiteCache"),
				filepath.Join(prof, "DawnWebGPUCache"),
				filepath.Join(prof, "GrShaderCache"),
				filepath.Join(prof, "Service Worker", "CacheStorage"),
			)
			cookieTargets = append(cookieTargets,
				filepath.Join(prof, "Network"),
			)
			historyTargets = append(historyTargets, prof)
		}
		if t, r := targetsFromDirs("*", cacheDirs...); len(t) > 0 {
			rules = append(rules, Rule{
				ID:             "browser_" + b.id + "_cache",
				Category:       "Tarayıcılar",
				Name:           b.name + " önbelleği",
				Description:    "Sayfa, görsel ve kod önbellekleri (şifreler ve yer imleri korunur).",
				Risk:           RiskSafe,
				DefaultChecked: true,
				ProcessNames:   []string{b.proc},
				Targets:        t,
				AllowedRoots:   r,
			})
		}
		if t, r := targetsFromDirs("Cookies*", cookieTargets...); len(t) > 0 {
			rules = append(rules, Rule{
				ID:           "browser_" + b.id + "_cookies",
				Category:     "Tarayıcılar",
				Name:         b.name + " çerezleri",
				Description:  "Oturum çerezleri ve site takip verileri.",
				Warning:      "Açık web oturumlarınızdan çıkış yapılabilir.",
				Risk:         RiskCaution,
				ProcessNames: []string{b.proc},
				Targets:      t,
				AllowedRoots: r,
			})
		}
		if t, r := targetsFromDirs("History*", historyTargets...); len(t) > 0 {
			rules = append(rules, Rule{
				ID:           "browser_" + b.id + "_history",
				Category:     "Tarayıcılar",
				Name:         b.name + " tarama geçmişi",
				Description:  "Ziyaret edilen sayfa ve indirme geçmişi (yer imlerine dokunmaz).",
				Warning:      "Tarayıcı geçmişiniz silinir.",
				Risk:         RiskCaution,
				ProcessNames: []string{b.proc},
				Targets:      t,
				AllowedRoots: r,
			})
		}
	}

	// Firefox profiles
	ffLocalProfs := discoverSubdirs(filepath.Join(localAppData, "Mozilla", "Firefox", "Profiles"))
	ffRoamProfs := discoverSubdirs(filepath.Join(appData, "Mozilla", "Firefox", "Profiles"))
	if len(ffLocalProfs) > 0 || len(ffRoamProfs) > 0 {
		var ffCacheDirs []string
		for _, p := range ffLocalProfs {
			ffCacheDirs = append(ffCacheDirs,
				filepath.Join(p, "cache2"),
				filepath.Join(p, "startupCache"),
				filepath.Join(p, "jumpListCache"),
				filepath.Join(p, "thumbnails"),
			)
		}
		if t, r := targetsFromDirs("*", ffCacheDirs...); len(t) > 0 {
			rules = append(rules, Rule{
				ID:             "browser_firefox_cache",
				Category:       "Tarayıcılar",
				Name:           "Mozilla Firefox önbelleği",
				Description:    "Firefox önbellek ve başlangıç önbelleği (şifreler ve yer imleri korunur).",
				Risk:           RiskSafe,
				DefaultChecked: true,
				ProcessNames:   []string{"firefox.exe"},
				Targets:        t,
				AllowedRoots:   r,
			})
		}
		if t, r := targetsFromDirs("cookies.sqlite*", ffRoamProfs...); len(t) > 0 {
			rules = append(rules, Rule{
				ID:           "browser_firefox_cookies",
				Category:     "Tarayıcılar",
				Name:         "Mozilla Firefox çerezleri",
				Description:  "Firefox oturum ve site çerezleri.",
				Warning:      "Açık web oturumlarınızdan çıkış yapılabilir.",
				Risk:         RiskCaution,
				ProcessNames: []string{"firefox.exe"},
				Targets:      t,
				AllowedRoots: r,
			})
		}
	}

	// 3. GPU & Game Caches
	if localAppData != "" {
		addDirRule("gpu_directx", "GPU ve Oyun", "DirectX gölgelendirici önbelleği",
			"Derlenmiş DirectX shader önbelleği (D3DSCache).", "",
			RiskSafe, true, false, false, "*", filepath.Join(localAppData, "D3DSCache"))
		addDirRule("gpu_nvidia", "GPU ve Oyun", "NVIDIA gölgelendirici önbelleği",
			"NVIDIA DXCache, GLCache ve NV_Cache dosyaları.", "",
			RiskSafe, true, false, false, "*",
			filepath.Join(localAppData, "NVIDIA", "DXCache"),
			filepath.Join(localAppData, "NVIDIA", "GLCache"),
			filepath.Join(localAppData, "NVIDIA Corporation", "NV_Cache"),
		)
		addDirRule("gpu_amd", "GPU ve Oyun", "AMD gölgelendirici önbelleği",
			"AMD DxCache, GLCache ve VkCache dosyaları.", "",
			RiskSafe, true, false, false, "*",
			filepath.Join(localAppData, "AMD", "DxCache"),
			filepath.Join(localAppData, "AMD", "GLCache"),
			filepath.Join(localAppData, "AMD", "VkCache"),
		)
		addDirRule("gpu_intel", "GPU ve Oyun", "Intel gölgelendirici önbelleği",
			"Intel ShaderCache dosyaları.", "",
			RiskSafe, true, false, false, "*", filepath.Join(localAppData, "Intel", "ShaderCache"))
		addDirRule("game_steam", "GPU ve Oyun", "Steam web ve günlük önbelleği",
			"Steam yerleşik tarayıcı önbelleği (htmlcache; oyunlara dokunmaz).", "",
			RiskSafe, true, false, false, "*",
			filepath.Join(localAppData, "Steam", "htmlcache"),
		)
		addDirRule("game_epic", "GPU ve Oyun", "Epic Games önbellek ve günlükleri",
			"Epic Games Launcher webcache ve kilitlenme kayıtları.", "",
			RiskSafe, true, false, false, "*",
			filepath.Join(localAppData, "EpicGamesLauncher", "Saved", "webcache"),
			filepath.Join(localAppData, "EpicGamesLauncher", "Saved", "webcache_4430"),
			filepath.Join(localAppData, "EpicGamesLauncher", "Saved", "Logs"),
			filepath.Join(localAppData, "EpicGamesLauncher", "Saved", "Crashes"),
		)
	}

	// 4. Desktop Applications
	if appData != "" || localAppData != "" {
		addDirRule("app_discord", "Uygulamalar", "Discord önbelleği",
			"Discord Cache, Code Cache ve GPUCache dosyaları.", "",
			RiskSafe, true, false, false, "*",
			filepath.Join(appData, "discord", "Cache"),
			filepath.Join(appData, "discord", "Code Cache"),
			filepath.Join(appData, "discord", "GPUCache"),
		)
		addDirRule("app_spotify", "Uygulamalar", "Spotify önbelleği",
			"Spotify geçici ses/kapak önbelleği.", "",
			RiskSafe, true, false, false, "*",
			filepath.Join(localAppData, "Spotify", "Data"),
			filepath.Join(localAppData, "Spotify", "Browser", "Cache"),
		)
		addDirRule("app_teams", "Uygulamalar", "Microsoft Teams önbelleği",
			"Teams klasik ve yeni sürüm önbellek klasörleri.", "",
			RiskSafe, true, false, false, "*",
			filepath.Join(appData, "Microsoft", "Teams", "Cache"),
			filepath.Join(appData, "Microsoft", "Teams", "Code Cache"),
			filepath.Join(appData, "Microsoft", "Teams", "GPUCache"),
			filepath.Join(localAppData, "Packages", "MSTeams_8wekyb3d8bbwe", "LocalCache", "Microsoft", "MSTeams", "EBWebView", "Default", "Cache"),
		)
		addDirRule("app_slack", "Uygulamalar", "Slack önbelleği",
			"Slack Cache ve Service Worker önbelleği.", "",
			RiskSafe, true, false, false, "*",
			filepath.Join(appData, "Slack", "Cache"),
			filepath.Join(appData, "Slack", "Code Cache"),
			filepath.Join(appData, "Slack", "Service Worker", "CacheStorage"),
		)
		addDirRule("app_vscode", "Uygulamalar", "VS Code önbellek ve günlükleri",
			"Visual Studio Code Cache, CachedData, GPUCache ve eski uzantı günlükleri.", "",
			RiskSafe, true, false, false, "*",
			filepath.Join(appData, "Code", "Cache"),
			filepath.Join(appData, "Code", "CachedData"),
			filepath.Join(appData, "Code", "Code Cache"),
			filepath.Join(appData, "Code", "GPUCache"),
			filepath.Join(appData, "Code", "logs"),
		)
		addDirRule("app_telegram", "Uygulamalar", "Telegram medya ve güncelleme önbelleği",
			"Telegram Desktop geçici medya önbelleği (oturum korunur).", "",
			RiskSafe, true, false, false, "*",
			filepath.Join(appData, "Telegram Desktop", "tdata", "user_data", "cache"),
			filepath.Join(appData, "Telegram Desktop", "tupdates", "ready"),
		)
		addDirRule("app_capcut", "Uygulamalar", "CapCut geçici önbelleği",
			"CapCut önbellek dosyaları (düzenlenen projeler büyüyebilir).",
			"Aktif projelerdeki önizleme önbelleği yeniden oluşturulabilir.",
			RiskCaution, false, false, false, "*",
			filepath.Join(localAppData, "CapCut", "User Data", "Cache"),
		)
		addDirRule("app_adobe", "Uygulamalar", "Adobe medya önbelleği",
			"Premiere / After Effects Media Cache dosyaları.",
			"Açık projelerde medya önbelleği tekrar işlenebilir.",
			RiskCaution, false, false, false, "*",
			filepath.Join(appData, "Adobe", "Common", "Media Cache"),
			filepath.Join(appData, "Adobe", "Common", "Media Cache Files"),
		)
	}

	// 5. Developer & Package Caches
	addDirRule("dev_npm", "Geliştirici ve Paketler", "npm önbelleği",
		"Node.js npm-cache indirme önbelleği.", "",
		RiskSafe, true, false, false, "*",
		filepath.Join(localAppData, "npm-cache"),
		filepath.Join(appData, "npm-cache"),
	)
	addDirRule("dev_pip", "Geliştirici ve Paketler", "Python pip önbelleği",
		"İndirilen .whl/.tar.gz Python paket önbelleği.", "",
		RiskSafe, true, false, false, "*", filepath.Join(localAppData, "pip", "cache"))
	addDirRule("dev_uv", "Geliştirici ve Paketler", "uv Python önbelleği",
		"Astral uv paket önbelleği.", "",
		RiskSafe, true, false, false, "*", filepath.Join(localAppData, "uv", "cache"))
	addDirRule("dev_nuget", "Geliştirici ve Paketler", "NuGet HTTP önbelleği",
		".NET NuGet v3-cache indirme önbelleği.", "",
		RiskSafe, true, false, false, "*", filepath.Join(localAppData, "NuGet", "v3-cache"))
	addDirRule("dev_pnpm_yarn", "Geliştirici ve Paketler", "pnpm ve Yarn önbelleği",
		"Yerel Yarn/pnpm paket depoları.",
		"Projeler bir sonraki kurulumda paketleri yeniden indirir.",
		RiskCaution, false, false, false, "*",
		filepath.Join(localAppData, "Yarn", "Cache"),
		filepath.Join(localAppData, "pnpm", "store"),
	)
	addDirRule("dev_go_build", "Geliştirici ve Paketler", "Go derleme önbelleği (go-build)",
		"Go derleyici ara derleme önbelleği.",
		"Temizlendikten sonra ilk Go derlemesi biraz daha uzun sürebilir.",
		RiskCaution, false, false, false, "*", filepath.Join(localAppData, "go-build"))
	addDirRule("dev_gradle", "Geliştirici ve Paketler", "Gradle önbelleği",
		"Android/Java Gradle indirilen bağımlılık önbelleği.",
		"Sonraki derlemede bağımlılıklar yeniden indirilir.",
		RiskCaution, false, false, false, "*", filepath.Join(userProfile, ".gradle", "caches"))
	addDirRule("dev_conda", "Geliştirici ve Paketler", "Conda paket önbelleği",
		"Miniconda/Anaconda pkgs önbellek dizini.",
		"Yeni sanal ortam oluştururken paketler yeniden indirilir.",
		RiskCaution, false, false, false, "*",
		filepath.Join(userProfile, "miniconda3", "pkgs"),
		filepath.Join(userProfile, "anaconda3", "pkgs"),
		filepath.Join(localAppData, "conda", "conda", "pkgs"),
	)
	addDirRule("dev_huggingface", "Geliştirici ve Paketler", "HuggingFace model önbelleği",
		"Yerel yapay zekâ modelleri (.cache\\huggingface\\hub).",
		"Çok büyük modelleri silebilir; modeller tekrar indirilmek zorunda kalır.",
		RiskCaution, false, false, false, "*", filepath.Join(userProfile, ".cache", "huggingface", "hub"))

	// 6. Custom user folders
	for _, cp := range cfg.CustomCleanPaths {
		if !cp.Enabled || strings.TrimSpace(cp.Path) == "" {
			continue
		}
		pat := strings.TrimSpace(cp.Pattern)
		if pat == "" {
			pat = "*"
		}
		if info, err := os.Stat(cp.Path); err == nil && info.IsDir() {
			name := cp.Name
			if name == "" {
				name = filepath.Base(cp.Path)
			}
			rules = append(rules, Rule{
				ID:             "custom_" + cp.ID,
				Category:       "Özel Klasörler",
				Name:           name,
				Description:    fmt.Sprintf("%s (%s)", cp.Path, pat),
				Warning:        "Kullanıcı tanımlı özel klasör.",
				Risk:           RiskCaution,
				DefaultChecked: true,
				Targets:        []RuleTarget{{Dir: cp.Path, Pattern: pat}},
				AllowedRoots:   []string{cp.Path},
			})
		}
	}

	return rules
}

func discoverChromiumProfiles(baseDirs []string) []string {
	var profiles []string
	seen := make(map[string]bool)
	for _, base := range baseDirs {
		if base == "" {
			continue
		}
		info, err := os.Stat(base)
		if err != nil || !info.IsDir() {
			continue
		}
		// Direct Opera Stable layout (Cache directly under base)
		if st, err := os.Stat(filepath.Join(base, "Cache")); err == nil && st.IsDir() {
			if !seen[base] {
				seen[base] = true
				profiles = append(profiles, base)
			}
		}
		entries, err := os.ReadDir(base)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			name := e.Name()
			if name == "Default" || strings.HasPrefix(name, "Profile ") || name == "Guest Profile" {
				full := filepath.Join(base, name)
				if !seen[full] {
					seen[full] = true
					profiles = append(profiles, full)
				}
			}
		}
	}
	return profiles
}

func discoverSubdirs(base string) []string {
	entries, err := os.ReadDir(base)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			out = append(out, filepath.Join(base, e.Name()))
		}
	}
	return out
}
