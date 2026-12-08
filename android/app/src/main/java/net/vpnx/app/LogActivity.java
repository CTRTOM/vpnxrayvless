package net.vpnx.app;

import android.app.Activity;
import android.content.ClipData;
import android.content.ClipboardManager;
import android.graphics.Typeface;
import android.os.Bundle;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.TextView;

public class LogActivity extends Activity {
    private TextView t;
    private final VpnState.Listener l = () -> t.setText(VpnState.logs());

    @Override
    protected void onCreate(Bundle b) {
        super.onCreate(b);
        LinearLayout col = Ui.screen(this, "Журнал", true);
        Button copy = Ui.button(this, "Копировать", false);
        copy.setOnClickListener(v -> {
            getSystemService(ClipboardManager.class).setPrimaryClip(ClipData.newPlainText("log", VpnState.logs()));
            Ui.toast(this, "Скопировано");
        });
        col.addView(copy, Ui.mb(this, 12));
        t = Ui.text(this, "", 12, Ui.TEXT);
        t.setTypeface(Typeface.MONOSPACE);
        t.setTextIsSelectable(true);
        col.addView(t);
    }

    @Override
    protected void onResume() {
        super.onResume();
        VpnState.listen(l);
        l.changed();
    }

    @Override
    protected void onPause() {
        VpnState.unlisten(l);
        super.onPause();
    }
}
