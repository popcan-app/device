package com.android.printspooler;

import android.content.ContentResolver;
import android.content.ContentValues;
import android.content.Context;
import android.database.Cursor;
import android.net.Uri;
import android.os.Bundle;
import android.os.Handler;
import android.os.IBinder;
import android.os.ICancellationSignal;
import android.os.Looper;
import android.os.ParcelFileDescriptor;
import android.os.RemoteException;
import android.os.SystemClock;
import android.print.ILayoutResultCallback;
import android.print.IPrintDocumentAdapter;
import android.print.IPrintDocumentAdapterObserver;
import android.print.IWriteResultCallback;
import android.print.PageRange;
import android.print.PrintAttributes;
import android.print.PrintDocumentAdapter;
import android.print.PrintDocumentInfo;
import android.print.PrintJobInfo;
import android.provider.MediaStore;
import android.system.ErrnoException;
import android.system.Os;
import android.system.OsConstants;
import android.system.StructPollfd;
import android.util.Log;
import android.widget.Toast;
import java.io.File;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.io.RandomAccessFile;

/** One job: the app lays its document out and writes it, and the PDF goes to Download of the app's user. */
final class Run implements Runnable {
    private static final long LAYOUT_MS = 120_000, SILENT_MS = 120_000, WRITE_MS = 900_000, CLOSE_MS = 10_000;
    private static final long MAX_BYTES = 512L << 20;
    private static final int MANY = 60, MANY_ALIKE = 20;
    private static final long MANY_SECONDS = 600;
    private static final int ENDS = 1024;

    private static final class Stopped extends Exception {
        final int state;

        Stopped(int state, String why) {
            super(why);
            this.state = state;
        }
    }

    private final Context context;
    private final PrintJobInfo job;
    private final IPrintDocumentAdapter adapter;
    final String app;
    private final boolean page;
    private final IBinder.DeathRecipient death = () -> {
        stop(PrintJobInfo.STATE_FAILED, "the app is gone");
        answered();
    };
    private ICancellationSignal signal;
    private Stopped stopped;
    private PrintDocumentInfo laidOut;
    private boolean written, owed, ended, freed;

    Run(Context context, PrintJobInfo job, IPrintDocumentAdapter adapter, String app, boolean page) {
        this.context = context;
        this.job = job;
        this.adapter = adapter;
        this.app = app;
        this.page = page;
    }

    void listen() {
        try {
            adapter.asBinder().linkToDeath(death, 0);
            adapter.setObserver(new IPrintDocumentAdapterObserver.Stub() {
                @Override
                public void onDestroy() {
                    stop(PrintJobInfo.STATE_CANCELED, "the app closed what it prints");
                    if (countsPages()) answered();
                }
            });
        } catch (RemoteException e) {
            stop(PrintJobInfo.STATE_FAILED, "the app is gone");
        }
    }

    synchronized boolean stopped() {
        return stopped != null;
    }

    /** A WebView and Chromium never say how many pages there are. Another app that closed its page often says nothing more. */
    private synchronized boolean countsPages() {
        return laidOut != null && laidOut.getPageCount() != PrintDocumentInfo.PAGE_COUNT_UNKNOWN;
    }

    private void answered() {
        synchronized (this) {
            owed = false;
        }
        free();
    }

    /** Chromium forgets a job at finish and then never says that its writing ended, so finish waits for that. */
    private void free() {
        synchronized (this) {
            if (!ended || owed || freed) return;
            freed = true;
        }
        try {
            adapter.finish();
            adapter.asBinder().unlinkToDeath(death, 0);
        } catch (RemoteException | RuntimeException ignored) {
        }
        Jobs.free(this);
    }

    synchronized PrintJobInfo info() {
        return new PrintJobInfo(job);
    }

    void cancel() {
        synchronized (this) {
            job.setCancelling(true);
        }
        stop(PrintJobInfo.STATE_CANCELED, "cancelled");
    }

    void stop(int state, String why) {
        ICancellationSignal s;
        synchronized (this) {
            if (stopped != null) return;
            stopped = new Stopped(state, why);
            s = signal;
            notifyAll();
        }
        try {
            if (s != null) s.cancel();
        } catch (RemoteException ignored) {
        }
        Jobs.leave(this);
    }

