package net.vpnx.app;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.content.pm.ServiceInfo;
import android.net.LocalServerSocket;
import android.net.LocalSocket;
import android.net.VpnService;
import android.os.Build;
import android.os.ParcelFileDescriptor;
import android.service.quicksettings.TileService;
import android.content.ComponentName;

import org.json.JSONObject;

import java.io.BufferedReader;
import java.io.FileDescriptor;
import java.io.InputStream;
import java.io.InputStreamReader;
import java.io.OutputStream;
import java.nio.charset.StandardCharsets;
import java.util.ArrayDeque;
import java.util.List;

/** VpnService that hands the TUN descriptor to the Xray helper process. */
public class VpnxService extends VpnService {
    static final String ACTION_START = "net.vpnx.START", ACTION_STOP = "net.vpnx.STOP";
    private static final String CHANNEL = "vpnx";
    private static final int NOTIFY_ID = 1;

    private ParcelFileDescriptor tun;
    private Process proc;
    private LocalServerSocket server;
    private LocalSocket peer;
    private Thread worker;
    private volatile boolean stopping;
    private int generation;

    static void start(Context c) {
        Intent i = new Intent(c, VpnxService.class).setAction(ACTION_START);
        c.startForegroundService(i);
    }

    static void stop(Context c) {
        c.startService(new Intent(c, VpnxService.class).setAction(ACTION_STOP));
    }

    @Override
    public int onStartCommand(Intent intent, int flags, int startId) {
        String action = intent == null ? ACTION_START : intent.getAction();
        if (ACTION_STOP.equals(action)) {
            shutdown(null);
            return START_NOT_STICKY;
        }
        foreground("Подключение…");
        startTunnel();
        return START_STICKY;
    }

    @Override
    public void onRevoke() {
        shutdown(null);
    }

    @Override
    public void onDestroy() {
        teardown();
        if (VpnState.status != VpnState.Status.ERROR) VpnState.set(VpnState.Status.OFF, null);
        super.onDestroy();
    }

