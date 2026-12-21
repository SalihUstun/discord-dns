<p align="center"><img src="assets/icon.png" width="128" alt="Discord DNS"></p>

<h1 align="center">Discord DNS</h1>

<p align="center">Sadece Discord trafiğini engelden geçiren, arka planda çalışan küçük bir program.<br>Diğer internet trafiğine dokunmaz, hızını düşürmez. macOS ve Windows'ta çalışır.</p>

## Kurulum

[Releases](https://github.com/SalihUstun/discord-dns/releases/latest) sayfasından sistemine uygun dosyayı indir.

### Windows

1. `Discord-DNS-Setup.exe` dosyasına çift tıkla ve **Evet**'e bas.
2. Sihirbazda **İleri → Kabul Ediyorum → Bitir**.

"Windows bilgisayarınızı korudu" uyarısı çıkarsa: **Ek bilgi → Yine de çalıştır**.
Güncellemek için yeni sürümün kurulum dosyasını çalıştır. Kaldırmak için: **Ayarlar → Uygulamalar → Discord DNS → Kaldır**.

### Mac

1. `discord-dns-mac.zip` dosyasını aç, **Discord DNS** uygulamasına çift tıkla.
2. **Kur**'a bas ve Mac şifreni gir.

"Discord DNS açılmadı" uyarısı çıkarsa: **Bitti**'ye bas, sonra
**Sistem Ayarları → Gizlilik ve Güvenlik → Yine de Aç**.

---

Kurulumdan sonra Discord'u tamamen kapatıp yeniden aç. Program bilgisayar her açıldığında kendiliğinden başlar.

## Kullanım

Mac'te uygulamayı kurduktan sonra tekrar açarsan **Kaldır / Yeniden Kur** seçenekleri çıkar. Kaldırınca uygulamanın kendi Discord kuralları silinir.

Terminalden de kullanılabilir:

```
discord-dns              kur, kuruluysa menüyü göster
discord-dns status       durum ve son log satırları
discord-dns uninstall    kaldır
discord-dns -v           ayrıntılı log ile kur
```

## Nasıl çalışır

- macOS’ta `/etc/resolver/` dosyaları, Windows’ta NRPT kuralları ile yalnızca [yerleşik Discord alan adları](domains.go) ve alt alanları yerel DNS sunucusuna yönlendirilir. Ağ adaptörlerinin DNS adresleri değiştirilmez. Servis diğer sorguları reddeder.
- Özel DNS kullanan uygulamalar sistem kurallarını atlayabilir. Kurulum, sistem üzerinden Discord ana alan adını ve bir alt alanı kontrol eder.
- Eski sürüm dururken kendi DNS yedeğini geri yükler. Eski yerel DNS ayarı kalırsa kurulumu yeniden denemeden önce ağ ayarlarını ve `dns-state.json` yedeğini kontrol et. Yedek, günlük ve kullanıcı dosyaları kaldırma sırasında korunur.
- Ek alan adı dosyası ve genel DNS iletimi yalnızca elle çalıştırılan `run -no-system-dns` modunda kullanılır.
- Proxy, Discord bağlantısının ilk paketini parçalara bölerek gönderir; böylece engelleme sistemi (DPI) hangi siteye gidildiğini göremez.
- Discord'un gerçek adresleri şifreli DNS (DoH) ile bulunur.
- Ses ve görüntü doğrudan gider, proxy'den geçmez.

## Kaynaktan derleme

[Go](https://go.dev) ve Windows kurulum dosyası için [NSIS](https://nsis.sourceforge.io) (`brew install makensis`) gerekir.

```bash
./build.sh       # dist/ klasörüne Mac ve Windows dosyalarını üretir
go test ./...
```

## Lisans

[MIT](LICENSE). Kullanılan açık kaynak bileşenler: [THIRD_PARTY_LICENSES.txt](THIRD_PARTY_LICENSES.txt).
