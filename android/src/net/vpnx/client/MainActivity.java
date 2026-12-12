package net.vpnx.client;

import android.Manifest;
import android.app.*;
import android.content.*;
import android.content.pm.PackageManager;
import android.net.VpnService;
import android.os.*;
import android.view.*;
import android.widget.*;
import java.io.*;

public final class MainActivity extends Activity {
    private TextView endpoint, status;
    private Button start, stop, install, routes;
    private String cachedUri = "";
    private String cachedLabel = "Выберите файл .vless с вашего VPS";
    private boolean hasValidProfile;

    private final Runnable onTunnelChange = () -> runOnUiThread(this::render);

    private void reloadProfile() {
        SharedPreferences prefs = getSharedPreferences("vpn", MODE_PRIVATE);
        String uri = prefs.getString("profile", "");
        boolean dpi = prefs.getBoolean("dpi_enabled", false);
        String key = uri + "|" + dpi + "|" + RoutesActivity.dpiSummary(prefs);
        if (key.equals(cachedUri)) return;
        cachedUri = key;
        if (uri.isEmpty()) {
            if (dpi) {
                hasValidProfile = true;
                cachedLabel = "Обход DPI (без VPS) · " + RoutesActivity.dpiSummary(prefs);
            } else {
                hasValidProfile = false;
                cachedLabel = "Выберите .vless профиль или включите обход DPI";
            }
            return;
        }
        try {
            String base = new Profile(uri).label();
            cachedLabel = dpi ? base + " + DPI (" + RoutesActivity.dpiSummary(prefs) + ")" : base;
            hasValidProfile = true;
        } catch (Exception e) {
            hasValidProfile = false;
            cachedLabel = "Повреждённый профиль — выберите заново";
        }
    }

    private void render() {
        reloadProfile();
        boolean active = Tunnel.isActive();
        boolean busy = Tunnel.isBusy();
        endpoint.setText(cachedLabel);
        status.setText(Tunnel.status);
        start.setEnabled(hasValidProfile && !active && !busy);
        stop.setEnabled(active);
        install.setEnabled(!active && !busy);
        routes.setEnabled(!active && !busy);
    }

    public void onCreate(Bundle state) {
        Ui.prepare(this);
        super.onCreate(state);
        LinearLayout body = new LinearLayout(this);
        body.setOrientation(LinearLayout.VERTICAL);
        int p = (int) (24 * getResources().getDisplayMetrics().density);
        setContentView(body);
        Ui.applySystemBarPadding(body, p);
        TextView title = new TextView(this);
        title.setText("VPNX"); title.setTextSize(34); body.addView(title);
        endpoint = new TextView(this); body.addView(endpoint);
        status = new TextView(this); status.setPadding(0, p, 0, p); body.addView(status);
        button(body, "Выбрать профиль", v -> {
            Intent i = new Intent(Intent.ACTION_OPEN_DOCUMENT).setType("*/*").addCategory(Intent.CATEGORY_OPENABLE);
            startActivityForResult(i, 1);
        });
        install = button(body, "Установить на VPS по SSH", v -> startActivityForResult(new Intent(this, InstallActivity.class), 3));
        routes = button(body, "Обход DPI и раздельный туннель", v -> startActivityForResult(new Intent(this, RoutesActivity.class), 4));
        start = button(body, "Подключить", v -> {
            if (Build.VERSION.SDK_INT >= 33 && checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) {
                requestPermissions(new String[]{Manifest.permission.POST_NOTIFICATIONS}, 10);
            }
            Intent permission = VpnService.prepare(this);
            if (permission == null) connect(); else startActivityForResult(permission, 2);
        });
        stop = button(body, "Отключить", v -> startService(new Intent(this, Tunnel.class).setAction(Tunnel.ACTION_STOP)));
    }

    private Button button(LinearLayout body, String label, View.OnClickListener click) {
        Button b = new Button(this); b.setText(label); b.setOnClickListener(click); body.addView(b); return b;
    }

    private void connect() { startForegroundService(new Intent(this, Tunnel.class)); }

    protected void onStart() {
        super.onStart();
        Tunnel.addListener(onTunnelChange);
        render();
    }

    protected void onStop() {
        Tunnel.removeListener(onTunnelChange);
        super.onStop();
    }

    protected void onActivityResult(int request, int result, Intent data) {
        super.onActivityResult(request, result, data);
        if (result != RESULT_OK) return;
        if (request == 3) {
            cachedUri = "";
            render();
            Toast.makeText(this, "Профиль сохранён. Нажмите «Подключить».", Toast.LENGTH_LONG).show();
            return;
        }
        if (request == 2) { connect(); return; }
        if (request != 1 || data == null || data.getData() == null) return;
        try (InputStream in = getContentResolver().openInputStream(data.getData())) {
            ByteArrayOutputStream bytes = new ByteArrayOutputStream();
            byte[] buf = new byte[512];
            int n;
            while ((n = in.read(buf)) != -1) {
                if (bytes.size() + n > 1024) throw new IOException("Слишком большой файл");
                bytes.write(buf, 0, n);
            }
            String uri = bytes.toString("UTF-8").trim();
            new Profile(uri);
            if (Tunnel.isActive()) startService(new Intent(this, Tunnel.class).setAction(Tunnel.ACTION_STOP));
            getSharedPreferences("vpn", MODE_PRIVATE).edit().putString("profile", uri).apply();
            cachedUri = "";
            render();
        } catch (Exception e) {
            Toast.makeText(this, "Не удалось прочитать профиль VPNX", Toast.LENGTH_LONG).show();
        }
    }
}
