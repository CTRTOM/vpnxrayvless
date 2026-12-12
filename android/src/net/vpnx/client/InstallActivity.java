package net.vpnx.client;

import android.app.*;
import android.content.*;
import android.os.Bundle;
import android.text.InputType;
import android.view.WindowManager;
import android.widget.*;
import java.io.*;
import java.nio.charset.StandardCharsets;
import java.util.concurrent.*;
import org.json.JSONObject;

public final class InstallActivity extends Activity {
    private EditText ip, port, password, sni;
    private Button start, keyButton;
    private TextView status;
    private String key = "";
    private Helper helper;
    private boolean closed;

    public void onCreate(Bundle state) {
        Ui.prepare(this);
        super.onCreate(state);
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_SECURE);
        ScrollView scroll = new ScrollView(this);
        LinearLayout form = new LinearLayout(this);
        form.setOrientation(LinearLayout.VERTICAL);
        int pad = (int) (20 * getResources().getDisplayMetrics().density);
        scroll.addView(form);
        setContentView(scroll);
        Ui.applySystemBarPadding(form, pad);
        TextView title = new TextView(this); title.setTextSize(24); title.setText("Установка на VPS"); form.addView(title);
        TextView info = new TextView(this); info.setText("Debian 12+ / Ubuntu 22.04+ · вход по SSH от root · VLESS REALITY 443/TCP"); form.addView(info);
        ip = field(form, "Публичный IPv4 сервера", InputType.TYPE_CLASS_PHONE);
        port = field(form, "Порт SSH", InputType.TYPE_CLASS_NUMBER); port.setText("22");
        password = field(form, "Пароль root или парольная фраза ключа", InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_PASSWORD);
        password.setSaveEnabled(false);
        sni = field(form, "SNI маскировки REALITY (необязательно)", InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_URI);
        sni.setHint("www.samsung.com");
        keyButton = new Button(this); keyButton.setText("Выбрать приватный SSH-ключ"); form.addView(keyButton);
        keyButton.setOnClickListener(v -> {
            if (!key.isEmpty()) { key = ""; keyButton.setText("Выбрать приватный SSH-ключ"); return; }
            startActivityForResult(new Intent(Intent.ACTION_OPEN_DOCUMENT).setType("*/*").addCategory(Intent.CATEGORY_OPENABLE), 1);
        });
        start = new Button(this); start.setText("Установить на VPS"); form.addView(start); start.setOnClickListener(v -> install());
        status = new TextView(this); form.addView(status);
    }

    private EditText field(LinearLayout form, String label, int type) {
        TextView name = new TextView(this); name.setText(label); form.addView(name);
        EditText text = new EditText(this); text.setSingleLine(true); text.setInputType(type); form.addView(text); return text;
    }

    protected void onActivityResult(int code, int result, Intent data) {
        super.onActivityResult(code, result, data);
        if (code != 1 || result != RESULT_OK || data == null || data.getData() == null) return;
        try (InputStream in = getContentResolver().openInputStream(data.getData())) {
            ByteArrayOutputStream buf = new ByteArrayOutputStream(); byte[] part = new byte[4096]; int n;
            while ((n = in.read(part)) != -1) { if (buf.size() + n > 131072) throw new IOException(); buf.write(part, 0, n); }
            key = new String(buf.toByteArray(), StandardCharsets.UTF_8);
            keyButton.setText("SSH-ключ выбран · убрать");
        } catch (Exception e) { status.setText("Не удалось прочитать файл приватного ключа"); }
    }

    private void busy(boolean yes) {
        start.setEnabled(!yes); ip.setEnabled(!yes); port.setEnabled(!yes);
        password.setEnabled(!yes); sni.setEnabled(!yes); keyButton.setEnabled(!yes);
    }

    private boolean confirm(String host, String fp) throws Exception {
        CompletableFuture<Boolean> answer = new CompletableFuture<>();
        runOnUiThread(() -> {
            if (closed) { answer.complete(false); return; }
            new AlertDialog.Builder(this).setTitle("Ключ SSH-сервера")
                .setMessage(host + "\n\n" + fp + "\n\nСверьте отпечаток с консолью VPS. Он совпадает?")
                .setPositiveButton("Совпадает", (d, w) -> answer.complete(true))
                .setNegativeButton("Отмена", (d, w) -> answer.complete(false))
                .setOnCancelListener(d -> answer.complete(false)).show();
        });
        return answer.get(110, TimeUnit.SECONDS);
    }

    private Thread job;

    private void install() {
        final JSONObject login = new JSONObject(); final String addr = ip.getText().toString().trim();
        try {
            login.put("IP", addr)
                .put("Port", Integer.parseInt(port.getText().toString().trim()))
                .put("Password", password.getText().toString())
                .put("Key", key)
                .put("SNI", sni.getText().toString().trim());
            helper = new Helper(this);
        } catch (Exception e) { status.setText("Проверьте порт SSH и доступность установщика"); return; }
        busy(true); status.setText("Подключение и установка. Оставьте экран открытым…");
        final Helper running = helper;
        job = new Thread(() -> {
            try (Helper h = running) {
                String uri = h.request(new JSONObject().put("mode", "install").put("login", login),
                    fp -> confirm(addr + ":" + login.getInt("Port"), fp));
                new Profile(uri);
                runOnUiThread(() -> {
                    if (closed) return;
                    getSharedPreferences("vpn", MODE_PRIVATE).edit().putString("profile", uri).apply();
                    setResult(RESULT_OK); finish();
                });
            } catch (Exception e) {
                runOnUiThread(() -> { if (!closed) { status.setText("Установка: " + e.getMessage()); busy(false); } });
            }
        });
        job.start();
    }

    protected void onDestroy() {
        closed = true; if (helper != null) helper.close(); if (job != null) job.interrupt();
        super.onDestroy();
    }
}
