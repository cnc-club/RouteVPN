package club.cnc.routevpn;

import android.content.Context;
import java.io.*;
import java.nio.charset.StandardCharsets;
import java.util.concurrent.TimeUnit;
import org.json.JSONObject;

final class Core {
    private final Process child;
    private final DataInputStream input;
    private final DataOutputStream output;

    Core(Context ctx, boolean validate) throws Exception {
        File binary = new File(ctx.getApplicationInfo().nativeLibraryDir, "libroutevpn.so");
        ProcessBuilder builder = new ProcessBuilder(binary.getAbsolutePath(),validate ? "check" : "run");
        builder.environment().put("TMPDIR",ctx.getCacheDir().getAbsolutePath());
        builder.redirectError(new File("/dev/null"));
        child = builder.start();
        input = new DataInputStream(new BufferedInputStream(child.getInputStream(),65536));
        output = new DataOutputStream(new BufferedOutputStream(child.getOutputStream(),65536));
    }

    synchronized void send(byte[] data,int length) throws IOException {
        if (length > 1048576) throw new IOException();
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
        int n = input.readInt();
        if (n<=0 || n>65535) throw new IOException();
        byte[] data = new byte[n];
        input.readFully(data);
        return data;
    }
    static boolean validate(Context ctx,JSONObject config) throws Exception {
        Core core = new Core(ctx,true);
        try {
            core.config(config);
            if (!core.child.waitFor(10,TimeUnit.SECONDS)) throw new IOException();
            return core.receive()[0] == 1;
        } finally { core.close(); }
    }
    void close() {
        try { output.close(); } catch (Exception ignored) {}
        try {
            if (!child.waitFor(2,TimeUnit.SECONDS)) child.destroyForcibly();
        } catch (Exception ignored) { child.destroy(); }
        try {input.close();} catch (Exception ignored) {}
    }
}
