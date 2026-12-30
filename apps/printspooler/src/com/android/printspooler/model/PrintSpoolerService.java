package com.android.printspooler.model;

import android.app.Service;
import android.content.Intent;
import android.os.IBinder;
import com.android.printspooler.Spooler;

/** The name under which Android's print service looks for the spooler. */
public class PrintSpoolerService extends Service {
    @Override
    public IBinder onBind(Intent intent) {
        return new Spooler(getApplicationContext());
    }
}
