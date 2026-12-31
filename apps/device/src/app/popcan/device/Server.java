package app.popcan.device;

import android.net.LocalServerSocket;
import android.net.LocalSocket;
import android.os.Process;
import android.util.Log;
import java.io.BufferedReader;
import java.io.IOException;
import java.io.InputStreamReader;
import java.io.OutputStream;
import java.nio.charset.StandardCharsets;
import java.util.concurrent.CopyOnWriteArrayList;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

final class Server {
    static final String SOCKET = "popcan.device";
    static final int VERSION = 1;

    static final class Failure extends Exception {
        final String code;
        final String field;
        final JSONObject value;

        Failure(String code, String message) {
            this(code, message, null, null);
        }

        Failure(String code, String message, String field, JSONObject value) {
            super(message);
            this.code = code;
            this.field = field;
            this.value = value;
        }
    }

    /** A result that is a list instead of an object. */
    static final class Rows extends JSONObject {
        final JSONArray list;

        Rows(JSONArray list) {
            this.list = list;
        }
    }

    interface Handler {
        JSONObject handle(JSONObject params) throws Exception;
    }

    private static final ThreadLocal<LocalSocket> caller = new ThreadLocal<>();

    /** The connection the call in progress came over. */
    static LocalSocket caller() {
        return caller.get();
    }

    private final App app;
    private final CopyOnWriteArrayList<Client> clients = new CopyOnWriteArrayList<>();

    Server(App app) {
        this.app = app;
    }

    void start() {
        Thread t = new Thread(this::serve, "popcan-server");
        t.setDaemon(true);
        t.start();
    }

    void event(String name, JSONObject data) {
        JSONObject msg = new JSONObject();
        try {
            msg.put("event", name);
            msg.put("data", data == null ? new JSONObject() : data);
        } catch (JSONException e) {
            return;
        }
        for (Client c : clients) c.send(msg);
    }

    static void emit(String name, JSONObject data) {
        App a = App.instance;
        if (a != null && a.server != null) a.server.event(name, data);
    }

    boolean hasClients() {
        return !clients.isEmpty();
    }

    private void serve() {
        LocalServerSocket server = Sockets.listen(SOCKET);
        Log.i(App.TAG, "listening on @" + SOCKET);
        for (;;) {
            try {
                LocalSocket s = server.accept();
                int uid = s.getPeerCredentials().getUid();
                if (uid != 0 && uid != Process.SHELL_UID && uid != Process.SYSTEM_UID) {
                    s.close();
                    continue;
                }
                Client c = new Client(s);
                Thread t = new Thread(c::run, "popcan-client");
                t.setDaemon(true);
                t.start();
            } catch (IOException e) {
                Log.w(App.TAG, "accept", e);
            }
        }
    }

    private final class Client {
        final LocalSocket socket;
        final OutputStream out;

        Client(LocalSocket socket) throws IOException {
            this.socket = socket;
            this.out = socket.getOutputStream();
        }

        synchronized void send(JSONObject msg) {
            try {
                out.write((msg.toString() + "\n").getBytes(StandardCharsets.UTF_8));
                out.flush();
            } catch (IOException e) {
                close();
            }
        }

        void close() {
            clients.remove(this);
            try {
                socket.close();
            } catch (IOException ignored) {
            }
        }

