# VPNX

Свой VPN на **Xray (VLESS + REALITY + XTLS-Vision)** с приложениями для **Android 11+ (arm64)** и **Windows 10/11 (x64)**.
Сервер ставится на чистый **VPS с Debian 12** автоматически по SSH прямо из приложения — как в AmneziaVPN self-hosted.

## Возможности

- **Установка в один клик.** Вводите IP VPS и пароль root (или SSH-ключ) — приложение само установит Xray, сгенерирует ключи, настроит службу и добавит сервер в список.
- **Маскировка.** VLESS + REALITY + XTLS-Vision на TCP/443: для наблюдателя соединение выглядит как обычный TLS 1.3 к крупному сайту (Microsoft, Samsung, NVIDIA и т. п. — установщик сам выбирает самый быстрый с VPS). Отпечаток TLS — как у Chrome (uTLS). Посторонние подключения и активные проверки DPI получают настоящий сайт, а не VPN. Сертификат не нужен, домен не нужен.
- **Раздельное туннелирование:**
  - *сайты*: «всё через VPN, кроме…» (с готовым пресетом «российские сайты напрямую») или «только выбранные сайты через VPN» (с пресетом «заблокированные в РФ»: YouTube, Instagram, Telegram, Discord, X, ChatGPT…). Свои домены, IP и подсети.
  - *приложения*: все / только выбранные через VPN / выбранные без VPN. Android — системный список VpnService, Windows — по имени `.exe`.
  - DNS разделяется так же: запросы к «прямым» сайтам идут напрямую (DoH 8.8.8.8), остальные — через туннель (DoH 1.1.1.1). Подмена DNS провайдером не работает.
- **Управление сервером**: добавить/удалить пользователя, получить ссылки, удалить VPN с сервера.
- Импорт и экспорт стандартных ссылок `vless://` — совместимо с v2rayNG, Hiddify, Nekobox, Streisand и др.
- Блокировка рекламы (опционально), плитка быстрых настроек на Android, автопереподключение при смене сети на Windows.

## Скачать

Готовые файлы — на странице [Releases](../../releases):

| Файл | Для чего |
| --- | --- |
| `VPNX-*-android-arm64.apk` | Android 11+ (arm64-v8a) |
| `VPNX-*-windows-x64.zip` | Windows 10/11 x64. Распакуйте целиком и запустите `VPNX.exe` (запросит права администратора) |
| `vpnx-*-linux-amd64` | консольная версия: установка сервера по SSH и SOCKS5-клиент |
| `vpnx-server-install.sh` | скрипт сервера для ручной установки |

Для Windows нужен Microsoft Edge WebView2 Runtime (в Windows 11 и обновлённой Windows 10 уже есть).

## Быстрый старт

1. Купите VPS с **Debian 12** (amd64 или arm64, от 512 МБ RAM) у зарубежного хостера. Убедитесь, что входящий TCP-порт 443 открыт.
2. Откройте VPNX → **Серверы** → **Установить на VPS**. Введите IP, пользователя `root` и пароль (или приватный ключ).
3. Сверьте показанный отпечаток SSH-ключа сервера (в консоли хостера: `ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub`) и подтвердите.
4. Через 1–2 минуты сервер появится в списке. Нажмите большую кнопку подключения.

Чтобы подключить второе устройство, используйте **«Добавить пользователя»** (у каждого устройства своя ссылка, её можно отозвать) или скопируйте ссылку сервера и вставьте её на другом устройстве («Добавить по ссылке»).

## Ручная установка сервера

```bash
curl -fsSLO https://github.com/CTRTOM/vpnxrayvless/releases/latest/download/vpnx-server-install.sh
sudo bash vpnx-server-install.sh install            # выведет ссылку vless://
sudo bash vpnx-server-install.sh add laptop         # ещё пользователь
sudo bash vpnx-server-install.sh list               # все ссылки
sudo bash vpnx-server-install.sh remove laptop
sudo bash vpnx-server-install.sh uninstall
```

Параметры `install`: `--sni домен` (сайт для маскировки, по умолчанию `auto`), `--port 443`, `--host IP`, `--name имя`.

Или с компьютера по SSH: `vpnx install -host 203.0.113.10` (пароль спросит), `vpnx add -host … -name phone`.

## Что делает установщик на сервере

- ставит официальный Xray-core (проверяет SHA-256 архива) в `/opt/vpnx`, конфигурация и ключи — в `/etc/vpnx`;
- служба `vpnx` (systemd) работает от отдельного непривилегированного пользователя;
- выбирает сайт для маскировки с TLS 1.3 + HTTP/2, ближайший к VPS;
- REALITY: x25519-ключи, несколько shortId, ограничение скорости «fallback»-трафика (сервер нельзя использовать как прокси к сайту-маскировке);
- блокирует доступ клиентов к локальным сетям сервера, BitTorrent и SMTP (защита от абьюза и жалоб хостеру);
- включает BBR и сетевые оптимизации, открывает порт в ufw/firewalld, если они включены.

Диагностика: `systemctl status vpnx`, `journalctl -u vpnx -n 50`.

## Советы по скрытности

- Оставьте порт 443. Не публикуйте ссылку — она равносильна ключу.
- Если соединение блокируется, переустановите с другим сайтом маскировки: «Дополнительно» → SNI, например `www.samsung.com`, или выберите сайт, который хостится в той же сети, что и ваш VPS.
- Не используйте VPS для других сервисов на 443.

## Сборка

Go 1.26, Java 17, Gradle 8.14, Android SDK 35.

```bash
VERSION=1.0.0 bash tools/build.sh          # Windows zip, Android-ядро libvpnx.so, CLI
cd android && gradle assembleRelease       # APK
go test ./...
```

Сборка и релиз выполняются GitHub Actions (`.github/workflows/build.yml`) при пуше тега `v*`.
APK подписывается ключом `android/vpnx-release.p12` (пароль в workflow) — для своего форка замените его.

Структура: `server/install.sh` — установщик сервера; `internal/deploy` — SSH; `internal/xcfg` — конфигурация клиента и правила раздельного туннеля; `internal/geodata` — урезанные geoip/geosite (`tools/geotrim`, источник — runetfreedom/russia-v2ray-rules-dat); `cmd/vpnx-windows` — приложение Windows (WebView2 + Wintun); `android` — приложение Android (VpnService → TUN-дескриптор передаётся ядру Xray); `cmd/vpnx` — CLI и ядро для Android.

## Лицензия

MIT. Xray-core — MPL-2.0, Wintun — © WireGuard LLC.
