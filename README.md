# VPNX

Личный VPN для Android 11+ (arm64-v8a) и Windows 10/11 (x64). Клиенты и сервер используют Xray-core 26.11.9, **VLESS + XTLS-Vision + REALITY** (uTLS `chrome`) поверх TCP/443. Собственный домен и сертификаты не требуются; клиенты также сохраняют обратную совместимость со старыми TLS-профилями v0.2.0.

Готовые сборки (`VPNX-arm64.apk`, `VPNX-windows-x64.zip`, `SHA256SUMS`) публикуются в [GitHub Releases](https://github.com/CTRTOM/vpnxrayvless/releases). Для Windows распакуйте ZIP целиком и запустите `VPNX.exe`.

## Установка на VPS

Понадобятся **Debian 12/13+** или **Ubuntu 22.04/24.04+** с systemd, публичный IPv4, свободный TCP-порт 443 и SSH-доступ под root. Разрешите входящий TCP/443 в сетевых правилах провайдера и на VPS. Для установки серверу нужен HTTPS-доступ к GitHub Releases и доступ к репозиториям ОС.

### Из приложения

1. На Android откройте **Установить на VPS по SSH**, на Windows — вкладку **Установка на VPS**. Введите публичный IPv4 сервера и порт SSH (обычно 22).
2. Введите пароль root (поддерживаются `password` и `keyboard-interactive`) или выберите файл приватного SSH-ключа. При желании укажите домен маскировки REALITY SNI (по умолчанию `www.samsung.com`).
3. Нажмите **Установить на VPS** и сверьте показанный отпечаток ключа SSH с консолью хостера (например, `ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub -E sha256`). Подтвердите совпадение и дождитесь завершения.
4. Нажмите **Подключить**. На Android результат сохраняется в закрытых настройках приложения, на Windows — в `%APPDATA%\VPNX`.

### Из командной строки

На компьютере с Python 3.9+ и OpenSSH откройте каталог проекта (или распакуйте `VPNX-installer.zip`) и замените IP на свой адрес:

```sh
python3 deploy.py root@203.0.113.10 203.0.113.10 home.vless
# С пользовательским SNI маскировки REALITY:
python3 deploy.py root@203.0.113.10 203.0.113.10 home.vless --sni www.apple.com
```

Установщик проверяет занятость порта 443, сверяет SHA-256 архива Xray, генерирует ключи REALITY (x25519 + shortId), включает TCP BBR, блокирует маршрутизацию в приватные сети с VPS, проверяет конфигурацию, запускает службу `vpnxray` и сохраняет профиль.

### Управление пользователями на VPS

```sh
# Список пользователей
python3 /usr/local/lib/vpnxray/configure.py --list-users /etc/vpnxray

# Добавить отдельное устройство и получить его .vless профиль
python3 /usr/local/lib/vpnxray/configure.py --add-user phone /etc/vpnxray 203.0.113.10
mv /etc/vpnxray/config.next.json /etc/vpnxray/config.json && systemctl reload-or-restart vpnxray

# Отозвать доступ устройства
python3 /usr/local/lib/vpnxray/configure.py --revoke-user phone /etc/vpnxray 203.0.113.10
mv /etc/vpnxray/config.next.json /etc/vpnxray/config.json && systemctl reload-or-restart vpnxray
```

## Подключение

- **Android.** Установите `VPNX-arm64.apk`, выберите профиль и нажмите **Подключить**. Поддерживаются тёмная тема, Always-On VPN и плитка быстрых настроек (**Quick Settings Tile**). Уведомление содержит кнопку быстрого отключения.
- **Windows.** Распакуйте архив и запустите `VPNX.exe`. Приложение работает в обычном оконном режиме с иконкой в области уведомлений (системном трее) и журналом в окне. Права администратора (UAC) запрашиваются только в момент запуска Wintun-туннеля. При закрытии окна активный туннель сворачивается в трей; выход из трея или кнопка **Отключить** корректно останавливают Xray и очищают маршруты.

На VPS статус доступен через `systemctl status vpnxray`, журнал — через `journalctl -u vpnxray -n 50`, отключение — через `systemctl disable --now vpnxray`.

## Обход DPI (ByeByeDPI — YouTube, Discord, Telegram)

VPNX умеет обходить DPI-блокировки локально (фрагментация TCP/TLS ClientHello + UDP-шум через `finalmask` Xray-core) — **как полностью без VPS**, так и совместно с VPS (разгружая сервер от трафика YouTube/Discord/Telegram).

- **На Windows**: откройте вкладку **Обход DPI**, включите **«Включить обход DPI (работает без VPS)»**, выберите нужные пресеты (**YouTube**, **Discord**, **Telegram**), при необходимости включите **UDP-шум** (для QUIC и голоса Discord) или добавьте свои домены, нажмите **Сохранить** и **Подключить**.
- **На Android**: откройте **Обход DPI и раздельный туннель**, включите **«Включить обход DPI»**, отметьте пресеты, нажмите **Сохранить** и **Подключить**.

Для Telegram помимо веб-доменов (`telegram.org`, `t.me`, `web.telegram.org`) автоматически фрагментируется и прямой TCP-трафик к диапазонам дата-центров Telegram (MTProto).

## Раздельный туннель

Откройте **Раздельный туннель** перед подключением. Отметьте приложения и/или введите домены по одному на строку. При необходимости включите опцию **Отключить IPv6 в туннеле** (полезно, если у VPS нет IPv6).

| Списки | Что идёт через VPS |
| --- | --- |
| Оба пусты | Весь поддерживаемый трафик |
| Только приложения | Соединения выбранных приложений |
| Только домены | Указанные сайты и их поддомены во всех приложениях |
| Оба заполнены | Все соединения выбранных приложений **плюс** выбранные сайты в остальных приложениях |

В режиме раздельного туннеля DNS-запросы к `1.1.1.1:53` принудительно направляются через VPN-туннель, чтобы исключить блокировку или подмену DNS провайдером.

## Сборка и проверка

В Linux x86_64 нужны Bash, Python 3.9+, Java 21 с keytool, curl, OpenSSL, tar, zip и unzip:

```sh
bash tools/build.sh
python3 tools/smoke.py
python3 tools/check_routes.py
```

Сборка, юнит-тесты Go, smoke-тест REALITY и проверка раздельного туннеля также запускаются автоматически в GitHub Actions (`.github/workflows/ci.yml`). При пуше тега `v*` автоматически создаётся GitHub Release с артефактами и `SHA256SUMS`.

Исходники внешних компонентов: [Xray-core](https://github.com/XTLS/Xray-core/tree/v26.11.9), [AndroidLibXrayLite](https://github.com/2dust/AndroidLibXrayLite/tree/v26.12.2), [Wintun](https://www.wintun.net/).
