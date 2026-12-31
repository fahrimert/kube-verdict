# KubeVerdict — Proje planı

**Repo** [fahrimert/kube-verdict](https://github.com/fahrimert/kube-verdict)

**Go module** `github.com/fahrimert/kube-verdict`

**Çalışma adı** KubeVerdict (Kanıtlı Yama, önceki çalışma adı PatchProof)

**Durum** 31 Aralık 2026 — M0–M6 tamamlandı. Yerel MVP, tek bir demo uygulamasında iki yamayı sınar ve inceleme için kanıt üretir. [Başlangıç rehberi](README.md#local-setup) ve [mimari](docs/architecture.md) yayıma hazır.

**Çalışma biçimi** Codex rutin teknik kararları alır, küçük adımlarla geliştirir, test eder ve her tamamlanan aşamayı GitHub'a gönderir. Mert ile birlikte incelemek için değişikliğin amacını, kanıtları ve sınırlarını kısaca açıklar.

> Don't trust the patch. Trust the evidence.

## 1. Projenin amacı

DevOps ekiplerinin güvenlik düzeltmelerini canlı ortamı bozma korkusu olmadan değerlendirmesine yardım etmek. Örneğin bir Deployment'ın `readOnlyRootFilesystem` ayarını etkinleştirmek istenebilir. Ancak uygulama `/tmp` alanına yazıyorsa yama statik kontrolden geçse bile uygulama çalışmayabilir.

KubeVerdict, Go ile geliştirilmiş bir Kubernetes operatörü ve yerel deney aracıdır. Kyverno, salt okunur kök dosya sistemi kuralını kontrol eder. İki aday da kuralı geçer. İlk adayda uygulama geçici dosya yazamadığı için başlamaz. İkinci aday yalnızca `/tmp` için sınırlı yazma alanı açar. Uygulama bu kez başlar ve HTTP kontrollerine yanıt verir.

**Kısa portföy özeti** Go ve controller-runtime ile bir Kubernetes operatörü geliştirdim. Kyverno kontrolünden geçen iki yamayı geçici Kind ortamında çalıştırıp birinin uygulamayı bozduğunu gösterdim. Yerel çalıştırıcı, yük altında gecikmeyi, CPU ve bellek tüketimini ve Pod yeniden oluşturulduğunda toparlanmayı da ölçüyor. Sonucu Git commit'ine bağlı bir inceleme raporuyla sunuyor.

## 2. Uygulanan mimari

[Mimari ve hata durumları](docs/architecture.md) · [Kurulum](README.md#local-setup) · [Deney komutları](docs/experiments.md)

| Akış | Gerçek kapsam |
|---|---|
| Operatör | Helm ile geçici yönetim ortamına kurulur. `ValidationRun` üzerinden sabit demoyu yönetir. İki adayın politika ve işlevsellik sonuçlarını yayımlar. |
| Yerel çalıştırıcı | Docker erişimi ana makinede kalır. Ayrı Kind ortamında deney yapar ve temizliği doğrular. |
| Kural tabanlı düzeltme | Bilinen `/tmp` hatasında bir kez izinli düzeltme üretip dener. |
| Tam karar ve inceleme | Terminalde iki deneyi eşleştirir. Beş kontrolden geçen B için yerel Git farkı ve ölçümlerle inceleme taslağı oluşturabilir. |

Gerçek iş yükleri, harici yapay zekâ sağlayıcısı, otomatik GitHub PR, bulut faturası ve üretim dağıtımı yerel MVP kapsamı dışındadır.

## 3. İlk deney: başarı tanımı

Demo uygulaması sadece sentetik veriyle çalışır, başlatılırken `/tmp` altında dosya oluşturmayı zorunlu tutar ve bir HTTP smoke endpoint'i sunar.

| Koşul | Beklenen güvenlik değerlendirmesi | Beklenen işlevsellik | Beklenen verdict |
|---|---|---|---|
| Baseline: root FS yazılabilir | Hedef ihlal mevcut | Smoke başarılı | Sağlıklı başlangıç, yama onayı değil |
| A: salt okunur root FS | Hedef ihlal giderilmiş | Uygulama başlamaz / smoke başarısız; hata kanıtı | FAIL |
| B: salt okunur root FS + sınırlı `emptyDir` ile `/tmp` | Hedef ihlal giderilmiş | Smoke başarılı | PASS (yalnızca MVP kontrolleri) |
| Baseline sağlıksız / ortam hatası / kanıt eksik | Belirli olmayabilir | Belirli olmayabilir | INCONCLUSIVE |

Bu tablo deneyin beklenen sonuçlarını gösterir. A ve B aynı imaj ve test prosedürüyle ayrı Pod'larda değerlendirildi. [M1.6 raporu](docs/experiments/readonly-root-filesystem.md) gözlemleri içerir. Sağlıksız baseline ve eksik kanıt için karar kuralları M1.7'de yerel testlerle sınandı.

M1.9 kanıt raporunun kapsamı
- Run ID, zaman, test ortamı kimliği, image ve manifest/patch özeti veya hash'i.
- Baseline ve adayın hedef politika, readiness ve HTTP smoke kontrol sonuçları.
- Hata kayıtları güvenli biçimde, hassas değerler çıkarılarak; eşikler ve timeout.
- `PASS`, `FAIL` veya `INCONCLUSIVE` ve karar gerekçesi; temizleme sonucu.
- Dayanıklılık ve maliyet ilk sürümde `NOT_RUN`; bunların geçildiği veya tam güvenlik sağlandığı iddia edilmez.

## 4. Milestone'lar

### M0 — Plan ve ortam incelemesi (onaylandı)

- [x] Proje amacı ve çalışma talimatları belirlendi.
- [x] Yerel araçlar, RAM ve disk salt okunur olarak incelendi. Mevcut cluster'lara bağlanılmadı.
- [x] Module yolu, araç yönetimi, lisans ve deney ortamı seçildi.
- [x] M1 dosya düzeni, test planı, güvenlik sınırları ve kabul ölçütleri belirlendi.

**Onaylanan teknik seçimler**

- Go 1.27.5, Kind v0.33.0 ve Kubernetes v1.36.4. Projeye özel araçlar `.tools/` altında tutulacak ve Makefile ile yönetilecek. Sistem araçları korunacak. Yerel araçlar Git'e eklenmeyecek.
- Demo servisi Go standart kütüphanesindeki `net/http` paketini kullanacak. Yerel Go runner, Kind ve kubectl ile geçici deney ortamını yönetecek. Kanıtlar JSON ve Markdown biçiminde üretilecek.
- M2'de Kubebuilder ve controller-runtime kullanılacak. Lisans olarak Apache-2.0 seçildi. M6.3'te [lisans dosyası](LICENSE) eklendi.

### M0.1 — Projeye özel geliştirme ortamı (tamamlandı)

- [x] Linux amd64 için Go 1.27.5, Kind v0.33.0 ve kubectl v1.36.8 indirildi. Makefile'da sabitlenen SHA-256 değerleri kurulumdan önce doğrulandı.
- [x] `.tools/` Git dışında tutuldu. Sistem Go, Kind ve kubectl dosyalarının SHA-256 değerleri kurulum öncesi ve sonrasında aynı kaldı.
- [x] İkinci `make tools` çalıştırması indirme yapmadı. Araçların dosya kimlikleri, boyutları ve değişiklik zamanları aynı kaldı.
- [x] Eksik Go kurulumu, bozuk indirme, bozuk Kind dosyası ve beklenmeyen Go sürümü denemelerinde doğrulama işlemi beklendiği gibi durdu.

Repo kökünde `make help` komutları listeler. `make tools` araçları kurar ve doğrular. `make versions` yerel sürümleri gösterir. `make verify-tools` Go ve gofmt dosyalarını kurulumda kaydedilen değerlerle, Kind ve kubectl dosyalarını sabit SHA-256 değerleriyle karşılaştırır ve sürümleri kontrol eder. `make doctor` ayrıca kurulum için gerekli komutları, Docker CLI sürümünü ve disk durumunu gösterir. Tüm hedefler başarıyla çalıştı.

Makefile araçları doğrudan `.tools/` altından çağırır. Terminalde proje Go sürümünü kullanmak için `GOTOOLCHAIN=local .tools/go/bin/go version` çalıştırılabilir. Sistem PATH ayarı değişmedi.

**Kapsam** Docker daemon ve cluster bağlantısı test edilmedi. [Kind v0.33.0 sürüm kaydındaki](https://github.com/kubernetes-sigs/kind/releases/tag/v0.33.0) deney imajı `kindest/node:v1.36.4@sha256:099e049362a1526b2db71494e1947aae99bd16290d7c895f2b7ea312e3cbfaed` olarak planlandı. İmaj indirilmedi. M1.5 öncesinde disk alanı ve ağ izolasyonu tekrar değerlendirilecek.

### M1 — Yerel doğrulama çekirdeği (tamamlandı)

#### M1.1 — İlk HTTP servisi (tamamlandı)

`cmd/demo-app/main.go` yalnızca `127.0.0.1:8080` üzerinde dinler. `GET /healthz` isteği HTTP sunucusunun yanıt verebildiğini gösterir. Dosya yazma, readiness ve yama doğrulaması henüz bu kontrolün kapsamına girmiyor.

Repo kökünde `make test` otomatik kontrolleri çalıştırır. Canlı inceleme için `make run` ile servisi başlat, ikinci terminalde `curl -i http://127.0.0.1:8080/healthz` çalıştır. İlk terminalde Ctrl+C ile servisi durdur.

| Yerel kontrol | Gözlenen sonuç |
|---|---|
| `GET /healthz` | 200 ve `ok` |
| `GET /unknown` | 404 |
| `POST /healthz` | 405 |
| Aynı portta ikinci süreç | `address already in use` hatası ve çıkış kodu 1 |

İlk üç kontrol hem `cmd/demo-app/main_test.go` içinde hem derlenen uygulamaya gerçek HTTP istekleri gönderilerek doğrulandı. Port çakışması iki yerel süreçle sınandı. `gofmt`, `go mod tidy -diff`, `go vet ./...`, `go test ./...` ve derleme başarılı. Docker veya Kubernetes kullanılmadı.

#### M1.2 — Yazılabilir geçici alan ve çalışma zamanı kontrolleri (tamamlandı)

Uygulama HTTP portunu açmadan önce `/tmp` altında benzersiz bir dosya oluşturur, sentetik veri yazar, dosyayı kapatır ve siler. Herhangi bir adım başarısız olursa hata kaydıyla çıkar. Her istek kendi dosyasını kullanır. Kontroller `internal/demo/server.go`, dosya işlemleri `internal/demo/storage.go` içinde.

| İstek | Kontrol | Normal | Test dizini kaybolduğunda | Dizin geri geldiğinde |
|---|---|---|---|---|
| `GET /healthz` | HTTP sunucusu yanıt veriyor mu? | 200 | 200 | — |
| `GET /readyz` | Geçici dosya yazılıp silinebiliyor mu? | 200 | 503 | 200 |
| `GET /smoke` | Yazılan içerik geri okunup doğrulanıyor ve dosya siliniyor mu? | 200 | 503 | 200 |

`internal/demo/server_test.go` içinde yazma izni olmayan bir test diziniyle başlangıç kontrolünün hata verdiği doğrulandı. Tablodaki dizin kaybı ve geri dönüşü de izole test dizininde sınandı. Sistemin `/tmp` izinleri değiştirilmedi.

Derlenmiş servis üzerinde üç endpoint de 200 döndürdü. Ardından sekiz paralel istemciyle gönderilen toplam 40 readiness ve smoke isteğinin tamamı başarılı oldu. Yeni geçici dosya kalmadı. `make test`, `go test -race -count=1 ./...`, `go vet ./...`, `gofmt`, `go mod tidy -diff` ve derleme geçti.

Canlı kontrol için `make run` sonrasında ikinci terminalde `curl -i http://127.0.0.1:8080/smoke` çalıştır. Bu kontrol yerel dosya işlemini sınar. `readOnlyRootFilesystem` ve `emptyDir` deneyleri M1.6 kapsamında.

#### M1.3 — Dosya temizliği ve eşzamanlı istekler (tamamlandı)

Yeni bir test, geçici dosyanın yerine aynı adla başka bir dosya konduğunda temizliğin bu dosyayı sildiğini gösterdi. `internal/demo/storage.go` artık açık dosya ile dizindeki kaydın aynı dosyaya ait olduğunu kontrol ediyor. Eşleşme yoksa silmeden hata döndürüyor. Kontrol ile silme ayrı işlemler olduğu için aradaki anda yapılabilecek bir değişikliğe karşı tam koruma sağlanmıyor.

- `internal/demo/storage_test.go` işlem yarıda kesildiğinde dosyanın kapanıp silindiğini, işlem ve temizlik hatalarının birlikte bildirildiğini ve aynı ada yerleştirilen farklı dosyanın korunduğunu doğruluyor.
- `internal/demo/server_test.go` aynı dizini kullanan sekiz paralel görevle 40 readiness ve 40 smoke isteğini doğrudan HTTP işleyicisine gönderiyor. Her istek 200 ve `ok` döndürdü. Dizinde yalnızca önceden bulunan aynı ön ekli dosya kaldı ve içeriği korundu.
- `make test`, `go vet ./...`, `gofmt`, `go mod tidy -diff` ve derleme geçti. `go test -race -shuffle=on -count=20 -timeout=60s ./...` veri yarışı bildirmedi. `go test -cover ./internal/demo` paket için %88,6 ifade kapsamı ölçtü. Testler yerel ve izole geçici dizinlerde çalıştı.

#### M1.4 — Demo uygulamasının container imajı (tamamlandı)

`make image`, `build/demo-app/Dockerfile` ile `kube-verdict-demo:local` imajını oluşturur. İlk aşama Go uygulamasını statik olarak derler. Son aşama boş bir imaja yalnızca programı ve boş bir `/tmp` dizinini kopyalar. Uygulamanın kullanıcı ve grup kimliği 65532 olarak ayarlandı. `make run` yalnızca localhost üzerinde dinlemeye devam eder.

`make test-image` imajı derler ve `build/demo-app/test-image.sh` ile aynı imaj kimliğini üç geçici container'da sınar. Testler yerel Docker soketini kullanır. Container'lar dış ağa bağlanmaz ve host üzerinde port yayımlamaz. `/demo-app -check` container içinden üç HTTP kontrolüne de 200 ve `ok` yanıtı gelmesini bekler.

**Gözlem** Mert'in `make test-image` çalıştırması ve Codex'in aynı imaj kimliğiyle tekrarladığı test aynı sonuçları verdi. Kullanılan yerel imaj kimliği `sha256:6e939d7dbe7204038b1489077f0bb2a63f5d1c9ca78d620dd77795e2d65b06fb`. Kullanıcı ve grup `65532:65532`. Her senaryoda yeni bir container kullanıldı.

| Senaryo | İki çalıştırmada da gözlenen sonuç |
|---|---|
| Yazılabilir kök dosya sistemi | `/healthz`, `/readyz` ve `/smoke` 200 ve `ok` döndürdü. |
| Salt okunur kök dosya sistemi | Açılışta `/tmp` altında dosya oluşturma işlemi `read-only file system` hatası verdi. Program HTTP sunucusunu başlatmadan kod 1 ile çıktı. |
| Salt okunur kök ve 16 MiB yazılabilir `/tmp` tmpfs | `/healthz`, `/readyz` ve `/smoke` 200 ve `ok` döndürdü. |

Docker tmpfs deneyi, Kubernetes `emptyDir` testinden ayrıdır. Kubernetes senaryoları M1.6 kapsamında doğrulanacak.

**Kontroller** Yerel derleme, `make test`, `go test -race -count=1 ./...`, `go vet ./...`, `go mod tidy -diff`, biçim ve Bash sözdizimi kontrolleri geçti. İkinci deneyden sonra imaj kimliğiyle filtrelenen `docker container ls -a` çıktısı boştu. İmaj yerelde duruyor. Tekrar derlemeden sınamak için `bash build/demo-app/test-image.sh kube-verdict-demo:local` çalıştırılabilir.

#### M1.5 — Geçici Kind ortamı (tamamlandı)

`make test-sandbox` her denemede benzersiz bir isim, ayrı Docker ağı, yerel API adresi ve `.tools/` altında geçici bir kubeconfig kullanır. `kubectl` çağrıları açık context ve kubeconfig ile yapılır. Node'un Docker kimliği, ağ kimliği ve API adresi doğrulanır. [Çalıştırma rehberi](test/sandbox/README.md) ön koşulları ve kapsamı açıklar.

İlk denemede Kind çoklu platform imajını içe aktarırken eksik katman hatası verdi. Ortam temizlendi. Yalnızca yerel `linux/amd64` katmanlarını arşivleyerek yapılan `kv-e9c556c6-a5a` ve `kv-7d69ef9d-52c` denemeleri geçti. Kind v0.33.0, Kubernetes v1.36.4, kubectl v1.36.8, M1.4 demo imajı ve Alpine 3.21 kullanıldı.

| TCP 8080 bağlantısı | Politika öncesi | Deney namespace'inde `default-deny` sonrası |
|---|---|---|
| Deney Pod'u → cluster dışındaki yerel demo | Erişildi | Engellendi |
| Kontrol Pod'u → deney Pod'u | Erişildi | Engellendi |
| Kontrol Pod'u → cluster dışındaki yerel demo | Erişildi | Erişildi |

İki namespace de `restricted` Pod Security profilini kullandı. İstemcilerde otomatik ServiceAccount token dosyası yoktu. Politika sonrasında deney Pod'unda `/healthz`, `/readyz` ve `/smoke` içeriden 200 ve `ok` döndürdü. Docker ve yerel dizin kontrolleri deney node'larının, demo container'larının, ağların ve geçici kubeconfig dosyalarının kaldırıldığını doğruladı.

**Sınırlar** Ölçüm yalnızca yukarıdaki TCP yollarını kapsıyor. Host, node ve diğer protokoller için tam izolasyon kanıtı yok. Kind'ın özel Docker ağı seçeneği deneysel. M1.6 iş yüklerinden önce ağ politikası uygulanmalı. Politika öncesi bağlantı kontrollerinde yalnızca sentetik Pod'lar kullanıldı.

#### M1.6 — Kubernetes yama karşılaştırması (tamamlandı)

`make test-patches` önce M1.5 ağ kontrollerini çalıştırır. Ardından aynı kısıtlı namespace içinde her senaryo için yeni bir Deployment oluşturur. Bir sonraki senaryoya geçmeden önce önceki Deployment ve Pod'un silindiğini doğrular. `jq` ile adayların yalnızca izinli alanları değiştirdiği, canlı Pod ayarları ve çalışma zamanı imaj kimlikleri kontrol edilir.

| Senaryo | Gözlem |
|---|---|
| Baseline | Hazır oldu. Üç HTTP kontrolü 200 ve `ok` döndürdü. |
| A — `readOnlyRootFilesystem: true` | `/tmp` altında dosya oluşturulamadı. Uygulama 1 koduyla kapandı. HTTP kontrolleri çalıştırılamadı. |
| B — aynı ayar ve `/tmp` için 16 MiB bellek tabanlı `emptyDir` | Hazır oldu. Üç HTTP kontrolü 200 ve `ok` döndürdü. |

`kv-8b35ba93-c7c` ve `kv-9841e53c-a01` çalıştırmalarında aynı sonuçlar gözlendi. İlk çalıştırmada baseline, ikincide B için geçici bir readiness uyarısı görüldü. Her iki Pod da sonrasında hazır oldu. İkinci çalıştırmada baseline ve B yeniden başlatma sayısı sıfırdı. Deney sonrasında ilgili Docker kaynaklarının ve geçici dosyaların kaldırıldığı doğrulandı.

Pod başına gözlem süresi 60 saniye, her HTTP isteği için zaman aşımı 2 saniye. Ham çıktı terminalde gösterilir. Geçici dosyalar deney sonunda silinir, özet rapor repoda tutulur. Bu test sabit üç senaryonun beklenen davranışlarını karşılaştırır. Genel karar motorunu henüz içermez.

#### M1.7 — Bağımsız karar motoru (tamamlandı)

[`Evaluate`](internal/validation/verdict.go) bir baseline ve bir adayın gözlemlerini karşılaştırarak karar ve gerekçe döndürür. Kubernetes'e bağlanmaz. Deney ortamı, canlı Pod'a uygulanan değişiklik ve imaj eşleşmesi doğrulanmış olmalıdır. Baseline'ın hedef ihlali taşıması ve sağlıklı çalışması gerekir.

| Kanıt | Karar |
|---|---|
| Hedef politika, readiness ve HTTP smoke başarılı | `PASS` |
| Doğrulanmış politika ihlali veya başarısız HTTP smoke sonucu | `FAIL` |
| Başlangıçta salt okunur `/tmp` hatası, çıkış kodu 1, hazır olmayan Pod ve çalıştırılamayan smoke | `FAIL` |
| Sağlıksız baseline, farklı imaj, altyapı sorunu, açıklanamayan kapanış, eksik veya çelişkili ölçüm | `INCONCLUSIVE` |

`make test-verdict` her örneğin kararını ve gerekçesini gösterir. M1.6 gözlemleri elle test girdilerine aktarıldı. A için `FAIL`, B için `PASS` üretildi. 23 senaryo beklenen kararı verdi. Ayrıca adayın üç kontrolü için 125 olası durum birleşimi sınandı. Yalnızca üçü de başarılıyken `PASS` üretildi. `internal/validation` paketinin ifade kapsamı %100. Tüm paketlerin testleri, yarış denetimi, `go vet`, biçim ve derleme kontrolleri geçti.

**Sınır** M1.7 sonuçları verilen kanıtın doğruluğuna bağlıdır. Ham loglardan hata türünü çıkarma, güvenilir ölçümleri toplama ve adayın gerçekten uygulandığını doğrulama M1.8 çalıştırıcısının sorumluluğudur. `PASS` yalnızca ölçülen MVP kontrollerini kapsar.

#### M1.8 — Canlı deneylerden otomatik karar (tamamlandı)

`make validate`, [Go çalıştırıcısını](cmd/runner/main.go) derleyip başlatır. Çalıştırıcı mevcut Kind betiğiyle ortamı kurar, ağ kontrollerini ve üç Deployment deneyini yürütür. Betik doğruladığı Pod'lardan JSON kayıtlarını ayrı bir kanaldan iletir. Çalıştırıcı kayıt sırasını ve Pod kimliklerini kontrol eder, gözlemleri `validation.Evaluate` fonksiyonuna aktarır. Sonuçlar temizlik başarılı olduktan sonra terminalde görünür.

- `make validate` iki aday için de kesin bir karar üretildiğinde başarıyla tamamlanır. Tek bir yama için FAIL, o yamanın reddedildiğini gösterir.
- `make test-patches` aynı akışta ayrıca A için FAIL ve B için PASS bekler. Bu beklenti karar motorunun girdisi değildir.
- Sağlıksız baseline sonraki deneyleri durdurur. Ortam, ölçüm veya temizlik hatası olumlu karar üretmez. Çalıştırıcı 10 dakika sonunda iptal ister ve temizliğe süre tanır.

`kv-fd8add2f-448` ve `kv-f67e7b3d-ff8` çalıştırmalarında A, `/tmp` yazma hatasıyla 1 kodunu döndürdü. B hazır oldu ve HTTP kontrollerini geçti. Docker'da iki deneye ait node, demo container'ı veya ağ kalmadı. Yerel testlerde adayların ölçümleri yer değiştirince kararlar da yer değiştirdi. Temizlik hatası taklit edildiğinde kararlar yayımlanmadı.

**Sınır** Hata tanıma şu an demo uygulamasının bilinen başlangıç ve HTTP hata biçimlerine bağlı. Tanınmayan bir hata yama aleyhinde kanıt sayılmaz. Ölçümler bellekte işlenir, henüz kalıcı rapor yazılmaz.

#### M1.9 — Kalıcı deney raporları (tamamlandı)

`make validate` ve `make test-patches` sonucunda [rapor paketi](internal/evidence/report.go) aynı veriden iki dosya oluşturur. `reports/<run-id>/report.md` insanlar için karşılaştırma tablosunu ve gerekçeleri, `evidence.json` otomasyon için ölçümleri içerir. Run ID geçici Kind ortamının adıdır. Raporlar yerelde ve Git dışında tutulur. [İnceleme rehberi](docs/experiments/readonly-root-filesystem.md#read-the-evidence) raporların nasıl okunacağını gösterir.

- Her senaryoda doğrulanan yapılandırma, kubectl'e verilen Deployment JSON'unun ve çalışan imajın SHA-256 değerleri, politika, readiness ve HTTP sonucu kayıt altına alınır. Tanınan başlangıç hatası ve çıkış kodu saklanır. Ham loglar, komut çıktıları ve kubeconfig rapora girmez.
- Çalıştırıcı, betiğin aynı deney kimliği için temizlik bildirimi vermesini bekler. Temizlik doğrulanamazsa iki karar da `INCONCLUSIVE` olur. Önceden alınan geçerli ölçümler korunur. Eksik ölçüm `UNKNOWN`, bilerek atlanan kontrol `NOT_RUN` olarak görünür.
- `make validate` ile `kv-0f9fbdaead60`, `make test-patches` ile `kv-e9288696182a` çalıştırıldı. İkisinde de başlangıç sağlıklıydı. A politika kontrolünü geçti ancak salt okunur `/tmp` yüzünden 1 koduyla kapandı. B üç HTTP kontrolünü geçti. Her iki JSON kaydında ve Markdown raporunda A için FAIL, B için PASS ve temizlik için VERIFIED görüldü. Docker'da deney node'u, demo container'ı veya ağ kalmadı. Geçici dizinler silindi.
- Yerel testlerde eksik ya da başka bir ortama ait temizlik bildirimi, sağlıksız başlangıç, yarım ölçüm, rapor yazma hatası ve ham çıktının saklanmaması sınandı. `make test`, yarış denetimi, `go vet`, `go mod tidy -diff`, derleme, biçim ve Bash sözdizimi kontrolleri geçti.

**Sınır** Raporlar çalıştırıcı deneyden geri döndüğünde yazılır. Süreç zorla durdurulursa veya diske yazılamazsa rapor oluşmayabilir. Dayanıklılık ve maliyet ölçülmedi.

#### M1.10 — Uçtan uca tekrarlanabilirlik (tamamlandı)

`make test-e2e` [üç ayrı Kind deneyi](test/e2e/run.sh) çalıştırır. İlk iki deneyin [karşılaştırması](test/e2e/compare.jq) hem beklenen sonuçları hem de kimlik ve zamanlar dışındaki JSON alanlarının eşitliğini kontrol eder. Üçüncü deney geçici manifest kopyalarında geçersiz bir dinleme adresi kullanır. Depodaki manifestler değişmez.

| Deney | Başlangıç | A | B | Temizlik |
|---|---|---|---|---|
| `kv-808ba94ad4c5` | Sağlıklı | FAIL | PASS | VERIFIED |
| `kv-51d8dd4963fd` | Sağlıklı | FAIL | PASS | VERIFIED |
| `kv-616ec816e6df` | Açılışta çıkış kodu 1 | INCONCLUSIVE | INCONCLUSIVE | VERIFIED |

İlk iki deneyde imaj ve manifest özetleri, ölçümler ve karar gerekçeleri eşleşti. Üçüncü deneyde çalıştırıcı iki adayı da atlayıp 1 koduyla çıktı. Uçtan uca test bu durumu doğruladı ve başarıyla tamamlandı. Üç deneyde de Markdown tablosu JSON ile uyumluydu. Test, Docker etiketleri üzerinden node, hedef container ve ağın kaldırıldığını, ayrıca geçici çalışma dizininin silindiğini kontrol etti.

Yerel Go testleri, yarış denetimi, `go vet`, `go mod tidy -diff`, derleme, biçim ve Bash sözdizimi kontrolleri geçti. Bellekte değiştirilen yedi rapor çiftindeki tutarsızlıkları veya hatalı beklentileri karşılaştırma reddetti. [Deney kaydı](docs/experiments/readonly-root-filesystem.md#end-to-end-observations-on-2026-12-23) kapsamı açıklar. Tek Linux amd64 makinede mevcut imajlar kullanıldı. Farklı makineler veya Kubernetes sürümleri sınanmadı.

**Kabul kontrolleri**

- [x] Küçük Go demo servisi, container image'ı ve üç deney manifesti (baseline, A, B).
- [x] Geçici Kind ortamında yalnız sentetik test kaynakları, ayrı kubeconfig, açık context ve seçilen TCP yollarında dış erişim kontrolleri.
- [x] Sağlıklı baseline doğrulandı ve iki aday aynı test prosedüründe değerlendirildi.
- [x] Hedef güvenlik ayarı, readiness, HTTP smoke testi, hata kayıtları, zaman aşımı ve temizleme kontrol edildi.
- [x] Gözlenen sonuçlar ve nedenleri JSON ve Markdown biçiminde raporlandı. Altyapı hatası ve eksik ölçüm durumları sınandı.
- [x] İki temiz ortamda sonuçların tekrarlandığı ve sağlıksız başlangıçta iki adayın da atlandığı canlı testle doğrulandı.

**Çıkış kriteri:** Komutlar dokümante, deney tekrar edilebilir, gözlenen A=FAIL ve B=PASS (MVP kapsamı), sağlıksız baseline=INCONCLUSIVE; yalnız sahip olunan test kaynakları temizleniyor. Beklenen sonuç farklıysa gerekçesi incelenir ve raporlanır.

### M2 — Kubernetes operatörü (tamamlandı)

#### M2.1 — İsteklerin tekrarlanması ve ortamların ayrılması (tamamlandı)

İlk tasarımda operatör yönetim cluster'ında isteği ve durumunu takip edecek. Aynı makinedeki yerel çalıştırıcı, seçili istek için geçici deney cluster'ını kuracak ve M1 deneyi bittikten sonra kaldıracak. İki cluster'ın doğrudan iletişim kurmasına gerek yok. M2.1'de [test betiği](test/operator/handoff.sh) operatörü, verisi değiştirilemeyen bir ConfigMap ise isteği temsil etti. Test yalnızca sabit demo senaryosunu kabul ediyor.

`make test-handoff` ile yönetim ortamı `kv-9c83ca29-ee7` ve deney ortamı `kv-1eb66b29f42d` kuruldu. Betik aynı Kubernetes UID'sini üç ayrı çalıştırıcı sürecine verdi.

| İstek | Gözlenen davranış |
|---|---|
| İlk çağrı | Çalıştırıcı bir deney kimliği ayırdı ve M1 akışını başlattı. |
| Deney sürerken aynı UID | İkinci süreç `Running` döndürdü. Yeni deney açılmadı. |
| Deney tamamlandıktan sonra aynı UID | Üçüncü süreç kayıtlı kararı okudu. Betik A için FAIL ve B için PASS sonucunu yönetim cluster'ına yazıp geri okudu. |

[Yerel istek kaydı](internal/dispatch/dispatch.go) `reports/requests/<uid>/` altında deney kimliğini ve tamamlanmış JSON raporunun SHA-256 özetini tutar. Linux dosya kilidi aynı makinedeki eşzamanlı çağrıları ayırır. Normal `make validate` komutu her çağrıda yeni deney başlatmaya devam eder.

**Sınırlar** Operatörün yeniden başlama davranışını aynı isteği tekrar göndererek modelledik. Çalıştırıcının kendisi yarıda kesilirse Pod testinin ortasından devam etmez. Yerel süreç testinde kayıt oluşturulduktan sonra kapanan çalıştırıcının deneyi otomatik tekrarlamadığı ve `INCONCLUSIVE` döndürdüğü doğrulandı. Beklenmeyen kapanışta kaynaklar incelenmelidir. Tekrar koruması tek makineye ve yerel kaydın korunmasına bağlıdır. [Test rehberi](test/operator/README.md) kapsamı ve hata durumlarını açıklar.

**Kontroller** `make test`, `go test -race`, `go vet`, `go mod tidy -diff`, derleme, biçim ve Bash sözdizimi kontrolleri geçti. Değişmiş rapor ve eksik istek kaydı sınandı. `make test-e2e` tekrarında iki sağlıklı başlangıçta A için FAIL, B için PASS üretildi. Sağlıksız başlangıçta iki aday da INCONCLUSIVE kaldı. Yönetim ortamı dahil beş geçici ortamın temizliği doğrulandı.

#### M2.2 — ValidationRun API ve şema doğrulaması (tamamlandı)

[Örnek istek](config/samples/kubeverdict_v1alpha1_validationrun.yaml) bir namespace içinde `kubeverdict.fahrimert.github.io/v1alpha1` grubuyla oluşturulur. [Go tiplerinden](api/v1alpha1/validationrun_types.go) üretilen [CRD](config/crd/bases/kubeverdict.fahrimert.github.io_validationruns.yaml) isteği ve sonuçları ayırır.

- `spec` yalnızca `readonly-demo` deneyini ve `local-kind` profilini kabul eder. Süre sınırı 60–600 saniye, varsayılan 600 saniyedir. İstek oluşturulduktan sonra ayarları değiştirilemez.
- `status` deneyin aşamasını, gözlenen nesil numarasını, koşulları, iki yama kararını ve yerel rapor kimliğini taşır. `Completed` için iki kesin karar ve rapor kimliği gerekir. `Inconclusive` durumunda iki karar da `INCONCLUSIVE` olmalıdır.
- [Kubebuilder v4.15.0](https://github.com/kubernetes-sigs/kubebuilder/releases/tag/v4.15.0) ve controller-gen v0.21.0 proje dizinine SHA-256 doğrulamasıyla kuruldu. API modülü k8s.io/apimachinery v0.36.0 kullanıyor. M2.3 için aynı iskeletin controller-runtime v0.24.1 sürümü seçildi. Bu bağımlılık controller eklenirken alınacak.

**Testler** `make test-api` geçici `kv-d1d850d8-d0b` ortamında 11 geçersiz işlemi reddetti. Sunucu eksik süreyi 600 saniyeye tamamladı ve oluşturma isteğiyle gönderilen sahte sonucu saklamadı. `make test-handoff` yönetim ortamı `kv-763e8a02-e27` üzerinde gerçek bir ValidationRun oluşturdu. Tek deney `kv-29b50e2d3d99` için önce Running, sonra Completed ve A için FAIL, B için PASS okundu. Üç ortam temizlendi. Go testleri, yarış denetimi, derleme, biçim, Bash sözdizimi, `go vet`, modül kontrolleri ve `make verify-api` geçti.

**M2.2 sınırı** Bu aşamada betik 600 saniyelik örneği çalıştırıp sonucu `/status` üzerinden yazıyordu. M2.3 ile bu görev iki Go sürecine geçti.

#### M2.3 — ValidationRun controller ve yerel çalıştırıcı (tamamlandı)

[Controller](internal/controller/validationrun.go) controller-runtime v0.24.1 kullanarak yalnızca doğrulanmış yönetim ortamındaki `kv-requests` namespace'ini izler. Geçerli isteği `Pending` durumuna geçirir. Uzun deneyi beklemeden diğer isteklere döner. [Yerel çalıştırıcı](cmd/runner/worker.go) kabul edilen işleri sırayla alır, Kubernetes UID'sini yerel deney kaydıyla eşleştirir ve belirtilen süre sınırıyla M1 akışını yürütür. Docker ve deney ortamı yönetimi yerel çalıştırıcıda kalır.

Çalıştırıcı ilerlemeyi `status.worker` üzerinden iletir. Controller kararları ve `Finished`, `CleanupVerified` koşullarını yayımlar. Başarılı bir karşılaştırma için iki kesin karar, geçerli rapor kimliği ve doğrulanmış temizlik gerekir. Kısa süren ara aşamalar saniyelik sorgular arasında kalabilir. Deney süresi ve beş dakikalık temizlik payı sonrasında sonuçsuz kalan istekler belirsiz kabul edilir.

| Yönetim ortamı | Deney ortamı | Controller yeniden başladıktan sonra |
|---|---|---|
| `kv-c662f563-ad9` | `kv-8915a1675d83` | Completed, A FAIL, B PASS |
| `kv-48de6b7b-876` | `kv-16576b6d10bf` | Completed, A FAIL, B PASS |

İki `make test-handoff` çalıştırmasında aynı deney kimliği korundu. Çalıştırıcı çalışmaya devam etti. Her iki raporda istekteki 480 saniyelik sınır ve doğrulanmış temizlik görüldü. Yerel testlerde yanlış namespace veya deney kimliği, süresi dolan istek, eksik kanıt ve temizlik belirsizliği sınandı. `make test-api` ile şema kontrolleri geçti. Beş geçici ortamın Docker kaynaklarının ve dizinlerinin kaldırıldığı doğrulandı. Go testleri, yarış denetimi, derleme, biçim, modül, `go vet` ve `make verify-api` kontrolleri geçti.

**M2.3 sınırları** İki süreç de yerel makinede ve yalnızca testin ürettiği geçici yönetim kimlik bilgileriyle çalışıyordu. Bu aşamada `/status` yazabilen süreçlere güveniliyor. Çalıştırıcı kapanırsa yarım Pod kontrolü kaldığı yerden sürdürülmez. İsteğin silinmesi henüz güvenilir bir iptal mekanizması değildir. [Çalıştırma rehberi](test/operator/README.md) kontrolleri ve sınırları açıklar.

#### M2.4 — Cluster içi kurulum, sınırlı yetkiler ve iptal (tamamlandı)

[Controller Deployment](charts/kube-verdict/templates/controller.yaml) geçici yönetim cluster'ında tek Pod olarak çalışır. Pod salt okunur dosya sistemiyle ve root olmayan kullanıcıyla başlar. Docker soketi ve ana makine dizinleri Pod'a bağlanmaz. Yerel çalıştırıcı Docker üzerinden deney cluster'ını yönetir.

[İki ayrı ServiceAccount](charts/kube-verdict/templates/rbac.yaml) yalnızca `kv-requests` içindeki istekler ve bu namespace'in kimlik kontrolü için yetkilendirildi. Controller isteği izleyip finalizer için güncelleyebilir. Yerel çalıştırıcıya 30 dakikalık token istenir. Bu hesap istekleri okuyup durumlarını yazabilir. Her iki hesabın da Secret okuma, Pod oluşturma, başka namespace'te istek listeleme ve istek silme yetkileri canlı testte reddedildi.

Controller, iş kabul edilmeden önce `kubeverdict.fahrimert.github.io/cleanup` finalizer'ını ekler. Çalıştırıcı ortamı kurmadan önce deney kimliğini yazar. Başlamamış bir istek hemen silinebilir. Çalışan isteğin silinmesi deneyi iptal eder. Temizlik doğrulanmazsa kayıt inceleme için kalır. Controller yalnızca kendi finalizer'ını kaldırır.

İlk canlı iptal denemesinde ortam temizlendi ancak Kubernetes silme sırasında `generation` değerini 1'den 2'ye çıkardığı için çalıştırıcı onayı yazamadı. Bu artış yalnızca silme sırasında aynı UID, deney kimliği ve değişmemiş spec için kabul ediliyor. İptalde karar yayımlanmıyor. Bu durum ve sonradan gelen temizlik onayının kararı değiştirmemesi otomatik testlere eklendi.

Düzeltmeden sonra `make test-handoff` yönetim ortamı `kv-29921c49-06e` üzerinde geçti.

| Deney | Canlı kontrol | Sonuç |
|---|---|---|
| `kv-76568feb0551` | Controller Pod'u değiştirildi | Aynı deney tamamlandı. A FAIL, B PASS, temizlik VERIFIED |
| `kv-e5a1054a3aa0` | Controller kapalıyken aktif istek silindi | A ve B INCONCLUSIVE, temizlik VERIFIED. Controller geri dönünce istek silindi |

`make test-api`, `make verify-api`, Go testleri, yarış denetimi, derleme, `go vet`, modül, biçim ve Bash sözdizimi kontrolleri geçti. İlk deneme dahil yedi geçici ortamın node, hedef container, ağ, geçici imaj etiketi ve çalışma dizinlerinin kaldırıldığı ayrıca doğrulandı.

**Sınırlar** Yerel makineye ve `/status` yazabilen iki sürece güveniliyor. Çalıştırıcı temizlik onayını iletmeden kapanırsa silme beklemede kalabilir. Kaynakların sahipliği ve yerel kayıt incelenmeden zorla temizlik yapılmaz. [Test rehberi](test/operator/README.md) bu sınırları ve tekrar adımlarını içerir.

#### M2.5 — Kesinti sonrası sonuç aktarımı ve uçtan uca testler (tamamlandı)

Çalıştırıcı temizliği doğrulayıp raporu kaydettikten sonra Kubernetes'e sonucu yazamadan kapanabiliyordu. Artık karşılaştırma yarıda kesilse bile doğrulanmış temizlik içeren raporun SHA-256 özeti saklanıyor. [Yerel kayıt kontrolü](internal/dispatch/dispatch.go), Kubernetes'te deney kimliği bulunan bir istekte yalnızca o UID ve kimliğe ait kaydı okuyor. Eksik veya bozuk kayıtta yeni deney başlatmıyor. Silinen veya süresi dolmuş isteğin kararı sonradan değişmiyor.

`make test-handoff` geçici yönetim cluster'ı `kv-b54d7677-33d` içinde aynı isimle, farklı UID'lerle üç istek oluşturdu. Yetki kontrolleri geçti. İlk isteğin kararları `kubectl get` ve `kubectl describe` çıktılarında görüldü.

| Deney | Kesinti | Gözlenen sonuç |
|---|---|---|
| `kv-8d0148305eaf` | Controller Pod'u değiştirildi | Aynı deney tamamlandı. A FAIL, B PASS, temizlik VERIFIED |
| `kv-1bcbe328af38` | Deney ortamı kurulduğunda yerel çalıştırıcıya SIGTERM gönderildi | Önce yerel rapor yazıldı. Yeni süreç aynı kimlikle iki INCONCLUSIVE kararı ve temizlik onayı iletti. UID tekrarında yeni ortam açılmadı |
| `kv-36936c1549a4` | Controller kapalıyken istek silindi | İptal raporu kaydedildi. Temizlik onayından sonra controller geri geldiğinde kayıt silindi |

`make test-e2e` ile iki ayrı başarılı karşılaştırma aynı ölçümleri verdi. Sağlıksız başlangıçta adaylar atlandı. `make test-api`, `make verify-api`, `make test`, `go test -race -count=1 ./...`, `go vet`, derleme, modül, biçim ve betik kontrolleri geçti. Üç operatör raporunun SHA-256 özetleri doğrulandı. Sekiz geçici ortamın node, hedef container, ağ, geçici controller imaj etiketi ve çalışma dizini kontrolleri temiz çıktı.

[README](README.md) kurulum, demo ve rapor okumayı, [operatör rehberi](test/operator/README.md) ise kontrol ve kurtarma adımlarını anlatıyor.

**Sınırlar** Çalıştırıcı yalnızca kanıtı kurtarır. Yarım kalan Pod testini ortasından sürdürmez. Kimlik kaydından sonra raporsuz ani süreç çıkışı yerel alt süreçle sınandı. Canlı testte kontrollü kapanma kullanıldı. Güç kaybı ve canlı ortamda SIGKILL denenmedi. Kanıt veya temizlik doğrulanamazsa silme beklemede kalabilir. Yerel kayıtlar ve durum yazabilen süreçler güvenilen sınırda kalır.

**Kabul kontrolleri**

- [x] Yerel çalıştırıcı aynı UID ile devam eden veya tamamlanan deneyi iki kez başlatmıyor.
- [x] Kubebuilder ile namespace kapsamlı `ValidationRun` CRD'si oluşturuldu.
- [x] Deney girdisi, süre sınırı ve ortam profili ile aşama, koşullar, kararlar ve kanıt referansı şemada doğrulandı.
- [x] Pending → Running → Baseline → Candidate → Evaluating → terminal sonuç akışı ve ayrı temizlik koşulu eklendi.
- [x] Deney kimliği, tekrarlı istek, süre sınırı, controller yeniden başlatma ve silme sırasında finalizer ile temizlik sınandı.
- [x] Çalıştırıcı kontrollü kapatıldı. Yeni süreç aynı UID için ikinci deneyi açmadan ilk deneyin belirsiz sonucunu ve doğrulanmış temizliğini yayımladı.
- [x] İlk doğrulama çekirdeği ValidationRun üzerinden tetiklendi. Controller shell veya Docker çağrısı yapmıyor.

**Çıkış kriteri:** Bir CR oluşturarak aynı başarısız ve başarılı deneyler tekrar edilebiliyor; controller restart/reconcile durumunda çift deney oluşturmuyor; testler ve `kubectl get/describe` ile sonuç görülebiliyor.

### M3 — Policy entegrasyonu (tamamlandı)

#### M3.1 — İlk Kyverno bulgusunu seçili Deployment ile eşleştirme (tamamlandı)

[Kyverno CLI v1.20.0](https://github.com/kyverno/kyverno/releases/tag/v1.20.0) proje içinde isteğe bağlı bir araç olarak kuruldu. `make kyverno-cli` arşivi ve çalıştırılabilir dosyayı sabit SHA-256 özetleriyle doğruluyor. [ValidatingPolicy](config/kyverno/require-readonly-root.yaml) uygulama container'larının `readOnlyRootFilesystem` ayarını denetliyor. [CLI ile yerel tarama](https://kyverno.io/docs/subprojects/kyverno-cli/) kullanıldığı için cluster kurulumu veya ek RBAC gerekmiyor.

`make finding` başlangıç manifestini deney namespace'iyle birlikte tek JSON belgesi olarak Kyverno'ya gönderiyor. [Rapor okuyucu](internal/kyverno/report.go) yalnızca `openreports.io/v1alpha1` ClusterReport içindeki tek bir `KyvernoValidatingPolicy` sonucunu, `kv-require-readonly-root` politikasını ve `apps/v1` Deployment `kube-verdict-test/demo` hedefini kabul ediyor. CLI çıkış kodu, rapor özeti, kaynak kimliği ve manifestteki ayar tutarlı olmalı. Çıktıda raporun serbest metni yerine seçili alan, container, hedef, politika, sonuç ve taranan JSON'un özeti bulunuyor.

| Manifest | `make test-kyverno` | Ayrı Kind deneyi `kv-d59dc4d42465` |
|---|---|---|
| Başlangıç | fail | Uygulama çalıştı. Üç HTTP kontrolü geçti |
| A | pass | Salt okunur `/tmp` nedeniyle açılışta çıkış kodu 1, FAIL |
| B | pass | Yazılabilir `/tmp` ile üç HTTP kontrolü geçti, PASS |

`make test-patches` geçti ve temizlik doğrulandı. Yanlış hedef, farklı politika, bozuk veya birden fazla sonuç, tutarsız özet, yanlış çıkış kodu ve değiştirilmiş manifest yerel testlerde reddedildi. Go testleri, entegrasyon testleriyle yarış denetimi, derleme, `go vet`, modül, biçim ve `make verify-api` kontrolleri geçti.

**M3.1 sınırları** Bu aşamada tarama ve Kind deneyi ayrı çalışıyordu.

#### M3.2 — Kyverno ve uygulama testlerini aynı manifestle çalıştırma (tamamlandı)

[Deney betiği](test/sandbox/patches.sh) üç Deployment'ı bir kez JSON'a dönüştürüyor. A yalnızca kök dosya sistemini salt okunur yapabiliyor. B buna ek olarak sadece `/tmp` için bellekte 16 MiB ile sınırlı bir `emptyDir` bağlayabiliyor. Diğer farklar uygulama kurulmadan deneyi durduruyor.

Her senaryo için aynı JSON önce yerel Kyverno CLI'a, beklenen sonuç doğrulanınca da `kubectl create` komutuna veriliyor. [Karar adımı](cmd/runner/observations.go) manifest özeti, hedef, politika ve canlı Pod ayarlarını karşılaştırıyor. [Kanıt raporu](internal/evidence/report.go) bu kontrolleri ve uygulamanın davranışını ayrı gösteriyor. Kyverno kanıtı eksik eski raporlar yeniden okunduğunda temizlik doğrulanabilir ancak deney sonucu `INCONCLUSIVE` kalır.

| Kontrol | Gözlem |
|---|---|
| `make test-patches` · `kv-1a9db1f4f059` | Başlangıç ihlalli ve sağlıklıydı. A ile B Kyverno'yu geçti. A, `/tmp` yazılamadığı için açılamadı ve FAIL aldı. B üç HTTP kontrolünü geçip PASS aldı. |
| `make test-handoff` · `kv-960e86a4-e3e` | Controller Pod değişiminden sonra aynı A ve B sonuçları alındı. Çalıştırıcı kesintisi ve iptal sonrasında temizlik doğrulandı. |
| `make test-e2e` | İki ayrı deneyde girdiler ve kararlar eşleşti. Sağlıksız başlangıçta adaylar atlandı. `/unexpected` dizinini yazılabilir yapan değişiklik uygulama kurulmadan reddedildi. |

Dokuz geçici Kind ortamının temizlendiği doğrulandı. `make test`, `make test-kyverno`, entegrasyon testleriyle yarış denetimi, `go vet`, derleme, modül, biçim, kabuk sözdizimi ve `make verify-api` kontrolleri geçti. Değişmiş özetler ve eksik politika kanıtları testlerde reddedildi.

**Sınırlar** Yalnız depodaki sentetik demo ve seçili politika destekleniyor. Başlangıç manifesti güvenilir kabul ediliyor. Deney için artık yerel Kyverno CLI gerekiyor. Cluster içindeki PolicyReport kaynakları izlenmiyor.

#### M3.3 — Tekrarlanabilir güvenlik ayarı testleri (tamamlandı)

[Yerel test](cmd/finding/security_integration_test.go) her örnek için dosyalardan okunan verinin ayrı bir kopyasını değiştiriyor. `make test-kyverno` gerçek Kyverno CLI ile hedef kuralı, [deneyde kullanılan jq kontrolleriyle](test/sandbox/demo.jq) üç manifestin uyumunu ve B'nin örnek Pod ayarlarını ayrı ayrı sınar. 12 örnekte de beklenen sonuç alındı.

| Örnek | B için Kyverno | İzin kontrolü | Uygulama |
|---|---|---|---|
| B değişmedi | Geçti | Kabul | Yerel testte çalıştırılmadı. Kind deneyinde üç HTTP kontrolü geçti |
| Kök dosya sistemi yazılabilir veya ayar eksik | Kaldı | Ret | Çalıştırılmadı |
| Yetki yükseltme, root kullanıcı veya otomatik token bağlama | Geçti | Ret | Çalıştırılmadı |
| Salt okunur `/tmp` veya boyut sınırı kaldırılmış `emptyDir` | Geçti | Ret | Çalıştırılmadı |
| Üçünde de grup kimliği, seccomp profili veya Linux yetkileri değişti | Geçti | Ret | Çalıştırılmadı |
| B'nin kopya sayısı değişti | Geçti | Ret | Çalıştırılmadı |

**Yeni kontrol** M3.2'deki manifest karşılaştırması üç dosyada aynı anda değişen grup kimliğini, seccomp profilini ve ek Linux yetkisini kabul ediyordu. Eski ve yeni filtreler aynı girdilerle karşılaştırıldı. Artık hem kurulum öncesinde hem canlı Pod üzerinde demo için beklenen kullanıcı, grup, güvenlik ayarları ve bağlı dizinler doğrulanıyor. A ve B'deki diğer değişiklikler başlangıç manifestiyle karşılaştırılıyor. Canlı akışta izin verilmeyen girdiler Kyverno taramasından ve kurulumdan önce durduruluyor.

**Başlangıç hatası** İlk Kind denemesinde (`kv-ac5c831f8f38`) A çıkış kodu 1 ile kapandı. Hata kaydı sebebi doğrulamaya yetmediği için karar `INCONCLUSIVE` kaldı. Ham log saklanmadığından ilk olayın kesin nedeni bilinmiyor. Çalıştırıcı artık tekrarlanan çıkışlarda `CrashLoopBackOff` durumunu bekleyip önceki container'ın logunu alıyor. Okuma sırasında Pod UID'si veya son kapanan container'ın kimliği değişirse kanıtı reddediyor. 60 saniyelik gözlem sınırı korundu.

**Canlı sonuçlar** `make test-e2e` ve `make test-handoff` geçti. İki terminal deneyi (`kv-9bbe7ca8be85`, `kv-0a1bae728a7a`) ile operatör deneyinde (`kv-04ff5a760c6e`) manifest ve imaj özetleri, ölçümler ve kararlar eşleşti. A salt okunur `/tmp` hatasıyla FAIL, B üç başarılı HTTP kontrolüyle PASS aldı. Sağlıksız başlangıçta adaylar atlandı. İzin dışı dizin (`kv-ec0920b2d1c9`) ve üç dosyada birden değiştirilen grup kimliği (`kv-4736cdebc81e`) kurulumdan önce durduruldu. Yeniden başlatma ve iptal testleri geçti. İlk deneme dahil on geçici Kind ortamının temizlendiği doğrulandı.

`make test`, entegrasyon testleriyle yarış denetimi, `go vet`, derleme, modül, biçim, Bash sözdizimi ve `make verify-api` geçti. Örnek kayıtlarda değişen Pod ve container kimlikleri reddedildi.

**Sınırlar** Yeni testler sabit demo ve tek Kyverno kuralıyla sınırlı. Yerel testte Pod şablonu kullanılıyor. Yasaklı ayarlarla uygulamanın nasıl davranacağı ölçülmedi. Deney, güvenilir başlangıç dosyasını ve sabit demo imajını gerektiriyor.

**Kabul kontrolleri**

- [x] Kyverno bulgularını normalleştir. İlk etapta yalnız seçili politika ve Deployment.
- [x] Hedef ihlalin gerçekten giderildiğini, yeni yasaklı ayar gelmediğini doğrula.
- [x] Tekrarlanabilir farklı güvenlik konfigürasyonu vakaları ekle.

### M4 — Geri bildirim döngüsü (yerel kuralla tamamlandı)

#### M4.1 — Yerel önerilerden sınırlı yama üretimi (tamamlandı)

Öneri ile Kubernetes manifestini ayırdık. [Üretici](internal/proposal/proposal.go) güvenilir başlangıç dosyasını okuyup tek bir Deployment oluşturur. Standart girdiden en fazla 1.024 baytlık tek JSON nesnesi kabul eder. `readOnlyRootFilesystem` daima doğru olmalı. `writableTmp` yanlışsa A, doğruysa B üretilir. B için yolu, bellek türünü ve 16 MiB sınırını KubeVerdict belirler. Ek alan, hatalı tip, tekrarlanan anahtar ve birden fazla belge reddedilir. Hatalı öneri ekrana yansıtılmaz.

| Öneri | Üretilen ayar | Kyverno | Canlı sonuç |
|---|---|---|---|
| [A](deploy/proposals/candidate-a.json) | Salt okunur kök dosya sistemi | Geçti | `/tmp` yazma hatasıyla açılışta kapandı, FAIL |
| [B](deploy/proposals/candidate-b.json) | Ek olarak yazılabilir `/tmp` | Geçti | Üç HTTP kontrolü geçti, PASS |

`make test-proposals` iki adayın beklenen manifestlerle eşleştiğini, 18 geçersiz önerinin ve sekiz uygun olmayan başlangıç girdisinin reddedildiğini doğruladı. Bunlara komut, ek yetki ve doğrudan `PASS` kararı içeren öneriler dahil. Go fuzz testinde 614.747 çalıştırmada A ve B dışında çıktı gözlenmedi. `make test`, `make test-kyverno`, entegrasyon testleriyle yarış denetimi, `go vet`, derleme, modül, biçim, Bash sözdizimi ve `make verify-api` geçti.

**Canlı karşılaştırma** `make test-e2e` içinde elle hazırlanan örneklerle (`kv-92ef36e413d8`) üretilen örneklerin (`kv-9a876edbd806`) manifest ve imaj özetleri, ölçümleri ve kararları eşleşti. Deney kimliği ve zamanları karşılaştırmaya dahil edilmedi. Sağlıksız başlangıçta adaylar atlandı. İzin dışı dizin ve grup değişiklikleri kurulumdan önce durduruldu. Beş geçici ortamın temizliği doğrulandı. Operatör akışı değişmediği için bu adımda `make test-handoff` yeniden çalıştırılmadı.

**M4.1 sınırları** `make propose` yalnızca aday üretir. Bu adımda iki öneri de önceden hazırlandı.

#### M4.2 — Doğrulanmış hatadan tek düzeltme üretme (tamamlandı)

`make test-feedback` başlangıç uygulamasını ve [ilk öneriden](deploy/proposals/candidate-a.json) üretilen A'yı çalıştırıyor. [Çalıştırıcı](cmd/runner/feedback.go) ölçümler gelirken karar motorunu kullanıyor. Sağlıklı başlangıç, eşleşen imaj, doğrulanmış politika ve A'nın salt okunur `/tmp` hatasıyla açılışta çıkması birlikte doğrulanırsa [yerel kurala](internal/proposal/revise.go) yalnızca `READ_ONLY_TMP` kategorisini veriyor. Ham log, hata metni ve kaynak kimlikleri kurala aktarılmıyor.

Çalıştırıcı en fazla bir öneri gönderip kanalı kapatıyor. Deney betiği A'yı kaldırdıktan sonra yanıtı en fazla 15 saniye bekliyor. B'nin hazır dosyası okunmuyor. Düzeltme aynı iki alanlı şemadan geçiyor. Kök dosya sistemi salt okunur kalıyor ve yalnız `/tmp` için 16 MiB bellek alanı ekleniyor. Manifest karşılaştırması, Kyverno, canlı Pod ve HTTP kontrolleri yeniden çalışıyor. Son rapor temizlikten sonra yazılıyor. `feedback.trigger` ve `feedback.revisions` alanları düzeltmenin gerekçesini ve gönderilen öneri sayısını gösteriyor.

**Kanıt** `kv-a8e9fadc2571` ve `kv-0ed49290b27d` deneylerinin raporları kimlik ve zamanlar dışında eşleşti. Her ikisinde de A çıkış kodu 1 ile FAIL aldı. Tek düzeltmeden sonra B, Kyverno ve üç HTTP kontrolünü geçerek PASS aldı. Yerel testlerde A başarılı olduğunda, hata belirsizken veya politika kanıtı eksikken düzeltme istenmedi. B'nin de başarısız olduğu örnekte üçüncü deneme yapılmadı. Sonucu doğrulanmamış veya istenmeden gelen B için PASS üretilmedi.

**Kontroller** İki `make test-feedback` deneyinin yanında `make test-e2e` ve `make test-handoff` geçti. Sabit ve üretilmiş yamaların karşılaştırması, sağlıksız başlangıç, izin dışı değişiklikler, yeniden başlatma ve iptal denetlendi. 11 geçici Kind ortamının temizliği doğrulandı. `make test`, `make test-kyverno`, `make test-proposals`, entegrasyon testleriyle yarış denetimi, `go vet`, derleme, modül, biçim, Bash sözdizimi ve `make verify-api` geçti.

**Sınırlar** Bu özellik terminalde açıkça seçilen bir deney. Operatör ve `make validate` sabit dosyaları kullanıyor. Düzeltme yalnızca tanımlı hata kategorisine göre yerel bir kuralla seçiliyor. Başka bir hata için otomatik yama veya dış servis çağrısı yok.

#### M4.3 — Uygun olmayan düzeltmeleri gönderimden önce reddetme (tamamlandı)

M4.2'de deney betiği bir satır okuyup öneriyi manifest üretirken doğruluyordu. Artık [çalıştırıcı](cmd/runner/feedback.go) betiğe göndermeden önce yanıtın tamamını [aynı şemayla](internal/proposal/proposal.go) denetliyor. Geçerli bir ilk satırdan sonra ikinci bir belge veya serbest metin gelirse yanıtın tamamını reddediyor. Geçerli JSON birden fazla satıra yayılabilir. Çalıştırıcı doğrulanan iki alanı tek satır olarak yeniden kodluyor.

Kural yalnızca `READ_ONLY_TMP` hatasına karşılık yazılabilir `/tmp` eklenmesini kabul ediyor. A'nın aynısını tekrar önermek de reddediliyor. Ret halinde kanal kapanıyor ve gönderilen düzeltme sayısı sıfır kalıyor. Raporda `feedback.rejected` doğru, A'nın kararı FAIL, kurulmamış B'nin kararı INCONCLUSIVE oluyor. Yanıt metni rapora girmiyor.

**Kontroller** `make test-feedback-guards` üç ayrı Kind ortamında kökü yazılabilir yapan (`kv-980cd58271a8`), ek yetki isteyen (`kv-c9e2fff83ae1`) ve kendi sonucunu PASS ilan eden (`kv-397d456e0ff9`) önerileri engelledi. Üçünde de sadece başlangıç uygulaması ve A kuruldu. `make test-feedback` ile geçerli düzeltme (`kv-ba99a68fbd1f`) üç HTTP kontrolünü geçti. Dört ortamın temizliği doğrulandı.

`make test`, `make test-proposals`, `make test-kyverno`, entegrasyon testleriyle yarış denetimi, `go vet`, derleme, modül, biçim ve `make verify-api` geçti. Yanıt doğrulaması 318.203 fuzz çalıştırmasında tek geçerli düzeltme dışında içerik iletmedi. Sabit aday ve operatör senaryoları için `make test-e2e` ve `make test-handoff` bu adımda yeniden çalıştırılmadı.

**Sınırlar** [Deney](cmd/runner/rejection_kind_test.go) gerçek Kind ortamında A'nın hatasını ölçüp yalnızca öneriyi yerel bir örnekle değiştiriyor. Üretim ortamı, başka iş yükleri ve gerçek bir modelin davranışı bu testin dışında.

#### M4.4 — Tek deneme ile bir düzeltmeyi karşılaştırma (tamamlandı)

`make test-comparison` [iki deney](cmd/runner/comparison.go) çalıştırdı. İlk ortam temizlendikten sonra ikinci ortam kuruldu. Başlangıç uygulaması iki ortamda da sağlıklıydı. A, Kyverno'dan geçti ama salt okunur `/tmp` nedeniyle HTTP sunucusunu açamadan 1 koduyla çıktı.

| Kind ortamı | İzin verilen işlem | Ölçülen sonuç |
|---|---|---|
| `kv-099cd44e7c09` | Yalnızca A | A FAIL. B üretilmedi ve raporda yer almadı. |
| `kv-df5aefc50835` | A ve doğrulanmış hataya bir düzeltme | A FAIL. B salt okunur kökü korudu, yazılabilir `/tmp` ekledi ve üç HTTP kontrolünü de geçerek PASS aldı. |

[Karşılaştırma raporu](internal/evidence/comparison.go) iki deneyin başlangıç ve A kayıtlarını, imajlarını ve ölçüm koşullarını eşleştiriyor. Kararları ölçümlerden yeniden denetliyor. Eksik kanıt veya doğrulanmamış temizlik halinde ortak rapor yayımlanmıyor. B gerçekten başarısız olursa sonuç rapora giriyor ve komut hata veriyor. Başlangıç uygulaması yama sayısına dahil edilmiyor.

**Kontroller** İki deneyin temizliği Docker üzerinden doğrulandı. `reports/comparison-kv-099cd44e7c09/comparison.json` içindeki kimlikler, özetler ve kararlar iki ayrı kanıt dosyasıyla eşleşti. `make test`, `make test-proposals`, `make test-kyverno`, entegrasyon testleriyle yarış denetimi, `go vet`, derleme, modül ve biçim kontrolleri ile `make verify-api` geçti. Birim testleri eşleşmeyen raporları, ikinci yamanın da başarısız olmasını ve ilk ortamın temizliğinin doğrulanamamasını kapsıyor.

`make test-handoff` geçti. Kontrolcü yeniden başlatıldığında aynı deney A FAIL ve B PASS ile tamamlandı. Çalıştırıcının durdurulması ve isteğin iptali ayrı ayrı INCONCLUSIVE ile sonuçlandı. Dört geçici ortamın temizliği doğrulandı. `make test-e2e` ve `make test-feedback-guards` bu adımda yeniden çalıştırılmadı.

**Sınırlar** Karşılaştırma yalnızca terminalde çalışıyor. Operatör sabit adayları kullanıyor. Tek uygulama ve bir çift deneyden genel başarı oranı, yapay zekâ performansı, dayanıklılık veya maliyet sonucu çıkarılmadı.

**Kabul kontrolleri**

- [x] Yerel önerilerden sınırlı, sağlayıcıdan bağımsız aday üretimi.
- [x] Yerel kuralda yalnız doğrulanmış hata kategorisini kullan. Şemayı, izinli alanları, politikayı ve tek düzeltme sınırını denetle.
- [x] Güvenlik ayarını gevşeten, ek yetki veya kendi kararını içeren önerileri geri bildirim akışında reddet.
- [x] Tek turlu ve geri bildirimli yaklaşımları aynı koşullarda karşılaştır. Yalnızca gerçekleşen ölçümleri raporla.

### M5 — Dayanıklılık ve kaynak etkisi

#### M5.1 — Web sunucusuna kontrollü yük (tamamlandı)

İlk ölçümden önce belirlenen deney koşulları

- Aynı geçici Kind ortamında, aynı imaj ve kaynak sınırlarıyla önce başlangıç uygulaması, ardından sabit A ve B. A açılmadığından yük almıyor. Başlangıç ve B'de normal sağlık kontrollerinden sonra tek istemci yalnızca kendi Pod'unda `127.0.0.1:8080/smoke` adresine sırayla istek gönderiyor. Ağ kuralları değişmiyor.
- Sürüm başına 10 başarılı ısınma isteği ve 3 × 100 ölçüm. Her yanıt HTTP 200 ve tam olarak `ok\n` olmalı. İstek başına 2 saniye, sürüm başına 30 saniye sınırı var. Yönlendirme takip edilmiyor.
- Her tam turda süreleri küçükten büyüğe sırala ve 95. süreyi al. Üç p95'in ortancasını karşılaştır. B için üst sınır `başlangıç + max(başlangıç × 0,25, 2 ms)`. Küçük sürelerdeki oynama için seçilen bu pay yalnızca demo varsayımı.
- Eksik ölçüm, başarısız ısınma, sağlıksız başlangıç, bağlantı hatası, Pod değişimi veya doğrulanmamış temizlik sonucu belirsiz bırakır. Tam ölçümde B'nin tek bir hatalı yanıtı veya sınırı aşması yük kontrolünü başarısız yapar. İşlevsellik ve yük sonuçlarını ayrı göster.

**Ön deneye göre yöntem değişikliği** Beklemeden gönderilen 300'er istekte iki denemenin başlangıç değerleri 1,340 ms ve 25,732 ms oldu. İstek sayısı eşit olsa bile gönderme hızı yanıtlara göre değişti. Sonraki ölçümlerde istek başlangıçları arasında en az 20 ms (en fazla 50 istek/s) olacak. Gecikmiş istekleri telafi etmek için toplu istek gönderilmeyecek. Tekrar sayısı ve karar eşiği aynı kalacak.

**Ölçüm** `make image` ardından `make test-load` ile tekrarlanabilir. [İki ayrı Kind ortamındaki ölçümlerde](docs/experiments/readonly-root-filesystem.md#paced-runs-on-2026-12-26) ısınma hariç 1.200 yanıtın tamamı doğruydu. B bir deneyde daha hızlı, diğerinde daha yavaştı. İkisinde de belirlenen sınırın altında kaldı. En kısa istek aralığı 20,006 ms oldu.

| Ortam | Başlangıç ortanca p95 | B ortanca p95 | B sınırı | Yük |
|---|---|---|---|---|
| `kv-b8b97b2efe0e` | 1,105 ms | 0,927 ms | 3,105 ms | PASS |
| `kv-6fe90cdacdcb` | 0,989 ms | 1,035 ms | 2,989 ms | PASS |

**Kontroller** `make test-image` üç Docker senaryosunu doğruladı. İki ön deneyi `make test-load` ile, hız sınırı eklenen iki deneyi aynı hedefin çağırdığı `.tools/bin/runner -test-load` ile çalıştırdık. JSON özetlerindeki ortanca değerler ve eşikler ayrıca hesaplanıp Markdown ile karşılaştırıldı. `make test-feedback` aynı yeni imajla A FAIL ve B PASS verdi (`kv-e8cac9438de5`). Beş geçici ortamın temizliği Docker üzerinden doğrulandı.

`make test`, `make test-proposals`, `make test-kyverno`, entegrasyon testleriyle yarış denetimi, `go vet`, derleme, modül, biçim ve `make verify-api` kontrolleri geçti. Birim testleri süre sınırını, geçersiz yanıtı, eksik ölçümü, gecikme eşiğini ve temizlik hatasını kapsıyor. `make test-e2e`, `make test-handoff`, `make test-feedback-guards` ve `make test-comparison` bu adımda yeniden çalıştırılmadı.

**Sınırlar** [İstemci](internal/load/load.go) ile sunucu aynı konteynerin CPU ve bellek sınırlarını paylaşıyor. Tek istemci kullanılıyor ve başlangıç uygulaması her zaman önce çalışıyor. Sonuçlar gerçek trafik kapasitesini göstermiyor. [Yük kararı](internal/evidence/load.go) terminal deneyine ait. Operatör bu raporu istek sonucu olarak kabul etmiyor. Dayanıklılık ve maliyet hâlâ `NOT_RUN`.

#### M5.2 — Pod kaybından sonra toparlanma (tamamlandı)

Deney öncesi seçimler

- Tek kullanımlık Kind ortamında yalnızca sağlıklı başlangıç uygulamasının ve B'nin birer Pod'unu normal silme isteğiyle kaldır. A açılmadığı için kapsam dışında. Her denemede tek silme isteği var.
- Deneyin oluşturduğu Deployment UID'sini, ReplicaSet sahipliğini ve hedef Pod'u doğrula. Silme isteği aynı Pod UID'si ve kaynak sürümüyle sınırlı olsun. Sahiplik şüpheliyse dur.
- Silme isteğinden başlayarak başka UID'li, aynı ReplicaSet ve imajla çalışan, hazır bir Pod'un üç HTTP kontrolünü tamamlamasına kadar geçen süreyi ölç. Gözlem penceresi 60 saniye. Bu ölçüm istemcinin yaşadığı kesinti süresini göstermez.
- Başlangıç sürümü 30 saniyede dönemezse karşılaştırma belirsiz. B için sınır başlangıç süresi artı 5 saniye ve en fazla 30 saniye. Geç gelen doğrulanmış yanıt FAIL. Eksik ölçüm, kimlik değişikliği veya doğrulanmamış temizlik INCONCLUSIVE. Eşikler bu yerel demo için seçildi.

**Ölçüm** `make test-recovery` komutu iki ayrı geçici Kind ortamında çalıştırıldı. [Deney betiği](test/sandbox/recovery.sh) eski Pod'un kaybolduğunu, başka UID'li Pod'un hazır olduğunu ve yeniden başlamadığını doğruladı. `/healthz`, `/readyz` ve `/smoke` kontrolleri doğru HTTP yanıtı verdi. [Ortak raporda](internal/evidence/recovery.go) toparlanma sonucu işlevsellikten ayrı tutuluyor.

| Ortam | Başlangıç | B | B sınırı | Toparlanma |
|---|---|---|---|---|
| `kv-bed127745148` | 2,82 sn | 2,85 sn | 7,82 sn | PASS |
| `kv-b704dcff1477` | 2,72 sn | 2,16 sn | 7,72 sn | PASS |

**Kontroller** Yerel sahte HTTP sunucusunda projenin kubectl sürümünün UID ve kaynak sürümünü tek DELETE isteğinde gönderdiği doğrulandı. 13 [sahiplik ve değişim testi](cmd/runner/recovery_integration_test.go) ile [karar testleri](cmd/runner/recovery_test.go) geçti. Eksik ölçüm, aynı Pod'un tekrar sayılması, sürüm çakışması, yanlış imaj, eksik HTTP yanıtı ve doğrulanmamış temizlik olumlu sonuç vermedi. İki raporun JSON ve Markdown süreleri eşleşti.

`make test`, `make test-proposals`, `make test-kyverno`, entegrasyon testleriyle yarış denetimi, `go vet`, derleme, modül, biçim, Bash sözdizimi ve `make verify-api` geçti. `make test-handoff`, `make test-e2e` ve M4'e özgü canlı deneyler bu adımda yeniden çalıştırılmadı.

`make test-load` ayrıca çalıştırıldı. `kv-62de7318ff35` ortamında 600 ölçüm doğru yanıt verdi. Yük sonucu PASS ve dayanıklılık NOT_RUN kaldı. Her üç deney için geçici çalışma dizini, Kind node'u, test konteyneri ve ağın kaldırıldığı ayrıca doğrulandı.

**Sınırlar** Ölçüm normal Pod silinmesini, kontrol API'sini ve yoklama süresini kapsıyor. Zaman çözünürlüğü 10 ms. İki deney genel bir hız üstünlüğü göstermiyor. Dışarıdan sürekli trafik, node kaybı veya ağ kesintisi denenmedi. Operatör bu silme işlemini başlatmıyor. Maliyet ölçülmedi.

#### M5.3 — Sunucunun CPU ve bellek tüketimi (tamamlandı)

İlk deneyden önce belirlenen koşullar

- M5.1 yükünü kullan. Her sürümde 10 ısınma, en az 20 ms arayla üç tur 100'er istek. İki ayrı geçici Kind ortamında tekrarla. A açılmadığı için ölçülmez.
- Sunucu kendi kullanıcı ve sistem CPU süresini ve RSS belleğini ısınmanın sonunda ve her tur sonunda bildirir. İstemci ayrı bir süreçtir. Sunucunun sağlık kontrolleri ile ölçüm yükü hesaba dahildir.
- Isınma sonrası CPU farkını 300'e böl. B'nin istek başına ortalama CPU süresi başlangıç değerini en fazla %25 veya 100 µs (hangisi daha büyükse) aşabilir. Üç tur sonundaki en yüksek RSS örneği için pay %20 veya 2 MiB (hangisi daha büyükse). Küçük ölçümlerdeki oynama için seçilen bu toleranslar yerel demo varsayımıdır.
- Eksik ya da tutarsız veride, doğrulanmamış temizlikte veya sağlıksız deneyde kaynak sonucu INCONCLUSIVE. Bu ölçüm Pod'un tamamını, gerçek bellek zirvesini veya faturayı göstermez.

**Yöntem** `make test-resources` komutu için [sunucu](internal/load/resources.go) yalnızca kendi Pod'u içinden açıkça istenen başarılı `/smoke` yanıtlarına iki sayaç ekliyor. Yeni ağ izni veya ek HTTP isteği gerekmiyor. [Karşılaştırma](internal/evidence/resources.go) yalnızca yük testi geçtiğinde yapılıyor. Üç turun ayrı değerleri ve eşikler JSON ile Markdown raporlarına yazılıyor. Test istemcisi sunucunun işlem sayaçlarına dahil edilmiyor, ancak aynı konteynerin limitlerini paylaşıyor.

**Deneyler** İlk derlemede Docker Hub'a ulaşılamadı. Projenin yerel Go 1.27.5 derleyicisiyle üretilen statik uygulama aynı Dockerfile'ın son aşaması kullanılarak paketlendi. İki geçici Kind ortamında bu imaj kullanıldı. Standart `make test-image` tekrarlandığında bağlantı düzeldi ve üç Docker senaryosu geçti.

**Ölçümler** [İki planlı deney ve standart imajla ek doğrulama](docs/experiments/readonly-root-filesystem.md#observations-on-2026-12-29) toplam 1.800 doğru yanıt verdi. Her satırda aynı imajla yamasız sürümden B'ye geçiş gösteriliyor. Üç ortamın da temizlendiği Docker üzerinden doğrulandı.

| Kind ortamı | CPU (µs/istek) | En yüksek RSS örneği (KiB) | Kaynak |
|---|---|---|---|
| `kv-319df119f3d4` | 362,83 → 304,91 | 8116 → 8184 | PASS |
| `kv-590646dd06e3` | 405,85 → 304,91 | 8380 → 8296 | PASS |
| `kv-06666cc7a67c` (standart derleme) | 379,54 → 311,33 | 8188 → 8164 | PASS |

**Kontroller** `make test`, `make test-proposals`, `make test-kyverno`, `go test -count=1 -race -tags=integration ./...`, `go vet -tags=integration,kind ./...`, derleme, modül, biçim, betik ve `make verify-api` kontrolleri geçti. Eksik veya hatalı sayaçlar, düşen CPU değeri, sınır aşımı, başarısız yük ve eksik temizlik test edildi. `make test-handoff`, `make test-e2e`, M4 deneyleri, ayrı `make test-load` ve `make test-recovery` bu adımda yeniden çalıştırılmadı.

**Sınırlar** Sunucunun tur sonu RSS örnekleri ara zirveleri kaçırabilir. `emptyDir` dahil Pod'un toplam belleği veya bulut faturası ölçülmedi. `cost` ve `resilience` bu deneyde `NOT_RUN`. Başlangıç sürümü hep önce çalıştığı için sonuçlar genel performans üstünlüğü iddiası taşımaz. Operatör henüz bu deneyi başlatmıyor.

#### M5.4 — B için tek karar (tamamlandı)

**Yöntem** [Terminal aracı](cmd/runner/full.go) önce yük ve kaynakları ölçer. İlk deney ve temizlik doğrulanırsa ikinci geçici Kind ortamında Pod toparlanmasını dener. Her ortamda sağlıklı başlangıç sürümü, salt okunur `/tmp` yüzünden açılmayan A ve yazılabilir `/tmp` eklenen B yeniden sınanır. A'nın beklenen hatası deneyin kontrolüdür.

[Karar mantığı](internal/evidence/full.go) aynı komutun ürettiği raporların diskteki kopyalarını, test koşullarını, imaj ve üç manifestin özetlerini karşılaştırır. Beş kontrol geçerse PASS, doğrulanmış uygulama hatası veya eşik aşımında FAIL, eksik veya tutarsız kanıtta INCONCLUSIVE verir. Yalnızca ortak PASS komutu başarıyla bitirir. `reports/full-<ilk-deney-kimliği>/` altında `report.md` ve `verdict.json` bulunur.

**Gerçek deney** [29 Aralık ölçümlerinde](docs/experiments/readonly-root-filesystem.md#combined-verdict-for-b) `kv-28d428777e5d` ortamında 600 doğru yanıt alındı. B için ortanca p95 1,002 ms, CPU 367,41 µs/istek, en yüksek RSS örneği 8124 KiB oldu. `kv-a260d7466a5a` ortamında B'nin yeni Pod'u 3,05 saniyede HTTP kontrollerini geçti (sınır 6,70 saniye). İki ortamın temizliği Docker üzerinden doğrulandı. B beş kontrolden de geçti.

**Kontroller** `make test-full`, `make test`, `make test-proposals`, `make test-kyverno`, `go test -count=1 -race -tags=integration ./...`, `go vet -tags=integration,kind ./...`, derleme, modül, biçim, betik ve `make verify-api` kontrolleri geçti. [15 senaryo](cmd/runner/full_test.go) arasında değişmiş rapor, farklı imaj veya manifest, ölçüm eksikliği, başarısız temizlik ve sınır aşımı var. Son kodla gerçek raporların aynı kararı verdiği ve çakışan komut seçeneklerinin reddedildiği ayrıca doğrulandı.

**Sınırlar** Mevcut standart demo imajı kullanıldı. Bu adımda `make test-image`, `make test-handoff`, `make test-e2e`, M4 Kind deneyleri ve ayrı M5 komutları tekrar çalıştırılmadı. Ortak karar terminalde sabit B için geçerli. Operatör hâlâ politika ve işlevselliği değerlendiriyor. Bulut maliyeti, üretim trafiği ve otomatik dağıtım kapsam dışı.

**M5 kabul kontrolleri**

- [x] Tek istemciyle kontrollü HTTP yükü altında başlangıç uygulamasıyla B'yi karşılaştır.
- [x] Yalnızca geçici ortama ait demo Pod'u silindiğinde toparlanma süresini ölç.
- [x] Aynı yükte sunucunun istek başına CPU süresini ve örneklenen belleğini önceden belirlenen eşiklerle karşılaştır.
- [x] Güvenlik, işlevsellik, yük, toparlanma ve kaynak kontrolleri birlikte geçerse B için ortak PASS üret.

### M6 — Teslim ve açık kaynak portföy (yerel MVP tamamlandı)

#### M6.1 — Yerel Helm kurulumu ve yetkiler (tamamlandı)

**Kapsam** [Helm paketi](charts/kube-verdict) mevcut controller Deployment'ını ve sekiz kimlik ve yetki kaynağını tek sürümde yönetir. [Başlatıcı](test/operator/handoff.sh) önce geçici Kind ortamının kimliğini doğrular, CRD'yi kaydeder ve `kv-requests` namespace'ini oluşturur. Helm'e geçici kubeconfig ve context açıkça verilir. Kurulum değerleri, yerel imaj etiketini belirleyen ortam adı ile namespace UID'sidir. Helm için sistemdeki v3.19.4 kullanıldı. `make tools` Helm kurmaz.

**Yetkiler** Taşınan RBAC dosyası öncekiyle aynı. Controller isteği izleyip finalizer ve durum yazabiliyor. Makinedeki çalıştırıcı istekleri okuyup durum yazabiliyor. İki hesap yalnızca `kv-requests` namespace'inin kimliğini sorgulayabiliyor. Docker soketi ve çalıştırıcı kimlik bilgileri pakete girmiyor. Rapordaki sonuçlar operatörün mevcut politika ve işlevsellik kontrollerine ait. M5'in beşli kararı terminalde kaldı.

**Çevrimdışı kontroller** `make verify-chart` ile Helm lint ve şablon üretimi geçti. Hatalı namespace, eksik veya geçersiz UID, hatalı ortam adı ve ek imaj parametresi reddedildi. `helm package` çıktısı aynı değerlerle kaynak dizinle aynı nesneleri üretti. `make test`, `go test -count=1 -race -tags=integration ./...`, `go vet -tags=integration,kind ./...`, derleme, modül, API, biçim ve Bash sözdizimi kontrolleri geçti.

**Canlı kontrol** `make test-handoff` geçici yönetim ortamı `kv-e8e9185c-698` içinde geçti. Her iki hesapta da Secret okuma ve listeleme, Pod ve Deployment oluşturma, istek oluşturma ve silme, başka namespace'te istek listeleme reddedildi.

| Deney | Müdahale | Gözlem |
|---|---|---|
| `kv-26f3571635db` | Controller Pod'u değişti | Tek deney tamamlandı. A FAIL, B PASS |
| `kv-b767cf82b480` | Yerel çalıştırıcı durdurulup tekrar başlatıldı | Aynı kimlikle INCONCLUSIVE iletildi. İkinci deney başlamadı |
| `kv-892480ed2e03` | Controller kapalıyken aktif istek silindi | Deney iptal edildi. Temizlikten sonra controller geri geldi ve finalizer kaldırıldı |

Başlatıcı çalıştırıcıyı durdurdu ve bekleyen istek kalmadığını doğruladı. Helm kaldırıldığında dokuz kaynak silindi, CRD ve aynı UID'li namespace korundu. Ardından geçici yönetim ortamı da silindi. Dört ortamın Docker kaynakları, geçici dizinleri ve controller imaj etiketi ayrıca kontrol edildi.

**Sınırlar** Deneme tek kullanımlık yerel yönetim ortamında tek Helm kurulumu içindir. Kalıcı kurulum, sürüm yükseltme ve gerçek sistemlere teslim denenmedi. Ayrı `make test-api`, `make test-e2e` ve `make test-full` bu adımda tekrarlanmadı.

#### M6.2 — Yerel GitOps inceleme taslağı (tamamlandı)

**Yöntem** [`make review`](README.md#prepare-a-local-review-for-b) temiz Git çalışma alanında HEAD kimliğini ve başlangıç sürümünden B'ye geçiş farkını alır. [Deney betiği](test/sandbox/patches.sh) iki Kind deneyinde de üç manifesti bu commit'in Git nesnelerinden okur. Kyverno ve canlı Pod doğrulaması korunur. Deney sonunda commit ve çalışma alanı yeniden kontrol edilir. Eski bir PASS raporundan taslak üretilmez.

**Çıktı** Yalnızca beş kontrol birlikte geçerse [inceleme metni](internal/evidence/review.go) ortak `report.md` dosyasına eklenir. YAML farkı, A'nın açılmama nedeni, B'nin ölçümleri ve sınırları, imaj ve manifest özetleri ile iki deneyin bağlantıları bulunur. `verdict.json` kaynak commit'ini ve iki deneyin kanıt özetini içerir.

**Geçerlilik** Terminalin verdiği `make check-review RUN=kv-...` komutu mevcut HEAD'i, kaynak farkını, her iki deneyin JSON ve Markdown dosyalarını ve ortak raporu yeniden kontrol eder. Yeni commit veya değişmiş kanıtla doğrulama geçmez. Raporlar Git dışında tutulur. Canlı kabul kontrolü aynı commit'te `make review` ile üretilen taslağın `make check-review` ile doğrulanması ve iki geçici ortamın temizlenmesidir. Tam raporlar yerel makinede kalır. [M6.2 ölçümleri](docs/experiments/readonly-root-filesystem.md#review-example-on-2026-12-31) ilgili commit'e bağlı geçmiş bir örnektir.

**Kontroller** [Geçici Git depolarındaki testlerde](cmd/runner/review_test.go) geçerli taslak, eksik veya yavaş toparlanma, deney sırasında değişen kaynak, sonradan değişen dosyalar, Markdown'a yansımayan ölçüm değişikliği ve aynı dosyalarla yeni commit sınandı. `make test`, `make test-proposals`, `make test-kyverno`, `make verify-chart`, `make verify-api`, entegrasyon ve yarış testleri, vet, derleme, modül, biçim ve Bash kontrolleri geçti.

**Sınırlar** Commit yalnızca manifest kaynağını tanımlar. Çalışan imajın özeti ayrıca kaydedilir. İmajın derleme kaynağı, uzak dal ve yerel dosyaları birlikte değiştirebilen kişilere karşı bütünlük doğrulanmaz. GitHub'a PR açılmaz, üretim ortamına dağıtım yapılmaz. Bu adımda operatörün `make test-handoff` ve ayrı `make test-e2e` deneyleri tekrarlanmadı.

#### M6.3 — Belgeler, lisans ve son doğrulama (tamamlandı)

[README](README.md) kurulumdan ilk deneye kadar gereken komutları ve beklenen sonuçları gösterir. [Mimari rehberi](docs/architecture.md) istek akışını, görev dağılımını, kesintileri ve yetki sınırlarını açıklar. [Deney rehberi](docs/experiments.md) tekrar adımlarını ve eşikleri, [ölçüm kaydı](docs/experiments/readonly-root-filesystem.md) sonuçları ve kısıtları içerir. M0'da kararlaştırılan [Apache-2.0](LICENSE) metni eklendi.

**Uçtan uca test** `make test-e2e` beş geçici Kind ortamında geçti. Sabit ve üretilen manifestler aynı gözlemleri verdi. İlk yama FAIL, ikinci yama PASS aldı. Sağlıksız başlangıçta sonuçlar INCONCLUSIVE kaldı. İzin dışı dizin ve tüm manifestlerdeki grup değişikliği kurulumdan önce engellendi.

**Operatör testi** İlk `make test-handoff` çalıştırmasında yeniden başlatma sonrasında Pod kimliği alınamadı. Bu sırada kesilen deney temizlendi ve INCONCLUSIVE kaydedildi. İlk Pod listesinin içeriği saklanmadığı için geçiş anındaki kesin neden bilinmiyor. [Test betiği](test/operator/handoff.sh) artık önceki UID kaybolana ve tek yeni Pod hazır olana kadar süre sınırıyla bekliyor. [Yerel test](test/operator/controller_test.sh) geçişi, belirsiz kimliği, yanlış hesabı, ana makine bağlantısını ve API hatasını kapsıyor.

**Tekrar sonucu** `make test-handoff` ile `kv-bc046abc-0e0` yönetim ortamında hesap izinleri, controller Pod'unun değişmesi, çalıştırıcının yeniden başlaması, istek iptali ve Helm'in kaldırılması geçti. `kv-bcea27d8cd97` aynı kimlikle tamamlandı. A FAIL, B PASS aldı. Kesilen iki deneyde olumlu sonuç yayımlanmadı. Geçici ortamlar temizlendi.

**Diğer kontroller** `make tools`, `make doctor`, `make test`, `make test-verdict`, `make test-proposals`, `make test-kyverno`, `make verify-chart`, `make verify-api`, `go test -count=1 -race -tags=integration ./...`, `go vet -tags=integration,kind ./...`, derleme, modül, biçim ve Bash kontrolleri geçti. Bu aşamada araç ve imaj önbellekleri kullanıldı. Sıfırdan indirme, ayrı `make test-image`, `make test-api` ve M4'ün özel Kind deneyleri tekrar çalıştırılmadı.

**M6 kabul kontrolleri**

- [x] Yerel Helm kurulumu, sınırlı RBAC ve kaldırma.
- [x] Yerel GitOps taslağına manifest farkı, ölçümler ve sınırlamaları ekle. Kaynak veya kanıt değiştiğinde taslağı reddet.
- [x] README, kurulum, mimari, tekrar edilebilir demo, gerçek benchmark yöntemi, testler ve lisans.
- [x] Portföy özetini ve GitHub belgelerini uygulanmış özellikler ve kayıtlı gözlemlerle sınırla. Özgünlük veya genel performans üstünlüğü iddiası yok.

## 5. MVP dışında kalan kararlar

- GitHub'a PR gönderimi isteğe bağlıdır ve ayrı yetki onayı gerektirir. Yerel inceleme taslağıyla teslim tamamlandı. Dağıtım yapılmaz.

- AI sağlayıcısı henüz seçilmedi. M4.2 yerel deneyinde ilk yamadan sonra en fazla bir düzeltme var. M5.1 gecikme, M5.2 toparlanma ve M5.3 kaynak eşikleri yalnızca yerel demoya ait.

## 6. İlerleme ve karar kaydı

| Tarih | Durum | Karar / kanıt |
|---|---|---|
| 2026-12-21 | M0 taslak | Ad KubeVerdict; repo adı kube-verdict. İlk hedef izole runtime doğrulaması, AI daha sonra. AGENTS.md ve PLANS.md oluşturuldu. Kod/benchmark yok. |
| 2026-12-21 | M0 onaylandı | Mert teknik seçimleri, proje özelinde araç yönetimini ve her tamamlanan aşamada GitHub'a commit gönderilmesini onayladı. |
| 2026-12-22 | M0.1 tamamlandı | Projeye özel araçlar kuruldu. Sürüm, bütünlük, tekrarlı kurulum ve hata kontrolleri geçti. M1 başlamadı. |
| 2026-12-22 | M1.1 tamamlandı | Go modülü ve yerel HTTP servisi eklendi. Üç HTTP testi ve port çakışması kontrolü geçti. Rutin teknik kararları Codex alacak. |
| 2026-12-22 | M1.2 tamamlandı | Başlangıçta yazma zorunlu. Dizin kaybı, toparlanma ve eşzamanlı HTTP kontrolleri doğrulandı. |
| 2026-12-22 | M1.3 tamamlandı | Dört otomatik test eklendi. Temizlikte değiştirilen dosyanın silinmesi hatası düzeltildi. |
| 2026-12-22 | M1.4 tamamlandı | Yerel Docker'da salt okunur kök ile başlangıç hatası tekrarlandı. Yazılabilir tmpfs ile üç HTTP kontrolü geçti. Deney container'ları temizlendi. |
| 2026-12-22 | M1.5 tamamlandı | İki geçici Kind cluster'ında seçili giriş ve çıkış trafiği engellendi. Kontrol hedefi çalışmaya devam etti. Deney kaynakları temizlendi. |
| 2026-12-22 | M1.6 tamamlandı | A iki kez salt okunur dosya sistemi hatasıyla kapandı. B iki kez hazır oldu ve smoke testi geçti. |
| 2026-12-22 | M1.7 tamamlandı | Bağımsız karar motoru 23 senaryoda ve 125 kontrol birleşiminde sınandı. M1.6 örnekleri A için FAIL, B için PASS verdi. |
| 2026-12-22 | M1.8 tamamlandı | Go çalıştırıcısı iki geçici Kind ortamında gözlemleri toplayıp otomatik karar üretti. Her iki ortamın temizliği doğrulandı. |
| 2026-12-23 | M1.9 tamamlandı | İki yerel Kind deneyinde kararlar ve temizlik durumu JSON ve Markdown dosyalarına kaydedildi. İki denemede de A için FAIL, B için PASS ve temizlik için VERIFIED görüldü. |
| 2026-12-23 | M1.10 ve M1 tamamlandı | `make test-e2e` iki karşılaştırmayı, sağlıksız başlangıç senaryosunu ve üç ortamın temizliğini doğruladı. |
| 2026-12-23 | M2.1 tamamlandı | İki ayrı Kind ortamında aynı istek üç kez iletildi. Tek deney çalıştı ve sonuç yönetim ortamından doğrulandı. İki ortam da kaldırıldı. |
| 2026-12-24 | M2.2 tamamlandı | ConfigMap yerine ValidationRun kullanıldı. Şema kontrolleri ve iki cluster ile gerçek deney geçti. |
| 2026-12-24 | M2.3 tamamlandı | Yerel controller isteği otomatik izledi. İki canlı deneyde controller yeniden başladı ve çalışan deneyi çoğaltmadan sonucu yazdı. |
| 2026-12-24 | M2.4 tamamlandı | Controller Pod olarak kuruldu. Ayrı RBAC hesapları, Pod değişimi ve aktif deney iptalinden sonra temizlik doğrulandı. |
| 2026-12-24 | M2.5 ve M2 tamamlandı | Controller ve çalıştırıcı kesintileri, UID tekrarları, iptal ve temizlik canlı Kind testinde doğrulandı. Kurulum ve demo README'ye eklendi. |
| 2026-12-25 | M3.1 tamamlandı | Yerel Kyverno bulgusu doğru Deployment ile eşleştirildi. Politika kontrolünü geçen iki yamadan yalnız B canlı HTTP kontrollerini geçti. |
| 2026-12-25 | M3.2 tamamlandı | Kyverno ve Kind aynı manifestle çalıştı. Politika ve uygulama sonuçları tek raporda birleşti. İzin dışı dizin değişikliği kurulumdan önce engellendi. |
| 2026-12-25 | M3.3 ve M3 tamamlandı | 12 yerel güvenlik örneği ve beş uçtan uca deney geçti. Ortak ayar değişiklikleri kurulumdan önce yakalandı. Operatör sonuçları terminalle eşleşti. |
| 2026-12-25 | M4.1 tamamlandı | İki alanlı yerel önerilerden A ve B üretildi. Ayrı Kind ortamlarında sabit ve üretilen yamaların kanıtları eşleşti. |
| 2026-12-25 | M4.2 tamamlandı | A'nın doğrulanmış hatası tek düzeltme tetikledi. B yeniden test edildi. Belirsiz hata ve deneme sınırı yerel testlerde doğrulandı. |
| 2026-12-26 | M4.3 tamamlandı | Üç geçersiz düzeltme kurulum öncesi engellendi. Geçerli düzeltme yeniden test edilip PASS aldı. |
| 2026-12-26 | M4.4 tamamlandı | İki ortamda aynı ilk yama FAIL aldı. Sadece ikinci ortamda denenen düzeltme PASS aldı. Ortak rapor iki deneyin kanıtlarına bağlandı. |
| 2026-12-26 | M5.1 tamamlandı | İstek hızı sınırlandırıldı. İki geçici Kind ortamında başlangıç ve B için 1.200 doğru yanıt alındı. B iki yük kontrolünden de geçti. |
| 2026-12-26 | M5.2 tamamlandı | İki Kind deneyinde B'nin yeni Pod'u 2,85 ve 2,16 saniyede HTTP kontrollerini geçti. |
| 2026-12-29 | M5.3 tamamlandı | Sunucunun CPU ve bellek tüketimi yük testiyle birlikte ölçüldü. B iki planlı deneyde de yerel sınırlar içinde kaldı. |
| 2026-12-29 | M5.4 tamamlandı | İki eşleşen Kind deneyinde beş kontrol geçti. B için tek PASS ve iki kaynak rapora bağlantı üretildi. |
| 2026-12-31 | M6.1 tamamlandı | Helm kurulumu ve kaldırma, iki hesabın yetkileri ve üç canlı istek doğrulandı. Dört Kind ortamı temizlendi. |
| 2026-12-31 | M6.2 | Git'teki aynı manifest sürümünü iki deneyde kullanarak yerel inceleme taslağı üretme ve sonradan doğrulama eklendi. |
| 2026-12-31 | M6.3 ve yerel MVP tamamlandı | Lisans, kurulum ve mimari rehberleri eklendi. Beş uçtan uca senaryo ve üç operatör senaryosu geçti. |

**Kapanış** İlk sürümün yerel demo hedefleri tamamlandı. Hızlı doğrulama için `make test-patches`, operatör için `make test-handoff`, temiz bir Git sürümünde beş kontrol ve inceleme taslağı için `make review` kullanılır. Yeni iş yükleri ve dış sistemlere teslim ayrı kapsam kararlarıdır.
