package net.vpnx.client;

import android.net.Uri;
import java.util.Locale;
import java.util.regex.Pattern;

final class Profile {
    private static final Pattern UUID_RE = Pattern.compile("^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$");
    private static final Pattern PIN_RE = Pattern.compile("^[0-9a-f]{64}$");
    private static final Pattern PBK_RE = Pattern.compile("^[A-Za-z0-9_-]{43,44}$");
    private static final Pattern SID_RE = Pattern.compile("^[0-9a-fA-F]{1,16}$");
    private static final Pattern IPV4_RE = Pattern.compile(
        "^(?:(?:25[0-5]|2[0-4][0-9]|1[0-9]{2}|[1-9]?[0-9])\\.){3}(?:25[0-5]|2[0-4][0-9]|1[0-9]{2}|[1-9]?[0-9])$");

    final String id, ip, security;

    Profile(String text) {
        if (text == null) throw new IllegalArgumentException("Нужен профиль .vless из установщика VPNX");
        Uri uri = Uri.parse(text.trim());
        String scheme = uri.getScheme();
        String user = uri.getUserInfo();
        String host = uri.getHost();
        int port = uri.getPort();
        if (!"vless".equals(scheme) || user == null || host == null) {
            throw new IllegalArgumentException("Нужен профиль .vless из установщика VPNX");
        }
        String normId = user.toLowerCase(Locale.US);
        if (!UUID_RE.matcher(normId).matches() || !IPV4_RE.matcher(host).matches() || (port != -1 && (port < 1 || port > 65535))) {
            throw new IllegalArgumentException("Нужен профиль .vless из установщика VPNX");
        }
        String enc = uri.getQueryParameter("encryption");
        String type = uri.getQueryParameter("type");
        String sec = uri.getQueryParameter("security");
        if (!"none".equals(enc) || (!"tcp".equals(type) && !"raw".equals(type))) {
            throw new IllegalArgumentException("Нужен профиль .vless из установщика VPNX");
        }
        if ("reality".equals(sec)) {
            String pbk = uri.getQueryParameter("pbk");
            String sid = uri.getQueryParameter("sid");
            String sni = uri.getQueryParameter("sni");
            if (pbk == null || sid == null || sni == null || sni.trim().isEmpty()
                || !PBK_RE.matcher(pbk).matches() || !SID_RE.matcher(sid).matches()) {
                throw new IllegalArgumentException("Некорректный профиль REALITY");
            }
        } else if ("tls".equals(sec)) {
            String pcs = uri.getQueryParameter("pcs");
            if (pcs == null || !PIN_RE.matcher(pcs.toLowerCase(Locale.US)).matches()) {
                throw new IllegalArgumentException("Некорректный профиль TLS");
            }
        } else {
            throw new IllegalArgumentException("Нужен профиль .vless из установщика VPNX");
        }
        id = normId;
        ip = host;
        security = sec;
    }

    String label() {
        return ip + "  ·  " + ("reality".equals(security) ? "VLESS / REALITY" : "VLESS / TLS");
    }
}
