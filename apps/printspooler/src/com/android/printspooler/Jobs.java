package com.android.printspooler;

import android.content.Context;
import android.os.Handler;
import android.os.Looper;
import android.os.Process;
import android.os.RemoteException;
import android.os.SystemClock;
import android.print.IPrintDocumentAdapter;
import android.print.IPrintSpoolerClient;
import android.print.PrintJobId;
import android.print.PrintJobInfo;
import android.print.PrintManager;
import android.util.Log;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

/** The jobs being printed. The system hears of each change; once none is left it lets go and the process ends. */
final class Jobs {
    static final String TAG = "PopcanPrint";
    private static final int ANY_APP = -2;
    private static final long IDLE_MS = 5000;
    private static final Map<PrintJobId, Run> running = new LinkedHashMap<>();
    private static final List<PrintJobInfo> unsaid = new ArrayList<>();
    private static final Turns<Run> turns = new Turns<>();
    private static final ExecutorService lane = Executors.newCachedThreadPool();
    private static final Handler main = new Handler(Looper.getMainLooper());
    private static final Runnable rest = Jobs::rest;
    private static IPrintSpoolerClient client;

    private Jobs() {}

    static void start(Context c, PrintJobInfo info, IPrintDocumentAdapter adapter, String app, int display) {
        boolean page = Asked.browser(c, app);
        Run run = new Run(c, info, adapter, app, page);
        synchronized (running) {
            if (running.putIfAbsent(info.getId(), run) != null) return;
        }
        stayAwake();
        connect(c.getApplicationContext() == null ? c : c.getApplicationContext());
        run.listen();
        if (page && !Asked.paid(c, display)) {
            run.stop(PrintJobInfo.STATE_FAILED, "a page printed and nobody had touched it");
            lane.execute(run);
            return;
        }
        switch (turns.enter(app, run, SystemClock.elapsedRealtime())) {
            case NOW:
                lane.execute(run);
                break;
            case LATER:
                if (run.stopped()) leave(run);
                break;
            case FULL:
                run.stop(PrintJobInfo.STATE_FAILED, "too many jobs of the app wait");
                lane.execute(run);
                break;
            default:
                run.stop(PrintJobInfo.STATE_FAILED, "the app still writes an earlier job");
                lane.execute(run);
        }
    }

    static void later(Runnable r) {
        lane.execute(r);
    }

    /** A job that ends while it waits needs no turn. */
    static void leave(Run run) {
        if (turns.leave(run.app, run)) lane.execute(run);
    }

    /** The app has answered or is gone: its next job may begin. */
    static void free(Run run) {
        Run next = turns.free(run.app, run);
        if (next != null) lane.execute(next);
        stayAwake();
    }

    /** The system binds the spooler when somebody asks for jobs, and only then hears what becomes of them. */
    private static void connect(Context c) {
        new Thread(() -> {
            try {
                c.getSystemService(PrintManager.class).getPrintJobs();
            } catch (RuntimeException e) {
                Log.w(TAG, "the system does not listen: " + e);
            }
        }, "print-connect").start();
    }

    static void client(Context c, IPrintSpoolerClient to) {
        boolean again;
        synchronized (running) {
            client = to;
            if (to != null) {
                for (PrintJobInfo i : unsaid) tell(i);
                unsaid.clear();
                for (Run r : running.values()) tell(r.info());
            }
            again = to == null && !running.isEmpty();
        }
        if (again) connect(c);
        else stayAwake();
    }

    static void changed(PrintJobInfo info) {
        synchronized (running) {
            if (client != null) tell(info);
        }
    }

    static void done(Run run) {
        PrintJobInfo info = run.info();
        turns.ended(run.app, run, SystemClock.elapsedRealtime());
        main.postDelayed(() -> {
            for (Run r : turns.stuck(run.app, run)) {
                r.stop(PrintJobInfo.STATE_FAILED, "the app still writes an earlier job");
                lane.execute(r);
            }
        }, Turns.PATIENCE_MS);
        synchronized (running) {
            running.remove(info.getId());
            if (client != null) tell(info);
            else unsaid.add(info);
        }
        stayAwake();
    }

    private static void tell(PrintJobInfo info) {
        try {
            client.onPrintJobStateChanged(info);
        } catch (RemoteException e) {
            Log.w(TAG, "the system is gone: " + e);
        }
    }

    static void cancel(PrintJobId id) {
        Run r;
        synchronized (running) {
            r = running.get(id);
        }
        if (r != null) r.cancel();
    }

    static List<PrintJobInfo> of(int appId) {
        List<PrintJobInfo> out = new ArrayList<>();
        synchronized (running) {
            for (Run r : running.values()) {
                PrintJobInfo i = r.info();
                if (appId == ANY_APP || i.getAppId() == appId) out.add(i);
            }
        }
        return out;
    }

    static PrintJobInfo one(PrintJobId id, int appId) {
        for (PrintJobInfo i : of(appId)) if (i.getId().equals(id)) return i;
        return null;
    }

    private static void stayAwake() {
        main.removeCallbacks(rest);
        main.postDelayed(rest, IDLE_MS);
    }

    private static void rest() {
        synchronized (running) {
            if (!running.isEmpty() || !turns.idle()) return;
            if (client != null) {
                try {
                    client.onAllPrintJobsHandled();
                } catch (RemoteException e) {
                    Log.w(TAG, "the system is gone: " + e);
                }
                client = null;
                main.postDelayed(rest, IDLE_MS);
                return;
            }
            Process.killProcess(Process.myPid());
        }
    }
}
