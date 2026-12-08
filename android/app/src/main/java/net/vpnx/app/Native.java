package net.vpnx.app;

import android.content.Context;

import java.io.BufferedReader;
import java.io.File;
import java.io.IOException;
import java.io.InputStreamReader;
import java.io.OutputStream;
import java.nio.charset.StandardCharsets;

/** Runs the Go helper (libvpnx.so) shipped as a native library. */
final class Native {
    private Native() {}

    static String binary(Context c) {
        return new File(c.getApplicationInfo().nativeLibraryDir, "libvpnx.so").getAbsolutePath();
    }

    interface Lines {
        void line(String kind, String text);
    }

    /** Starts the helper with a JSON request on stdin; calls back for each "KIND text" line. Blocking. */
    static Process run(Context c, String cmd, String stdin, Lines out) throws IOException {
        ProcessBuilder pb = new ProcessBuilder(binary(c), cmd);
        pb.redirectErrorStream(true);
        Process p = pb.start();
        try (OutputStream os = p.getOutputStream()) {
            os.write(stdin.getBytes(StandardCharsets.UTF_8));
        }
        try (BufferedReader r = new BufferedReader(new InputStreamReader(p.getInputStream(), StandardCharsets.UTF_8))) {
            String l;
            while ((l = r.readLine()) != null) {
                int sp = l.indexOf(' ');
                if (sp > 0 && l.substring(0, sp).matches("LOG|RESULT|ERROR")) out.line(l.substring(0, sp), l.substring(sp + 1));
                else out.line("LOG", l);
            }
        }
        try {
            p.waitFor();
        } catch (InterruptedException ignored) {
        }
        return p;
    }
}