        void run() {
            caller.set(socket);
            try {
                JSONObject hello = new JSONObject();
                hello.put("protocol", "popcan.device");
                hello.put("version", VERSION);
                hello.put("features", new JSONArray().put("ime").put("biometric").put("recents").put("apps").put("contacts").put("calendar").put("passkeys").put("notifications").put("displays").put("input").put("compose").put("camera").put("microphone").put("sensors").put("location").put("device").put("ui").put("browser").put("net").put("packages"));
                if (Nfc.available(app)) hello.getJSONArray("features").put("nfc");
                if (Autofill.active(app)) hello.getJSONArray("features").put("autofill").put("autofillSave");
                hello.getJSONArray("features").put("clipboard").put("isolation").put("screenshots").put("launchUri").put("uiWatchDisplays");
                hello.put("image", Version.describe());
                hello.put("uid", Process.myUid());
                Ops.features(hello.getJSONArray("features"));
                hello.getJSONArray("features").put("web").put("peerUid").put("isolationSubnets").put("browserClosed").put("ready").put("managementNetworks");
                hello.getJSONArray("features").put("dnsSteering").put("contactsVisibility").put("contactsGuard");
                hello.getJSONArray("features").put("audioOut");
                AppSettings.features(hello.getJSONArray("features"));
                hello.getJSONArray("features").put("pendingChoices").put("guardedBinds").put("netHeld").put("downloadsByApp").put("downloadsRetry").put("netLog");
                hello.getJSONArray("features").put("a11yMode").put("uiBridge").put("uiMoving").put("agentCalls").put("uiBrief").put("readingModes").put("calendarAccounts").put("calendarOccurrences").put("profileLogins").put("notificationUsers").put("browserSessions");
                if (Web.fetches(app)) hello.getJSONArray("features").put("webFetch");
                JSONObject msg = new JSONObject();
                msg.put("event", "hello");
                msg.put("data", hello);
                synchronized (Ready.class) {
                    hello.put("ready", Ready.get());
                    send(msg);
                    clients.add(this);
                }
                BufferedReader in = new BufferedReader(new InputStreamReader(socket.getInputStream(), StandardCharsets.UTF_8));
                String line;
                while ((line = in.readLine()) != null) {
                    if (!line.trim().isEmpty()) send(dispatch(line));
                }
            } catch (IOException | JSONException e) {
                Log.d(App.TAG, "client: " + e);
            } finally {
                close();
            }
        }
    }

    private JSONObject dispatch(String line) {
        JSONObject res = new JSONObject();
        Object id = null;
        try {
            JSONObject req;
            try {
                req = new JSONObject(line);
            } catch (JSONException e) {
                throw new Failure("bad_request", "not a JSON object");
            }
            id = req.opt("id");
            String method = req.optString("method", "");
            JSONObject params = req.optJSONObject("params");
            if (params == null) params = new JSONObject();
            Handler h = handler(method);
            if (h == null) throw new Failure("unknown_method", method);
            if (Ready.gated(method)) Ready.await();
            String as = req.optString("as", "");
            if (!as.isEmpty() && !as.equals("agent")) throw new Failure("bad_request", "as: agent or nothing");
            Reach.allow(method, !as.isEmpty(), params);
            h = Prints.counted(method, h);
            JSONObject result = as.isEmpty() ? Agents.owner(method, params, h) : Agents.handle(app, method, params, h);
            Reach.allow(method, !as.isEmpty(), params);
            res.put("ok", true);
            res.put("result", result instanceof Rows ? ((Rows) result).list : result == null ? new JSONObject() : result);
        } catch (Failure f) {
            fail(res, f.code, f.getMessage());
            if (f.field != null) {
                try {
                    res.getJSONObject("error").put(f.field, f.value);
                } catch (JSONException ignored) {
                }
            }
        } catch (Exception e) {
            fail(res, "internal", String.valueOf(e));
        }
        try {
            if (id != null) res.put("id", id);
        } catch (JSONException ignored) {
        }
        return res;
    }

    private static void fail(JSONObject res, String code, String message) {
        try {
            res.put("ok", false);
            res.put("error", new JSONObject().put("code", code).put("message", message == null ? "" : message));
        } catch (JSONException ignored) {
        }
    }

    private ContactsSync contacts() throws Failure {
        ContactsSync c = app.contacts;
        if (c == null) throw new Failure("not_ready", "contacts are not available before the user is unlocked");
        return c;
    }

    private CalendarSync calendar() throws Failure {
        CalendarSync c = app.calendar;
        if (c == null) throw new Failure("not_ready", "the calendar is not available before the user is unlocked");
        return c;
    }

