package net.vpnx.app;

import android.app.Activity;
import android.content.Context;
import android.content.res.ColorStateList;
import android.graphics.Color;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.graphics.drawable.RippleDrawable;
import android.text.InputType;
import android.util.TypedValue;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.widget.Button;
import android.widget.CheckBox;
import android.widget.EditText;
import android.widget.ImageButton;
import android.widget.LinearLayout;
import android.widget.RadioButton;
import android.widget.ScrollView;
import android.widget.TextView;
import android.widget.Toast;

/** Small helpers to build the dark UI in code. */
final class Ui {
    static final int BG = 0xFF0F1218, PANEL = 0xFF171B24, PANEL2 = 0xFF1E2330, LINE = 0xFF2A3040;
    static final int TEXT = 0xFFE7EAF0, MUTED = 0xFF8A93A6, ACCENT = 0xFF4F8CFF, OK = 0xFF2ECC71,
            WARN = 0xFFF5A524, ERR = 0xFFFF5D5D;

    private Ui() {}

    static int dp(Context c, float v) {
        return (int) TypedValue.applyDimension(TypedValue.COMPLEX_UNIT_DIP, v, c.getResources().getDisplayMetrics());
    }

    static GradientDrawable rounded(Context c, int color, float radius, int stroke) {
        GradientDrawable g = new GradientDrawable();
        g.setColor(color);
        g.setCornerRadius(dp(c, radius));
        if (stroke != 0) g.setStroke(dp(c, 1), stroke);
        return g;
    }

    static LinearLayout vbox(Context c) {
        LinearLayout l = new LinearLayout(c);
        l.setOrientation(LinearLayout.VERTICAL);
        return l;
    }

    static LinearLayout hbox(Context c) {
        LinearLayout l = new LinearLayout(c);
        l.setOrientation(LinearLayout.HORIZONTAL);
        l.setGravity(Gravity.CENTER_VERTICAL);
        return l;
    }

    /** Screen with a title bar and a scrollable column. Returns the column. */
    static LinearLayout screen(Activity a, String title, boolean back) {
        LinearLayout root = vbox(a);
        root.setBackgroundColor(BG);
        root.setFitsSystemWindows(true);
        LinearLayout bar = hbox(a);
        bar.setPadding(dp(a, 8), dp(a, 10), dp(a, 16), dp(a, 10));
        if (back) {
            TextView b = new TextView(a);
            b.setText("←");
            b.setTextSize(24);
            b.setTextColor(TEXT);
            b.setPadding(dp(a, 12), 0, dp(a, 12), dp(a, 2));
            b.setOnClickListener(v -> a.finish());
            bar.addView(b);
        } else {
            bar.setPadding(dp(a, 20), dp(a, 14), dp(a, 16), dp(a, 10));
        }
        TextView t = new TextView(a);
        t.setText(title);
        t.setTextSize(20);
        t.setTypeface(Typeface.DEFAULT_BOLD);
        t.setTextColor(TEXT);
        bar.addView(t, new LinearLayout.LayoutParams(0, -2, 1));
        root.addView(bar);
        ScrollView sv = new ScrollView(a);
        sv.setFillViewport(true);
        LinearLayout col = vbox(a);
        col.setPadding(dp(a, 16), dp(a, 4), dp(a, 16), dp(a, 24));
        sv.addView(col);
        root.addView(sv, new LinearLayout.LayoutParams(-1, 0, 1));
        a.setContentView(root);
        return col;
    }

    static LinearLayout card(Context c) {
        LinearLayout l = vbox(c);
        l.setBackground(rounded(c, PANEL, 14, LINE));
        int p = dp(c, 16);
        l.setPadding(p, p, p, p);
        return l;
    }

    static LinearLayout.LayoutParams mb(Context c, int bottomDp) {
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(-1, -2);
        lp.bottomMargin = dp(c, bottomDp);
        return lp;
    }

