package app.popcan.device;

import android.app.PendingIntent;
import android.content.ComponentName;
import android.content.Context;
import android.content.Intent;
import android.content.ServiceConnection;
import android.os.Handler;
import android.os.IBinder;
import android.os.Parcel;
import android.os.ParcelFileDescriptor;
import android.os.RemoteException;
import android.os.SystemClock;
import android.util.Log;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.util.Map;
import java.util.UUID;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.Executor;
import java.util.concurrent.Future;
import java.util.concurrent.RejectedExecutionException;
import java.util.concurrent.SynchronousQueue;
import java.util.concurrent.ThreadPoolExecutor;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.TimeoutException;
import java.util.function.BooleanSupplier;
import org.json.JSONObject;

final class StoreClient {
    static final int VERSION = 1;
    private static final String DESCRIPTOR = "app.popcan.store.IStore";
    private static final ComponentName SERVICE = new ComponentName(Services.STORE, "app.popcan.store.StoreService");
    private static final int MAX_REQUEST = 65536;
    private static final int THREADS = 8;
    private static final int BINDS = 10;
    private static final long BIND_SECONDS = 2;
    private static final long CALL_SECONDS = 90;
    private static final long LOOK_MS = 250;
    private static final long IDLE_MS = 5 * 60 * 1000;
    static final long SIGN_IN_MS = 16 * 60 * 1000;

    static final class Reply {
        Map<String, Object> result;
        PendingIntent screen;
        ParcelFileDescriptor file;

        void close() {
            if (file == null) return;
            try {
                file.close();
            } catch (IOException ignored) {
            }
        }
    }

    private static final class Link implements ServiceConnection {
        final CountDownLatch ready = new CountDownLatch(1);
        volatile IBinder binder;

        @Override
        public void onServiceConnected(ComponentName n, IBinder b) {
            binder = b;
            ready.countDown();
        }

        @Override
        public void onServiceDisconnected(ComponentName n) {
            lost();
        }

        @Override
        public void onBindingDied(ComponentName n) {
            lost();
        }

        @Override
        public void onNullBinding(ComponentName n) {
            lost();
        }

        private void lost() {
            binder = null;
            ready.countDown();
        }
    }

    private static final Object BINDING = new Object();
    private static final Executor DIRECT = Runnable::run;
    private static final ThreadPoolExecutor calls = new ThreadPoolExecutor(0, THREADS, 30, TimeUnit.SECONDS, new SynchronousQueue<>());
    private static final long CHECK_MS = 60_000L;
    private static final Runnable IDLE_CHECK = Bg.quiet("store idle", StoreClient::checkIdle);
    private static Context ctx;
    private static BooleanSupplier busyCheck = () -> false;
    private static volatile Link link;
    private static volatile long until;

    private StoreClient() {}

    static void start(Context c, BooleanSupplier busy) {
        ctx = c;
        busyCheck = busy;
    }

    private static void armIdleCheck() {
        Handler h = Bg.handler();
        h.removeCallbacks(IDLE_CHECK);
        if (link == null) return;
        long left = until - SystemClock.elapsedRealtime();
        h.postDelayed(IDLE_CHECK, Math.max(CHECK_MS, left));
    }

    private static void checkIdle() {
        if (link == null) return;
        if (SystemClock.elapsedRealtime() > until && !busyCheck.getAsBoolean()) {
            drop();
            return;
        }
        armIdleCheck();
    }

    static synchronized void keep(long ms) {
        until = Math.max(until, SystemClock.elapsedRealtime() + ms);
        if (link != null) armIdleCheck();
    }

    static void drop() {
        Link l = link;
        link = null;
        if (l == null) return;
        l.ready.countDown();
        unbind(l);
    }

    private static void unbind(Link l) {
        try {
            ctx.unbindService(l);
        } catch (IllegalArgumentException ignored) {
        }
    }

    static Reply call(String method, JSONObject params) throws Server.Failure {
        return call(method, params, () -> false);
    }