    private Handler handler(String method) {
        if (method.startsWith("web.")) return Web.handler(app, method);
        switch (method) {
            case "ping":
                return p -> new JSONObject().put("version", VERSION);
            case "ime.state":
                return p -> Ime.state();
            case "ime.setInset":
                return Ime::setInset;
            case "ime.commit":
                return Ime::commit;
            case "ime.compose":
                return Ime::compose;
            case "ime.finishCompose":
                return Ime::finishCompose;
            case "ime.delete":
                return Ime::delete;
            case "ime.select":
                return Ime::select;
            case "ime.key":
                return Ime::key;
            case "ime.action":
                return Ime::action;
            case "ime.text":
                return Ime::text;
            case "ime.hide":
                return Ime::hide;
            case "biometric.status":
                return p -> app.biometrics.status();
            case "biometric.enroll":
                return app.biometrics::enroll;
            case "biometric.remove":
                return app.biometrics::remove;
            case "biometric.respond":
                return app.biometrics::respond;
            case "recents.show":
                return p -> {
                    RecentsActivity.toggle(app, true);
                    return null;
                };
            case "apps.list":
                return p -> Apps.list(app, p);
            case "apps.icon":
                return p -> Apps.icon(app, p);
            case "apps.colors":
                return p -> Apps.colors(app, p);
            case "contacts.push":
                return p -> contacts().push(p);
            case "contacts.pull":
                return p -> contacts().pull(p);
            case "contacts.ack":
                return p -> contacts().ack(p);
            case "contacts.list":
                return p -> contacts().list(p);
            case "contacts.reset":
                return p -> contacts().reset(p);
            case "contacts.visibility.set":
                return p -> {
                    contacts();
                    return ContactsVisibility.set(p);
                };
            case "contacts.visibility.list":
                return ContactsVisibility::list;
            case "calendar.calendars":
                return p -> calendar().calendars(p);
            case "calendar.pushCalendars":
                return p -> calendar().pushCalendars(p);
            case "calendar.push":
                return p -> calendar().push(p);
            case "calendar.pull":
                return p -> calendar().pull(p);
            case "calendar.ack":
                return p -> calendar().ack(p);
            case "calendar.list":
                return p -> calendar().list(p);
            case "calendar.accounts":
                return p -> calendar().accounts(p);
            case "calendar.events":
                return p -> calendar().events(p);
            case "calendar.reset":
                return p -> calendar().reset(p);
            case "notifications.list":
                return p -> Notifications.list(app);
            case "notifications.icon":
                return p -> Notifications.icon(app, p);
            case "notifications.open":
                return p -> Notifications.open(app, p);
            case "notifications.action":
                return p -> Notifications.action(app, p);
            case "notifications.dismiss":
                return Notifications::dismiss;
            case "notifications.snooze":
                return Notifications::snooze;
            case "notifications.settings":
                return p -> Notifications.settings(app, p);
            case "compose.list":
                return p -> Compose.list();
            case "compose.attachment":
                return Compose::attachment;
            case "compose.respond":
                return Compose::respond;
            case "display.create":
                return p -> Displays.create(app, p);
            case "display.list":
                return p -> Displays.list(app);
            case "display.remove":
                return p -> Displays.remove(app, p);
            case "display.launch":
                return p -> Displays.launch(app, p);
            case "display.screenshot":
                return Displays::screenshot;
            case "camera.image":
                return Camera::image;
            case "camera.clear":
                return Camera::clear;
            case "camera.status":
                return p -> Camera.status();
            case "microphone.status":
                return p -> Microphone.status();
            case "sensors.list":
                return p -> Sensors.list();
            case "sensors.set":
                return Sensors::set;
            case "location.set":
                return p -> DeviceControl.setLocation(app, p);
            case "location.clear":
                return p -> DeviceControl.clearLocation(app, p);
            case "device.state":
                return p -> DeviceControl.state(app);
            case "device.rotation":
                return p -> DeviceControl.setRotation(app, p);
            case "device.battery":
                return p -> DeviceControl.setBattery(app, p);
            case "device.batteryReset":
                return p -> DeviceControl.resetBattery(app);
            case "device.locale":
                return p -> DeviceControl.setLocale(app, p);
            case "device.time":
                return p -> DeviceControl.setTime(app, p);
            case "device.theme":
                return p -> DeviceControl.setTheme(app, p);
            case "device.network":
                return p -> DeviceControl.setNetwork(app, p);
            case "device.sim":
                return p -> DeviceControl.setSim(app, p);
            case "device.gcm":
                return p -> DeviceControl.setGcm(app, p);
            case "ui.tree":
                return Ui::tree;
            case "ui.find":
                return Ui::find;
            case "ui.act":
                return Ui::act;
            case "ui.wait":
                return Ui::waitFor;
            case "ui.scrollTo":
                return Ui::scrollTo;
            case "ui.watch":
                return Ui::watch;
            case "ui.subscribe":
                return UiStream::subscribe;
            case "ui.global":
                return Ui::global;
            case "a11y.state":
                return p -> Reach.state();
            case "a11y.set":
                return Reach::set;
            case "browser.open":
                return p -> Browser.openCall(app, p);
            case "browser.close":
                return p -> Browser.closeCall(app, p);
            case "browser.list":
                return p -> Browser.list(app);
            case "browser.sessions.list":
            case "browser.sessions.clear":
            case "browser.sessions.remove":
                return p -> Sessions.call(app, method, p);
            case "tasks.list":
                return p -> Browser.tasks(app, p);
            case "ui.capture":
                return Ui::capture;
            case "ui.views":
                return Ui::views;
            case "input.tap":
                return Input::tap;
            case "input.swipe":
                return Input::swipe;
            case "input.touch":
                return Input::touch;
            case "input.key":
                return Input::key;
            case "net.state":
                return p -> Network.state();
            case "net.log":
                return p -> Network.request("log", new JSONObject());
            case "net.routes.set":
                return Network::setRoutes;
            case "net.default.set":
                return Network::setDefault;
            case "net.apps.set":
                return Network::setApps;
            case "net.apps.clear":
                return p -> Network.clearApps();
            case "net.reset":
                return p -> Network.reset();
            case "net.owner":
                return Network::owner;
            case "net.downloads.retry":
                return Network::retryDownloads;
            case "net.uids":
                return p -> Network.uidList();
            case "passkeys.sync":
                return p -> Passkeys.sync(app, p);
            case "passkeys.list":
                return p -> Passkeys.list(app);
            case "passkey.respond":
                return Passkeys::respond;
            case "autofill.offer":
                return Autofill::offer;
            case "autofill.respond":
                return Autofill::respond;
            case "autofill.take":
                return Autofill::take;
            case "autofill.fill":
                return Autofill::fill;
            case "packages.install":
                return Packages::install;
            case "packages.info":
                return Packages::info;
            case "packages.list":
                return Packages::list;
            case "packages.uninstall":
                return Packages::uninstall;
            case "packages.uploads":
                return p -> Uploads.list();
            case "packages.discard":
                return Uploads::discard;
            case "packages.dexopt":
                return Dexopt::start;
            case "packages.dexopt.state":
                return Dexopt::state;
            case "packages.dexopt.cancel":
                return Dexopt::cancel;
            case "clipboard.get":
                return Clipboard::get;
            case "clipboard.set":
                return Clipboard::set;
            case "clipboard.clear":
                return Clipboard::clear;
            case "net.isolation.state":
                return Isolation::state;
            case "net.isolation.set":
                return Isolation::set;
            case "nfc.state":
                return p -> Nfc.state(app);
            case "nfc.enable":
                return p -> Nfc.enable(app, p);
            case "nfc.tag":
                return Nfc::tag;
            case "nfc.card":
                return Nfc::card;
            case "nfc.respond":
                return Nfc::respond;
            case "nfc.remove":
                return Nfc::remove;
            case "nfc.reader":
                return Nfc::reader;
            case "nfc.transceive":
                return Nfc::transceive;
            default:
                return Ops.handler(app, method);
        }
    }
}
