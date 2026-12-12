package net.vpnx.app;

import android.Manifest;
import android.app.Activity;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.RectF;
import android.graphics.Typeface;
import android.net.VpnService;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.view.Gravity;
import android.view.View;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.TextView;

import org.json.JSONObject;

import java.util.List;

public class MainActivity extends Activity {
    private static final int REQ_VPN = 1;
    private Store store;
    private PowerButton power;
    private TextView status, sub, serverText, modeText;
    private final Handler h = new Handler(Looper.getMainLooper());
    private final VpnState.Listener listener = this::render;
    private final Runnable tick = new Runnable() {
        @Override
        public void run() {
            render();
            h.postDelayed(this, 1000);
        }
    };

    @Override
    protected void onCreate(Bundle b) {
        super.onCreate(b);
        store = new Store(this);
        LinearLayout col = Ui.screen(this, "VPNX", false);

        LinearLayout hero = Ui.vbox(this);
        hero.setGravity(Gravity.CENTER_HORIZONTAL);
        hero.setPadding(0, Ui.dp(this, 24), 0, Ui.dp(this, 20));
        power = new PowerButton(this);
        int size = Ui.dp(this, 180);
        hero.addView(power, new LinearLayout.LayoutParams(size, size));
        power.setOnClickListener(v -> toggle());
        status = Ui.text(this, "", 22, Ui.TEXT);
        status.setTypeface(Typeface.DEFAULT_BOLD);
        status.setPadding(0, Ui.dp(this, 20), 0, 0);
        hero.addView(status);
        sub = Ui.text(this, "", 14, Ui.MUTED);
        sub.setGravity(Gravity.CENTER);
        sub.setPadding(Ui.dp(this, 16), Ui.dp(this, 4), Ui.dp(this, 16), 0);
        hero.addView(sub);
        col.addView(hero);

        LinearLayout card = Ui.card(this);
        serverText = Ui.text(this, "", 16, Ui.TEXT);
        serverText.setTypeface(Typeface.DEFAULT_BOLD);
        card.addView(serverText);
        modeText = Ui.text(this, "", 13, Ui.MUTED);
        modeText.setPadding(0, Ui.dp(this, 4), 0, 0);
        card.addView(modeText);
        card.setOnClickListener(v -> startActivity(new Intent(this, ServersActivity.class)));
        col.addView(card, Ui.mb(this, 12));

        Button servers = Ui.button(this, "Серверы и установка на VPS", false);
        servers.setOnClickListener(v -> startActivity(new Intent(this, ServersActivity.class)));
        col.addView(servers, Ui.mb(this, 10));
        Button split = Ui.button(this, "Раздельный туннель", false);
        split.setOnClickListener(v -> startActivity(new Intent(this, SplitActivity.class)));
        col.addView(split, Ui.mb(this, 10));
        Button log = Ui.button(this, "Журнал", false);
        log.setOnClickListener(v -> startActivity(new Intent(this, LogActivity.class)));
        col.addView(log, Ui.mb(this, 10));

        if (checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
                && android.os.Build.VERSION.SDK_INT >= 33) {
            requestPermissions(new String[]{Manifest.permission.POST_NOTIFICATIONS}, 2);
        }
        handleIntent(getIntent());
    }

    @Override
    protected void onNewIntent(Intent intent) {
        super.onNewIntent(intent);
        handleIntent(intent);
    }

    private void handleIntent(Intent i) {
        if (i == null) return;
        String text = null;
        if (Intent.ACTION_VIEW.equals(i.getAction()) && i.getData() != null) text = i.getDataString();
        if (Intent.ACTION_SEND.equals(i.getAction())) text = i.getStringExtra(Intent.EXTRA_TEXT);
        if (text != null) {
            int n = store.addLinks(text, null, 0, null);
            Ui.toast(this, n > 0 ? "Добавлено серверов: " + n : "Ссылки vless:// не найдены");
            i.setAction(null);
        }
    }

    @Override
    protected void onResume() {
        super.onResume();
        VpnState.listen(listener);
        h.post(tick);
    }

    @Override
    protected void onPause() {
        VpnState.unlisten(listener);
        h.removeCallbacks(tick);
        super.onPause();
    }

