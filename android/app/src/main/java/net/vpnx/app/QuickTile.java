package net.vpnx.app;

import android.app.PendingIntent;
import android.content.Intent;
import android.net.VpnService;
import android.service.quicksettings.Tile;
import android.service.quicksettings.TileService;

/** Quick settings tile: one tap connect / disconnect. */
public class QuickTile extends TileService {
    private final VpnState.Listener l = this::update;

    @Override
    public void onStartListening() {
        VpnState.listen(l);
        update();
    }

    @Override
    public void onStopListening() {
        VpnState.unlisten(l);
    }

    private void update() {
        Tile t = getQsTile();
        if (t == null) return;
        VpnState.Status s = VpnState.status;
        t.setState(s == VpnState.Status.ON || s == VpnState.Status.CONNECTING ? Tile.STATE_ACTIVE : Tile.STATE_INACTIVE);
        t.setLabel("VPNX");
        t.setSubtitle(s == VpnState.Status.ON ? VpnState.serverName : s == VpnState.Status.CONNECTING ? "Подключение…" : "Отключено");
        t.updateTile();
    }

    @SuppressWarnings("deprecation")
    private void startActivityAndCollapseLegacy(Intent i) {
        startActivityAndCollapse(i);
    }

    @Override
    public void onClick() {
        VpnState.Status s = VpnState.status;
        if (s == VpnState.Status.ON || s == VpnState.Status.CONNECTING) {
            VpnxService.stop(this);
        } else if (VpnService.prepare(this) == null && new Store(this).selected() != null) {
            VpnxService.start(this);
        } else {
            Intent i = new Intent(this, MainActivity.class).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
            if (android.os.Build.VERSION.SDK_INT >= 34) {
                startActivityAndCollapse(PendingIntent.getActivity(this, 0, i, PendingIntent.FLAG_IMMUTABLE));
            } else {
                startActivityAndCollapseLegacy(i);
            }
        }
    }
}
