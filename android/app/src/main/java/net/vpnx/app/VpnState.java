package net.vpnx.app;

import android.os.Handler;
import android.os.Looper;

import java.text.SimpleDateFormat;
import java.util.ArrayList;
import java.util.Date;
import java.util.List;
import java.util.Locale;
import java.util.concurrent.CopyOnWriteArrayList;

/** Process-wide tunnel state shared between the service and the UI. */
final class VpnState {
    enum Status { OFF, CONNECTING, ON, ERROR }

    interface Listener {
        void changed();
    }

    static volatile Status status = Status.OFF;
    static volatile String error = "";
    static volatile long since;
    static volatile String serverName = "";
    private static final List<String> logs = new ArrayList<>();
    private static final CopyOnWriteArrayList<Listener> listeners = new CopyOnWriteArrayList<>();
    private static final Handler main = new Handler(Looper.getMainLooper());

    private VpnState() {}

    static void set(Status s, String err) {
        status = s;
        error = err == null ? "" : err;
        since = s == Status.ON ? System.currentTimeMillis() : 0;
        notifyAll0();
    }

    static void log(String s) {
        String line = new SimpleDateFormat("HH:mm:ss ", Locale.US).format(new Date()) + s;
        synchronized (logs) {
            logs.add(line);
            if (logs.size() > 400) logs.subList(0, logs.size() - 400).clear();
        }
        notifyAll0();
    }

    static String logs() {
        synchronized (logs) {
            return String.join("\n", logs);
        }
    }

    static void listen(Listener l) {
        listeners.add(l);
    }

    static void unlisten(Listener l) {
        listeners.remove(l);
    }

    private static void notifyAll0() {
        main.post(() -> {
            for (Listener l : listeners) l.changed();
        });
    }
}
