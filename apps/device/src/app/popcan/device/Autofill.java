package app.popcan.device;

import android.app.Activity;
import android.app.PendingIntent;
import android.app.assist.AssistStructure;
import android.app.assist.AssistStructure.ViewNode;
import android.app.assist.AssistStructure.WindowNode;
import android.content.ComponentName;
import android.content.ContentResolver;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageInfo;
import android.content.pm.PackageManager;
import android.content.pm.Signature;
import android.net.Uri;
import android.os.Bundle;
import android.os.CancellationSignal;
import android.os.Handler;
import android.os.Looper;
import android.provider.Settings;
import android.service.autofill.AutofillService;
import android.service.autofill.Dataset;
import android.service.autofill.FillCallback;
import android.service.autofill.FillContext;
import android.service.autofill.FillRequest;
import android.service.autofill.FillResponse;
import android.service.autofill.SaveCallback;
import android.service.autofill.SaveInfo;
import android.service.autofill.SaveRequest;
import android.util.Log;
import android.util.Pair;
import android.view.View;
import android.view.ViewStructure;
import android.view.autofill.AutofillId;
import android.view.autofill.AutofillValue;
import android.widget.RemoteViews;
import android.widget.Toast;
import java.security.MessageDigest;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.UUID;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.Semaphore;
import org.json.JSONArray;
import org.json.JSONObject;

final class Autofill {
    private static final long SHEET_MS = 5000 * 3;
    private static final long PICK_MS = 120_000;
    private static final int MAX_FIELDS = Limits.LIST;
    private static final int MAX_ENTRIES = Limits.LIST;
    private static final int MAX_NODES = 2000;
    private static final int MAX_FROM_CLONES = 4;
    private static final int MAX_SAVES = 4;
    static final String FILL = "fill", STOP = "stop", SAVE = "save";
    static final String DECLINED = "declined", TIMEOUT = "timeout", UNKNOWN = "unknown";

    private static final Semaphore fromClones = new Semaphore(MAX_FROM_CLONES);
    private static final AutofillPending pending = new AutofillPending();
    private static final Semaphore saves = new Semaphore(MAX_SAVES);
    private static final Map<String, JSONObject> typed = new ConcurrentHashMap<>();

    private Autofill() {}

    static boolean ready() {
        App a = App.instance;
        return a != null && a.server != null && a.server.hasClients();
    }

    static JSONObject offer(JSONObject p) throws Exception {
        String id = Limits.id(p, "requestId");
        List<AutofillEntries.Entry> raw = new ArrayList<>();
        JSONArray a = Limits.list(p, "entries");
        for (int i = 0; i < a.length(); i++) {
            JSONObject o = a.optJSONObject(i);
            if (o == null) continue;
            raw.add(new AutofillEntries.Entry(o.has("id") ? o.optString("id") : null, o.optString("label"), o.optString("username")));
        }
        List<AutofillEntries.Entry> entries = AutofillEntries.normalize(raw, MAX_ENTRIES, Limits.ID, Limits.TEXT, Limits.TEXT);
        if (!pending.deliver(id, new Offer(entries, p.optBoolean("save")))) throw new Server.Failure("nothing_pending", "no autofill request " + id);
        return new JSONObject();
    }

    static final class Offer {
        final List<AutofillEntries.Entry> entries;
        final boolean save;

        Offer(List<AutofillEntries.Entry> entries, boolean save) {
            this.entries = entries;
            this.save = save;
        }
    }

    /** The app that asks, as Android knows it, and the site when it is our browser. */
    static final class Asker {
        final int user;
        final String pkg, webDomain;
        final List<String> wire = new ArrayList<>(), hex = new ArrayList<>();

        Asker(int user, String pkg, Signature[] signers, String site) throws Exception {
            this.user = user;
            this.pkg = pkg == null ? "" : pkg;
            if (signers != null) {
                MessageDigest md = MessageDigest.getInstance("SHA-256");
                for (Signature s : signers) {
                    byte[] d = md.digest(s.toByteArray());
                    wire.add(b64(d));
                    hex.add(Uploads.hex(d));
                }
            }
            webDomain = AutofillIdentity.webDomain(this.pkg, hex, site);
        }

