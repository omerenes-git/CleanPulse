# CleanPulse v2.0 Araştırma ve Açık Kaynak Teknik Analizi

Bu belge, **CleanPulse** uygulamasının tasarımı ve v2.0 yükseltmesi sırasında incelenen ticari ve açık kaynaklı araçların mimari özetidir.

## 1. İncelenen Araçlar ve Uygulanan Teknikler

| Kaynak Proje | Kullanılan Temel Teknik | CleanPulse v2.0 Karşılığı |
|---|---|---|
| **CCleaner Pro** | Sağlık kontrolü, özel temizlik, akıllı izleme, uyku modu | `health`, `cleaner`, `perf` (EcoQoS + tarayıcı kapanışı + zamanlayıcı) |
| **FluentCleaner** | Topluluk tabanlı `Winapp2.ini` kural veritabanı | `internal/cleaner/winapp2.go` — güvenlik duvarlı ayrıştırıcı (`RegKey`, `System32`, şifre/yer imi engeli) |
| **BleachBit** | Tarayıcı SQLite veritabanlarını veri silmeden `VACUUM` ile sıkıştırma | `internal/cleaner/sqlite_opt.go` — saf Go `modernc.org/sqlite` + `PRAGMA quick_check` + otomatik yedek/geri dönüş |
| **WizTree / Everything** | Düşük seviyeli hızlı dosya numaralandırma | `internal/disk/fastwalk.go` — Win32 `FindFirstFileExW` (`FindExInfoBasic` + `LARGE_FETCH`) + paralel alt dizin tarama + **Disk Farkı (Snapshot)** |
| **Czkawka** | `BLAKE3` ile ultra hızlı tekilleştirme ve algısal görsel özet (dHash) | `internal/duplicates/finder.go` (`BLAKE3`) + `similar.go` (64-bit dHash, küçük resim API, en yüksek kalite tespiti) |
| **UniGetUI / BCUninstaller** | Toplu `winget` güncelleme, paket sabitleme, sessiz kaldırma ve derin artık tarama | `internal/software/manager.go` (`UpdateBatch`, `IgnoredWingetIDs`, `QuietUninstallString`, `ScanDeepLeftovers`) |
| **WinUtil / Optimizer** | Geri alınabilir Windows 11 gizlilik/öneri ayarları ve isteğe bağlı Appx kaldırma | `internal/tweaks/tweaks.go` (8 geri alınabilir kayıt defteri ayarı + sıkı izin listeli Appx yöneticisi) |

## 2. Güvenlik ve Şeffaflık İlkeleri

- **Varsayılan Geri Dönüşüm Kutusu:** Tüm dosya ve fotoğraf silme işlemleri varsayılan olarak Geri Dönüşüm Kutusu'nu kullanır.
- **Winapp2 Güvenlik Duvarı:** Topluluk kuralları varsayılan olarak işaretli gelmez; tüm `RegKey` satırları yoksayılır ve kritik sistem/şifre/yer imi yolları reddedilir.
- **SQLite Geri Alma Koruması:** `VACUUM` öncesinde `PRAGMA quick_check` yapılır ve `.cpbak` yedeği alınır; hata oluşursa orijinal dosya anında geri yüklenir.
- **Görsel Önizleme İzolasyonu:** `/api/image-thumb` uç noktası yalnızca oturum token'ı olan istemcilere ve **son Benzer Fotoğraf taramasının izin listesinde** bulunan dosyalara yanıt verir (rastgele dosya okunamaz).
- **Kayıt Defteri ve Appx Sınırları:** Kayıt defteri temizliğinde `.reg` yedeği zorunludur. Appx yöneticisi Microsoft Store, Winget, Güvenlik, Fotoğraflar, Terminal, Hesap Makinesi ve Not Defteri gibi temel uygulamaları asla kaldırmaz.
- **Dürüst Donanım Uyarıları:** SSD disklerde çok geçişli parçalama için TRIM/wear-leveling sınırı açıkça belirtilir; üçüncü parti sürücü indiriciler kullanılmaz.
