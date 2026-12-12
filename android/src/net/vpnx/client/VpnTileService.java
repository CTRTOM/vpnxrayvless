package net.vpnx.client;

import android.app.PendingIntent;
import android.content.Intent;
import android.net.VpnService;
import android.os.Build;
import android.service.quicksettings.Tile;
import android.service.quicksettings.TileService;

public final class VpnTileService extends TileService {
    private final Runnable onChange = this::syncTile;

    public void onStartListening() {
        super.onStartListening();
        Tunnel.addListener(onChange);
        syncTile();
    }

    public void onStopListening() {
        Tunnel.removeListener(onChange);
        super.onStopListening();
    }

    public void onClick() {
        super.onClick();
        if (Tunnel.isActive()) {
            startService(new Intent(this, Tunnel.class).setAction(Tunnel.ACTION_STOP));
            return;
        }
        boolean dpi = getSharedPreferences("vpn", MODE_PRIVATE).getBoolean("dpi_enabled", false);
        String uri = getSharedPreferences("vpn", MODE_PRIVATE).getString("profile", "");
        if ((uri.isEmpty() && !dpi) || VpnService.prepare(this) != null) {
            Intent open = new Intent(this, MainActivity.class).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
            if (Build.VERSION.SDK_INT >= 34) {
                PendingIntent pi = PendingIntent.getActivity(this, 0, open, PendingIntent.FLAG_IMMUTABLE);
                startActivityAndCollapse(pi);
            } else {
                startActivityAndCollapse(open);
            }
            return;
        }
        startForegroundService(new Intent(this, Tunnel.class));
    }

    private void syncTile() {
        Tile tile = getQsTile();
        if (tile == null) return;
        boolean dpi = getSharedPreferences("vpn", MODE_PRIVATE).getBoolean("dpi_enabled", false);
        String uri = getSharedPreferences("vpn", MODE_PRIVATE).getString("profile", "");
        if (uri.isEmpty() && !dpi) {
            tile.setState(Tile.STATE_UNAVAILABLE);
        } else if (Tunnel.isActive()) {
            tile.setState(Tile.STATE_ACTIVE);
        } else {
            tile.setState(Tile.STATE_INACTIVE);
        }
        tile.setSubtitle(Tunnel.status);
        tile.updateTile();
    }
}
