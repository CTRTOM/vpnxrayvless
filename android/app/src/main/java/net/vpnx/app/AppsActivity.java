package net.vpnx.app;

import android.Manifest;
import android.app.Activity;
import android.content.pm.ApplicationInfo;
import android.content.pm.PackageInfo;
import android.content.pm.PackageManager;
import android.graphics.drawable.Drawable;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.text.Editable;
import android.text.TextWatcher;
import android.view.View;
import android.view.ViewGroup;
import android.widget.BaseAdapter;
import android.widget.CheckBox;
import android.widget.EditText;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ListView;
import android.widget.TextView;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Arrays;
import java.util.HashSet;
import java.util.List;
import java.util.Locale;
import java.util.Set;

public class AppsActivity extends Activity {
    private static final class App {
        String pkg, label;
        Drawable icon;
        boolean system;
    }

    private final List<App> all = new ArrayList<>();
    private final List<App> shown = new ArrayList<>();
    private final Set<String> selected = new HashSet<>();
    private Store store;
    private BaseAdapter adapter;
    private String query = "";
    private boolean showSystem;
    private TextView count;

    @Override
    protected void onCreate(Bundle b) {
        super.onCreate(b);
        store = new Store(this);
        selected.addAll(Store.list(store.settings(), "apps"));

        LinearLayout root = Ui.vbox(this);
        root.setBackgroundColor(Ui.BG);
        root.setFitsSystemWindows(true);
        LinearLayout bar = Ui.hbox(this);
        bar.setPadding(Ui.dp(this, 8), Ui.dp(this, 10), Ui.dp(this, 16), Ui.dp(this, 6));
        TextView back = Ui.text(this, "←", 24, Ui.TEXT);
        back.setPadding(Ui.dp(this, 12), 0, Ui.dp(this, 12), 0);
        back.setOnClickListener(v -> finish());
        bar.addView(back);
        TextView title = Ui.text(this, "Приложения", 20, Ui.TEXT);
        title.setTypeface(android.graphics.Typeface.DEFAULT_BOLD);
        bar.addView(title, new LinearLayout.LayoutParams(0, -2, 1));
        count = Ui.text(this, "", 13, Ui.MUTED);
        bar.addView(count);
        root.addView(bar);

        LinearLayout tools = Ui.vbox(this);
        tools.setPadding(Ui.dp(this, 16), Ui.dp(this, 4), Ui.dp(this, 16), Ui.dp(this, 8));
        EditText search = Ui.input(this, "Поиск", false);
        search.addTextChangedListener(new TextWatcher() {
            public void beforeTextChanged(CharSequence s, int a, int b2, int c) {}
            public void onTextChanged(CharSequence s, int a, int b2, int c) {}
            public void afterTextChanged(Editable e) {
                query = e.toString().toLowerCase(Locale.ROOT).trim();
                filter();
            }
        });
        tools.addView(search, Ui.mb(this, 8));
        CheckBox sys = Ui.check(this, "Показать системные", null);
        sys.setOnCheckedChangeListener((v, c) -> {
            showSystem = c;
            filter();
        });
        tools.addView(sys);
        root.addView(tools);

        ListView lv = new ListView(this);
        lv.setDivider(null);
        adapter = new BaseAdapter() {
            public int getCount() { return shown.size(); }
            public Object getItem(int i) { return shown.get(i); }
            public long getItemId(int i) { return i; }
            public View getView(int i, View v, ViewGroup parent) { return row(shown.get(i), v); }
        };
        lv.setAdapter(adapter);
        lv.setOnItemClickListener((p, v, i, id) -> {
            App a = shown.get(i);
            if (!selected.remove(a.pkg)) selected.add(a.pkg);
            adapter.notifyDataSetChanged();
            save();
        });
        root.addView(lv, new LinearLayout.LayoutParams(-1, 0, 1));
        setContentView(root);
        count.setText("загрузка…");
        new Thread(this::load).start();
    }

    private View row(App a, View v) {
        LinearLayout l;
        if (v instanceof LinearLayout) l = (LinearLayout) v;
        else {
            l = Ui.hbox(this);
            l.setPadding(Ui.dp(this, 16), Ui.dp(this, 8), Ui.dp(this, 16), Ui.dp(this, 8));
            ImageView iv = new ImageView(this);
            int s = Ui.dp(this, 40);
            LinearLayout.LayoutParams ip = new LinearLayout.LayoutParams(s, s);
            ip.rightMargin = Ui.dp(this, 14);
            l.addView(iv, ip);
            LinearLayout t = Ui.vbox(this);
            t.addView(Ui.text(this, "", 15, Ui.TEXT));
            t.addView(Ui.text(this, "", 11, Ui.MUTED));
            l.addView(t, new LinearLayout.LayoutParams(0, -2, 1));
            CheckBox cb = new CheckBox(this);
            cb.setClickable(false);
            cb.setFocusable(false);
            cb.setButtonTintList(android.content.res.ColorStateList.valueOf(Ui.ACCENT));
            l.addView(cb);
        }
        ((ImageView) l.getChildAt(0)).setImageDrawable(a.icon);
        LinearLayout t = (LinearLayout) l.getChildAt(1);
        ((TextView) t.getChildAt(0)).setText(a.label);
        ((TextView) t.getChildAt(1)).setText(a.pkg);
        ((CheckBox) l.getChildAt(2)).setChecked(selected.contains(a.pkg));
        return l;
    }

    private void load() {
        PackageManager pm = getPackageManager();
        List<PackageInfo> pkgs = pm.getInstalledPackages(PackageManager.GET_PERMISSIONS);
        List<App> out = new ArrayList<>();
        for (PackageInfo pi : pkgs) {
            if (pi.packageName.equals(getPackageName()) || pi.applicationInfo == null) continue;
            if (pi.requestedPermissions == null || !Arrays.asList(pi.requestedPermissions).contains(Manifest.permission.INTERNET)) continue;
            App a = new App();
            a.pkg = pi.packageName;
            a.label = String.valueOf(pi.applicationInfo.loadLabel(pm));
            a.icon = pi.applicationInfo.loadIcon(pm);
            a.system = (pi.applicationInfo.flags & ApplicationInfo.FLAG_SYSTEM) != 0
                    && (pi.applicationInfo.flags & ApplicationInfo.FLAG_UPDATED_SYSTEM_APP) == 0
                    && pm.getLaunchIntentForPackage(pi.packageName) == null;
            out.add(a);
        }
        out.sort((x, y) -> {
            boolean sx = selected.contains(x.pkg), sy = selected.contains(y.pkg);
            if (sx != sy) return sx ? -1 : 1;
            return x.label.compareToIgnoreCase(y.label);
        });
        new Handler(Looper.getMainLooper()).post(() -> {
            all.clear();
            all.addAll(out);
            filter();
        });
    }

    private void filter() {
        shown.clear();
        for (App a : all) {
            if (a.system && !showSystem && !selected.contains(a.pkg)) continue;
            if (!query.isEmpty() && !a.label.toLowerCase(Locale.ROOT).contains(query) && !a.pkg.contains(query)) continue;
            shown.add(a);
        }
        adapter.notifyDataSetChanged();
        count.setText("выбрано: " + selected.size());
    }

    private void save() {
        try {
            JSONObject o = store.settings();
            o.put("apps", new JSONArray(new ArrayList<>(selected)));
            store.saveSettings(o);
        } catch (Exception ignored) {
        }
        count.setText("выбрано: " + selected.size());
    }
}
