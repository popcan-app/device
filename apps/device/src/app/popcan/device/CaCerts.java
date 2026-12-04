package app.popcan.device;

import android.app.admin.DevicePolicyManager;
import android.content.Context;
import android.util.Log;
import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.NoSuchFileException;
import java.nio.file.Paths;

final class CaCerts {
    private CaCerts() {}

    static void approve(Context c) {
        try {
            DevicePolicyManager dpm = c.getSystemService(DevicePolicyManager.class);
            var m = DevicePolicyManager.class.getMethod("approveCaCert", String.class, int.class, boolean.class);
            for (String alias : Files.readAllLines(Paths.get("/dev/.popcan-ca-user"))) {
                if (!alias.isEmpty()) m.invoke(dpm, alias, 0, true);
            }
        } catch (NoSuchFileException e) {
            return;
        } catch (IOException | ReflectiveOperationException | RuntimeException e) {
            Log.e(App.TAG, "ca approve", e);
        }
    }
}
