package app.popcan.probe;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.Service;
import android.content.Intent;
import android.content.pm.ServiceInfo;
import android.os.IBinder;
import android.util.Log;

public class Stay extends Service {
    @Override
    public IBinder onBind(Intent i) {
        return null;
    }

    @Override
    public int onStartCommand(Intent i, int flags, int start) {
        getSystemService(NotificationManager.class).createNotificationChannel(new NotificationChannel("stay", "Stay", NotificationManager.IMPORTANCE_LOW));
        Notification n = new Notification.Builder(this, "stay").setSmallIcon(android.R.drawable.stat_sys_download).setContentTitle("Fetching").build();
        startForeground(8, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC);
        Log.i("PopcanProbe", "PROBE stays " + (i == null ? "-" : i.getStringExtra("id")));
        return START_NOT_STICKY;
    }
}
