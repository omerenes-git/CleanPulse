# CleanPulse v2.1 — Windows 11 Sistem Temizleme ve Bakım Uygulaması

**CleanPulse**, tek bir taşınabilir yürütülebilir dosyada (`CleanPulse.exe`) çalışan, güvenlik odaklı, sıfır-telemetri bir Windows 11 temizlik, disk analizi, fotoğraf/dosya tekilleştirme ve performans bakım aracıdır. Go + yerel Microsoft Edge WebView2 üzerine kuruludur; gömülü çok çözünürlüklü uygulama simgesi, `PerMonitorV2` DPI manifesti ve Windows Sürüm Bilgisi içerir.

## Öne Çıkan Özellikler (v2.1)

- **Çift Dilli Arayüz (TR / EN):** Üst çubuktaki tek tık dil anahtarı ve Ayarlar menüsünden anlık Türkçe / İngilizce geçiş (seçim `config.json` dosyasında kalıcı olarak saklanır).

- **Sağlık Kontrolü:** Depolama, tarayıcı gizliliği, başlangıç yükü, kayıt defteri ve yoksayılan paketleri dışlayan güncellik puanlaması.
- **Özel Temizlik (3 Sekme):**
  - *Önbellek ve Dosyalar:* Windows, kurulu tarayıcılar (Chrome, Edge, Brave, Vivaldi, Opera, Opera GX, Perplexity Comet, Firefox), GPU/oyun önbellekleri, uygulamalar ve geliştirici paketleri. İncele çekmecesinden **Göster** ve tek tık **Hariç tut** desteği.
  - *Veritabanı Sıkıştırma (SQLite):* BleachBit tekniğiyle tarayıcı veritabanlarında `PRAGMA quick_check` + otomatik yedek + `VACUUM`. Şifreler ve yer imleri korunur.
  - *Topluluk Kuralları (Winapp2.ini):* `MoscaDotTo/Winapp2` topluluk veritabanından binlerce uygulama kuralı. Tüm `RegKey` satırları, sistem klasörleri ve şifre/yer imi hedefleri güvenlik duvarıyla engellenir.
- **Disk Analizörü (Win32 Hızlı Motor & Snapshot Farkı):**
  - Doğrudan `FindFirstFileExW` (`FindExInfoBasic` + `LARGE_FETCH`) ve sınırlı çoklu iş parçacığıyla yüksek hızlı tarama.
  - Pencere boyutuna otomatik uyum sağlayan (`ResizeObserver`) Canvas **Squarified Treemap**, eski dosya ve geliştirici klasörü avcısı (`node_modules`, `.venv`, `target`, `dist`).
  - *Disk Farkı (Snapshot):* Her tarama sonunda kaydedilen özetler karşılaştırılarak en çok büyüyen ve küçülen klasörleri gösterir.
- **Kopya Dosyalar & Benzer Fotoğraflar (Czkawka tekniği):**
  - *Birebir Kopyalar:* 3 aşamalı **BLAKE3** doğrulama (boyut → 4 KB kısmi özet → tam özet).
  - *Benzer Fotoğraflar:* 64-bit algısal **dHash** ile yeniden boyutlandırılmış veya sıkıştırılmış benzer görselleri küçük resim ızgarasında gösterir; en yüksek çözünürlüklü kareyi **En yüksek kalite** olarak işaretler ve her grupta en az 1 kopyayı korur.
- **Kayıt Defteri:** Muhafazakâr tarama + zorunlu UTF-16LE `.reg` yedeği ve tek tıkla geri yükleme.
- **Başlangıç ve Performans:** `StartupApproved` başlangıç yöneticisi, Windows 11 EcoQoS (Uyku Modu), RAM çalışma kümesi temizliği, Akıllı İzleme ve Görev Zamanlayıcı.
- **Yazılım ve Sürücüler:** Resmi `winget` tekli ve **toplu güncelleme**, paket **Yoksayma/Takip etme**, **Sessiz kaldırma** (`QuietUninstallString`), klasör + kısayol + kayıt defteri tarayan **Derin Artık Analizi** ve sürücü envanteri.
- **Gizlilik ve İnce Ayar:** Geri alınabilir 8 Windows 11 gizlilik/öneri/performans ayarı ve sıkı izin listeli isteğe bağlı Microsoft Store (`Appx`) uygulama yöneticisi.
- **Araçlar ve Güvenli Silme:** 1/3 geçişli dosya parçalayıcı (SSD uyarısıyla), boş klasörler, kırık `.lnk` kısayolları, `Flush DNS`, `DISM`, `SFC /verifyonly`, Sistem Geri Yükleme Noktası ve donanım özeti.

## Klavye Kısayolları
- `Alt + 1` .. `Alt + 9`: Ana ekranlar arasında hızlı geçiş
- `Esc`: Açık çekmece veya onay penceresini kapatma

## Çalıştırma ve Komut Satırı

```powershell
# Normal masaüstü arayüzü
.\CleanPulse.exe

# Sistem tepsisinde küçültülmüş başlatma
.\CleanPulse.exe --minimized

# Başsız (headless) güvenli otomatik temizlik
.\CleanPulse.exe --auto-clean

# Sadece yerel HTTP sunucusu (test/geliştirme)
.\CleanPulse.exe --server --port 18494
```

## Derleme ve Test

```powershell
go vet ./...
go test -count=1 -v ./...
$env:CGO_ENABLED="0"; go build -ldflags="-H windowsgui -s -w" -o CleanPulse.exe ./cmd/cleanpulse
```
