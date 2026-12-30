package app.popcan.probe;

import android.app.Activity;
import android.content.ComponentName;
import android.content.pm.PackageManager;
import android.graphics.Bitmap;
import android.graphics.Canvas;
import android.graphics.Color;
import android.graphics.Paint;
import android.graphics.pdf.PdfDocument;
import android.os.Bundle;
import android.os.CancellationSignal;
import android.os.Handler;
import android.os.Looper;
import android.os.ParcelFileDescriptor;
import android.os.Process;
import android.print.PageRange;
import android.print.PrintAttributes;
import android.print.PrintDocumentAdapter;
import android.print.PrintDocumentInfo;
import android.print.PrintJob;
import android.print.PrintJobInfo;
import android.print.PrintManager;
import android.print.pdf.PrintedPdfDocument;
import android.util.Log;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.Button;
import androidx.print.PrintHelper;
import java.io.FileOutputStream;
import java.io.IOException;

/** Prints the ways apps do; "how" is the way or the fault, the job's end is logged. */
public class PrintActivity extends Activity {
    private static final String TAG = "PopcanProbe";
    private static boolean exporting;
    private static ParcelFileDescriptor kept;
    private final Handler main = new Handler(Looper.getMainLooper());
    private String id, how, name;
    private WebView web;
    private int ended;

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        id = getIntent().getStringExtra("id");
        how = getIntent().getStringExtra("print");
        name = getIntent().getStringExtra("name");
        if (state != null) {
            finish();
            return;
        }
        if (how.equals("web")) web();
        else if (how.equals("helper")) helper();
        else if (how.equals("exported")) follow(job(name, exporter(100)), 0);
        else if (how.equals("let-go")) letGo();
        else if (how.equals("away")) away();
        else if (how.equals("twice")) twice();
        else if (how.equals("again")) again();
        else if (how.equals("burst")) burst();
        else if (how.equals("knock")) knock();
        else if (how.equals("later")) later();
        else print(new Pages(how.equals("many") ? 200 : 2));
    }

    private void log(String s) {
        Log.i(TAG, "PROBE print " + id + " " + s);
    }

    private void twice() {
        PrintJob one = job(name + " 1", exporter(1500)), two = job(name + " 2", exporter(1500));
        watch(one, "1", () -> watch(two, "2", this::finish));
    }

    private void letGo() {
        PrintJob j = job(name, exporter(100));
        main.postDelayed(j::cancel, 1500);
        follow(j, 0);
    }

    private void away() {
        job(name, exporter(6000));
        main.postDelayed(this::finish, 2500);
    }

    private void again() {
        PrintJob one = job(name + " 1", exporter(6000));
        main.postDelayed(() -> {
            one.cancel();
            PrintJob two = job(name + " 2", exporter(100));
            watch(one, "1", () -> {
                log("1 still writes " + exporting);
                watch(two, "2", this::finish);
            });
        }, 2500);
    }

    private void burst() {
        for (int i = 1; i <= 10; i++) {
            ends(job(name + " " + i, exporter(-1)));
        }
    }

    private void ends(PrintJob j) {
        if (end(j) == null) main.postDelayed(() -> ends(j), 100);
        else log("ended " + ++ended + " " + end(j));
    }

    /** A page that prints again and again. */
    private void knock() {
        asBrowser(true);
        Button b = new Button(this);
        b.setText("Print it");
        setContentView(b);
        knock(1);
    }

    private void knock(int n) {
        if (isDestroyed()) return;
        watch(job(name, exporter(10)), "" + n, () -> main.postDelayed(() -> knock(n + 1), 300));
    }

    private void asBrowser(boolean on) {
        getPackageManager().setComponentEnabledSetting(new ComponentName(getPackageName(), "app.popcan.probe.Browser"),
                on ? PackageManager.COMPONENT_ENABLED_STATE_ENABLED : PackageManager.COMPONENT_ENABLED_STATE_DEFAULT, PackageManager.DONT_KILL_APP);
    }

    @Override
    protected void onDestroy() {
        super.onDestroy();
        if (how.equals("knock")) asBrowser(false);
    }

    private PrintJob job(String label, PrintDocumentAdapter adapter) {
        return getSystemService(PrintManager.class).print(label, adapter, new PrintAttributes.Builder().build());
    }

    private void web() {
        web = new WebView(this);
        setContentView(web);
        web.setWebViewClient(new WebViewClient() {
            @Override
            public void onPageFinished(WebView v, String url) {
                print(web.createPrintDocumentAdapter(name));
            }
        });
        web.loadDataWithBaseURL(null, "<h1>Invoice</h1><p>Printed from a WebView.</p>", "text/html", "UTF-8", null);
    }

    private void later() {
        log("waits");
        main.postDelayed(() -> print(new Pages(2)), 3000);
    }

    private void helper() {
        Bitmap b = Bitmap.createBitmap(640, 480, Bitmap.Config.ARGB_8888);
        b.eraseColor(Color.rgb(40, 120, 200));
        new PrintHelper(this).printBitmap(name, b, () -> log("finish"));
        PrintManager m = getSystemService(PrintManager.class);
        if (m == null) {
            log("no service");
            return;
        }
        main.postDelayed(() -> {
            for (PrintJob j : m.getPrintJobs()) if (name.equals(j.getInfo().getLabel())) follow(j, 0);
        }, 200);
    }

    private void print(PrintDocumentAdapter adapter) {
        PrintAttributes.Builder a = new PrintAttributes.Builder();
        if (how.equals("letter")) a.setMediaSize(PrintAttributes.MediaSize.NA_LETTER);
        if (how.equals("landscape")) a.setMediaSize(PrintAttributes.MediaSize.UNKNOWN_LANDSCAPE);
        PrintJob j = ((PrintManager) getSystemService(PRINT_SERVICE)).print(name, adapter, a.build());
        if (how.equals("cancel")) main.postDelayed(j::cancel, 1500);
        follow(j, 0);
    }

    private static String end(PrintJob j) {
        int s = j.getInfo().getState();
        return s == PrintJobInfo.STATE_COMPLETED ? "completed" : s == PrintJobInfo.STATE_FAILED ? "failed" : s == PrintJobInfo.STATE_CANCELED ? "cancelled" : null;
    }

    private void watch(PrintJob j, String which, Runnable then) {
        String end = end(j);
        if (end == null) {
            main.postDelayed(() -> watch(j, which, then), 100);
            return;
        }
        log(which + " " + end);
        then.run();
    }

    private void follow(PrintJob j, int tries) {
        String end = end(j);
        if (end == null && tries <= 3000) {
            main.postDelayed(() -> follow(j, tries + 1), 100);
            return;
        }
        log(end == null ? "stuck " + j.getInfo().getState() : end);
        if (!how.equals("wait-cancel") && !how.equals("flood")) finish();
    }

    /** Writes as a WebView does: one document at a time, deaf to a cancel, and a second one ends the app. */
    private PrintDocumentAdapter exporter(long ms) {
        return new Pages(PrintDocumentInfo.PAGE_COUNT_UNKNOWN) {
            @Override
            public void onWrite(PageRange[] pages, ParcelFileDescriptor to, CancellationSignal cancel, WriteResultCallback done) {
                if (exporting) throw new IllegalStateException("printing is already pending");
                exporting = true;
                kept = to;
                if (ms < 0) return;
                if (how.equals("let-go")) {
                    exporting = false;
                    try {
                        to.close();
                    } catch (IOException e) {
                        log("close " + e);
                    }
                    return;
                }
                main.postDelayed(() -> {
                    try (FileOutputStream out = new FileOutputStream(to.getFileDescriptor())) {
                        write(out);
                        done.onWriteFinished(new PageRange[] {PageRange.ALL_PAGES});
                    } catch (IOException e) {
                        done.onWriteFailed(null);
                    }
                    log("ended its writing");
                    exporting = false;
                }, ms);
            }
        };
    }

    private class Pages extends PrintDocumentAdapter {
        private final int count;
        private PrintAttributes attributes;

        Pages(int count) {
            this.count = count;
        }

        @Override
        public void onLayout(PrintAttributes old, PrintAttributes now, CancellationSignal cancel, LayoutResultCallback done, Bundle extras) {
            attributes = now;
            log("paper " + now.getMediaSize().getId() + " " + now.getMediaSize().getWidthMils() + "x" + now.getMediaSize().getHeightMils());
            if (how.equals("hang-layout")) return;
            if (how.equals("fail-layout")) {
                done.onLayoutFailed("nothing to print");
                return;
            }
            done.onLayoutFinished(new PrintDocumentInfo.Builder(name).setContentType(PrintDocumentInfo.CONTENT_TYPE_DOCUMENT).setPageCount(count).build(), true);
        }

        @Override
        public void onWrite(PageRange[] pages, ParcelFileDescriptor to, CancellationSignal cancel, WriteResultCallback done) {
            if (how.equals("wait-cancel")) {
                kept = to;
                cancel.setOnCancelListener(() -> {
                    log("told to cancel");
                    done.onWriteCancelled();
                });
                return;
            }
            if (how.equals("leave")) {
                finish();
                return;
            }
            new Thread(() -> {
                try (FileOutputStream out = new FileOutputStream(to.getFileDescriptor())) {
                    if (how.equals("cancel")) {
                        while (!cancel.isCanceled()) {
                            out.write("%PDF-1.4\n".getBytes());
                            Thread.sleep(50);
                        }
                        log("told to cancel");
                        done.onWriteCancelled();
                        return;
                    }
                    if (how.equals("flood")) for (byte[] b = new byte[1 << 20]; ; ) out.write(b);
                    if (how.equals("rubbish")) out.write("this is no document".getBytes());
                    else if (!how.equals("empty")) write(out);
                    if (how.equals("die")) {
                        out.write(new byte[1 << 16]);
                        Process.killProcess(Process.myPid());
                    }
                    if (how.equals("fail-write")) done.onWriteFailed("out of ink");
                    else done.onWriteFinished(new PageRange[] {PageRange.ALL_PAGES});
                } catch (IOException | InterruptedException e) {
                    log("write " + e);
                    done.onWriteFailed(e.toString());
                }
            }).start();
        }

        void write(FileOutputStream out) throws IOException {
            PrintedPdfDocument d = new PrintedPdfDocument(PrintActivity.this, attributes);
            Paint p = new Paint();
            p.setTextSize(18);
            for (int i = 0; i < Math.max(1, count); i++) {
                PdfDocument.Page page = d.startPage(i);
                Canvas c = page.getCanvas();
                c.drawText(name + " " + (i + 1), 72, 72, p);
                d.finishPage(page);
            }
            d.writeTo(out);
            d.close();
        }

        @Override
        public void onFinish() {
            log("finish");
        }
    }
}
