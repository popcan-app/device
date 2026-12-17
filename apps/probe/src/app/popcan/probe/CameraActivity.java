package app.popcan.probe;

import android.Manifest;
import android.app.Activity;
import android.content.pm.PackageManager;
import android.os.Bundle;
import android.os.Process;
import android.util.Log;

public class CameraActivity extends Activity {
    @Override
    protected void onCreate(Bundle b) {
        super.onCreate(b);
        report("starts with");
        if (checkSelfPermission(Manifest.permission.CAMERA) != PackageManager.PERMISSION_GRANTED) requestPermissions(new String[] {Manifest.permission.CAMERA}, 1);
    }

    @Override
    public void onRequestPermissionsResult(int code, String[] names, int[] results) {
        if (names.length == 0) return;
        report("was answered");
        finish();
    }

    private void report(String what) {
        Log.i("PopcanProbe", "PROBE camera " + Process.myUid() + " " + what + " " + (checkSelfPermission(Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED));
    }
}
