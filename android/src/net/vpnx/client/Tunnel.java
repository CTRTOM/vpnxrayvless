package net.vpnx.client;

import android.app.*;
import android.content.*;
import android.net.VpnService;
import android.os.*;
import hev.htproxy.TProxyService;
import java.io.*;
import java.net.*;
import java.nio.file.*;
import java.util.UUID;
import java.util.concurrent.*;

public final class Tunnel extends VpnService {
    static volatile boolean active;
    static volatile String status = "Отключено";
    private final ScheduledExecutorService worker = Executors.newSingleThreadScheduledExecutor();
    private ParcelFileDescriptor tun;
    private java.lang.Process core;
    private boolean failed;

    public int onStartCommand(Intent intent, int flags, int startId) {
        if (active) return START_NOT_STICKY;
        active = true;
        status = "Запуск туннеля…";
        String channel = "tunnel";
        NotificationManager nm = getSystemService(NotificationManager.class);
        nm.createNotificationChannel(new NotificationChannel(channel,"VPN",NotificationManager.IMPORTANCE_LOW));
        PendingIntent open = PendingIntent.getActivity(this,0,new Intent(this, MainActivity.class),PendingIntent.FLAG_IMMUTABLE);
        startForeground(1,new Notification.Builder(this,channel).setSmallIcon(android.R.drawable.ic_lock_lock)
              .setContentTitle("VPNX").setContentText("Служба VPN").setContentIntent(open).setOngoing(true).build());
        worker.execute(() -> {
            try {
                startTunnel();
                status = "Туннель запущен";
                if (!worker.isShutdown()) worker.scheduleWithFixedDelay(() -> {
                    if (!core.isAlive() || !TProxyService.TProxyIsRunning()) fail();
                }, 1, 1, TimeUnit.SECONDS);
            } catch (Exception | LinkageError e) { fail(); }
        });
        return START_NOT_STICKY;
    }
    private void fail() {
        failed = true;
        status = "Ошибка запуска или остановка туннеля";
        stopSelf();
    }
    private void startTunnel() throws Exception {
        Profile p = new Profile(getSharedPreferences("vpn",MODE_PRIVATE).getString("profile",""));
        String password = UUID.randomUUID().toString();
        Path dir = getFilesDir().toPath();
        try (InputStream in = getAssets().open("client.json")) {
            java.util.Scanner s = new java.util.Scanner(in,"UTF-8").useDelimiter("\\A");
            String config = s.next().replace("__IP__",p.ip).replace("__UUID__",p.id)
                              .replace("__PIN__",p.pin).replace("__PASSWORD__",password);
            Files.write(dir.resolve("core.json"),config.getBytes("UTF-8"));
        }
        Path bridge = dir.resolve("tun.yml");
        String yaml = "tunnel:\n  mtu: 1500\nsocks5:\n  address: 127.0.0.1\n  port: 10879\n" +
                      "  username: vpnx\n  password: '" + password + "'\n  udp: udp\n";
        Files.write(bridge,yaml.getBytes("UTF-8"));
        core = new ProcessBuilder(getApplicationInfo().nativeLibraryDir + "/libxray.so","run","-c","core.json")
              .directory(getFilesDir()).redirectErrorStream(true).redirectOutput(new File("/dev/null")).start();
        for (int attempt = 0; ; attempt++) {
            if (!core.isAlive()) throw new IOException("Xray stopped");
            try (Socket s = new Socket()) {
                s.connect(new InetSocketAddress("127.0.0.1",10879),100);
                break;
            } catch (IOException e) {
                if (attempt >= 45) throw e;
                Thread.sleep(100);
            }
        }
        Builder b = new Builder().setSession("VPNX").setMtu(1500)
            .addAddress("10.77.0.1",32).addAddress("fd87:77::1",128)
            .addRoute("0.0.0.0",0).addRoute("::",0).addDnsServer("1.1.1.1");
        b.addDisallowedApplication(getPackageName());
        tun = b.establish();
        if (tun == null || !TProxyService.TProxyStartService(bridge.toString(),tun.getFd()))
            throw new IOException("TUN unavailable");
    }
    public void onRevoke() { stopSelf(); }
    public void onDestroy() {
        worker.execute(() -> {
            try {
                if (tun != null) {
                    TProxyService.TProxyStopService();
                    tun.close();
                }
            } catch (IOException | LinkageError ignored) {
            } finally {
                if (core != null) core.destroyForcibly();
                new File(getFilesDir(),"core.json").delete();
                new File(getFilesDir(),"tun.yml").delete();
                if (!failed) status = "Отключено";
                active = false;
            }
        });
        worker.shutdown();
        stopForeground(STOP_FOREGROUND_REMOVE);
        super.onDestroy();
    }
}
