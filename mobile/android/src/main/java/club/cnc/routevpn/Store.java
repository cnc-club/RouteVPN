package club.cnc.routevpn;

import android.content.Context;
import android.security.keystore.KeyGenParameterSpec;
import android.security.keystore.KeyProperties;
import android.util.Base64;
import java.io.IOException;
import java.security.KeyStore;
import java.nio.charset.StandardCharsets;
import javax.crypto.Cipher;
import javax.crypto.KeyGenerator;
import javax.crypto.SecretKey;
import javax.crypto.spec.GCMParameterSpec;
import org.json.JSONObject;

final class Store {
    private static final String ALIAS = "RouteVPN.settings.v1";

    private static SecretKey key(boolean create) throws Exception {
        KeyStore store = KeyStore.getInstance("AndroidKeyStore");
        store.load(null);
        if (store.containsAlias(ALIAS)) return (SecretKey)store.getKey(ALIAS, null);
        if (!create) throw new IOException();
        KeyGenerator generator = KeyGenerator.getInstance("AES", "AndroidKeyStore");
        generator.init(new KeyGenParameterSpec.Builder(ALIAS,
                KeyProperties.PURPOSE_ENCRYPT | KeyProperties.PURPOSE_DECRYPT)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).build());
        return generator.generateKey();
    }

    static synchronized JSONObject read(Context context) throws Exception {
        String text = context.getSharedPreferences("vpn", 0).getString("sealed", null);
        if (text == null) return new JSONObject();
        byte[] packed = Base64.decode(text, Base64.NO_WRAP);
        Cipher cipher = Cipher.getInstance("AES/GCM/NoPadding");
        cipher.init(Cipher.DECRYPT_MODE, key(false), new GCMParameterSpec(128, packed, 0, 12));
        return new JSONObject(new String(cipher.doFinal(packed, 12, packed.length-12), StandardCharsets.UTF_8));
    }

    static synchronized void save(Context context, JSONObject json) throws Exception {
        Cipher cipher = Cipher.getInstance("AES/GCM/NoPadding");
        cipher.init(Cipher.ENCRYPT_MODE, key(true));
        byte[] data = cipher.doFinal(json.toString().getBytes(StandardCharsets.UTF_8));
        byte[] packed = new byte[12+data.length];
        if (cipher.getIV().length != 12) throw new IOException();
        System.arraycopy(cipher.getIV(), 0, packed, 0, 12);
        System.arraycopy(data, 0, packed, 12, data.length);
        if (!context.getSharedPreferences("vpn",0).edit()
                .putString("sealed",Base64.encodeToString(packed,Base64.NO_WRAP)).commit()) throw new IOException();
    }
}