        boolean savable(Context c) {
            try {
                PackageManager pm = Profiles.pm(c, user);
                boolean platform = pm.checkSignatures(pkg, "android") == PackageManager.SIGNATURE_MATCH;
                Intent anySite = new Intent(Intent.ACTION_VIEW, Uri.parse("https://popcan.invalid/")).addCategory(Intent.CATEGORY_BROWSABLE).setPackage(pkg);
                boolean browser = !pm.queryIntentActivities(anySite, PackageManager.ResolveInfoFlags.of(PackageManager.MATCH_ALL)).isEmpty();
                return AutofillIdentity.savable(pkg, hex, webDomain, platform, browser);
            } catch (Exception e) {
                Log.w(App.TAG, "autofill place: " + e);
                return false;
            }
        }

        JSONObject put(JSONObject o) throws Exception {
            o.put("package", pkg).put("signers", new JSONArray(wire));
            if (user != 0) o.put("user", user);
            if (!webDomain.isEmpty()) o.put("webDomain", webDomain);
            return o;
        }
    }

    /** What the server offers this app for fields, null without an answer in time. */
    static Offer look(String requestId, Asker who, List<AutofillFields.Field> fields, long timeoutMs) throws Exception {
        if (!ready() || !pending.register(requestId)) return null;
        try {
            JSONArray fa = new JSONArray();
            for (AutofillFields.Field f : fields) {
                JSONObject o = new JSONObject();
                if (!f.hint.isEmpty()) o.put("hint", f.hint);
                if (!f.type.isEmpty()) o.put("type", f.type);
                if (!f.value.isEmpty()) o.put("value", f.value);
                fa.put(o);
            }
            Server.emit("autofill.query", who.put(new JSONObject().put("requestId", requestId)).put("fields", fa));
            Object v = pending.await(requestId, timeoutMs);
            if (v == null) stop(requestId);
            return v instanceof Offer ? (Offer) v : null;
        } finally {
            pending.cancel(requestId);
        }
    }

    /** The login behind a picked entry, null when the server gives none. The caller registered the request. */
    static JSONObject fetch(String requestId, String entryId) throws Exception {
        Server.emit("autofill.get", new JSONObject().put("requestId", requestId).put("entryId", entryId));
        Object v = pending.await(requestId, PICK_MS);
        return v instanceof JSONObject && !((JSONObject) v).has("error") ? (JSONObject) v : null;
    }

    static boolean begin(String requestId) {
        return pending.register(requestId);
    }

    static void end(String requestId) {
        pending.cancel(requestId);
    }

    static void done(String requestId, String entryId, String reason) {
        try {
            JSONObject done = new JSONObject().put("requestId", requestId).put("entryId", entryId).put("filled", reason == null);
            Server.emit("autofill.done", reason == null ? done : done.put("reason", reason));
        } catch (Exception e) {
            Log.w(App.TAG, "autofill done: " + e);
        }
    }

    /** Hands a typed login to the server and waits until it is kept: null then, else why not. */
    static String keep(String requestId, Asker who, String username, String password) {
        if (!ready() || !pending.register(requestId)) return UNKNOWN;
        try {
            JSONObject login = new JSONObject().put("password", password);
            if (!username.isEmpty()) login.put("username", username);
            typed.put(requestId, login);
            Server.emit("autofill.save", who.put(new JSONObject().put("requestId", requestId)));
            Object v = pending.await(requestId, PICK_MS);
            if (v == null) stop(requestId);
            if (!(v instanceof JSONObject)) return TIMEOUT;
            return ((JSONObject) v).has("error") ? ((JSONObject) v).optString("error") : null;
        } catch (Exception e) {
            Log.w(App.TAG, "autofill save: " + e.getClass().getSimpleName());
            return UNKNOWN;
        } finally {
            typed.remove(requestId);
            pending.cancel(requestId);
        }
    }

    static JSONObject take(JSONObject p) throws Exception {
        String id = Limits.id(p, "requestId");
        JSONObject login = typed.remove(id);
        if (login == null) throw new Server.Failure("nothing_pending", "no login to save " + id);
        return login;
    }

    static void save(int user, Bundle in) {
        App a = App.instance;
        if (a == null) return;
        if (!in.containsKey("password")) {
            Log.i(App.TAG, "autofill save: nothing to keep");
            notSaved(a);
            return;
        }
        if (!saves.tryAcquire()) {
            notSaved(a);
            return;
        }
        new Thread(() -> {
            String error;
            try {
                String pkg = in.getString("package", "");
                Asker who = new Asker(user, pkg, signers(a, user, pkg), in.getString("site", ""));
                error = who.savable(a) ? keep(UUID.randomUUID().toString(), who, in.getString("username", ""), in.getString("password", "")) : UNKNOWN;
            } catch (Exception e) {
                Log.w(App.TAG, "autofill save: " + e.getClass().getSimpleName());
                error = UNKNOWN;
            } finally {
                saves.release();
            }
            if (error == null || error.equals(DECLINED)) return;
            notSaved(a);
        }, "popcan-autofill-save").start();
    }