    /** The app may take a write only after its job was stopped, so it hears of the stop here. */
    private void signal(ICancellationSignal s) {
        synchronized (this) {
            signal = s;
            if (stopped == null) return;
        }
        try {
            if (s != null) s.cancel();
        } catch (RemoteException ignored) {
        }
    }

    private synchronized void check() throws Stopped {
        if (stopped != null) throw stopped;
    }

    @Override
    public void run() {
        int state = PrintJobInfo.STATE_FAILED;
        File pdf = new File(context.getCacheDir(), job.getId().hashCode() + "-" + SystemClock.elapsedRealtimeNanos() + ".pdf");
        try {
            adapter.start();
            check();
            layout();
            set(PrintJobInfo.STATE_STARTED);
            write(pdf);
            String name = save(pdf);
            state = PrintJobInfo.STATE_COMPLETED;
            notice(name);
        } catch (Stopped s) {
            state = s.state;
            Log.i(Jobs.TAG, "a job of " + app + " ended: " + s.getMessage());
        } catch (Exception e) {
            Log.w(Jobs.TAG, "a job of " + app + " failed: " + e);
        } finally {
            pdf.delete();
            if (!wrote()) stop(state, "ended");
            synchronized (this) {
                job.setState(state);
                job.setCancelling(false);
            }
            Jobs.done(this);
            synchronized (this) {
                ended = true;
            }
            free();
        }
    }

    private void set(int state) {
        synchronized (this) {
            job.setState(state);
        }
        Jobs.changed(info());
    }

    private PrintAttributes attributes() {
        PrintAttributes asked = job.getAttributes();
        PrintAttributes.MediaSize size = asked == null ? null : asked.getMediaSize();
        boolean open = size == null || size.equals(PrintAttributes.MediaSize.UNKNOWN_PORTRAIT) || size.equals(PrintAttributes.MediaSize.UNKNOWN_LANDSCAPE);
        if (open) {
            boolean wide = size != null && !size.isPortrait();
            size = Paper.letter(context.getResources().getConfiguration().getLocales().get(0).getCountry())
                    ? PrintAttributes.MediaSize.NA_LETTER : PrintAttributes.MediaSize.ISO_A4;
            if (wide) size = size.asLandscape();
        }
        PrintAttributes.Margins margins = asked == null ? null : asked.getMinMargins();
        int color = asked == null ? 0 : asked.getColorMode();
        return new PrintAttributes.Builder()
                .setMediaSize(size)
                .setResolution(new PrintAttributes.Resolution("pdf", "PDF", 300, 300))
                .setMinMargins(margins == null ? PrintAttributes.Margins.NO_MARGINS : margins)
                .setColorMode(color == 0 ? PrintAttributes.COLOR_MODE_COLOR : color)
                .setDuplexMode(PrintAttributes.DUPLEX_MODE_NONE)
                .build();
    }

    private void layout() throws Exception {
        PrintAttributes paper = attributes();
        synchronized (this) {
            job.setAttributes(paper);
        }
        Bundle extras = new Bundle();
        extras.putBoolean(PrintDocumentAdapter.EXTRA_PRINT_PREVIEW, false);
        adapter.layout(new PrintAttributes.Builder().build(), paper, new ILayoutResultCallback.Stub() {
            @Override
            public void onLayoutStarted(ICancellationSignal cancellation, int sequence) {
                signal(cancellation);
            }

            @Override
            public void onLayoutFinished(PrintDocumentInfo info, boolean changed, int sequence) {
                synchronized (Run.this) {
                    laidOut = info;
                    if (info != null) Run.this.notifyAll();
                }
                if (info == null) stop(PrintJobInfo.STATE_FAILED, "laid out nothing");
            }

            @Override
            public void onLayoutFailed(CharSequence error, int sequence) {
                stop(PrintJobInfo.STATE_FAILED, "the app could not lay out");
            }

            @Override
            public void onLayoutCanceled(int sequence) {
                stop(PrintJobInfo.STATE_CANCELED, "the app cancelled its layout");
            }
        }, extras, 1);
        long until = SystemClock.elapsedRealtime() + LAYOUT_MS;
        synchronized (this) {
            for (long left; laidOut == null && stopped == null; wait(left)) {
                left = until - SystemClock.elapsedRealtime();
                if (left <= 0) {
                    stopped = new Stopped(PrintJobInfo.STATE_FAILED, "no layout in time");
                    break;
                }
            }
            check();
            job.setDocumentInfo(laidOut);
        }
    }

