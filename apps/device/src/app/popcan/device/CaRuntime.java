package app.popcan.device;

import android.app.admin.DevicePolicyManager;
import android.content.Context;
import java.io.ByteArrayInputStream;
import java.nio.file.NoSuchFileException;
import java.nio.file.Paths;
import java.security.MessageDigest;
import java.security.cert.CertificateException;
import java.security.cert.CertificateFactory;
import java.security.cert.X509Certificate;
import java.util.Collection;
import java.util.HashSet;
import java.util.List;
import java.util.Locale;
import java.util.Set;
import org.json.JSONArray;
import org.json.JSONObject;

final class CaRuntime {
    private static final int MAX_PEM = 64 * 1024;
    private static final int MAX_USER = 64;

    private CaRuntime() {}

    private static X509Certificate parse(byte[] der) throws CertificateException {
        return (X509Certificate) CertificateFactory.getInstance("X.509").generateCertificate(new ByteArrayInputStream(der));
    }

    private static String hashOld(X509Certificate c) throws Exception {
        byte[] md5 = MessageDigest.getInstance("MD5").digest(c.getSubjectX500Principal().getEncoded());
        long h = (md5[0] & 0xffL) | (md5[1] & 0xffL) << 8 | (md5[2] & 0xffL) << 16 | (md5[3] & 0xffL) << 24;
        return String.format(Locale.ROOT, "%08x", h);
    }

    private static Set<String> bootHashes() {
        Set<String> out = new HashSet<>();
        try {
            for (String a : java.nio.file.Files.readAllLines(Paths.get("/dev/.popcan-ca-user"))) {
                if (a.startsWith("user:")) out.add(a.substring(5, a.lastIndexOf('.') > 5 ? a.lastIndexOf('.') : a.length()));
            }
        } catch (NoSuchFileException e) {
            return out;
        } catch (Exception ignored) {
        }
        return out;
    }

    private static JSONObject describe(X509Certificate c, byte[] der, Set<String> boot) throws Exception {
        String hash = hashOld(c);
        return new JSONObject().put("sha256", Uploads.hex(MessageDigest.getInstance("SHA-256").digest(der)))
                .put("subject", c.getSubjectX500Principal().getName()).put("issuer", c.getIssuerX500Principal().getName())
                .put("notBefore", c.getNotBefore().getTime()).put("notAfter", c.getNotAfter().getTime())
                .put("hash", hash).put("source", boot.contains(hash) ? "boot" : "runtime");
    }

    private static List<byte[]> installed(DevicePolicyManager dpm) {
        return dpm.getInstalledCaCerts(null);
    }

    static JSONObject list(Context c) throws Exception {
        DevicePolicyManager dpm = c.getSystemService(DevicePolicyManager.class);
        Set<String> boot = bootHashes();
        JSONArray a = new JSONArray();
        for (byte[] der : installed(dpm)) {
            try {
                a.put(describe(parse(der), der, boot));
            } catch (CertificateException ignored) {
            }
        }
        return new JSONObject().put("certificates", a);
    }

    static JSONObject add(Context c, JSONObject p) throws Exception {
        String pem = Limits.text(p, "pem");
        if (pem.length() > MAX_PEM) throw new Server.Failure("bad_params", "pem is too long");
        X509Certificate cert;
        try {
            Collection<? extends java.security.cert.Certificate> all = CertificateFactory.getInstance("X.509")
                    .generateCertificates(new ByteArrayInputStream(pem.replace("\\n", "\n").getBytes(java.nio.charset.StandardCharsets.US_ASCII)));
            if (all.size() != 1) throw new Server.Failure("bad_params", "pem must hold exactly one certificate");
            cert = (X509Certificate) all.iterator().next();
        } catch (CertificateException e) {
            throw new Server.Failure("bad_params", "not a PEM certificate");
        }
        if (cert.getBasicConstraints() < 0) throw new Server.Failure("bad_params", "not a CA certificate");
        DevicePolicyManager dpm = c.getSystemService(DevicePolicyManager.class);
        if (installed(dpm).size() >= MAX_USER) throw new Server.Failure("rejected", "at most " + MAX_USER + " user CAs");
        byte[] der = cert.getEncoded();
        if (!dpm.installCaCert(null, der)) throw new Server.Failure("rejected", "the certificate was not installed");
        String hash = hashOld(cert);
        var approve = DevicePolicyManager.class.getMethod("approveCaCert", String.class, int.class, boolean.class);
        int same = 0;
        for (byte[] d : installed(dpm)) {
            try {
                if (hashOld(parse(d)).equals(hash)) same++;
            } catch (CertificateException ignored) {
            }
        }
        for (int i = 0; i < Math.max(1, same); i++) approve.invoke(dpm, "user:" + hash + "." + i, 0, true);
        return describe(cert, der, bootHashes());
    }

    static JSONObject remove(Context c, JSONObject p) throws Exception {
        String sha = Limits.id(p, "sha256").toLowerCase(Locale.ROOT);
        DevicePolicyManager dpm = c.getSystemService(DevicePolicyManager.class);
        Set<String> boot = bootHashes();
        for (byte[] der : installed(dpm)) {
            if (!Uploads.hex(MessageDigest.getInstance("SHA-256").digest(der)).equals(sha)) continue;
            X509Certificate cert = parse(der);
            if (boot.contains(hashOld(cert))) throw new Server.Failure("rejected", "it comes from POPCAN_CA_CERTS; remove it there");
            dpm.uninstallCaCert(null, der);
            return describe(cert, der, boot);
        }
        throw new Server.Failure("not_found", "no user CA with that SHA-256");
    }
}
