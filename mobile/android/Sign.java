import com.android.apksig.ApkSigner;
import com.android.apksig.ApkVerifier;
import java.io.*;
import java.nio.file.*;
import java.security.*;
import java.security.cert.X509Certificate;
import java.util.*;

public final class Sign {
    public static void main(String[] args) throws Exception {
        Path keyDir=Paths.get(args[0]);
        char[] password=Files.readString(keyDir.resolve("password")).trim().toCharArray();
        KeyStore ks=KeyStore.getInstance("PKCS12");
        try(InputStream stream=Files.newInputStream(keyDir.resolve("signing.p12"))) {ks.load(stream,password);}
        X509Certificate certificate=(X509Certificate)ks.getCertificate("routevpn");
        PrivateKey key=(PrivateKey)ks.getKey("routevpn",password);
        ApkSigner.SignerConfig signer=new ApkSigner.SignerConfig.Builder("RouteVPN", key,List.of(certificate)).build();
        File apk=new File(args[2]);
        new ApkSigner.Builder(List.of(signer)).setInputApk(new File(args[1])).setOutputApk(apk)
                .setV1SigningEnabled(false).setV2SigningEnabled(true).setV3SigningEnabled(true)
                .setV4SigningEnabled(false).setMinSdkVersion(28).build().sign();
        // Check both schemes, including the v2-only Android 7/8 verifier.
        ApkVerifier.Result result=new ApkVerifier.Builder(apk).setMinCheckedPlatformVersion(24).build().verify();
        if(!result.isVerified() || !result.isVerifiedUsingV2Scheme() || !result.isVerifiedUsingV3Scheme()
                || !result.getSignerCertificates().equals(List.of(certificate)))throw new IOException(result.getAllErrors()+" v2="+result.isVerifiedUsingV2Scheme()+" v3="+result.isVerifiedUsingV3Scheme());
        System.out.println("Verified APK v2 + v3. Signing certificate SHA-256 "+
            HexFormat.of().formatHex(MessageDigest.getInstance("SHA-256").digest(certificate.getEncoded())));
    }
}