    private void write(File pdf) throws Exception {
        ParcelFileDescriptor[] ends = ParcelFileDescriptor.createPipe();
        ParcelFileDescriptor in = ends[0];
        try (FileOutputStream out = new FileOutputStream(pdf)) {
            try (ParcelFileDescriptor to = ends[1]) {
                synchronized (this) {
                    check();
                    owed = true;
                }
                adapter.write(new PageRange[] {PageRange.ALL_PAGES}, to, new IWriteResultCallback.Stub() {
                    @Override
                    public void onWriteStarted(ICancellationSignal cancellation, int sequence) {
                        signal(cancellation);
                    }

                    @Override
                    public void onWriteFinished(PageRange[] pages, int sequence) {
                        if (pages == null || pages.length == 0) {
                            stop(PrintJobInfo.STATE_FAILED, "wrote no page");
                        } else {
                            synchronized (Run.this) {
                                written = true;
                                Run.this.notifyAll();
                            }
                        }
                        answered();
                    }

                    @Override
                    public void onWriteFailed(CharSequence error, int sequence) {
                        stop(PrintJobInfo.STATE_FAILED, "the app could not write");
                        answered();
                    }

                    @Override
                    public void onWriteCanceled(int sequence) {
                        stop(PrintJobInfo.STATE_CANCELED, "the app cancelled its writing");
                        answered();
                    }
                }, 2);
            }
            copy(in, out);
            out.getFD().sync();
        } finally {
            Jobs.later(() -> drain(in));
        }
        long size = pdf.length();
        try (RandomAccessFile f = new RandomAccessFile(pdf, "r")) {
            byte[] head = new byte[(int) Math.min(ENDS, size)], tail = new byte[head.length];
            f.readFully(head);
            f.seek(size - tail.length);
            f.readFully(tail);
            if (!Paper.pdf(head, tail)) throw new Stopped(PrintJobInfo.STATE_FAILED, "what the app wrote is no PDF");
        }
    }

    private synchronized boolean owes() {
        return owed;
    }

    private synchronized boolean wrote() {
        return written;
    }

    /** An app that let go of the pipe writes no more, even if it never says so. One that writes without an end finds the pipe closed. */
    private void drain(ParcelFileDescriptor in) {
        byte[] buf = new byte[1 << 16];
        long until = SystemClock.elapsedRealtime() + WRITE_MS, total = 0;
        try (in) {
            while (owes()) {
                if (poll(in, (int) CLOSE_MS) == 0) continue;
                int n = Os.read(in.getFileDescriptor(), buf, 0, buf.length);
                total += Math.max(0, n);
                if (total > MAX_BYTES || n > 0 && SystemClock.elapsedRealtime() > until) return;
                if (n > 0) continue;
                SystemClock.sleep(CLOSE_MS);
                answered();
            }
        } catch (IOException | ErrnoException e) {
            Log.w(Jobs.TAG, "the pipe of " + app + ": " + e);
        }
    }

