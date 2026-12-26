## VPNX 1.4.4

- **Windows (исправление автопереподключения Wintun):** устранена ошибка `Xray: An attempt was made to perform an initialization operation when initialization has already been completed.` (`ERROR_ALREADY_INITIALIZED`, код `1247`) при переподключении и переключении транспорта (например TCP → Hysteria2). Добавлена пауза/очистка адаптера `VPNX` в `stop()` и автоматический повтор запуска с нарастающей задержкой.
