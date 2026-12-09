package net.vpnx.app;

import android.app.Activity;
import android.app.AlertDialog;
import android.content.ClipData;
import android.content.ClipboardManager;
import android.content.Intent;
import android.graphics.Bitmap;
import android.graphics.BitmapFactory;
import android.graphics.Typeface;
import android.net.Uri;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.text.InputType;
import android.util.Base64;
import android.view.View;
import android.widget.Button;
import android.widget.CheckBox;
import android.widget.EditText;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.RadioButton;
import android.widget.RadioGroup;
import android.widget.TextView;

import com.google.zxing.integration.android.IntentIntegrator;
import com.google.zxing.integration.android.IntentResult;

import org.json.JSONArray;
import org.json.JSONObject;

import java.io.BufferedReader;
import java.io.InputStream;
import java.io.InputStreamReader;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.List;

public class ServersActivity extends Activity {
    private static final int REQ_KEY = 7;
    private Store store;
    private LinearLayout list;
    private EditText host, port, user, password, key, passphrase, sni, vpnPort, name;
    private RadioButton authKey;
    private LinearLayout keyBox, pwBox;
    private TextView log;
    private final List<Button> actionButtons = new ArrayList<>();
    private final Handler h = new Handler(Looper.getMainLooper());
    private volatile boolean busy;

    @Override
    protected void onCreate(Bundle b) {
        super.onCreate(b);
        store = new Store(this);
        LinearLayout col = Ui.screen(this, "Серверы", true);

        list = Ui.vbox(this);
        col.addView(list);
        CheckBox failover = Ui.check(this, "Автопереключение", "Если сервер не отвечает, подключиться к другому из списка");
        failover.setChecked(!store.settings().optBoolean("noFailover", false));
        failover.setOnCheckedChangeListener((v, on) -> {
            JSONObject st = store.settings();
            try {
                st.put("noFailover", !on);
            } catch (Exception ignored) {
            }
            store.saveSettings(st);
        });
        col.addView(failover, Ui.mb(this, 8));

        col.addView(Ui.header(this, "Добавить по ссылке"));
        LinearLayout imp = Ui.card(this);
        TextView ih = Ui.text(this, "Скопируйте ссылку vless:// (из приложения на ПК или от друга) и нажмите кнопку.", 13, Ui.MUTED);
        imp.addView(ih, Ui.mb(this, 10));
        Button paste = Ui.button(this, "Вставить из буфера обмена", true);
        paste.setOnClickListener(v -> {
            ClipboardManager cm = getSystemService(ClipboardManager.class);
            ClipData cd = cm.getPrimaryClip();
            String t = cd != null && cd.getItemCount() > 0 ? String.valueOf(cd.getItemAt(0).coerceToText(this)) : "";
            int n = store.addLinks(t, null, 0, null);
            Ui.toast(this, n > 0 ? "Добавлено серверов: " + n : "В буфере нет ссылки vless://");
            renderList();
        });
        imp.addView(paste, Ui.mb(this, 8));
        Button scan = Ui.button(this, "Сканировать QR-код", false);
        scan.setOnClickListener(v -> new IntentIntegrator(this)
                .setDesiredBarcodeFormats(IntentIntegrator.QR_CODE)
                .setPrompt("Наведите камеру на QR-код сервера")
                .setOrientationLocked(false)
                .setBeepEnabled(false)
                .initiateScan());
        imp.addView(scan);
        col.addView(imp, Ui.mb(this, 8));

        col.addView(Ui.header(this, "Установить на свой VPS"));
        LinearLayout f = Ui.card(this);
        f.addView(Ui.text(this, "VPNX подключится по SSH и сам установит Xray (VLESS + REALITY + XTLS-Vision) на Debian 12. Пароль и ключ не сохраняются.", 13, Ui.MUTED), Ui.mb(this, 12));
        host = Ui.input(this, "203.0.113.10", false);
        f.addView(Ui.field(this, "IP-адрес сервера", host));
        LinearLayout row = Ui.hbox(this);
        port = Ui.input(this, "22", false);
        port.setText("22");
        port.setInputType(InputType.TYPE_CLASS_NUMBER);
        user = Ui.input(this, "root", false);
        user.setText("root");
        LinearLayout pf = Ui.field(this, "Порт SSH", port);
        LinearLayout uf = Ui.field(this, "Пользователь", user);
        LinearLayout.LayoutParams lp1 = new LinearLayout.LayoutParams(0, -2, 1);
        lp1.rightMargin = Ui.dp(this, 8);
        row.addView(pf, lp1);
        row.addView(uf, new LinearLayout.LayoutParams(0, -2, 2));
        f.addView(row);

        RadioGroup rg = new RadioGroup(this);
        rg.setOrientation(RadioGroup.HORIZONTAL);
        RadioButton authPw = Ui.radio(this, "Пароль", null);
        authKey = Ui.radio(this, "Ключ SSH", null);
        authPw.setId(View.generateViewId());
        authKey.setId(View.generateViewId());
        RadioGroup.LayoutParams rp = new RadioGroup.LayoutParams(0, -2, 1);
        rp.rightMargin = Ui.dp(this, 8);
        rg.addView(authPw, rp);
        rg.addView(authKey, new RadioGroup.LayoutParams(0, -2, 1));
        authPw.setChecked(true);
        f.addView(rg, Ui.mb(this, 12));

        pwBox = Ui.vbox(this);
        password = Ui.input(this, "", false);
        password.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_PASSWORD);
        pwBox.addView(Ui.field(this, "Пароль", password));
        f.addView(pwBox);

