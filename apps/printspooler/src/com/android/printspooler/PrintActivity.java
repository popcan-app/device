package com.android.printspooler;

import android.app.Activity;
import android.content.Intent;
import android.os.Bundle;
import android.os.IBinder;
import android.print.IPrintDocumentAdapter;
import android.print.PrintJobInfo;
import android.util.Log;

/** Android opens this where the print dialog would be: it takes the job and is gone before it shows, in a task of its own so that the app stays where it is. */
public class PrintActivity extends Activity {
    @Override
    protected void onCreate(Bundle saved) {
        super.onCreate(saved);
        try {
            Bundle in = getIntent().getExtras();
            IBinder adapter = in == null ? null : in.getBinder("android.print.intent.extra.EXTRA_PRINT_DOCUMENT_ADAPTER");
            PrintJobInfo job = in == null ? null : in.getParcelable("android.print.intent.extra.EXTRA_PRINT_JOB", PrintJobInfo.class);
            String app = in == null ? null : in.getString(Intent.EXTRA_PACKAGE_NAME);
            if (saved == null && adapter != null && job != null && app != null) {
                Jobs.start(createDisplayContext(getDisplay()), new PrintJobInfo(job), IPrintDocumentAdapter.Stub.asInterface(adapter), app, getDisplay().getDisplayId());
            }
        } catch (RuntimeException e) {
            Log.w(Jobs.TAG, "a job that can't be read: " + e);
        }
        finish();
    }
}