    private static void notSaved(Context c) {
        new Handler(Looper.getMainLooper()).post(() -> Toast.makeText(c, R.string.device_autofill_not_saved, Toast.LENGTH_LONG).show());
    }

    static JSONObject respond(JSONObject p) throws Exception {
        String id = Limits.id(p, "requestId");
        JSONObject secret = new JSONObject();
        if (p.has("error")) {
            secret.put("error", Limits.text(p, "error"));
        } else {
            if (p.has("username")) secret.put("username", Limits.text(p, "username"));
            if (p.has("password")) secret.put("password", Limits.text(p, "password"));
            if (p.has("otp")) secret.put("otp", Limits.text(p, "otp"));
        }
        if (!pending.deliver(id, secret)) throw new Server.Failure("nothing_pending", "no autofill request " + id);
        return new JSONObject().put("answered", true);
    }

    static JSONObject fill(JSONObject p) throws Exception {
        String entryId = Limits.id(p, "entryId");
        int display = p.optInt("display", 0);
        String requestId = UUID.randomUUID().toString();
        pending.register(requestId);
        try {
            JSONObject secret = fetch(requestId, entryId);
            if (secret == null) return new JSONObject().put("filled", false);
            String password = secret.optString("password", "");
            String username = secret.optString("username", "");
            String otp = secret.optString("otp", "");
            String text = !password.isEmpty() ? password : !username.isEmpty() ? username : otp;
            boolean filled = !text.isEmpty() && Ui.setFocusedText(display, text);
            return new JSONObject().put("filled", filled);
        } finally {
            pending.cancel(requestId);
        }
    }

    static boolean active(Context ctx) {
        ComponentName me = new ComponentName(ctx, Service.class);
        String current = Settings.Secure.getString(ctx.getContentResolver(), "autofill_service");
        return me.flattenToString().equals(current);
    }

    static boolean ensure(Context ctx) {
        try {
            ContentResolver cr = ctx.getContentResolver();
            String current = Settings.Secure.getString(cr, "autofill_service");
            if (current != null && !current.isEmpty()) return true;
            return Settings.Secure.putString(cr, "autofill_service", new ComponentName(ctx, Service.class).flattenToString());
        } catch (SecurityException e) {
            Log.w(App.TAG, "autofill: " + e);
            return false;
        }
    }

    static Bundle fromClone(int user, Bundle in) {
        String requestId = in.getString("requestId");
        AssistStructure structure = in.getParcelable("structure", AssistStructure.class);
        if (structure == null || !fromClones.tryAcquire()) return null;
        try {
            Bundle out = new Bundle();
            AutofillId focused = in.getParcelable("focused", AutofillId.class);
            out.putParcelable("response", offers(App.instance, user, requestId, structure, focused));
            return out;
        } finally {
            fromClones.release();
        }
    }

    static void stop(String requestId) {
        if (pending.cancel(requestId)) Server.emit("autofill.cancel", obj("requestId", requestId));
    }

    private static String b64(byte[] b) {
        return Passkeys.b64(b);
    }

    private static final class Scan {
        final List<Seen> fields = new ArrayList<>();
        final AutofillTargets<AutofillId> targets = new AutofillTargets<>();
        final AutofillId focused;
        int budget = MAX_NODES;

        Scan(AutofillId focused) {
            this.focused = focused;
        }
    }

    private static final class Seen {
        final AutofillId id;
        final String[] hints;
        final String site, type, value, typed;

        Seen(AutofillId id, AutofillTargets.Shape s, String value, String typed) {
            this.id = id;
            hints = s.hints;
            site = s.site;
            type = String.valueOf(s.inputType);
            this.value = value;
            this.typed = typed;
        }
    }

