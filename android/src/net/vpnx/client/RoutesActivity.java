package net.vpnx.client;

import android.app.*;
import android.content.*;
import android.content.pm.*;
import android.os.Bundle;
import android.widget.*;
import java.util.*;
import java.util.concurrent.*;
import org.json.*;

public final class RoutesActivity extends Activity {
    private final TreeMap<String, String> labels = new TreeMap<>();
    private final ExecutorService executor = Executors.newSingleThreadExecutor();
    private Set<String> selected;
    private Button applications, saveButton;
    private EditText sites, dpiCustom;
    private CheckBox disableIpv6, dpiEnabled, dpiYoutube, dpiDiscord, dpiTelegram, dpiUdpNoise;
    private TextView error;
    private SharedPreferences prefs;
    private boolean closed;

    public void onCreate(Bundle state) {
        Ui.prepare(this);
        super.onCreate(state);
        prefs = getSharedPreferences("vpn", MODE_PRIVATE);
        selected = new HashSet<>(prefs.getStringSet("apps", Collections.emptySet()));
        LinearLayout body = new LinearLayout(this);
        body.setOrientation(LinearLayout.VERTICAL);
        int p = (int) (20 * getResources().getDisplayMetrics().density);
        ScrollView scroll = new ScrollView(this);
        scroll.addView(body);
        setContentView(scroll);
        Ui.applySystemBarPadding(body, p);

        TextView dpiTitle = new TextView(this); dpiTitle.setTextSize(22); dpiTitle.setText("Обход DPI (ByeByeDPI)"); body.addView(dpiTitle);
        TextView dpiInfo = new TextView(this);
        dpiInfo.setText("Локальная фрагментация TLS ClientHello и UDP-шум. Работает без VPS или вместе с VPS (разгружает сервер).");
        body.addView(dpiInfo);
        dpiEnabled = checkbox(body, "Включить обход DPI (работает без VPS)", prefs.getBoolean("dpi_enabled", false));
        dpiYoutube = checkbox(body, "YouTube (видео и превью)", prefs.getBoolean("dpi_youtube", true));
        dpiDiscord = checkbox(body, "Discord (чат и голос)", prefs.getBoolean("dpi_discord", true));
        dpiTelegram = checkbox(body, "Telegram (приложение и веб)", prefs.getBoolean("dpi_telegram", true));
        dpiUdpNoise = checkbox(body, "UDP-шум (для QUIC / голоса Discord)", prefs.getBoolean("dpi_udp_noise", true));
        TextView dpiCustomLabel = new TextView(this); dpiCustomLabel.setText("Доп. домены для обхода DPI (по одному на строку)"); body.addView(dpiCustomLabel);
        dpiCustom = new EditText(this); dpiCustom.setMinLines(2); dpiCustom.setHint("example.org"); dpiCustom.setText(prefs.getString("dpi_custom", "")); body.addView(dpiCustom);
        Runnable syncDpi = () -> {
            boolean on = dpiEnabled.isChecked();
            dpiYoutube.setEnabled(on); dpiDiscord.setEnabled(on); dpiTelegram.setEnabled(on);
            dpiUdpNoise.setEnabled(on); dpiCustom.setEnabled(on);
        };
        dpiEnabled.setOnCheckedChangeListener((b, c) -> syncDpi.run());
        syncDpi.run();

        TextView title = new TextView(this); title.setTextSize(22); title.setPadding(0, p, 0, 0); title.setText("Раздельный туннель (VPS)"); body.addView(title);
        TextView info = new TextView(this);
        info.setText("Через VPS идут выбранные приложения и указанные сайты во всех остальных. Оба списка пусты — весь трафик через VPS.");
        body.addView(info);
        applications = new Button(this); body.addView(applications); count();
        PackageManager pm = getPackageManager();
        for (ResolveInfo r : pm.queryIntentActivities(new Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_LAUNCHER), 0)) {
            String name = r.activityInfo.packageName;
            if (!name.equals(getPackageName())) labels.put(name, r.loadLabel(pm) + "\n" + name);
        }
        // Keep removed packages visible so users can clear stale rules.
        for (String name : selected) if (!labels.containsKey(name)) labels.put(name, name);
        applications.setOnClickListener(v -> pickApps());
        TextView label = new TextView(this); label.setText("Домены через VPS, по одному на строку"); body.addView(label);
        sites = new EditText(this); sites.setMinLines(3); sites.setHint("example.org"); sites.setText(prefs.getString("sites", "")); body.addView(sites);
        disableIpv6 = checkbox(body, "Отключить IPv6 в туннеле (если на VPS нет IPv6)", prefs.getBoolean("disable_ipv6", false));
        saveButton = new Button(this); saveButton.setText("Сохранить"); body.addView(saveButton); saveButton.setOnClickListener(v -> save());
        error = new TextView(this); body.addView(error);
    }

    private CheckBox checkbox(LinearLayout parent, String text, boolean checked) {
        CheckBox cb = new CheckBox(this);
        cb.setText(text);
        cb.setChecked(checked);
        parent.addView(cb);
        return cb;
    }

    private void count() { applications.setText("Выбрать приложения (" + selected.size() + ")"); }

    private void pickApps() {
        String[] names = labels.keySet().toArray(new String[0]);
        String[] items = new String[names.length];
        boolean[] checked = new boolean[names.length];
        for (int i = 0; i < names.length; i++) {
            items[i] = labels.get(names[i]);
            checked[i] = selected.contains(names[i]);
        }
        new AlertDialog.Builder(this).setTitle("Приложения через VPN")
            .setMultiChoiceItems(items, checked, (d, i, on) -> checked[i] = on)
            .setPositiveButton("Готово", (d, w) -> {
                selected.clear();
                for (int i = 0; i < names.length; i++) if (checked[i]) selected.add(names[i]);
                count();
            })
            .setNegativeButton("Отмена", null).show();
    }

    static JSONArray domains(String raw) {
        JSONArray a = new JSONArray();
        for (String s : raw.split("[,;\\s]+")) if (!s.isEmpty()) a.put(s);
        return a;
    }

    static JSONObject dpiFromPrefs(SharedPreferences prefs) throws JSONException {
        return new JSONObject()
            .put("enabled", prefs.getBoolean("dpi_enabled", false))
            .put("youtube", prefs.getBoolean("dpi_youtube", true))
            .put("discord", prefs.getBoolean("dpi_discord", true))
            .put("telegram", prefs.getBoolean("dpi_telegram", true))
            .put("udpNoise", prefs.getBoolean("dpi_udp_noise", true))
            .put("custom", domains(prefs.getString("dpi_custom", "")));
    }

    static String dpiSummary(SharedPreferences prefs) {
        List<String> parts = new ArrayList<>();
        if (prefs.getBoolean("dpi_youtube", true)) parts.add("YouTube");
        if (prefs.getBoolean("dpi_discord", true)) parts.add("Discord");
        if (prefs.getBoolean("dpi_telegram", true)) parts.add("Telegram");
        return parts.isEmpty() ? "все 443" : String.join(", ", parts);
    }

    private void save() {
        final String raw = sites.getText().toString().trim();
        final String rawDpi = dpiCustom.getText().toString().trim();
        final Set<String> appsCopy = new HashSet<>(selected);
        final boolean noIpv6 = disableIpv6.isChecked();
        final boolean dpiOn = dpiEnabled.isChecked();
        final boolean yt = dpiYoutube.isChecked();
        final boolean dc = dpiDiscord.isChecked();
        final boolean tg = dpiTelegram.isChecked();
        final boolean noise = dpiUdpNoise.isChecked();
        saveButton.setEnabled(false);
        error.setText("Проверка…");
        executor.execute(() -> {
            try (Helper helper = new Helper(this)) {
                JSONObject dpi = new JSONObject()
                    .put("enabled", dpiOn)
                    .put("youtube", yt)
                    .put("discord", dc)
                    .put("telegram", tg)
                    .put("udpNoise", noise)
                    .put("custom", domains(rawDpi));
                JSONObject rules = new JSONObject().put("sites", domains(raw)).put("dpi", dpi);
                helper.request(new JSONObject().put("mode", "validate").put("rules", rules), null);
                runOnUiThread(() -> {
                    if (closed) return;
                    prefs.edit()
                        .putStringSet("apps", appsCopy)
                        .putString("sites", raw)
                        .putBoolean("disable_ipv6", noIpv6)
                        .putBoolean("dpi_enabled", dpiOn)
                        .putBoolean("dpi_youtube", yt)
                        .putBoolean("dpi_discord", dc)
                        .putBoolean("dpi_telegram", tg)
                        .putBoolean("dpi_udp_noise", noise)
                        .putString("dpi_custom", rawDpi)
                        .apply();
                    setResult(RESULT_OK);
                    finish();
                });
            } catch (Exception e) {
                runOnUiThread(() -> {
                    if (closed) return;
                    error.setText(e.getMessage());
                    saveButton.setEnabled(true);
                });
            }
        });
    }

    protected void onDestroy() {
        closed = true;
        executor.shutdownNow();
        super.onDestroy();
    }
}