    private void copy(ParcelFileDescriptor in, OutputStream out) throws Exception {
        byte[] buf = new byte[1 << 16];
        long start = SystemClock.elapsedRealtime(), heard = start, said = 0, total = 0;
        for (;;) {
            check();
            long now = SystemClock.elapsedRealtime();
            synchronized (this) {
                if (written && said == 0) said = now;
            }
            if (said != 0 && now - Math.max(said, heard) > CLOSE_MS) return;
            if (now - heard > SILENT_MS || now - start > WRITE_MS) throw new Stopped(PrintJobInfo.STATE_FAILED, "the app stopped writing");
            if (poll(in, 200) == 0) continue;
            int n = Os.read(in.getFileDescriptor(), buf, 0, buf.length);
            if (n <= 0) break;
            heard = SystemClock.elapsedRealtime();
            total += n;
            if (total > MAX_BYTES) throw new Stopped(PrintJobInfo.STATE_FAILED, "the document is larger than " + MAX_BYTES + " bytes");
            out.write(buf, 0, n);
        }
        long until = SystemClock.elapsedRealtime() + SILENT_MS;
        synchronized (this) {
            for (long left; !written && stopped == null; wait(left)) {
                left = until - SystemClock.elapsedRealtime();
                if (left <= 0) throw new Stopped(PrintJobInfo.STATE_FAILED, "the app never finished writing");
            }
            check();
        }
    }

    private static int poll(ParcelFileDescriptor in, int ms) throws ErrnoException {
        StructPollfd fd = new StructPollfd();
        fd.fd = in.getFileDescriptor();
        fd.events = (short) OsConstants.POLLIN;
        try {
            return Os.poll(new StructPollfd[] {fd}, ms);
        } catch (ErrnoException e) {
            if (e.errno == OsConstants.EINTR) return 0;
            throw e;
        }
    }

    private String save(File pdf) throws Exception {
        ContentResolver r = context.getContentResolver();
        Uri asker = Uri.parse("android-app://" + app);
        long since = System.currentTimeMillis() / 1000 - MANY_SECONDS;
        String name = Paper.name(job.getLabel(), laidOut.getName());
        try (Cursor c = r.query(MediaStore.Downloads.EXTERNAL_CONTENT_URI, new String[] {MediaStore.MediaColumns.DISPLAY_NAME},
                MediaStore.Downloads.REFERER_URI + "=? AND " + MediaStore.MediaColumns.DATE_ADDED + ">?", new String[] {asker.toString(), "" + since}, null)) {
            if (c != null && c.getCount() >= MANY) throw new Stopped(PrintJobInfo.STATE_FAILED, "it printed " + MANY + " documents within ten minutes");
            int alike = 0;
            while (page && c != null && c.moveToNext()) if (Paper.named(c.getString(0), name)) alike++;
            if (alike >= MANY_ALIKE) throw new Stopped(PrintJobInfo.STATE_FAILED, "a page printed " + MANY_ALIKE + " times within ten minutes");
        }
        Uri row;
        try {
            row = insert(r, name, asker);
        } catch (IllegalStateException e) {
            row = insert(r, name + " " + System.currentTimeMillis(), asker);
        }
        boolean whole = false;
        try {
            try (InputStream in = new FileInputStream(pdf); OutputStream out = r.openOutputStream(row)) {
                if (out == null) throw new IOException("no file");
                in.transferTo(out);
            }
            check();
            ContentValues v = new ContentValues();
            v.put(MediaStore.MediaColumns.IS_PENDING, 0);
            if (r.update(row, v, null, null) != 1) throw new IOException("not published");
            whole = true;
        } finally {
            if (!whole) r.delete(row, null, null);
        }
        try (Cursor c = r.query(row, new String[] {MediaStore.MediaColumns.DISPLAY_NAME}, null, null, null)) {
            return c != null && c.moveToFirst() ? c.getString(0) : name + ".pdf";
        }
    }

    private static Uri insert(ContentResolver r, String name, Uri asker) throws IOException {
        ContentValues v = new ContentValues();
        v.put(MediaStore.MediaColumns.DISPLAY_NAME, name + ".pdf");
        v.put(MediaStore.MediaColumns.MIME_TYPE, "application/pdf");
        v.put(MediaStore.MediaColumns.IS_PENDING, 1);
        v.put(MediaStore.Downloads.REFERER_URI, asker.toString());
        Uri row = r.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, v);
        if (row == null) throw new IOException("the media store took no file");
        return row;
    }

    private void notice(String name) {
        new Handler(Looper.getMainLooper()).post(() -> Toast.makeText(context, context.getString(R.string.device_print_saved, name), Toast.LENGTH_LONG).show());
    }
}