    public static class Service extends AutofillService {
        @Override
        public void onFillRequest(FillRequest request, CancellationSignal cancel, FillCallback callback) {
            List<FillContext> ctxs = request.getFillContexts();
            if (ctxs == null || ctxs.isEmpty()) {
                callback.onSuccess(null);
                return;
            }
            FillContext last = ctxs.get(ctxs.size() - 1);
            AssistStructure structure = last.getStructure();
            AutofillId focused = last.getFocusedId();
            String requestId = UUID.randomUUID().toString();
            boolean clone = Clones.user() != 0;
            Bundle in = new Bundle();
            in.putString("requestId", requestId);
            cancel.setOnCancelListener(() -> {
                if (clone) Clones.ask(this, STOP, in);
                else stop(requestId);
            });
            new Thread(() -> {
                FillResponse r;
                if (cancel.isCanceled()) {
                    r = null;
                } else if (clone) {
                    Bundle ask = new Bundle(in);
                    ask.putParcelable("structure", structure);
                    ask.putParcelable("focused", focused);
                    Bundle out = Clones.ask(this, FILL, ask);
                    r = out == null ? null : out.getParcelable("response", FillResponse.class);
                } else {
                    r = offers(this, 0, requestId, structure, focused);
                }
                callback.onSuccess(r);
            }, "popcan-autofill").start();
        }

        @Override
        public void onSaveRequest(SaveRequest request, SaveCallback callback) {
            List<FillContext> ctxs = request.getFillContexts();
            callback.onSuccess();
            new Thread(() -> {
                AutofillSaves.Login l = login(ctxs);
                Bundle in = new Bundle();
                if (l != null) {
                    in.putString("package", l.packageName);
                    in.putString("site", l.site);
                    in.putString("username", l.username);
                    in.putString("password", l.password);
                }
                if (Clones.user() != 0) Clones.ask(this, SAVE, in);
                else save(0, in);
            }, "popcan-autofill-save").start();
        }
    }

    private static AutofillSaves.Login login(List<FillContext> ctxs) {
        List<AutofillSaves.Screen<AutofillId>> screens = new ArrayList<>();
        for (FillContext c : ctxs) {
            Scan scan = scan(c.getStructure(), c.getFocusedId());
            Map<AutofillId, String> values = new HashMap<>();
            for (Seen f : scan.fields) values.put(f.id, f.typed);
            screens.add(new AutofillSaves.Screen<>(pkg(c.getStructure()), scan.targets, values));
        }
        return AutofillSaves.login(screens);
    }

    private static String pkg(AssistStructure s) {
        ComponentName component = s.getActivityComponent();
        return component == null ? "" : component.getPackageName();
    }

    private static Scan scan(AssistStructure structure, AutofillId focused) {
        Scan scan = new Scan(focused);
        for (int i = 0; i < structure.getWindowNodeCount(); i++) {
            WindowNode w = structure.getWindowNodeAt(i);
            if (w.getRootViewNode() != null) walk(w.getRootViewNode(), scan, "", true);
        }
        return scan;
    }

    private static FillResponse offers(Context ctx, int user, String requestId, AssistStructure structure, AutofillId focused) {
        if (ctx == null || !ready()) return null;
        try {
            String pkg = pkg(structure);
            Scan scan = scan(structure, focused);
            if (scan.targets.all().isEmpty() && scan.targets.keepable().isEmpty()) return null;
            Asker who = new Asker(user, pkg, signers(ctx, user, pkg), scan.targets.site());
            Offer o = look(requestId, who, AutofillFields.normalize(reported(scan), MAX_FIELDS, Limits.ID, Limits.TEXT), SHEET_MS);
            if (o == null) return null;
            return response(o.entries, scan, requestId, user, o.save && who.savable(ctx) ? saveInfo(scan, who) : null);
        } catch (Exception e) {
            Log.w(App.TAG, "autofill query: " + e);
            return null;
        }
    }

    private static SaveInfo saveInfo(Scan scan, Asker who) {
        List<AutofillId> passwords = scan.targets.keepable();
        AutofillId name = scan.targets.nameOnly();
        if (passwords.isEmpty()) {
            if (name == null) return null;
            return new SaveInfo.Builder(SaveInfo.SAVE_DATA_TYPE_USERNAME, new AutofillId[] {name}).setFlags(SaveInfo.FLAG_DELAY_SAVE).build();
        }
        SaveInfo.Builder b;
        if (passwords.size() == 1) b = new SaveInfo.Builder(SaveInfo.SAVE_DATA_TYPE_PASSWORD, new AutofillId[] {passwords.get(0)});
        else b = new SaveInfo.Builder(SaveInfo.SAVE_DATA_TYPE_PASSWORD).setOptionalIds(passwords.toArray(new AutofillId[0]));
        if (who.webDomain.isEmpty()) b.setFlags(SaveInfo.FLAG_SAVE_ON_ALL_VIEWS_INVISIBLE);
        return b.build();
    }

