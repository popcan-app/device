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
import android.view.View;
import android.view.autofill.AutofillId;
import android.view.autofill.AutofillValue;
import android.widget.RemoteViews;
import java.security.MessageDigest;
import java.util.ArrayList;
import java.util.List;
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
            out.putParcelable("response", offers(App.instance, user, requestId, structure));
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
        final List<AutofillFields.Field> fields = new ArrayList<>();
        final AutofillTargets<AutofillId> targets = new AutofillTargets<>();
        String webDomain = "";
        int budget = MAX_NODES;
    }

    public static class Service extends AutofillService {
        @Override
        public void onFillRequest(FillRequest request, CancellationSignal cancel, FillCallback callback) {
            List<FillContext> ctxs = request.getFillContexts();
            if (ctxs == null || ctxs.isEmpty()) {
                callback.onSuccess(null);
                return;
            }
            AssistStructure structure = ctxs.get(ctxs.size() - 1).getStructure();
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
                    Bundle out = Clones.ask(this, FILL, ask);
                    r = out == null ? null : out.getParcelable("response", FillResponse.class);
                } else {
                    r = offers(this, 0, requestId, structure);
                }
                callback.onSuccess(r);
            }, "popcan-autofill").start();
        }

        @Override
        public void onSaveRequest(SaveRequest request, SaveCallback callback) {
            callback.onSuccess();
        }
    }

    private static FillResponse offers(Context ctx, int user, String requestId, AssistStructure structure) {
        if (ctx == null || !ready() || !pending.register(requestId)) return null;
        try {
            ComponentName component = structure.getActivityComponent();
            String pkg = component == null ? "" : component.getPackageName();
            List<String> wire = new ArrayList<>();
            List<String> hex = new ArrayList<>();
            signers(ctx, user, pkg, wire, hex);
            Scan scan = new Scan();
            for (int i = 0; i < structure.getWindowNodeCount(); i++) {
                WindowNode w = structure.getWindowNodeAt(i);
                if (w.getRootViewNode() != null) walk(w.getRootViewNode(), scan);
            }
            String webDomain = AutofillIdentity.webDomain(pkg, hex, scan.webDomain);
            List<AutofillFields.Field> fields = AutofillFields.normalize(scan.fields, MAX_FIELDS, Limits.ID, Limits.TEXT);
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

    private static void walk(ViewNode n, Scan scan) {
        if (scan.budget-- <= 0 || n == null) return;
        if (scan.webDomain.isEmpty() && n.getWebDomain() != null && !n.getWebDomain().isEmpty()) {
            String scheme = n.getWebScheme();
            scan.webDomain = scheme == null || scheme.isEmpty() ? n.getWebDomain() : scheme + "://" + n.getWebDomain();
        }
        AutofillId id = n.getAutofillId();
        if (id != null && n.getAutofillType() != View.AUTOFILL_TYPE_NONE) {
            String[] hints = n.getAutofillHints();
            int inputType = n.getInputType();
            CharSequence text = n.getText();
            scan.fields.add(new AutofillFields.Field(AutofillTargets.hint(hints), String.valueOf(inputType), text == null ? "" : text.toString()));
            scan.targets.add(id, hints, inputType, n.isFocused());
        }
        for (int i = 0; i < n.getChildCount(); i++) walk(n.getChildAt(i), scan);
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
            in.putParcelableArrayListExtra("passwordIds", new ArrayList<>(scan.targets.passwords));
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
            Thread t = new Thread(() -> {
                try {
                    if (entryId == null || entryId.isEmpty()) throw new IllegalStateException("no entryId");
                    Server.emit("autofill.get", new JSONObject().put("requestId", requestId).put("entryId", entryId));
                    Object v = pending.await(requestId, PICK_MS);
                    if (!(v instanceof JSONObject)) throw new IllegalStateException("timeout");
                    JSONObject secret = (JSONObject) v;
                    if (secret.has("error")) throw new IllegalStateException("refused");
                    Dataset ds = dataset(secret, users, passwords, otps);
                    Intent result = new Intent();
                    result.putExtra(android.view.autofill.AutofillManager.EXTRA_AUTHENTICATION_RESULT, ds);
                    setResult(RESULT_OK, result);
                } catch (Exception e) {
                    setResult(RESULT_CANCELED);
                } finally {
                    pending.cancel(requestId);
                    runOnUiThread(this::finish);
                }
            }, "popcan-autofill-pick");
            t.start();
        }

        @Override
        protected void onDestroy() {
            super.onDestroy();
            stop(requestId);
        }

        private Dataset dataset(JSONObject secret, List<AutofillId> users, List<AutofillId> passwords, List<AutofillId> otps) {
            RemoteViews rv = new RemoteViews(getPackageName(), android.R.layout.simple_list_item_1);
            rv.setTextViewText(android.R.id.text1, AutofillEntries.isolate(getString(R.string.app_name)));
            Dataset.Builder db = new Dataset.Builder(rv);
            String username = secret.optString("username", "");
            String password = secret.optString("password", "");
            String otp = secret.optString("otp", "");
            if (!username.isEmpty() && users != null) for (AutofillId id : users) db.setValue(id, AutofillValue.forText(username), rv);
            if (!password.isEmpty() && passwords != null) for (AutofillId id : passwords) db.setValue(id, AutofillValue.forText(password), rv);
            if (!otp.isEmpty() && otps != null) {
                for (int i = 0; i < otps.size(); i++) db.setValue(otps.get(i), AutofillValue.forText(AutofillTargets.part(otp, i, otps.size())), rv);
            }
            return db.build();
        }
    }
}
