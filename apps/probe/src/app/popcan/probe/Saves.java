package app.popcan.probe;

import android.app.DownloadManager;
import android.content.ContentResolver;
import android.content.ContentValues;
import android.content.Context;
import android.net.Uri;
import android.os.Environment;
import android.provider.MediaStore;
import android.util.Log;
import java.io.File;
import java.io.FileOutputStream;
import java.io.OutputStream;

/** Leaves files on the shared storage the ways apps do. */
final class Saves {
    private Saves() {}

    static void run(Context c, String id, String how, String name) {
        new Thread(() -> {
            String said = "done";
            try {
                save(c, how, name);
            } catch (Exception e) {
                said = e.toString();
            }
            Log.i("PopcanProbe", "PROBE save " + id + " " + said);
        }).start();
    }

    private static void save(Context c, String how, String name) throws Exception {
        File dir = Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_DOWNLOADS);
        if (how.startsWith("download:")) {
            DownloadManager.Request r = new DownloadManager.Request(Uri.parse(how.substring(9)));
            r.setDestinationInExternalPublicDir(Environment.DIRECTORY_DOWNLOADS, name);
            c.getSystemService(DownloadManager.class).enqueue(r);
            return;
        }
        switch (how) {
            case "media":
                media(c, name, 1);
                return;
            case "many":
                for (int i = 0; i < 300; i++) media(c, i + name, 0);
                return;
            case "slow":
                try (FileOutputStream out = new FileOutputStream(new File(dir, name))) {
                    for (int i = 0; i < 8; i++) {
                        out.write(new byte[1000]);
                        Thread.sleep(1000);
                    }
                }
                return;
            case "part":
                write(new File(dir, name + ".part"));
                Thread.sleep(3000);
                if (!new File(dir, name + ".part").renameTo(new File(dir, name))) throw new java.io.IOException("not renamed");
                return;
            default:
                write(new File(dir, name));
        }
    }

    private static void write(File f) throws Exception {
        try (FileOutputStream out = new FileOutputStream(f)) {
            out.write(new byte[2000]);
        }
    }

    private static void media(Context c, String name, int seconds) throws Exception {
        ContentResolver r = c.getContentResolver();
        ContentValues v = new ContentValues();
        v.put(MediaStore.MediaColumns.DISPLAY_NAME, name);
        v.put(MediaStore.MediaColumns.MIME_TYPE, "text/plain");
        v.put(MediaStore.MediaColumns.IS_PENDING, 1);
        Uri u = r.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, v);
        try (OutputStream out = r.openOutputStream(u)) {
            out.write(new byte[3000]);
        }
        Thread.sleep(seconds * 2000L);
        v.clear();
        v.put(MediaStore.MediaColumns.IS_PENDING, 0);
        r.update(u, v, null, null);
    }
}