    private static Signature[] signers(Context ctx, int user, String pkg) {
        if (pkg == null || pkg.isEmpty()) return null;
        try {
            PackageInfo pi = Profiles.pm(ctx, user).getPackageInfo(pkg, PackageManager.PackageInfoFlags.of(PackageManager.GET_SIGNING_CERTIFICATES));
            return pi.signingInfo == null ? null : pi.signingInfo.getApkContentsSigners();
        } catch (Exception e) {
            Log.w(App.TAG, "autofill signers: " + e);
            return null;
        }
    }

    private static List<AutofillFields.Field> reported(Scan scan) {
        List<AutofillFields.Field> out = new ArrayList<>();
        for (Seen f : scan.fields) if (f.site.equals(scan.targets.site())) out.add(new AutofillFields.Field(scan.targets.hint(f.id), f.type, f.value));
        return out;
    }

    private static void walk(ViewNode n, Scan scan, String site, boolean shown) {
        if (scan.budget-- <= 0 || n == null) return;
        String domain = n.getWebDomain();
        if (domain != null && !domain.isEmpty()) {
            String scheme = n.getWebScheme();
            if (scheme != null && !scheme.isEmpty()) site = scheme + "://" + domain;
            else if (!site.endsWith("://" + domain)) site = domain;
        }
        AutofillTargets.Shape s = shape(n);
        s.site = site;
        if (s.tag.equalsIgnoreCase("form")) scan.targets.form(s.site, s.name, s.id);
        AutofillId id = n.getAutofillId();
        s.focused = scan.focused == null ? n.isFocused() : scan.focused.equals(id);
        shown &= n.getVisibility() == View.VISIBLE;
        if (id != null && n.getAutofillType() != View.AUTOFILL_TYPE_NONE) {
            CharSequence text = n.getText();
            AutofillValue value = n.getAutofillValue();
            CharSequence typed = value != null && value.isText() ? value.getTextValue() : text;
            scan.fields.add(new Seen(id, s, text == null ? "" : text.toString(), typed == null ? "" : typed.toString()));
            if (n.getAutofillType() == View.AUTOFILL_TYPE_TEXT && (shown || s.focused)) scan.targets.add(id, s);
        }
        for (int i = 0; i < n.getChildCount(); i++) walk(n.getChildAt(i), scan, site, shown);
    }

    private static AutofillTargets.Shape shape(ViewNode n) {
        AutofillTargets.Shape s = new AutofillTargets.Shape();
        s.hints = n.getAutofillHints();
        s.inputType = n.getInputType();
        s.maxLength = n.getMaxTextLength();
        s.placeholder = text(n.getHint());
        s.label = text(n.getContentDescription());
        s.id = text(n.getIdEntry());
        ViewStructure.HtmlInfo html = n.getHtmlInfo();
        if (html == null) return s;
        s.tag = text(html.getTag());
        if (html.getAttributes() == null) return s;
        for (Pair<String, String> a : html.getAttributes()) {
            if (a == null || a.first == null || a.second == null || a.second.isEmpty()) continue;
            switch (a.first.toLowerCase(Locale.ROOT)) {
                case "type":
                    s.type = a.second;
                    break;
                case "name":
                    s.name = a.second;
                    break;
                case "id":
                    s.id = a.second;
                    break;
                case "label":
                    s.label = a.second;
                    break;
                case "placeholder":
                    s.placeholder = a.second;
                    break;
                case "autocomplete":
                    if (s.hints == null || s.hints.length == 0) s.hints = a.second.trim().split("\\s+");
                    break;
                case "maxlength":
                    if (a.second.matches("\\d{1,6}")) s.maxLength = Integer.parseInt(a.second);
                    break;
                default:
            }
        }
        return s;
    }

    private static String text(CharSequence s) {
        return s == null ? "" : AutofillFields.cap(s.toString(), Limits.TEXT);
    }

