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
import android.content.pm.SigningInfo;
import android.net.Uri;
import android.os.Bundle;
import android.os.CancellationSignal;
import android.provider.Settings;
import android.service.autofill.AutofillService;
import android.service.autofill.Dataset;
import android.service.autofill.FillCallback;
import android.service.autofill.FillContext;
import android.service.autofill.FillRequest;
import android.service.autofill.FillResponse;
import android.service.autofill.SaveCallback;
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
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.UUID;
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
    static final String FILL = "fill", STOP = "stop";

    private static final Semaphore fromClones = new Semaphore(MAX_FROM_CLONES);
    private static final AutofillPending pending = new AutofillPending();

    private Autofill() {}

    private static boolean ready() {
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
        if (!pending.deliver(id, entries)) throw new Server.Failure("nothing_pending", "no autofill request " + id);
        return new JSONObject();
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
            Server.emit("autofill.get", new JSONObject().put("requestId", requestId).put("entryId", entryId));
            Object v = pending.await(requestId, PICK_MS);
            if (!(v instanceof JSONObject)) return new JSONObject().put("filled", false);
            JSONObject secret = (JSONObject) v;
            if (secret.has("error")) return new JSONObject().put("filled", false);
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
        final String site, type, value;

        Seen(AutofillId id, AutofillTargets.Shape s, String value) {
            this.id = id;
            hints = s.hints;
            site = s.site;
            type = String.valueOf(s.inputType);
            this.value = value;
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
            callback.onSuccess();
        }
    }

    private static FillResponse offers(Context ctx, int user, String requestId, AssistStructure structure, AutofillId focused) {
        if (ctx == null || !ready() || !pending.register(requestId)) return null;
        try {
            ComponentName component = structure.getActivityComponent();
            String pkg = component == null ? "" : component.getPackageName();
            List<String> wire = new ArrayList<>();
            List<String> hex = new ArrayList<>();
            signers(ctx, user, pkg, wire, hex);
            Scan scan = new Scan(focused);
            for (int i = 0; i < structure.getWindowNodeCount(); i++) {
                WindowNode w = structure.getWindowNodeAt(i);
                if (w.getRootViewNode() != null) walk(w.getRootViewNode(), scan, "", true);
            }
            if (scan.targets.all().isEmpty()) return null;
            String webDomain = AutofillIdentity.webDomain(pkg, hex, scan.targets.site());
            List<AutofillFields.Field> fields = AutofillFields.normalize(reported(scan), MAX_FIELDS, Limits.ID, Limits.TEXT);
            JSONObject query = new JSONObject().put("requestId", requestId).put("package", pkg).put("signers", new JSONArray(wire));
            if (user != 0) query.put("user", user);
            if (!webDomain.isEmpty()) query.put("webDomain", webDomain);
            JSONArray fa = new JSONArray();
            for (AutofillFields.Field f : fields) {
                JSONObject o = new JSONObject();
                if (!f.hint.isEmpty()) o.put("hint", f.hint);
                if (!f.type.isEmpty()) o.put("type", f.type);
                if (!f.value.isEmpty()) o.put("value", f.value);
                fa.put(o);
            }
            query.put("fields", fa);
            Server.emit("autofill.query", query);
            Object v = pending.await(requestId, SHEET_MS);
            if (!(v instanceof List)) {
                if (v == null) stop(requestId);
                return null;
            }
            @SuppressWarnings("unchecked")
            List<AutofillEntries.Entry> entries = (List<AutofillEntries.Entry>) v;
            return response(entries, scan, requestId, user);
        } catch (Exception e) {
            Log.w(App.TAG, "autofill query: " + e);
            return null;
        } finally {
            pending.cancel(requestId);
        }
    }

    private static void signers(Context ctx, int user, String pkg, List<String> wire, List<String> hex) {
        if (pkg == null || pkg.isEmpty()) return;
        try {
            PackageInfo pi = Profiles.pm(ctx, user).getPackageInfo(pkg, PackageManager.PackageInfoFlags.of(PackageManager.GET_SIGNING_CERTIFICATES));
            SigningInfo si = pi.signingInfo;
            Signature[] sigs = si == null ? null : si.getApkContentsSigners();
            if (sigs == null) return;
            MessageDigest md = MessageDigest.getInstance("SHA-256");
            for (Signature s : sigs) {
                byte[] d = md.digest(s.toByteArray());
                wire.add(b64(d));
                hex.add(Uploads.hex(d));
            }
        } catch (Exception e) {
            Log.w(App.TAG, "autofill signers: " + e);
        }
    }

    private static List<AutofillFields.Field> reported(Scan scan) {
        List<AutofillFields.Field> out = new ArrayList<>();
        for (Seen f : scan.fields) if (f.site.equals(scan.targets.site())) out.add(new AutofillFields.Field(scan.targets.hint(f.id, f.hints), f.type, f.value));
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
            scan.fields.add(new Seen(id, s, text == null ? "" : text.toString()));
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

    private static FillResponse response(List<AutofillEntries.Entry> entries, Scan scan, String requestId, int user) {
        List<AutofillId> all = scan.targets.all();
        if (entries.isEmpty() || all.isEmpty()) return null;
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
                    Server.emit("autofill.get", new JSONObject().put("requestId", requestId).put("entryId", entryId));
                    Object v = pending.await(requestId, PICK_MS);
                    if (!(v instanceof JSONObject)) throw new IllegalStateException("timeout");
                    JSONObject secret = (JSONObject) v;
                    if (secret.has("error")) throw new IllegalStateException("refused");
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
            try {
                JSONObject done = new JSONObject().put("requestId", requestId).put("entryId", entryId).put("filled", reason == null);
                Server.emit("autofill.done", reason == null ? done : done.put("reason", reason));
            } catch (Exception e) {
                Log.w(App.TAG, "autofill done: " + e);
            }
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
