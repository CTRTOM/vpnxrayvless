package net.vpnx.client;

import android.app.*;
import android.content.*;
import android.content.pm.PackageManager;
import android.net.ConnectivityManager;
import android.net.VpnService;
import android.os.ParcelFileDescriptor;
import android.system.OsConstants;
import go.Seq;
import libv2ray.*;
import org.json.*;
import java.io.IOException;
import java.net.*;
import java.util.*;
import java.util.concurrent.*;

public final class Tunnel extends VpnService {
    static final String ACTION_STOP = "net.vpnx.client.STOP";

    enum State { STOPPED, STARTING, RUNNING, STOPPING }

    private static final ExecutorService WORKER = Executors.newSingleThreadExecutor();
    private static final CopyOnWriteArrayList<Runnable> LISTENERS = new CopyOnWriteArrayList<>();

    static volatile State state = State.STOPPED;
    static volatile String status = "Отключено";

    private ParcelFileDescriptor tun;
    private CoreController core;

    static boolean isActive() {
        return state == State.STARTING || state == State.RUNNING;
    }

    static boolean isBusy() {
        return state == State.STARTING || state == State.STOPPING;
    }

    static void addListener(Runnable r) { LISTENERS.addIfAbsent(r); }
    static void removeListener(Runnable r) { LISTENERS.remove(r); }

    private static void setState(State next, String text) {
        state = next;
        status = text;
        for (Runnable r : LISTENERS) {
            try { r.run(); } catch (Exception ignored) {}
        }
    }

    public int onStartCommand(Intent intent, int flags, int startId) {
        if (intent != null && ACTION_STOP.equals(intent.getAction())) {
            requestStop();
            return START_NOT_STICKY;
        }
        if (state == State.STARTING || state == State.RUNNING) {
            return START_NOT_STICKY;
        }
        setState(State.STARTING, "Запуск туннеля…");
        String channel = "tunnel";
        getSystemService(NotificationManager.class).createNotificationChannel(
            new NotificationChannel(channel, "VPN", NotificationManager.IMPORTANCE_LOW));
        PendingIntent open = PendingIntent.getActivity(this, 0, new Intent(this, MainActivity.class), PendingIntent.FLAG_IMMUTABLE);
        PendingIntent stopIntent = PendingIntent.getService(this, 1, new Intent(this, Tunnel.class).setAction(ACTION_STOP), PendingIntent.FLAG_IMMUTABLE);
        startForeground(1, new Notification.Builder(this, channel)
            .setSmallIcon(android.R.drawable.ic_lock_lock)
            .setContentTitle("VPNX")
            .setContentText("Служба VPN")
            .setContentIntent(open)
            .addAction(new Notification.Action.Builder(null, "Отключить", stopIntent).build())
            .setOngoing(true)
            .build());
        WORKER.execute(() -> {
            if (state != State.STARTING) return;
            try {
                startTunnel();
                if (state == State.STARTING) {
                    setState(State.RUNNING, "Туннель запущен");
                }
            } catch (Exception | LinkageError e) {
                cleanup();
                setState(State.STOPPED, "Ошибка туннеля: " + e.getMessage());
                stopForeground(STOP_FOREGROUND_REMOVE);
                stopSelf();
            }
        });
        return START_NOT_STICKY;
    }

    private void requestStop() {
        if (state == State.STOPPED || state == State.STOPPING) {
            stopSelf();
            return;
        }
        setState(State.STOPPING, "Отключение…");
        WORKER.execute(() -> {
            cleanup();
            setState(State.STOPPED, "Отключено");
            stopForeground(STOP_FOREGROUND_REMOVE);
            stopSelf();
        });
    }

    private void cleanup() {
        try { if (core != null) core.stopLoop(); } catch (Exception ignored) {}
        if (core != null) {
            try { core.registerProcessFinder(null); } catch (Exception ignored) {}
            core = null;
        }
        if (tun != null) {
            try { tun.close(); } catch (IOException ignored) {}
            tun = null;
        }
    }

    private void startTunnel() throws Exception {
        SharedPreferences prefs = getSharedPreferences("vpn", MODE_PRIVATE);
        String profile = prefs.getString("profile", "");
        boolean dpiEnabled = prefs.getBoolean("dpi_enabled", false);
        if (profile.isEmpty() && !dpiEnabled) throw new IOException("Выберите профиль или включите обход DPI");
        Set<String> apps = prefs.getStringSet("apps", Collections.emptySet());
        boolean disableIpv6 = prefs.getBoolean("disable_ipv6", false);
        JSONArray domains = RoutesActivity.domains(prefs.getString("sites", ""));
        JSONArray uids = new JSONArray();
        Builder builder = new Builder().setSession("VPNX").setMtu(1500)
            .addAddress("10.77.0.1", 32)
            .addRoute("0.0.0.0", 0)
            .addDnsServer("1.1.1.1");
        if (!disableIpv6) {
            builder.addAddress("fd87:77::1", 128).addRoute("::", 0);
        }
        boolean appsOnly = !apps.isEmpty() && domains.length() == 0 && !dpiEnabled;
        if (!appsOnly) builder.addDisallowedApplication(getPackageName());
        for (String pkg : apps) {
            try {
                if (appsOnly) builder.addAllowedApplication(pkg);
                else uids.put(Integer.toString(getPackageManager().getApplicationInfo(pkg, 0).uid));
            } catch (PackageManager.NameNotFoundException e) {
                throw new IOException("Удалите отсутствующее приложение из списка: " + pkg);
            }
        }
        JSONObject rules = new JSONObject()
            .put("apps", uids)
            .put("sites", domains)
            .put("disableIpv6", disableIpv6)
            .put("dpi", RoutesActivity.dpiFromPrefs(prefs));
        String config;
        try (Helper helper = new Helper(this)) {
            config = helper.request(new JSONObject().put("mode", "config").put("profile", profile).put("rules", rules), null);
        }
        Seq.setContext(getApplicationContext());
        Libv2ray.initCoreEnv(getFilesDir().toString(), "");
        core = Libv2ray.newCoreController(new CoreCallbackHandler() {
            public long startup() { return 0; }
            public long shutdown() { return 0; }
            public long onEmitStatus(long code, String text) { return 0; }
        });
        if (uids.length() > 0) {
            ConnectivityManager cm = getSystemService(ConnectivityManager.class);
            core.registerProcessFinder((net, src, sp, dst, dp) -> {
                try {
                    int proto = net.equals("tcp") ? OsConstants.IPPROTO_TCP : OsConstants.IPPROTO_UDP;
                    InetSocketAddress local = new InetSocketAddress(InetAddress.getByName(src), (int) sp);
                    InetSocketAddress remote = new InetSocketAddress(InetAddress.getByName(dst), (int) dp);
                    return cm.getConnectionOwnerUid(proto, local, remote);
                } catch (Exception ignored) { return -1; }
            });
        }
        tun = builder.establish();
        if (tun == null) throw new IOException("Требуется разрешение Android VPN");
        core.startLoop(config, tun.getFd());
    }

    public void onRevoke() {
        requestStop();
    }

    public void onDestroy() {
        if (state != State.STOPPED) {
            setState(State.STOPPING, "Отключение…");
            WORKER.execute(() -> {
                cleanup();
                setState(State.STOPPED, "Отключено");
            });
        }
        stopForeground(STOP_FOREGROUND_REMOVE);
        super.onDestroy();
    }
}