    static TextView text(Context c, String s, float size, int color) {
        TextView t = new TextView(c);
        t.setText(s);
        t.setTextSize(size);
        t.setTextColor(color);
        return t;
    }

    static TextView header(Context c, String s) {
        TextView t = text(c, s.toUpperCase(), 12, MUTED);
        t.setTypeface(Typeface.DEFAULT_BOLD);
        t.setLetterSpacing(0.06f);
        t.setPadding(dp(c, 4), dp(c, 18), 0, dp(c, 8));
        return t;
    }

    static Button button(Context c, String s, boolean primary) {
        Button b = new Button(c);
        b.setText(s);
        b.setAllCaps(false);
        b.setTextSize(15);
        b.setTextColor(primary ? Color.WHITE : TEXT);
        b.setStateListAnimator(null);
        GradientDrawable bg = rounded(c, primary ? ACCENT : PANEL2, 10, primary ? 0 : LINE);
        b.setBackground(new RippleDrawable(ColorStateList.valueOf(0x33FFFFFF), bg, null));
        b.setPadding(dp(c, 16), dp(c, 10), dp(c, 16), dp(c, 10));
        b.setMinHeight(dp(c, 46));
        return b;
    }

    static Button danger(Context c, String s) {
        Button b = button(c, s, false);
        b.setTextColor(0xFFFF9A9A);
        b.setBackground(new RippleDrawable(ColorStateList.valueOf(0x33FFFFFF), rounded(c, 0xFF3A1D22, 10, 0xFF5A2A30), null));
        return b;
    }

    static EditText input(Context c, String hint, boolean multiline) {
        EditText e = new EditText(c);
        e.setHint(hint);
        e.setHintTextColor(0xFF5D667A);
        e.setTextColor(TEXT);
        e.setTextSize(15);
        e.setBackground(rounded(c, PANEL2, 10, LINE));
        int p = dp(c, 12);
        e.setPadding(p, p, p, p);
        if (multiline) {
            e.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_FLAG_MULTI_LINE | InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS);
            e.setMinLines(4);
            e.setGravity(Gravity.TOP | Gravity.START);
            e.setTypeface(Typeface.MONOSPACE);
            e.setTextSize(13);
        } else {
            e.setSingleLine(true);
            e.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS);
        }
        return e;
    }

    static LinearLayout field(Context c, String label, View v) {
        LinearLayout l = vbox(c);
        TextView t = text(c, label, 12, MUTED);
        t.setPadding(dp(c, 2), 0, 0, dp(c, 4));
        l.addView(t);
        l.addView(v, new LinearLayout.LayoutParams(-1, -2));
        l.setLayoutParams(mb(c, 12));
        return l;
    }

    static CheckBox check(Context c, String title, String sub) {
        CheckBox cb = new CheckBox(c);
        cb.setText(sub == null ? title : title + "\n" + sub);
        cb.setTextColor(TEXT);
        cb.setTextSize(15);
        cb.setButtonTintList(ColorStateList.valueOf(ACCENT));
        cb.setBackground(rounded(c, PANEL2, 10, LINE));
        cb.setPadding(dp(c, 8), dp(c, 10), dp(c, 12), dp(c, 10));
        return cb;
    }

    static RadioButton radio(Context c, String title, String sub) {
        RadioButton r = new RadioButton(c);
        r.setText(sub == null ? title : title + "\n" + sub);
        r.setTextColor(TEXT);
        r.setTextSize(15);
        r.setButtonTintList(ColorStateList.valueOf(ACCENT));
        r.setBackground(rounded(c, PANEL2, 10, LINE));
        r.setPadding(dp(c, 8), dp(c, 10), dp(c, 12), dp(c, 10));
        return r;
    }

    static void toast(Context c, String s) {
        Toast.makeText(c, s, Toast.LENGTH_LONG).show();
    }

    static View gap(Context c, int h) {
        View v = new View(c);
        v.setLayoutParams(new ViewGroup.LayoutParams(1, dp(c, h)));
        return v;
    }
}