    private void toggle() {
        VpnState.Status s = VpnState.status;
        if (s == VpnState.Status.ON || s == VpnState.Status.CONNECTING) {
            VpnxService.stop(this);
            return;
        }
        if (store.selected() == null && !store.settings().optBoolean("dpiBypass", false)) {
            startActivity(new Intent(this, ServersActivity.class));
            Ui.toast(this, "Добавьте сервер или включите «Обход DPI»");
            return;
        }
        Intent prep = VpnService.prepare(this);
        if (prep != null) startActivityForResult(prep, REQ_VPN);
        else VpnxService.start(this);
    }

    @Override
    protected void onActivityResult(int req, int res, Intent data) {
        super.onActivityResult(req, res, data);
        if (req == REQ_VPN && res == RESULT_OK) VpnxService.start(this);
        else if (req == REQ_VPN) Ui.toast(this, "Без разрешения VPN подключиться нельзя");
    }

    private void render() {
        VpnState.Status s = VpnState.status;
        power.setState(s);
        switch (s) {
            case ON:
                status.setText("Подключено");
                status.setTextColor(Ui.OK);
                long sec = (System.currentTimeMillis() - VpnState.since) / 1000;
                sub.setText(String.format("%s · %d:%02d:%02d", VpnState.serverName, sec / 3600, sec / 60 % 60, sec % 60));
                break;
            case CONNECTING:
                status.setText("Подключение…");
                status.setTextColor(Ui.WARN);
                sub.setText(VpnState.serverName);
                break;
            case ERROR:
                status.setText("Ошибка");
                status.setTextColor(Ui.ERR);
                sub.setText(VpnState.error);
                break;
            default:
                status.setText("Отключено");
                status.setTextColor(Ui.TEXT);
                sub.setText(store.selected() == null ? "Добавьте сервер, чтобы подключиться" : "Нажмите, чтобы подключиться");
        }
        Store.Server srv = store.selected();
        serverText.setText(srv == null ? "Сервер не выбран" : srv.name + "  ·  " + srv.address);
        JSONObject st = store.settings();
        String mode = "selected".equals(st.optString("siteMode")) ? "Через VPN только выбранные сайты"
                : st.optBoolean("ruDirect") ? "Через VPN всё, кроме российских сайтов" : "Через VPN весь трафик";
        List<String> apps = Store.list(st, "apps");
        String am = st.optString("appMode", "all");
        if ("include".equals(am) && !apps.isEmpty()) mode += " · только " + apps.size() + " прилож.";
        if ("exclude".equals(am) && !apps.isEmpty()) mode += " · " + apps.size() + " прилож. без VPN";
        modeText.setText(mode + "\nНажмите, чтобы сменить сервер");
    }

    /** Round connect button. */
    static final class PowerButton extends View {
        private final Paint p = new Paint(Paint.ANTI_ALIAS_FLAG);
        private VpnState.Status state = VpnState.Status.OFF;
        private float phase;

        PowerButton(Activity a) {
            super(a);
            setClickable(true);
        }

        void setState(VpnState.Status s) {
            state = s;
            invalidate();
        }

        @Override
        protected void onDraw(Canvas c) {
            float w = getWidth(), cx = w / 2, cy = getHeight() / 2f, r = w / 2 * 0.86f;
            int col = state == VpnState.Status.ON ? Ui.OK : state == VpnState.Status.CONNECTING ? Ui.WARN
                    : state == VpnState.Status.ERROR ? Ui.ERR : Ui.MUTED;
            p.setStyle(Paint.Style.FILL);
            if (state == VpnState.Status.CONNECTING) {
                phase = (phase + 0.05f) % 1f;
                p.setColor(col);
                p.setAlpha((int) (60 * (1 - phase)));
                c.drawCircle(cx, cy, r + (w / 2 - r) * phase, p);
                postInvalidateDelayed(30);
            } else if (state == VpnState.Status.ON) {
                p.setColor(col);
                p.setAlpha(40);
                c.drawCircle(cx, cy, w / 2, p);
            }
            p.setAlpha(255);
            p.setColor(0xFF232939);
            c.drawCircle(cx, cy, r, p);
            p.setColor(0xFF1A1F2B);
            c.drawCircle(cx, cy, r * 0.9f, p);
            p.setStyle(Paint.Style.STROKE);
            p.setStrokeCap(Paint.Cap.ROUND);
            p.setStrokeWidth(r * 0.09f);
            p.setColor(col);
            float ir = r * 0.36f;
            c.drawArc(new RectF(cx - ir, cy - ir, cx + ir, cy + ir), -60, 300, false, p);
            c.drawLine(cx, cy - ir * 1.25f, cx, cy - ir * 0.2f, p);
        }
    }
}
