package net.vpnx.client;

import android.app.Activity;
import android.graphics.Insets;
import android.view.View;
import android.view.Window;
import android.view.WindowInsets;

final class Ui {
    static void prepare(Activity activity) {
        activity.requestWindowFeature(Window.FEATURE_NO_TITLE);
    }

    static void applySystemBarPadding(View root, int basePad) {
        root.setPadding(basePad, basePad, basePad, basePad);
        root.setOnApplyWindowInsetsListener((v, insets) -> {
            Insets bars = insets.getInsets(WindowInsets.Type.systemBars() | WindowInsets.Type.displayCutout());
            v.setPadding(basePad + bars.left, basePad + bars.top, basePad + bars.right, basePad + bars.bottom);
            return insets;
        });
        root.requestApplyInsets();
    }
}
