package app.popcan.device;

import android.graphics.Bitmap;
import android.hardware.display.DisplayManager;
import android.util.Base64;
import android.view.Display;
import java.io.ByteArrayOutputStream;
import org.json.JSONObject;

final class Screenshots {
    private static final int MAX_SIDE = 4096;

    private Screenshots() {}

    static JSONObject take(JSONObject p) throws Exception {
        if (!p.has("id")) throw new Server.Failure("bad_params", "id is required");
        int id = p.optInt("id", -1);
        String format = p.optString("format", "png");
        if (!format.equals("png") && !format.equals("jpeg")) throw new Server.Failure("bad_params", "format: png or jpeg");
        int quality = p.optInt("quality", 80);
        if (quality < 1 || quality > 100) throw new Server.Failure("bad_params", "quality: 1 to 100");
        int max = p.has("maxSide") ? p.optInt("maxSide", 0) : p.optInt("maxSize", 0);
        if (max < 0 || max > MAX_SIDE) throw new Server.Failure("bad_params", "maxSide: 0 to " + MAX_SIDE);
        Bitmap b = scale(capture(id), max);
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        if (format.equals("png")) b.compress(Bitmap.CompressFormat.PNG, 100, out);
        else b.compress(Bitmap.CompressFormat.JPEG, quality, out);
        return new JSONObject().put("id", id).put("width", b.getWidth()).put("height", b.getHeight()).put("format", format)
                .put(format, Base64.encodeToString(out.toByteArray(), Base64.NO_WRAP));
    }

    static Bitmap capture(int id) throws Exception {
        if (Displays.owns(id)) return Displays.frame(id);
        if (id == Display.DEFAULT_DISPLAY) return Ui.screenshot();
        App a = App.instance;
        if (a != null && a.getSystemService(DisplayManager.class).getDisplay(id) != null) {
            throw new Server.Failure("unsupported", "display " + id + " is neither the main screen nor a Popcan display");
        }
        throw new Server.Failure("not_found", "no display " + id);
    }

    static Bitmap scale(Bitmap b, int max) {
        if (max <= 0 || Math.max(b.getWidth(), b.getHeight()) <= max) return b;
        float k = (float) max / Math.max(b.getWidth(), b.getHeight());
        return Bitmap.createScaledBitmap(b, Math.max(1, Math.round(b.getWidth() * k)), Math.max(1, Math.round(b.getHeight() * k)), true);
    }
}
