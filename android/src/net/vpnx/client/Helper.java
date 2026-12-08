package net.vpnx.client;

import android.content.Context;
import org.json.JSONObject;
import java.io.*;
import java.nio.charset.StandardCharsets;

// The SSH credentials only cross private stdin/stdout pipes inside the app UID.
final class Helper implements Closeable {
    interface Trust { boolean confirm(String fingerprint) throws Exception; }
    private final Process process;
    Helper(Context ctx) throws IOException {
        process = new ProcessBuilder(ctx.getApplicationInfo().nativeLibraryDir + "/libvpnxhelper.so").start();
    }
    String request(JSONObject input, Trust trust) throws Exception {
        try (BufferedWriter writer = new BufferedWriter(new OutputStreamWriter(process.getOutputStream(),StandardCharsets.UTF_8));
             BufferedReader reader = new BufferedReader(new InputStreamReader(process.getInputStream(),StandardCharsets.UTF_8))) {
            writer.write(input.toString()); writer.newLine(); writer.flush();
            String line;
            while ((line=reader.readLine())!=null) {
                JSONObject event = new JSONObject(line);
                String kind=event.getString("event"), value=event.getString("value");
                if ("ok".equals(kind)) return value;
                if ("error".equals(kind)) throw new IOException(value);
                if (!"hostKey".equals(kind) || trust==null) throw new IOException("Некорректный ответ компонента VPNX");
                writer.write(Boolean.toString(trust.confirm(value))); writer.newLine(); writer.flush();
            }
            throw new IOException("Компонент VPNX завершился до получения результата");
        }
    }
    public void close() { process.destroyForcibly(); }
}