        keyBox = Ui.vbox(this);
        key = Ui.input(this, "-----BEGIN OPENSSH PRIVATE KEY-----", true);
        keyBox.addView(Ui.field(this, "Приватный ключ", key));
        Button pick = Ui.button(this, "Загрузить ключ из файла…", false);
        pick.setOnClickListener(v -> {
            Intent i = new Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("*/*");
            startActivityForResult(i, REQ_KEY);
        });
        keyBox.addView(pick, Ui.mb(this, 12));
        passphrase = Ui.input(this, "", false);
        passphrase.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_PASSWORD);
        keyBox.addView(Ui.field(this, "Парольная фраза ключа (если есть)", passphrase));
        keyBox.setVisibility(View.GONE);
        f.addView(keyBox);
        rg.setOnCheckedChangeListener((g, id) -> {
            boolean k = id == authKey.getId();
            keyBox.setVisibility(k ? View.VISIBLE : View.GONE);
            pwBox.setVisibility(k ? View.GONE : View.VISIBLE);
        });

        TextView adv = Ui.text(this, "▸ Дополнительно", 14, Ui.MUTED);
        adv.setPadding(0, Ui.dp(this, 4), 0, Ui.dp(this, 10));
        f.addView(adv);
        LinearLayout advBox = Ui.vbox(this);
        advBox.setVisibility(View.GONE);
        sni = Ui.input(this, "auto", false);
        sni.setText("auto");
        advBox.addView(Ui.field(this, "Сайт для маскировки (SNI): auto — текущий, new — подобрать заново", sni));
        vpnPort = Ui.input(this, "443", false);
        vpnPort.setText("443");
        vpnPort.setInputType(InputType.TYPE_CLASS_NUMBER);
        advBox.addView(Ui.field(this, "Порт VPN", vpnPort));
        name = Ui.input(this, "phone", false);
        name.setText("phone");
        advBox.addView(Ui.field(this, "Имя пользователя при установке", name));
        f.addView(advBox);
        adv.setOnClickListener(v -> {
            boolean show = advBox.getVisibility() != View.VISIBLE;
            advBox.setVisibility(show ? View.VISIBLE : View.GONE);
            adv.setText(show ? "▾ Дополнительно" : "▸ Дополнительно");
        });

        Button install = Ui.button(this, "Установить VPN на сервер", true);
        install.setOnClickListener(v -> start("install", null));
        f.addView(install, Ui.mb(this, 8));
        actionButtons.add(install);
        String[][] acts = {{"add", "Добавить пользователя"}, {"list", "Получить ссылки"}, {"check", "Проверить сервер"}, {"remove", "Удалить пользователя"}};
        for (String[] a : acts) {
            Button bt = Ui.button(this, a[1], false);
            bt.setOnClickListener(v -> askName(a[0]));
            f.addView(bt, Ui.mb(this, 8));
            actionButtons.add(bt);
        }
        Button un = Ui.danger(this, "Удалить VPN с сервера");
        un.setOnClickListener(v -> new AlertDialog.Builder(this)
                .setTitle("Удалить VPN с сервера?")
                .setMessage("Все пользователи этого сервера перестанут подключаться.")
                .setPositiveButton("Удалить", (d, w) -> start("uninstall", null))
                .setNegativeButton("Отмена", null).show());
        f.addView(un);
        actionButtons.add(un);

        log = Ui.text(this, "", 12, Ui.TEXT);
        log.setTypeface(Typeface.MONOSPACE);
        log.setTextIsSelectable(true);
        log.setBackground(Ui.rounded(this, 0xFF0A0C10, 8, Ui.LINE));
        int p = Ui.dp(this, 10);
        log.setPadding(p, p, p, p);
        log.setVisibility(View.GONE);
        LinearLayout.LayoutParams llp = Ui.mb(this, 0);
        llp.topMargin = Ui.dp(this, 12);
        f.addView(log, llp);
        col.addView(f);
        renderList();
    }

    private void renderList() {
        list.removeAllViews();
        List<Store.Server> servers = store.servers();
        String sel = store.selected() == null ? "" : store.selected().id;
        if (servers.isEmpty()) {
            TextView t = Ui.text(this, "Серверов пока нет. Установите VPN на свой VPS ниже или добавьте ссылку.", 14, Ui.MUTED);
            t.setPadding(Ui.dp(this, 4), Ui.dp(this, 8), 0, Ui.dp(this, 8));
            list.addView(t);
            return;
        }
        for (Store.Server s : servers) {
            LinearLayout c = Ui.card(this);
            if (s.id.equals(sel)) c.setBackground(Ui.rounded(this, Ui.PANEL, 14, Ui.ACCENT));
            TextView n = Ui.text(this, (s.id.equals(sel) ? "✓ " : "") + s.name, 16, Ui.TEXT);
            n.setTypeface(Typeface.DEFAULT_BOLD);
            c.addView(n);
            c.addView(Ui.text(this, s.address + (s.sshHost != null ? " · SSH " + s.sshUser + "@" + s.sshHost : ""), 13, Ui.MUTED));
            c.setOnClickListener(v -> {
                boolean wasOn = VpnState.status == VpnState.Status.ON;
                store.select(s.id);
                renderList();
                if (wasOn) VpnxService.start(this);
            });
            c.setOnLongClickListener(v -> {
                menu(s);
                return true;
            });
            TextView more = Ui.text(this, "Нажмите — выбрать · удерживайте — меню", 11, 0xFF5D667A);
            more.setPadding(0, Ui.dp(this, 6), 0, 0);
            c.addView(more);
            list.addView(c, Ui.mb(this, 10));
        }
    }

    private void showQr(Store.Server s) {
        new Thread(() -> {
            final String[] png = {null}, err = {null};
            try {
                Native.run(this, "app-qr", s.link, (kind, text) -> {
                    if (kind.equals("RESULT")) png[0] = text;
                    else if (kind.equals("ERROR") || text.startsWith("ошибка")) err[0] = text;
                });
            } catch (Exception e) {
                err[0] = e.getMessage();
            }
            runOnUiThread(() -> {
                if (isFinishing()) return;
                if (png[0] == null) {
                    Ui.toast(this, "Не удалось создать QR-код" + (err[0] != null ? ": " + err[0] : ""));
                    return;
                }
                byte[] b = Base64.decode(png[0], Base64.DEFAULT);
                Bitmap bmp = BitmapFactory.decodeByteArray(b, 0, b.length);
                ImageView iv = new ImageView(this);
                iv.setImageBitmap(bmp);
                iv.setAdjustViewBounds(true);
                iv.setBackgroundColor(0xFFFFFFFF);
                int pad = Ui.dp(this, 12);
                LinearLayout box = new LinearLayout(this);
                box.setOrientation(LinearLayout.VERTICAL);
                box.setPadding(pad, pad, pad, 0);
                box.addView(iv, new LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT));
                TextView hint = Ui.text(this, "Отсканируйте камерой другого телефона (ссылка откроется в VPNX) или в v2rayNG и других клиентах VLESS. Показывайте код только своим устройствам.", 12, 0xFF8A93A6);
                hint.setPadding(0, pad, 0, 0);
                box.addView(hint);
                new AlertDialog.Builder(this).setTitle(s.name).setView(box).setPositiveButton("Закрыть", null).show();
            });
        }, "vpnx-qr").start();
    }

    private void menu(Store.Server s) {
        String[] items = s.sshHost != null
                ? new String[]{"Поделиться ссылкой", "QR-код", "Копировать ссылку", "Переименовать", "Управлять по SSH", "Удалить из списка"}
                : new String[]{"Поделиться ссылкой", "QR-код", "Копировать ссылку", "Переименовать", "Удалить из списка"};
        new AlertDialog.Builder(this).setTitle(s.name).setItems(items, (d, w) -> {
            String it = items[w];
            switch (it) {
                case "Поделиться ссылкой":
                    startActivity(Intent.createChooser(new Intent(Intent.ACTION_SEND).setType("text/plain")
                            .putExtra(Intent.EXTRA_TEXT, s.link), "Ссылка VPNX"));
                    break;
                case "QR-код":
                    showQr(s);
                    break;
                case "Копировать ссылку":
                    getSystemService(ClipboardManager.class).setPrimaryClip(ClipData.newPlainText("vless", s.link));
                    Ui.toast(this, "Ссылка скопирована. Передавайте её только своим устройствам.");
                    break;
                case "Переименовать": {
                    EditText e = Ui.input(this, "", false);
                    e.setText(s.name);
                    new AlertDialog.Builder(this).setTitle("Название").setView(e)
                            .setPositiveButton("OK", (dd, ww) -> {
                                String nn = e.getText().toString().trim();
                                if (!nn.isEmpty()) store.rename(s.id, nn);
                                renderList();
                            }).setNegativeButton("Отмена", null).show();
                    break;
                }
                case "Управлять по SSH":
                    host.setText(s.sshHost);
                    port.setText(String.valueOf(s.sshPort));
                    user.setText(s.sshUser);
                    password.requestFocus();
                    Ui.toast(this, "Введите пароль или ключ и выберите действие внизу");
                    break;
                default:
                    new AlertDialog.Builder(this).setTitle("Удалить «" + s.name + "»?")
                            .setMessage("Сервер удалится только из приложения.")
                            .setPositiveButton("Удалить", (dd, ww) -> {
                                store.delete(s.id);
                                renderList();
                            }).setNegativeButton("Отмена", null).show();
            }
        }).show();
    }

    private void askName(String action) {
        if ("list".equals(action) || "check".equals(action)) {
            start(action, null);
            return;
        }
        EditText e = Ui.input(this, "латиница, цифры", false);
        if ("add".equals(action)) e.setText("laptop");
        new AlertDialog.Builder(this)
                .setTitle("add".equals(action) ? "Имя нового пользователя" : "Имя или UUID пользователя для удаления")
                .setView(e)
                .setPositiveButton("OK", (d, w) -> {
                    String n = e.getText().toString().trim();
                    if (!n.isEmpty()) start(action, n);
                }).setNegativeButton("Отмена", null).show();
    }

    @Override
    protected void onActivityResult(int req, int res, Intent data) {
        super.onActivityResult(req, res, data);
        IntentResult scanned = IntentIntegrator.parseActivityResult(req, res, data);
        if (scanned != null) {
            String t = scanned.getContents();
            if (t == null) return; // cancelled
            int n = store.addLinks(t, null, 0, null);
            Ui.toast(this, n > 0 ? "Добавлено серверов: " + n : "В QR-коде нет ссылки vless://");
            renderList();
            return;
        }
        if (req != REQ_KEY || res != RESULT_OK || data == null || data.getData() == null) return;
        Uri u = data.getData();
        try (InputStream in = getContentResolver().openInputStream(u);
             BufferedReader r = new BufferedReader(new InputStreamReader(in, StandardCharsets.UTF_8))) {
            StringBuilder sb = new StringBuilder();
            String l;
            int n = 0;
            while ((l = r.readLine()) != null && n++ < 500) sb.append(l).append('\n');
            key.setText(sb.toString());
        } catch (Exception e) {
            Ui.toast(this, "Не удалось прочитать файл: " + e.getMessage());
        }
    }

    private void out(String s) {
        h.post(() -> {
            log.setVisibility(View.VISIBLE);
            log.append(s + "\n");
        });
    }

    private void setBusy(boolean b) {
        busy = b;
        h.post(() -> {
            for (Button bt : actionButtons) bt.setEnabled(!b);
        });
    }

    private JSONObject request(String action, String userName) throws Exception {
        JSONObject r = new JSONObject();
        r.put("host", host.getText().toString().trim());
        r.put("port", parse(port, 22));
        r.put("user", user.getText().toString().trim().isEmpty() ? "root" : user.getText().toString().trim());
        if (authKey.isChecked()) {
            r.put("key", key.getText().toString());
            r.put("passphrase", passphrase.getText().toString());
        } else {
            r.put("password", password.getText().toString());
        }
        r.put("action", action);
        if ("install".equals(action)) {
            r.put("sni", sni.getText().toString().trim().isEmpty() ? "auto" : sni.getText().toString().trim());
            r.put("vpnPort", parse(vpnPort, 443));
            r.put("name", name.getText().toString().trim().isEmpty() ? "phone" : name.getText().toString().trim());
        } else if (userName != null) {
            r.put("name", userName);
        }
        return r;
    }

    private static int parse(EditText e, int d) {
        try {
            return Integer.parseInt(e.getText().toString().trim());
        } catch (NumberFormatException ex) {
            return d;
        }
    }

    private void start(String action, String userName) {
        if (busy) return;
        if (host.getText().toString().trim().isEmpty()) {
            Ui.toast(this, "Введите IP-адрес сервера");
            return;
        }
        if (authKey.isChecked() ? key.getText().toString().trim().isEmpty() : password.getText().toString().isEmpty()) {
            Ui.toast(this, "Введите пароль или ключ");
            return;
        }
        final JSONObject req;
        try {
            req = request(action, userName);
        } catch (Exception e) {
            return;
        }
        log.setText("");
        out("Проверка ключа сервера…");
        setBusy(true);
        new Thread(() -> {
            final String[] fp = {null}, err = {null};
            try {
                Native.run(this, "app-hostkey", req.toString(), (k, t) -> {
                    if (k.equals("RESULT")) fp[0] = t;
                    else if (k.equals("ERROR")) err[0] = t;
                });
            } catch (Exception e) {
                err[0] = e.getMessage();
            }
            if (fp[0] == null) {
                out("✖ " + (err[0] == null ? "нет ответа" : err[0]));
                setBusy(false);
                return;
            }
            String hk = req.optString("host") + ":" + req.optInt("port");
            String known = store.knownHost(hk);
            if (fp[0].equals(known)) {
                out("Ключ сервера совпадает с сохранённым");
                deploy(req, fp[0], hk);
                return;
            }
            h.post(() -> new AlertDialog.Builder(this)
                    .setTitle(known == null ? "Проверка сервера" : "⚠ Ключ сервера изменился!")
                    .setMessage((known == null ? "Первое подключение. Отпечаток ключа SSH:\n\n"
                            : "Если вы не переустанавливали ОС на VPS, возможна атака. Новый отпечаток:\n\n")
                            + fp[0] + "\n\nСверьте его с консолью хостера (ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub).")
                    .setPositiveButton("Подтвердить", (d, w) -> new Thread(() -> deploy(req, fp[0], hk)).start())
                    .setNegativeButton("Отмена", (d, w) -> {
                        out("Отменено");
                        setBusy(false);
                    })
                    .setCancelable(false).show());
        }).start();
    }

    private void deploy(JSONObject req, String fp, String hk) {
        try {
            req.put("fingerprint", fp);
        } catch (Exception ignored) {
        }
        final String[] result = {null}, err = {null};
        try {
            Native.run(this, "app-deploy", req.toString(), (k, t) -> {
                switch (k) {
                    case "RESULT":
                        result[0] = t;
                        break;
                    case "ERROR":
                        err[0] = t;
                        break;
                    default:
                        out(t);
                }
            });
        } catch (Exception e) {
            err[0] = e.getMessage();
        }
        if (result[0] == null) {
            out("✖ " + (err[0] == null ? "нет результата" : err[0]));
            setBusy(false);
            return;
        }
        store.setKnownHost(hk, fp);
        int added = 0;
        try {
            JSONArray links = new JSONObject(result[0]).optJSONArray("links");
            StringBuilder sb = new StringBuilder();
            if (links != null) {
                for (int i = 0; i < links.length(); i++) {
                    JSONObject l = links.getJSONObject(i);
                    out("\n" + l.optString("name") + ":\n" + l.optString("url"));
                    sb.append(l.optString("url")).append('\n');
                }
            }
            String action = req.optString("action");
            if (action.equals("install") || action.equals("add") || action.equals("list")) {
                added = store.addLinks(sb.toString(), req.optString("host"), req.optInt("port"), req.optString("user"));
            }
        } catch (Exception ignored) {
        }
        final int n = added;
        if ("check".equals(req.optString("action"))) {
            int problems = 0;
            try {
                problems = new JSONObject(result[0]).optInt("problems");
            } catch (Exception ignored) {
            }
            out(problems > 0 ? "✖ Найдено проблем: " + problems : "✔ Сервер в порядке");
        } else out("✔ Готово" + (n > 0 ? ", серверов в приложении: " + n : ""));
        h.post(() -> {
            password.setText("");
            passphrase.setText("");
            renderList();
            if ("install".equals(req.optString("action"))) Ui.toast(this, "VPN установлен! Вернитесь назад и нажмите кнопку подключения.");
        });
        setBusy(false);
    }
}
