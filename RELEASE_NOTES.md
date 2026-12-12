## VPNX 1.4.2

- **Windows (исправление Wintun):** устранена ошибка `Xray: Cannot create a file when that file already exists.` при первом подключении и после перезапуска приложения (предварительное освобождение зависшего адаптера `VPNX` через `wintun.dll` + автоматический повтор запуска).
- **Обход DPI (ByeByeDPI) для YouTube, Discord и Telegram:** добавлен локальный режим обхода DPI (фрагментация TLS ClientHello + UDP-шум для QUIC/голоса Discord + фрагментация TCP для Telegram MTProto) в интерфейсе Windows и Android. Работает как полностью без VPS, так и совместно с VPS.
- **Синхронизация `main`:** современная кодовая база v1.3.x (тёмный WebView2 UI, Hysteria2, автопереключение серверов, QR-сканер, Android Gradle-сборка) перенесена в основную ветку `main`.
