package net.vpnx.client;

import android.util.Patterns;
import java.util.regex.*;

final class Profile {
    private static final Pattern URI = Pattern.compile(
        "vless://([0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12})@([0-9.]+):443" +
        "\\?encryption=none&security=tls&type=tcp&pcs=([0-9a-f]{64})");
    final String id, ip, pin;

    Profile(String text) {
        Matcher m = URI.matcher(text.trim());
        if (!m.matches() || !Patterns.IP_ADDRESS.matcher(m.group(2)).matches())
            throw new IllegalArgumentException("Нужен профиль .vless из установщика VPNX");
        id = m.group(1);
        ip = m.group(2);
        pin = m.group(3);
    }
}
