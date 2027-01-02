package app.popcan.device;

import android.content.pm.PackageManager;
import android.net.LocalServerSocket;
import android.net.LocalSocket;
import android.os.Process;
import android.util.Log;
import java.io.IOException;
import java.io.OutputStream;
import java.nio.charset.StandardCharsets;
import java.util.concurrent.Semaphore;
import java.util.function.Consumer;
import org.json.JSONArray;
import org.json.JSONObject;

final class Ops {
    private Ops() {}

    static void start(App app) {
        Screen.start(app);
        Storage.start(app);
        Saved.start(app);
        Logs.start(app);
        AppData.start(app);
        Audio.start(app);
        Profiles.start(app);
    }

    static void features(JSONArray f) {
        f.put("screen").put("files").put("logs").put("appdata").put("appsControl").put("animations").put("mitmWindows").put("caCerts").put("inputSettle").put("profiles").put("appFreeze").put("packageUsers").put("dexopt").put("fileExpect").put("screenFrames").put("filesSaved").put("fileUsers").put("appClose").put("protectedWindows").put("appEnded");
        if (App.instance.getPackageManager().hasSystemFeature(PackageManager.FEATURE_PRINTING)) f.put("print");
        Services.features(f);
    }

    static Server.Handler handler(App app, String method) {
        switch (method) {
            case "apps.launch":
                return p -> Apps.launch(app, p);
            case "apps.stop":
                return p -> Apps.stop(app, p);
            case "apps.clearData":
                return p -> Apps.clearData(app, p);
            case "apps.clearCache":
                return p -> Apps.clearCache(app, p);
            case "apps.running":
                return p -> Apps.running(app, p);
            case "apps.freeze":
                return p -> Apps.freeze(app, p);
            case "apps.close":
                return p -> Close.close(app, p);
            case "services.configure":
                return Services::configure;
            case "services.state":
                return Services::state;
            case "accounts.google.list":
                return p -> GoogleAccounts.list(app);
            case "accounts.google.add":
                return p -> GoogleAccounts.add(app, p);
            case "accounts.google.remove":
                return p -> GoogleAccounts.remove(app, p);
            case "store.auth.status":
                return Store::authStatus;
            case "store.auth.select":
                return Store::authSelect;
            case "store.search":
                return Store::search;
            case "store.details":
                return Store::details;
            case "store.reviews":
                return Store::reviews;
            case "store.updates":
                return Store::updates;
            case "store.install":
                return Store::install;
            case "store.cancel":
                return Store::cancel;
            case "store.installs":
                return Store::installs;
            case "profiles.list":
                return p -> Profiles.list(app);
            case "profiles.ensure":
                return p -> Profiles.ensure(app, p);
            case "profiles.remove":
                return p -> Profiles.remove(app, p);
            case "profiles.stop":
                return p -> Profiles.stop(app, p);
            case "profiles.policy":
                return p -> Profiles.policy(app, p);
            case "profiles.install":
                return p -> Profiles.install(app, p);
            case "display.keyframe":
                return Screen::keyframe;
            case "display.streams":
                return p -> Screen.list();
            case "files.list":
                return Storage::list;
            case "files.stat":
                return Storage::stat;
            case "files.mkdir":
                return Storage::mkdir;
            case "files.move":
                return Storage::move;
            case "files.delete":
                return Storage::delete;
            case "files.recent":
                return Saved::recent;
            case "logs.read":
                return p -> Logs.read(app, p);
            case "appdata.databases":
                return p -> AppData.databases(app, p);
            case "appdata.query":
                return p -> AppData.query(app, p);
            case "appdata.list":
                return p -> AppData.list(app, p);
            case "appdata.stat":
                return p -> AppData.stat(app, p);
            case "appdata.mkdir":
                return p -> AppData.mkdir(app, p);
            case "appdata.move":
                return p -> AppData.move(app, p);
            case "appdata.delete":
                return p -> AppData.delete(app, p);
            case "device.animations":
                return p -> DeviceControl.setAnimations(app, p);
            case "net.mitm.window":
                return Network::window;
            case "net.dns.set":
                return Network::setDns;
            case "ca.list":
                return p -> CaRuntime.list(app);
            case "ca.add":
                return p -> CaRuntime.add(app, p);
            case "ca.remove":
                return p -> CaRuntime.remove(app, p);
            default:
                return AppSettings.handler(app, method);
        }
    }

    static boolean trusted(LocalSocket s) throws IOException {
        int uid = s.getPeerCredentials().getUid();
        return uid == 0 || uid == Process.SHELL_UID || uid == Process.SYSTEM_UID;
    }

    static void serve(String name, int max, Consumer<LocalSocket> session) {
        Semaphore slots = new Semaphore(max);
        Thread t = new Thread(() -> {
            LocalServerSocket server = Sockets.listen(name);
            for (;;) {
                try {
                    LocalSocket s = server.accept();
                    if (!trusted(s)) {
                        s.close();
                        continue;
                    }
                    if (!slots.tryAcquire()) {
                        reply(s.getOutputStream(), refusal("busy", "too many connections to @" + name));
                        s.close();
                        continue;
                    }
                    Thread w = new Thread(() -> {
                        try {
                            session.accept(s);
                        } catch (RuntimeException e) {
                            Log.w(App.TAG, name + ": " + e);
                        } finally {
                            slots.release();
                            try {
                                s.close();
                            } catch (IOException ignored) {
                            }
                        }
                    }, "popcan-" + name);
                    w.setDaemon(true);
                    w.start();
                } catch (IOException e) {
                    Log.w(App.TAG, "accept @" + name, e);
                }
            }
        }, "popcan-listen-" + name);
        t.setDaemon(true);
        t.start();
    }

    static JSONObject refusal(String code, String message) {
        try {
            return new JSONObject().put("ok", false).put("error", new JSONObject().put("code", code).put("message", message == null ? "" : message));
        } catch (org.json.JSONException e) {
            return new JSONObject();
        }
    }

    static void reply(OutputStream out, JSONObject o) throws IOException {
        out.write((o + "\n").getBytes(StandardCharsets.UTF_8));
        out.flush();
    }

    static int peer(LocalSocket s) {
        try {
            return s.getPeerCredentials().getUid();
        } catch (IOException e) {
            return -1;
        }
    }
}
