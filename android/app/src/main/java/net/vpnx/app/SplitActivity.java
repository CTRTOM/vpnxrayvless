package net.vpnx.app;

import android.app.Activity;
import android.content.Intent;
import android.os.Bundle;
import android.view.View;
import android.widget.Button;
import android.widget.CheckBox;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.RadioButton;
import android.widget.RadioGroup;
import android.widget.TextView;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.List;

public class SplitActivity extends Activity {
    private Store store;
    private JSONObject st;
    private RadioButton siteAll, siteSel, appAll, appInc, appExc;
    private CheckBox ruDirect, blocked, ipv6, ads;
    private EditText directList, proxyList;
    private LinearLayout allBox, selBox;
    private TextView appsInfo;
    private Button pickApps;

    @Override
    protected void onCreate(Bundle b) {
        super.onCreate(b);
        store = new Store(this);
        st = store.settings();
        LinearLayout col = Ui.screen(this, "Раздельный туннель", true);

        col.addView(Ui.header(this, "Сайты"));
        LinearLayout c1 = Ui.card(this);
        RadioGroup g1 = new RadioGroup(this);
        siteAll = Ui.radio(this, "Весь трафик через VPN", "Кроме сайтов-исключений");
        siteSel = Ui.radio(this, "Только выбранные сайты через VPN", "Остальное — напрямую");
        addRadio(g1, siteAll);
        addRadio(g1, siteSel);
        c1.addView(g1);

        allBox = Ui.vbox(this);
        ruDirect = Ui.check(this, "Российские сайты напрямую", ".ru, .рф, Госуслуги, банки, Яндекс, VK, IP-адреса РФ");
        allBox.addView(ruDirect, Ui.mb(this, 12));
        directList = Ui.input(this, "example.com\n192.168.0.0/16", true);
        allBox.addView(Ui.field(this, "Не через VPN (домены, IP, подсети — по строке)", directList));
        c1.addView(allBox);

        selBox = Ui.vbox(this);
        blocked = Ui.check(this, "Заблокированные в РФ сайты", "YouTube, Instagram, Telegram, Discord, X, ChatGPT и др.");
        selBox.addView(blocked, Ui.mb(this, 12));
        proxyList = Ui.input(this, "youtube.com\nopenai.com", true);
        selBox.addView(Ui.field(this, "Через VPN (домены, IP, подсети — по строке)", proxyList));
        c1.addView(selBox);
        c1.addView(Ui.text(this, "Домен включает поддомены: google.com → mail.google.com", 12, Ui.MUTED));
        col.addView(c1, Ui.mb(this, 8));

        col.addView(Ui.header(this, "Приложения"));
        LinearLayout c2 = Ui.card(this);
        RadioGroup g2 = new RadioGroup(this);
        appAll = Ui.radio(this, "Все приложения", null);
        appInc = Ui.radio(this, "Только выбранные через VPN", "Остальные приложения — напрямую");
        appExc = Ui.radio(this, "Выбранные — без VPN", "Например, банки и госприложения");
        addRadio(g2, appAll);
        addRadio(g2, appInc);
        addRadio(g2, appExc);
        c2.addView(g2);
        appsInfo = Ui.text(this, "", 13, Ui.MUTED);
        appsInfo.setPadding(Ui.dp(this, 4), 0, 0, Ui.dp(this, 8));
        c2.addView(appsInfo);
        pickApps = Ui.button(this, "Выбрать приложения…", false);
        pickApps.setOnClickListener(v -> {
            save(false);
            startActivity(new Intent(this, AppsActivity.class));
        });
        c2.addView(pickApps);
        col.addView(c2, Ui.mb(this, 8));

        col.addView(Ui.header(this, "Прочее"));
        LinearLayout c3 = Ui.card(this);
        ads = Ui.check(this, "Блокировать рекламу и трекеры", null);
        c3.addView(ads, Ui.mb(this, 8));
        ipv6 = Ui.check(this, "IPv6 через VPN", "Только если у VPS есть IPv6");
        c3.addView(ipv6);
        col.addView(c3, Ui.mb(this, 16));

        Button save = Ui.button(this, "Сохранить", true);
        save.setOnClickListener(v -> save(true));
        col.addView(save);

        boolean sel = "selected".equals(st.optString("siteMode"));
        siteAll.setChecked(!sel);
        siteSel.setChecked(sel);
        String am = st.optString("appMode", "all");
        appAll.setChecked(am.equals("all"));
        appInc.setChecked(am.equals("include"));
        appExc.setChecked(am.equals("exclude"));
        ruDirect.setChecked(st.optBoolean("ruDirect"));
        blocked.setChecked(st.optBoolean("blockedPreset"));
        ipv6.setChecked(st.optBoolean("ipv6"));
        ads.setChecked(st.optBoolean("blockAds"));
        directList.setText(String.join("\n", Store.list(st, "directList")));
        proxyList.setText(String.join("\n", Store.list(st, "proxyList")));
        g1.setOnCheckedChangeListener((g, id) -> sync());
        g2.setOnCheckedChangeListener((g, id) -> sync());
        sync();
    }

    @Override
    protected void onResume() {
        super.onResume();
        st = store.settings();
        sync();
    }

    private void addRadio(RadioGroup g, RadioButton r) {
        r.setId(View.generateViewId());
        RadioGroup.LayoutParams lp = new RadioGroup.LayoutParams(-1, -2);
        lp.bottomMargin = Ui.dp(this, 8);
        g.addView(r, lp);
    }

    private void sync() {
        allBox.setVisibility(siteAll.isChecked() ? View.VISIBLE : View.GONE);
        selBox.setVisibility(siteSel.isChecked() ? View.VISIBLE : View.GONE);
        boolean apps = !appAll.isChecked();
        pickApps.setVisibility(apps ? View.VISIBLE : View.GONE);
        appsInfo.setVisibility(apps ? View.VISIBLE : View.GONE);
        int n = Store.list(st, "apps").size();
        appsInfo.setText(n == 0 ? "Приложения не выбраны" : "Выбрано приложений: " + n);
    }

    private static JSONArray lines(EditText e) {
        JSONArray a = new JSONArray();
        for (String s : e.getText().toString().split("\n")) {
            s = s.trim();
            if (!s.isEmpty()) a.put(s);
        }
        return a;
    }

    private void save(boolean finish) {
        try {
            JSONObject o = store.settings();
            o.put("siteMode", siteSel.isChecked() ? "selected" : "all");
            o.put("ruDirect", ruDirect.isChecked());
            o.put("blockedPreset", blocked.isChecked());
            o.put("directList", lines(directList));
            o.put("proxyList", lines(proxyList));
            o.put("appMode", appInc.isChecked() ? "include" : appExc.isChecked() ? "exclude" : "all");
            o.put("ipv6", ipv6.isChecked());
            o.put("blockAds", ads.isChecked());
            store.saveSettings(o);
            st = o;
            if (!finish) return;
            List<String> apps = Store.list(o, "apps");
            if (!appAll.isChecked() && apps.isEmpty()) {
                Ui.toast(this, "Выберите приложения");
                return;
            }
            if (VpnState.status == VpnState.Status.ON) {
                VpnxService.start(this);
                Ui.toast(this, "Сохранено, переподключение…");
            } else {
                Ui.toast(this, "Сохранено");
            }
            finish();
        } catch (Exception e) {
            Ui.toast(this, "Ошибка: " + e.getMessage());
        }
    }
}
