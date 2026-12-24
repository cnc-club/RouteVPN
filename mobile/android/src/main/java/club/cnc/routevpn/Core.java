package club.cnc.routevpn;

import android.content.Context;
import java.io.*;
import java.nio.charset.StandardCharsets;
import java.util.concurrent.*;
import java.util.concurrent.atomic.AtomicBoolean;
import org.json.JSONObject;

final class Core {
    private static final ScheduledExecutorService watchdog =
            Executors.newSingleThreadScheduledExecutor(task -> {
                Thread thread = new Thread(task, "VPN watchdog");
                thread.setDaemon(true);
                return thread;
            });
    private final AtomicBoolean closing = new AtomicBoolean();
    private final Process child;
    private final DataInputStream input;
    private final DataOutputStream output;

    Core(Context ctx, String mode) throws Exception {
        File binary = new File(ctx.getApplicationInfo().nativeLibraryDir, "libroutevpn.so");
        ProcessBuilder builder = new ProcessBuilder(binary.getAbsolutePath(), mode);
        builder.environment().put("TMPDIR",ctx.getCacheDir().getAbsolutePath());
        builder.redirectError(new File("/dev/null"));
        child = builder.start();
        input = new DataInputStream(new BufferedInputStream(child.getInputStream(),65536));
        output = new DataOutputStream(new BufferedOutputStream(child.getOutputStream(),65536));
    }

    synchronized void send(byte[] data,int length) throws IOException {
        if (closing.get() || length > 1048576) throw new IOException();
        output.writeInt(length);
        output.write(data,0,length);
        output.flush();
    }
    void config(JSONObject json) throws IOException {
        byte[] bytes = json.toString().getBytes(StandardCharsets.UTF_8);
        send(bytes,bytes.length);
    }
    void update(String rules) throws IOException {
        byte[] bytes = ("\0"+rules).getBytes(StandardCharsets.UTF_8);
        send(bytes,bytes.length);
    }
    byte[] receive() throws IOException {
        return receive(65535);
    }
    private byte[] receive(int limit) throws IOException {
        int n = input.readInt();
        if (n<=0 || n>limit) throw new IOException();
        byte[] data = new byte[n];
        input.readFully(data);
        return data;
    }
    boolean connect(JSONObject config) throws IOException {
        // Also bound startup if the worker stalls before opening the HTTPS request.
        ScheduledFuture<?> timeout = killAfter(20);
        try {
            config(config);
            byte[] response = receive();
            return response.length == 1 && response[0] == 1;
        } finally { timeout.cancel(false); }
    }
    static boolean validate(Context ctx,JSONObject config) throws Exception {
        Core core = new Core(ctx, "check");
        ScheduledFuture<?> timeout = core.killAfter(10);
        try {
            core.config(config);
            return core.receive()[0] == 1;
        } finally { timeout.cancel(false); core.stop(); }
    }
    static String rules(Context ctx, String text) throws Exception {
        if (text.trim().isEmpty()) return "";
        byte[] data = text.getBytes(StandardCharsets.UTF_8);
        if (data.length > 512 * 1024) throw new IllegalArgumentException(RouteText.t("Список больше 512 КБ."));
        Core core = new Core(ctx, "rules");
        ScheduledFuture<?> timeout = core.killAfter(10);
        try {
            core.send(data, data.length);
            byte[] response = core.receive(512 * 1024 + 1);
            String value = new String(response, 1, response.length - 1, StandardCharsets.UTF_8);
            if (response[0] == 3) throw new IllegalArgumentException(value);
            if (response[0] != 1 || value.isEmpty()) throw new IOException();
            return value;
        } finally { timeout.cancel(false); core.stop(); }
    }
    private ScheduledFuture<?> killAfter(int seconds) {
        return watchdog.schedule(() -> {
            if (child.isAlive()) child.destroyForcibly();
        }, seconds, TimeUnit.SECONDS);
    }

    // Neither a blocked pipe nor the graceful shutdown of the Go worker
    // should delay closing the VPN interface on the main thread.
    void stop() {
        if (!closing.compareAndSet(false, true)) return;
        ScheduledFuture<?> timeout = killAfter(2);
        new Thread(() -> {
            try {
                synchronized (this) { output.close(); }
                child.waitFor();
            } catch (Exception ignored) {
                child.destroyForcibly();
            } finally {
                timeout.cancel(false);
                try { input.close(); } catch (IOException ignored) {}
            }
        }, "VPN shutdown").start();
    }
}
