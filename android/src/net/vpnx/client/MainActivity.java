package net.vpnx.client;

import android.app.*;
import android.content.*;
import android.net.VpnService;
import android.os.*;
import android.view.*;
import android.widget.*;
import java.io.*;
import java.nio.charset.StandardCharsets;

public final class MainActivity extends Activity {
    private TextView endpoint, status;
    private Button start, stop, install, routes;
    private final Handler timer = new Handler(Looper.getMainLooper());
    private final Runnable refresh = new Runnable() {
        public void run() {
            String uri = getSharedPreferences("vpn", MODE_PRIVATE).getString("profile", "");
            endpoint.setText(uri.isEmpty() ? "Выберите файл .vless с вашего VPS" : new Profile(uri).ip + "  ·  VLESS / TLS");
            status.setText(Tunnel.status);
            start.setEnabled(!uri.isEmpty() && !Tunnel.active);
            stop.setEnabled(Tunnel.active);
            install.setEnabled(!Tunnel.active); routes.setEnabled(!Tunnel.active);
            timer.postDelayed(this, 500);
        }
    };
    public void onCreate(Bundle state) {
        super.onCreate(state);
        LinearLayout body = new LinearLayout(this);
        body.setOrientation(LinearLayout.VERTICAL);
        int p = (int)(24 * getResources().getDisplayMetrics().density);
        body.setPadding(p, p, p, p);
        setContentView(body);
        TextView title = new TextView(this);
        title.setText("VPNX"); title.setTextSize(34); body.addView(title);
        endpoint = new TextView(this); body.addView(endpoint);
        status = new TextView(this); status.setPadding(0,p,0,p); body.addView(status);
        button(body, "Выбрать профиль", v -> {
            Intent i = new Intent(Intent.ACTION_OPEN_DOCUMENT).setType("*/*").addCategory(Intent.CATEGORY_OPENABLE);
            startActivityForResult(i, 1);
        });
        install = button(body, "Установить на VPS по SSH", v -> startActivityForResult(new Intent(this, InstallActivity.class), 3));
        routes = button(body, "Раздельный туннель", v -> startActivityForResult(new Intent(this, RoutesActivity.class), 4));
        start = button(body, "Подключить", v -> {
            Intent permission = VpnService.prepare(this);
            if (permission == null) connect(); else startActivityForResult(permission, 2);
        });
        stop = button(body, "Отключить", v -> stopService(new Intent(this, Tunnel.class)));
    }
    private Button button(LinearLayout body, String label, View.OnClickListener click) {
        Button b = new Button(this); b.setText(label); b.setOnClickListener(click); body.addView(b); return b;
    }
    private void connect() { startForegroundService(new Intent(this, Tunnel.class)); }
    protected void onResume() { super.onResume(); timer.post(refresh); }
    protected void onPause() { timer.removeCallbacks(refresh); super.onPause(); }
    protected void onActivityResult(int request, int result, Intent data) {
        super.onActivityResult(request,result,data);
        if (result != RESULT_OK) return;
        if (request == 3) { Toast.makeText(this, "Профиль сохранён. Нажмите «Подключить».", Toast.LENGTH_LONG).show(); return; }
        if (request == 2) { connect(); return; }
        if (request != 1 || data == null || data.getData() == null) return;
        try (InputStream in = getContentResolver().openInputStream(data.getData())) {
            ByteArrayOutputStream bytes = new ByteArrayOutputStream();
            byte[] buf = new byte[512];
            int n;
            while ((n = in.read(buf)) != -1) {
                if (bytes.size() + n > 1024) throw new IOException("Слишком большой файл");
                bytes.write(buf,0,n);
            }
            String uri = bytes.toString("UTF-8").trim();
            new Profile(uri);
            if (Tunnel.active) stopService(new Intent(this, Tunnel.class));
            getSharedPreferences("vpn", MODE_PRIVATE).edit().putString("profile",uri).apply();
        } catch (Exception e) { Toast.makeText(this, "Не удалось прочитать профиль VPNX", Toast.LENGTH_LONG).show(); }
    }
}
