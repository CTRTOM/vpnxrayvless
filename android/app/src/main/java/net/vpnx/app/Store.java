package net.vpnx.app;

import android.content.Context;
import android.content.SharedPreferences;
import android.net.Uri;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.security.SecureRandom;
import java.util.ArrayList;
import java.util.List;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/** Persistent servers and split-tunnel settings. */
final class Store {
    private static final Pattern LINK = Pattern.compile("vless://[^\\s\"'<>]+");
    private final SharedPreferences p;

    Store(Context c) {
        p = c.getApplicationContext().getSharedPreferences("vpnx", Context.MODE_PRIVATE);
    }

    static final class Server {
        String id, name, link, address, sshHost, sshUser;
        int sshPort;

        JSONObject json() throws JSONException {
            JSONObject o = new JSONObject();
            o.put("id", id).put("name", name).put("link", link).put("address", address);
            if (sshHost != null) o.put("sshHost", sshHost).put("sshPort", sshPort).put("sshUser", sshUser);
            return o;
        }

        static Server from(JSONObject o) {
            Server s = new Server();
            s.id = o.optString("id");
            s.name = o.optString("name");
            s.link = o.optString("link");
            s.address = o.optString("address");
            s.sshHost = o.has("sshHost") ? o.optString("sshHost") : null;
            s.sshPort = o.optInt("sshPort", 22);
            s.sshUser = o.optString("sshUser", "root");
            return s;
        }
    }

    List<Server> servers() {
        List<Server> out = new ArrayList<>();
        try {
            JSONArray a = new JSONArray(p.getString("servers", "[]"));
            for (int i = 0; i < a.length(); i++) out.add(Server.from(a.getJSONObject(i)));
        } catch (JSONException ignored) {
        }
        return out;
    }

    void saveServers(List<Server> list) {
        JSONArray a = new JSONArray();
        try {
            for (Server s : list) a.put(s.json());
        } catch (JSONException ignored) {
        }
        p.edit().putString("servers", a.toString()).apply();
    }

    String selectedId() {
        return p.getString("selected", "");
    }

    void select(String id) {
        p.edit().putString("selected", id).apply();
    }

    Server selected() {
        List<Server> l = servers();
        String id = selectedId();
        for (Server s : l) if (s.id.equals(id)) return s;
        return l.isEmpty() ? null : l.get(0);
    }

    /** Stores the TLS fingerprint that worked for a server in its link. */
    synchronized void setFingerprint(String id, String fp) {
        if (!fp.matches("[a-z0-9]+")) return;
        List<Server> list = servers();
        for (Server s : list) {
            if (!s.id.equals(id)) continue;
            if (s.link.matches("(?s).*[?&]fp=[^&#]*.*")) s.link = s.link.replaceAll("([?&])fp=[^&#]*", "$1fp=" + fp);
            else {
                int h = s.link.indexOf('#');
                String base = h < 0 ? s.link : s.link.substring(0, h), frag = h < 0 ? "" : s.link.substring(h);
                s.link = base + (base.contains("?") ? "&" : "?") + "fp=" + fp + frag;
            }
        }
        saveServers(list);
    }

    static String newId() {
        byte[] b = new byte[6];
        new SecureRandom().nextBytes(b);
        StringBuilder sb = new StringBuilder();
        for (byte x : b) sb.append(String.format("%02x", x));
        return sb.toString();
    }

    /** Imports all vless:// links in text. Returns count of links found. */
    /** Links that differ only in the TLS fingerprint (fp) are the same server. */
    static boolean sameLink(String a, String b) {
        return a.replaceAll("([?&])fp=[^&#]*", "$1").equals(b.replaceAll("([?&])fp=[^&#]*", "$1"));
    }

    int addLinks(String text, String sshHost, int sshPort, String sshUser) {
        if (text == null) return 0;
        Matcher m = LINK.matcher(text);
        List<Server> list = servers();
        int n = 0;
        String first = null;
        while (m.find()) {
            String link = m.group();
            Uri u = Uri.parse(link);
            if (u.getHost() == null || u.getUserInfo() == null) continue;
            n++;
            Server existing = null;
            for (Server s : list) if (sameLink(s.link, link)) { s.link = link; existing = s; }
            if (existing == null) {
                Server s = new Server();
                s.id = newId();
                s.link = link;
                s.address = u.getHost();
                String frag = u.getFragment();
                s.name = frag == null || frag.isEmpty() ? s.address : frag;
                s.sshHost = sshHost;
                s.sshPort = sshPort;
                s.sshUser = sshUser;
                list.add(s);
                existing = s;
            }
            if (first == null) first = existing.id;
        }
        if (n > 0) {
            saveServers(list);
            if (selected() == null || selectedId().isEmpty() || !exists(list, selectedId())) select(first);
        }
        return n;
    }

    private static boolean exists(List<Server> l, String id) {
        for (Server s : l) if (s.id.equals(id)) return true;
        return false;
    }

    void delete(String id) {
        List<Server> l = servers();
        l.removeIf(s -> s.id.equals(id));
        saveServers(l);
        if (selectedId().equals(id)) select(l.isEmpty() ? "" : l.get(0).id);
    }

    void rename(String id, String name) {
        List<Server> l = servers();
        for (Server s : l) if (s.id.equals(id)) s.name = name;
        saveServers(l);
    }

    // ---- settings (same JSON as Go xcfg.Settings) ----

    JSONObject settings() {
        try {
            return new JSONObject(p.getString("settings", defaults()));
        } catch (JSONException e) {
            try {
                return new JSONObject(defaults());
            } catch (JSONException ex) {
                throw new RuntimeException(ex);
            }
        }
    }

    private static String defaults() {
        return "{\"siteMode\":\"all\",\"ruDirect\":true,\"blockedPreset\":true,\"appMode\":\"all\",\"apps\":[],"
                + "\"directList\":[],\"proxyList\":[],\"ipv6\":false,\"blockAds\":false}";
    }

    void saveSettings(JSONObject o) {
        p.edit().putString("settings", o.toString()).apply();
    }

    String knownHost(String key) {
        return p.getString("host:" + key, null);
    }

    void setKnownHost(String key, String fp) {
        p.edit().putString("host:" + key, fp).apply();
    }

    static List<String> list(JSONObject o, String key) {
        List<String> out = new ArrayList<>();
        JSONArray a = o.optJSONArray(key);
        if (a != null) for (int i = 0; i < a.length(); i++) out.add(a.optString(i));
        return out;
    }
}
