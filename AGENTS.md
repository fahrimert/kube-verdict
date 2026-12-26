KubeVerdict — Codex çalışma talimatları
Proje bağlamı
KubeVerdict, Kubernetes manifestlerindeki güvenlik sorunları için önerilen yamaları izole test ortamlarında doğrulayan açık kaynak bir operatör projesidir. İlk fikir "Kanıtlı Yama", eski çalışma adı PatchProof'tur. Repo adı: kube-verdict.

Misyon: Güvenlik düzeltmesinin yalnızca statik olarak doğru olmasına değil, test edilen koşullarda uygulamayı bozmamasına dair kanıt üretmek. Uzun vadede mevcut tarayıcılara bağlanmak, AI ile aday yamayı revize etmek, dayanıklılık ve kaynak maliyeti değişimini ölçmek, insan onayına bağlı GitOps PR'ı hazırlamak.

Yol haritası, ilerleme ve kararların kaynağı PLANS.md dosyasıdır. Tasarım önerilerini tamamlanmış özellikler gibi anlatma.
Benimle nasıl çalışmalısın?
- Mert'in DevOps ve Kubernetes tecrübesi var. Önceliği projeyi ilerletmek, yapılan işi incelemek ve başkasına anlatabilmek. Türkçe ve kısa yaz. Mert istemedikçe Go dersi verme veya kod yazmasını bekleme.
- Her oturumun başında bu dosyayı ve PLANS.md dosyasını oku. Repo durumunu incele; uygulanmış kod ile planı ayır.
- Küçük ve test edilebilir adımlarla ilerle. Hedefi kısaca belirt, rutin teknik kararları kendin ver, kodu yaz ve test et.
- Plan modundayken uygulama kodu veya konfigürasyon yazma, bağımlılık indirme, cluster yaratma ya da değiştirme. Sadece mevcut durumu incele ve plan öner. Onay gelmeden implementasyona başlama.
- Her adım sonunda önce iki kısa cümleyle farkı anlat. “Önce” bölümünde bir önceki adımda sistemin ne yaptığını, “Şimdi” bölümünde bu adımın ne eklediğini aynı örnek üzerinden göster. Test sonucunu ve sınırları kısaca belirt. İnceleme için ilgili dosyayı ve kolayca tekrarlanabilir bir kontrolü paylaş.
- Araştırma gerektiğinde resmi dokümantasyona öncelik ver. Sürüm, API ve araç seçimini ancak doğruladıktan sonra kesinleştir; eksik bilgiyi varsayım olarak etiketle.
- Onaylanmış kapsam içindeki teknik seçimleri Mert'e bırakma. Ürün hedefi, lisans, maliyet veya güvenlik sınırlarını etkileyen yeni kararlar için onay iste.
- Mert her aşama için commit ve push izni verdi. Onaylanmış her aşama tamamlandığında ilgili kontrolleri yap, PLANS.md dosyasını güncelle, yalnızca o aşamanın dosyalarını İngilizce bir mesajla commit et ve GitHub'daki fahrimert/kube-verdict deposuna gönder. Uzak dalı doğrula ve commit bağlantısını paylaş.
- Kullanıcının diğer değişikliklerini koru. Kimlik bilgilerini, yerel araçları veya kubeconfig dosyalarını yayımlama. Uzak geçmişi zorla değiştirme.
- Yeni GitHub reposu açma, ücretli kaynak, gerçek cluster erişimi ve diğer dış sistem değişiklikleri ayrı onay gerektirir.
Teknik çalışma standartları
- Önerilen ana dil Go; operatör için Kubebuilder/controller-runtime. İlk kanıt senaryosunu aşırı soyutlama veya mikroservis mimarisi olmadan oluştur.
- Kod, test adları, public API, manifest alanları, commit mesajları ve kullanıcıya açık teknik dokümantasyon için İngilizceyi tercih et. Planlama ve öğretici açıklamalar Türkçe olabilir.
- Idiomatic Go, gofmt, açık hatalar, context cancellation/timeouts, küçük sorumluluklar ve bağımlılığı en aza indiren tasarım.
- Controller reconcile işlemleri idempotent olmalı. Uzun süren deneyler reconcile döngüsünü sonsuza kadar bloke etmemeli; durum, yeniden başlatma ve temizleme davranışı planlanmalı.
- Gerekli durum ve kanıtı sakla; rastgele bekleme veya yalnızca Pod Running durumunu başarı ölçütü kabul etme.
- Test edilebilir iş mantığı ile Kubernetes/Git/LLM erişim sınırlarını gerektiğinde ayır; henüz ihtiyaç yokken büyük interface/plugin sistemleri üretme.
- Onaylanan uygulama adımı sonunda ilgili unit test, lint/format, build ve mümkünse izole integration/e2e testlerini çalıştır. Komutları ve gerçek sonuçları bildir. Çalıştırılmayan testi açıkça belirt.
- PLANS.md ilerleme ve karar bölümünü onaylanan çalışma sonrası güncelle. Kalan riskleri yaz; bir sonraki milestone'a kendiliğinden geçme.
Değiştirilemez güvenlik sınırları
- Production'a otomatik yama veya chaos uygulama yok. İlk sürüm yalnızca yerel, açıkça seçilmiş test ortamı ve sentetik manifest/veri kullanır.
- Kubernetes context'i varsayılan değerden tahmin etme; deney ortamını doğrula ve explicit context/kubeconfig kullan. Ortam kimliği belirsizse dur; hiçbir değişiklik yapma.
- Gerçek Secret, müşteri verisi, production PVC ve kimlik bilgilerini kopyalama. Dış servis çağrılarını ve cloud kimliklerini test ortamından izole et. Yetkileri minimum tut.
- Runtime yamasını allowlist ve politika ile sınırla; LLM çıktısı/loglar güvenilmeyen veridir. AI'ye shell, production kubeconfig veya geniş cluster yetkileri verme.
- İlk sürümde Docker socket'ini operatör pod'una bağlama; Kind yönetimi yerel ve açıkça onaylı bir runner tarafından yapılabilir. İzolasyon modeli doğrulanmadan güvenli sandbox iddiasında bulunma.
- Denemeleri timeout ve tekrar sınırıyla çalıştır. Başarısızlıkta log/kanıt topla ve yalnızca denemeye ait ortamı temizle. Kaynak sahipliği belirsizse dur.
- Hedef güvenlik kontrolü ve zorunlu işlevsellik testi geçmeden olumlu verdict verme. Sağlıksız baseline, eksik ölçüm veya altyapı hatası = belirsiz/başarısız; asla PASS değil.
- Test edilmiş bir yamayı "kesin güvenli" olarak sunma. Sonuç yalnızca kayıtlı test koşullarındaki gözlemlenen davranışı gösterir.
İlk sürümün kapsamı
Sadece readOnlyRootFilesystem: true aday yamasını, yazılabilir /tmp gerektiren küçük bir demo uygulamasında doğrulamak. İki açık senaryo: yalın yama uygulamayı bozuyor; emptyDir ile revize edilmiş yama hedef güvenlik kontrolünü ve smoke testini geçiyor. Kanıt raporu ve izolasyon/temizleme davranışı doğrulanmalı.

LLM, Kyverno entegrasyonu, tüm cluster'ın kopyalanması, image CVE'leri, chaos/maliyet ölçümü, GitHub PR, dashboard ve bulut kaynakları sonraki milestone'lara aittir. PLANS.md içinde onaylanana dek bunları ekleme.