    private void foreground(String text) {
        NotificationManager nm = getSystemService(NotificationManager.class);
        nm.createNotificationChannel(new NotificationChannel(CHANNEL, "VPN", NotificationManager.IMPORTANCE_LOW));
        PendingIntent open = PendingIntent.getActivity(this, 0, new Intent(this, MainActivity.class),
                PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
        PendingIntent stop = PendingIntent.getService(this, 1, new Intent(this, VpnxService.class).setAction(ACTION_STOP),
                PendingIntent.FLAG_IMMUTABLE);
        Notification n = new Notification.Builder(this, CHANNEL)
                .setSmallIcon(R.drawable.ic_stat)
                .setContentTitle("VPNX")
                .setContentText(text)
                .setContentIntent(open)
                .setOngoing(true)
                .addAction(new Notification.Action.Builder(null, "Отключить", stop).build())
                .build();
        if (Build.VERSION.SDK_INT >= 34) startForeground(NOTIFY_ID, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE);
        else startForeground(NOTIFY_ID, n);
    }

    private synchronized void startTunnel() {
        teardown();
        stopping = false;
        final int gen = ++generation;
        Store store = new Store(this);
        JSONObject settings = store.settings();
        Store.Server srv = store.selected();
        boolean dpiOnly = srv == null && settings.optBoolean("dpiBypass", false);
        if (srv == null && !dpiOnly) {
            shutdown("Добавьте сервер или включите «Обход DPI»");
            return;
        }
        VpnState.serverName = dpiOnly ? "Обход DPI (без VPS)" : srv.name;
        VpnState.set(VpnState.Status.CONNECTING, null);
        VpnState.log(dpiOnly ? "Запуск локального обхода DPI (без VPS)" : "Подключение к " + srv.name + " (" + srv.address + ")");
        try {
            Builder b = new Builder()
                    .setSession("VPNX " + VpnState.serverName)
                    .setMtu(1500)
                    .addAddress("172.19.0.1", 30)
                    .addRoute("0.0.0.0", 0)
                    .addAddress("fdfe:dcba:9876::1", 126)
                    .addRoute("::", 0)
                    .addDnsServer("172.19.0.2")
                    .setMetered(false)
                    .setConfigureIntent(PendingIntent.getActivity(this, 0, new Intent(this, MainActivity.class),
                            PendingIntent.FLAG_IMMUTABLE));
            String mode = settings.optString("appMode", "all");
            List<String> apps = Store.list(settings, "apps");
            int applied = 0;
            if ("include".equals(mode)) {
                for (String pkg : apps) {
                    if (pkg.equals(getPackageName())) continue;
                    try {
                        b.addAllowedApplication(pkg);
                        applied++;
                    } catch (PackageManager.NameNotFoundException ignored) {
                    }
                }
            }
            if (applied == 0) {
                b.addDisallowedApplication(getPackageName());
                if ("exclude".equals(mode)) {
                    for (String pkg : apps) {
                        try {
                            if (!pkg.equals(getPackageName())) b.addDisallowedApplication(pkg);
                        } catch (PackageManager.NameNotFoundException ignored) {
                        }
                    }
                }
            }
            tun = b.establish();
            if (tun == null) {
                shutdown("Нет разрешения на VPN");
                return;
            }

            JSONObject req = new JSONObject();
            org.json.JSONArray servers = new org.json.JSONArray();
            if (srv != null) {
                req.put("link", srv.link);
                // selected server first, then the others for failover
                servers.put(new JSONObject().put("id", srv.id).put("name", srv.name).put("link", srv.link));
                if (!settings.optBoolean("noFailover", false)) {
                    for (Store.Server o : store.servers()) {
                        if (!o.id.equals(srv.id)) servers.put(new JSONObject().put("id", o.id).put("name", o.name).put("link", o.link));
                    }
                }
            }
            req.put("servers", servers);
            JSONObject goSettings = new JSONObject(settings.toString());
            goSettings.put("appMode", "all");
            req.put("settings", goSettings);
            req.put("logLevel", "warning");

            String sock = "vpnx-" + Store.newId();
            server = new LocalServerSocket(sock);
            ProcessBuilder pb = new ProcessBuilder(Native.binary(this), "android-run", "--socket", sock,
                    "--assets", getFilesDir().getAbsolutePath() + "/assets");
            pb.redirectErrorStream(true);
            proc = pb.start();
            try (OutputStream os = proc.getOutputStream()) {
                os.write(req.toString().getBytes(StandardCharsets.UTF_8));
            }
            final Process p = proc;
            final ArrayDeque<String> tail = new ArrayDeque<>();
            final boolean[] reconnect = {false};
            Thread reader = new Thread(() -> {
                try (BufferedReader r = new BufferedReader(new InputStreamReader(p.getInputStream(), StandardCharsets.UTF_8))) {
                    String l;
                    while ((l = r.readLine()) != null) {
                        if (l.equals("STARTED")) continue;
                        if (l.startsWith("LINK ")) {
                            String[] f = l.split(" ", 3);
                            if (f.length == 3) new Store(VpnxService.this).setLink(f[1], f[2].trim());
                            continue;
                        }
                        if (l.startsWith("SERVER ")) {
                            String id = l.substring(7).trim();
                            for (Store.Server o : new Store(VpnxService.this).servers()) {
                                if (o.id.equals(id)) VpnState.serverName = o.name;
                            }
                            continue;
                        }
                        if (l.equals("RECONNECT")) {
                            reconnect[0] = true;
                            continue;
                        }
                        VpnState.log(l);
                        synchronized (tail) {
                            tail.add(l);
                            if (tail.size() > 3) tail.poll();
                        }
                    }
                } catch (Exception ignored) {
                }
                int code = -1;
                try {
                    code = p.waitFor();
                } catch (InterruptedException ignored) {
                }
                synchronized (VpnxService.this) {
                    if (gen != generation || stopping) return;
                }
                if (reconnect[0]) {
                    VpnState.log("Переподключение…");
                    foreground("Переподключение…");
                    startTunnel();
                    return;
                }
                String last;
                synchronized (tail) {
                    last = String.join(" ", tail);
                }
                shutdown("Ядро остановилось (" + code + "): " + last);
            }, "vpnx-log");
            reader.start();

            final LocalServerSocket srvSock = server;
            final ParcelFileDescriptor fd = tun;
            worker = new Thread(() -> {
                try {
                    LocalSocket s = srvSock.accept();
                    if (s.getPeerCredentials().getUid() != android.os.Process.myUid()) {
                        s.close();
                        throw new SecurityException("foreign peer");
                    }
                    s.setFileDescriptorsForSend(new FileDescriptor[]{fd.getFileDescriptor()});
                    s.getOutputStream().write(1);
                    s.setFileDescriptorsForSend(null);
                    synchronized (VpnxService.this) {
                        if (gen != generation) {
                            s.close();
                            return;
                        }
                        peer = s;
                    }
                    InputStream in = s.getInputStream();
                    if (in.read() == 1) {
                        VpnState.log("Подключено");
                        VpnState.set(VpnState.Status.ON, null);
                        foreground("Подключено: " + VpnState.serverName);
                        TileService.requestListeningState(this, new ComponentName(this, QuickTile.class));
                    }
                } catch (Exception e) {
                    synchronized (VpnxService.this) {
                        if (gen != generation || stopping) return;
                    }
                    VpnState.log("Ошибка: " + e);
                }
            }, "vpnx-accept");
            worker.start();
        } catch (Exception e) {
            shutdown("Ошибка запуска: " + e.getMessage());
        }
    }

    private synchronized void teardown() {
        stopping = true;
        generation++;
        try {
            if (peer != null) peer.close();
        } catch (Exception ignored) {
        }
        peer = null;
        try {
            if (server != null) server.close();
        } catch (Exception ignored) {
        }
        server = null;
        if (proc != null) {
            proc.destroy();
            proc = null;
        }
        try {
            if (tun != null) tun.close();
        } catch (Exception ignored) {
        }
        tun = null;
    }

    private void shutdown(String err) {
        teardown();
        if (err != null) {
            VpnState.log(err);
            VpnState.set(VpnState.Status.ERROR, err);
        } else {
            VpnState.log("Отключено");
            VpnState.set(VpnState.Status.OFF, null);
        }
        stopForeground(STOP_FOREGROUND_REMOVE);
        stopSelf();
        TileService.requestListeningState(this, new ComponentName(this, QuickTile.class));
    }
}
