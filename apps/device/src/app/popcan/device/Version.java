package app.popcan.device;

import android.os.Build;
import java.io.File;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.util.regex.Pattern;
import org.json.JSONObject;

final class Version {
    private static final File FILE = new File("/system/etc/popcan/version");
    private static final Pattern VALID = Pattern.compile("[A-Za-z0-9._+-]{1,64}");

    private Version() {}

    static String image() {
        try {
            String v = new String(Files.readAllBytes(FILE.toPath()), StandardCharsets.UTF_8).trim();
            if (VALID.matcher(v).matches()) return v;
        } catch (Exception ignored) {
        }
        return "dev";
    }

    static JSONObject describe() throws org.json.JSONException {
        return new JSONObject().put("version", image()).put("android", Build.VERSION.RELEASE).put("sdk", Build.VERSION.SDK_INT);
    }
}