    static Reply call(String method, JSONObject params, BooleanSupplier unwanted) throws Server.Failure {
        keep(IDLE_MS);
        String id = UUID.randomUUID().toString();
        byte[] request;
        try {
            request = new JSONObject().put("v", VERSION).put("id", id).put("method", method).put("params", params)
                    .toString().getBytes(StandardCharsets.UTF_8);
        } catch (org.json.JSONException e) {
            throw new Server.Failure("internal", "store request");
        }
        if (request.length > MAX_REQUEST) throw new Server.Failure("bad_params", "the request is over " + MAX_REQUEST + " bytes");
        Future<Reply> f;
        try {
            f = calls.submit(() -> transact(connect(), request, id));
        } catch (RejectedExecutionException e) {
            throw new Server.Failure("busy", "too many store calls");
        }
        try {
            return wait(f, unwanted);
        } catch (TimeoutException e) {
            f.cancel(true);
            Log.w(App.TAG, "store: " + method + " hangs, restarting the store");
            Apps.forceStop(ctx, Services.STORE);
            throw new Server.Failure("timeout", "the store did not answer");
        } catch (InterruptedException e) {
            f.cancel(true);
            throw new Server.Failure("internal", "interrupted");
        } catch (ExecutionException e) {
            Throwable t = e.getCause();
            if (t instanceof Server.Failure) throw (Server.Failure) t;
            if (t instanceof StoreReply.Refused) throw new Server.Failure(((StoreReply.Refused) t).code, t.getMessage());
            if (t instanceof RemoteException) throw new Server.Failure("aborted", "the store stopped");
            throw new Server.Failure("internal", "the store's answer: " + (t instanceof StoreJson.Bad ? t.getMessage() : t.getClass().getSimpleName()));
        }
    }

    private static Reply wait(Future<Reply> f, BooleanSupplier unwanted)
            throws InterruptedException, ExecutionException, TimeoutException, Server.Failure {
        long end = SystemClock.elapsedRealtime() + CALL_SECONDS * 1000;
        while (true) {
            try {
                return f.get(LOOK_MS, TimeUnit.MILLISECONDS);
            } catch (TimeoutException e) {
                if (unwanted.getAsBoolean()) {
                    f.cancel(true);
                    throw new Server.Failure("cancelled", "nobody waits for the answer");
                }
                if (SystemClock.elapsedRealtime() > end) throw e;
            }
        }
    }

    /** Android forgets a start that a change of the package kills; binding the same link again asks for it anew. */
    private static boolean bind(Link l) {
        try {
            return ctx.bindService(new Intent().setComponent(SERVICE), Context.BIND_AUTO_CREATE, DIRECT, l);
        } catch (SecurityException e) {
            return false;
        }
    }

    private static IBinder connect() throws Server.Failure, InterruptedException {
        synchronized (BINDING) {
            Link l = link;
            if (l != null) {
                IBinder b = l.binder;
                if (b != null && b.isBinderAlive()) return b;
                drop();
            }
            if (!Services.store()) throw new Server.Failure("rejected", "Popcan Store is off");
            l = new Link();
            link = l;
            boolean bound = bind(l);
            boolean answered = bound && l.ready.await(BIND_SECONDS, TimeUnit.SECONDS);
            for (int i = 1; i < BINDS && bound && !answered; i++) {
                bind(l);
                answered = l.ready.await(BIND_SECONDS, TimeUnit.SECONDS);
            }
            IBinder b = l.binder;
            if (b != null && link == l) {
                armIdleCheck();
                return b;
            }
            if (link == l) link = null;
            unbind(l);
            throw answered || !bound ? new Server.Failure("aborted", "the store does not start") : new Server.Failure("timeout", "the store does not start");
        }
    }

    private static Reply transact(IBinder b, byte[] request, String id) throws Exception {
        Parcel data = Parcel.obtain(), reply = Parcel.obtain();
        Reply r = new Reply();
        boolean done = false;
        try {
            data.writeInterfaceToken(DESCRIPTOR);
            data.writeInt(VERSION);
            data.writeByteArray(request);
            data.writeStrongBinder(null);
            if (!b.transact(IBinder.FIRST_CALL_TRANSACTION, data, reply, 0)) throw new RemoteException("no such transaction");
            reply.readException();
            byte[] body = reply.createByteArray();
            r.screen = reply.readTypedObject(PendingIntent.CREATOR);
            r.file = reply.readTypedObject(ParcelFileDescriptor.CREATOR);
            r.result = StoreReply.result(body, id);
            done = true;
            return r;
        } finally {
            if (!done) r.close();
            data.recycle();
            reply.recycle();
        }
    }
}
