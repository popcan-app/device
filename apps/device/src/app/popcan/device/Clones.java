package app.popcan.device;

import android.content.ContentProvider;
import android.content.ContentProviderClient;
import android.content.ContentValues;
import android.content.Context;
import android.content.pm.PackageManager;
import android.database.Cursor;
import android.net.Uri;
import android.os.Binder;
import android.os.Bundle;
import android.os.Process;
import android.util.Log;
import java.util.Set;
import java.util.concurrent.ConcurrentHashMap;

/** Android binds autofill and passkeys per user: the copy in a clone hands each request to the main user's process. */
final class Clones {
    private static final String AUTHORITY = "app.popcan.device.clones";
    static final int PER_USER = 100_000;
    private static final Set<Integer> done = ConcurrentHashMap.newKeySet();

    private Clones() {}

    static int user() {
        return Process.myUid() / PER_USER;
    }

    static void start(Context c) {
        new Thread(() -> {
            for (int user : Profiles.cloneUsers(c)) ensure(c, user);
        }, "popcan-clones").start();
    }

    static void ensure(Context c, int user) {
        if (done.contains(user)) return;
        try {
            Context uc = Profiles.as(c, user);
            try {
                uc.getPackageManager().getPackageInfo(c.getPackageName(), 0);
            } catch (PackageManager.NameNotFoundException e) {
                Profiles.link(c, c.getPackageName(), user);
            }
            try {
                uc.getPackageManager().getPackageInfo(SavedFiles.SPOOLER, 0);
            } catch (PackageManager.NameNotFoundException e) {
                Profiles.link(c, SavedFiles.SPOOLER, user);
            }
            if (Autofill.ensure(uc)) done.add(user);
        } catch (Exception e) {
            Log.w(App.TAG, "autofill of user " + user + ": " + e);
        }
    }

    static void forget(int user) {
        done.remove(user);
    }

    static Bundle ask(Context c, String method, Bundle in) {
        try (ContentProviderClient main = Profiles.as(c, 0).getContentResolver().acquireUnstableContentProviderClient(AUTHORITY)) {
            return main == null ? null : main.call(method, null, in);
        } catch (Exception e) {
            Log.w(App.TAG, "clone " + method + ": " + e);
            return null;
        }
    }

    public static class Provider extends ContentProvider {
        @Override
        public boolean onCreate() {
            return true;
        }

        @Override
        public Bundle call(String method, String arg, Bundle in) {
            int uid = Binder.getCallingUid();
            if (uid % PER_USER != Process.myUid() % PER_USER) throw new SecurityException("only Popcan's own copies ask here");
            if (user() != 0 || in == null) return null;
            int user = uid / PER_USER;
            long token = Binder.clearCallingIdentity();
            try {
                switch (method) {
                    case Autofill.FILL:
                        return Autofill.fromClone(user, in);
                    case Autofill.SAVE:
                        Autofill.save(user, in);
                        return null;
                    case Autofill.STOP:
                        Autofill.stop(in.getString("requestId"));
                        return null;
                    case Passkeys.GET:
                    case Passkeys.CREATE:
                        return Passkeys.fromClone(user, method, in);
                    default:
                        return null;
                }
            } finally {
                Binder.restoreCallingIdentity(token);
            }
        }

        @Override
        public Cursor query(Uri uri, String[] projection, String selection, String[] selectionArgs, String sortOrder) {
            return null;
        }

        @Override
        public String getType(Uri uri) {
            return null;
        }

        @Override
        public Uri insert(Uri uri, ContentValues values) {
            return null;
        }

        @Override
        public int delete(Uri uri, String selection, String[] selectionArgs) {
            return 0;
        }

        @Override
        public int update(Uri uri, ContentValues values, String selection, String[] selectionArgs) {
            return 0;
        }
    }
}
