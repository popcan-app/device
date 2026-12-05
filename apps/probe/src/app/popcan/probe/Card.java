package app.popcan.probe;

import android.nfc.cardemulation.HostApduService;
import android.os.Bundle;
import android.util.Log;
import java.nio.charset.StandardCharsets;

public class Card extends HostApduService {
    @Override
    public byte[] processCommandApdu(byte[] apdu, Bundle extras) {
        StringBuilder h = new StringBuilder();
        for (byte b : apdu) h.append(String.format("%02X", b));
        Log.i("PopcanProbe", "PROBE hce " + h);
        byte[] body = "PROBE".getBytes(StandardCharsets.US_ASCII);
        byte[] out = new byte[body.length + 2];
        System.arraycopy(body, 0, out, 0, body.length);
        out[body.length] = (byte) 0x90;
        return out;
    }

    @Override
    public void onDeactivated(int reason) {
        Log.i("PopcanProbe", "PROBE hce deactivated " + reason);
    }
}
