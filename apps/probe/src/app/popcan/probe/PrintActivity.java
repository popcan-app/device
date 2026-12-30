package app.popcan.probe;

import android.app.Activity;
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
import androidx.print.PrintHelper;
import java.io.FileOutputStream;
import java.io.IOException;

/** Prints the ways apps do; "how" is the way or the fault, the job's end is logged. */
public class PrintActivity extends Activity {
    private static final String TAG = "PopcanProbe";
    private final Handler main = new Handler(Looper.getMainLooper());
    private String id, how, name;
    private WebView web;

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
        else print(new Pages(how.equals("many") ? 200 : 2));
    }

    private void log(String s) {
        Log.i(TAG, "PROBE print " + id + " " + s);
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

    private void follow(PrintJob j, int tries) {
        PrintJobInfo i = j.getInfo();
        int s = i.getState();
        String end = s == PrintJobInfo.STATE_COMPLETED ? "completed" : s == PrintJobInfo.STATE_FAILED ? "failed" : s == PrintJobInfo.STATE_CANCELED ? "cancelled" : null;
        if (end == null && tries <= 3000) {
            main.postDelayed(() -> follow(j, tries + 1), 100);
            return;
        }
        log(end == null ? "stuck " + s : end);
        finish();
    }

    private final class Pages extends PrintDocumentAdapter {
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
            if (how.equals("hang-write")) return;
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

        private void write(FileOutputStream out) throws IOException {
            PrintedPdfDocument d = new PrintedPdfDocument(PrintActivity.this, attributes);
            Paint p = new Paint();
            p.setTextSize(18);
            for (int i = 0; i < count; i++) {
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