    private static FillResponse response(List<AutofillEntries.Entry> entries, Scan scan, String requestId, int user, SaveInfo save) {
        List<AutofillId> all = scan.targets.all();
        if (all.isEmpty()) entries = List.of();
        if (entries.isEmpty() && save == null) return null;
        App app = App.instance;
        FillResponse.Builder rb = new FillResponse.Builder();
        int code = 0;
        for (AutofillEntries.Entry e : entries) {
            RemoteViews rv = presentation(app, e);
            Dataset.Builder db = new Dataset.Builder(rv);
            for (AutofillId id : all) db.setValue(id, null, rv);
            Intent in = new Intent(app, Pick.class).setData(Uri.parse("popcan://autofill/" + user));
            in.putExtra("requestId", requestId);
            in.putExtra("entryId", e.id);
            in.putParcelableArrayListExtra("usernameIds", new ArrayList<>(scan.targets.usernames()));
            in.putParcelableArrayListExtra("passwordIds", new ArrayList<>(scan.targets.passwords()));
            in.putParcelableArrayListExtra("otpIds", new ArrayList<>(scan.targets.codes()));
            PendingIntent pi = PendingIntent.getActivity(app, code++, in, PendingIntent.FLAG_MUTABLE | PendingIntent.FLAG_CANCEL_CURRENT);
            db.setAuthentication(pi.getIntentSender());
            rb.addDataset(db.build());
        }
        if (save != null) rb.setSaveInfo(save);
        return rb.build();
    }

    private static RemoteViews presentation(Context ctx, AutofillEntries.Entry e) {
        RemoteViews rv = new RemoteViews(ctx.getPackageName(), android.R.layout.simple_list_item_1);
        rv.setTextViewText(android.R.id.text1, AutofillEntries.title(e));
        return rv;
    }

    private static JSONObject obj(String key, Object value) {
        try {
            return new JSONObject().put(key, value);
        } catch (Exception e) {
            return new JSONObject();
        }
    }

    public static class Pick extends Activity {
        private volatile String requestId;

        @Override
        protected void onCreate(Bundle state) {
            super.onCreate(state);
            Intent in = getIntent();
            String entryId = in.getStringExtra("entryId");
            List<AutofillId> users = in.getParcelableArrayListExtra("usernameIds", AutofillId.class);
            List<AutofillId> passwords = in.getParcelableArrayListExtra("passwordIds", AutofillId.class);
            List<AutofillId> otps = in.getParcelableArrayListExtra("otpIds", AutofillId.class);
            requestId = in.getStringExtra("requestId");
            if (requestId == null || requestId.isEmpty()) {
                setResult(RESULT_CANCELED);
                finish();
                return;
            }
            pending.register(requestId);
            boolean[] given = {false};
            String[] failed = {null};
            Thread t = new Thread(() -> {
                try {
                    if (entryId == null || entryId.isEmpty()) throw new IllegalStateException("no entryId");
                    JSONObject secret = fetch(requestId, entryId);
                    if (secret == null) throw new IllegalStateException("refused");
                    given[0] = true;
                    Map<AutofillId, String> values = AutofillTargets.values(users, passwords, otps,
                            secret.optString("username", ""), secret.optString("password", ""), secret.optString("otp", ""));
                    if (values.isEmpty()) {
                        failed[0] = "no_value";
                        throw new IllegalStateException("no value for the fields");
                    }
                    Dataset ds = dataset(values);
                    Intent result = new Intent();
                    result.putExtra(android.view.autofill.AutofillManager.EXTRA_AUTHENTICATION_RESULT, ds);
                    setResult(RESULT_OK, result);
                } catch (Exception e) {
                    Log.w(App.TAG, "autofill pick: " + e);
                    if (failed[0] == null) failed[0] = "failed";
                    setResult(RESULT_CANCELED);
                } finally {
                    pending.cancel(requestId);
                    runOnUiThread(() -> end(entryId, given[0], failed[0]));
                }
            }, "popcan-autofill-pick");
            t.start();
        }

        private void end(String entryId, boolean given, String failed) {
            boolean gone = isFinishing() || isDestroyed();
            String reason = failed != null ? failed : gone ? "gone" : null;
            finish();
            if (!given) return;
            if (reason != null) Toast.makeText(this, R.string.device_autofill_not_filled, Toast.LENGTH_LONG).show();
            done(requestId, entryId, reason);
        }

        @Override
        protected void onDestroy() {
            super.onDestroy();
            stop(requestId);
        }

        private Dataset dataset(Map<AutofillId, String> values) {
            RemoteViews rv = new RemoteViews(getPackageName(), android.R.layout.simple_list_item_1);
            rv.setTextViewText(android.R.id.text1, AutofillEntries.isolate(getString(R.string.app_name)));
            Dataset.Builder db = new Dataset.Builder(rv);
            for (Map.Entry<AutofillId, String> v : values.entrySet()) db.setValue(v.getKey(), AutofillValue.forText(v.getValue()), rv);
            return db.build();
        }
    }
}
