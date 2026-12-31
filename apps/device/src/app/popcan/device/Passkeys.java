package app.popcan.device;

import android.app.Activity;
import android.app.ActivityManager;
import android.app.PendingIntent;
import android.app.slice.Slice;
import android.app.slice.SliceSpec;
import android.content.Context;
import android.content.Intent;
import android.content.pm.Signature;
import android.content.pm.SigningInfo;
import android.credentials.CreateCredentialException;
import android.credentials.CreateCredentialResponse;
import android.credentials.Credential;
import android.credentials.GetCredentialException;
import android.credentials.GetCredentialResponse;
import android.graphics.drawable.Icon;
import android.net.Uri;
import android.os.Bundle;
import android.os.CancellationSignal;
import android.os.OutcomeReceiver;
import android.os.SystemClock;
import android.service.credentials.BeginCreateCredentialRequest;
import android.service.credentials.BeginCreateCredentialResponse;
import android.service.credentials.BeginGetCredentialOption;
import android.service.credentials.BeginGetCredentialRequest;
import android.service.credentials.BeginGetCredentialResponse;
import android.service.credentials.CallingAppInfo;
import android.service.credentials.ClearCredentialStateRequest;
import android.service.credentials.CreateCredentialRequest;
import android.service.credentials.CreateEntry;
import android.service.credentials.CredentialEntry;
import android.service.credentials.CredentialProviderService;
import android.service.credentials.GetCredentialRequest;
import android.util.Base64;
import android.util.Log;
import java.io.File;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.security.MessageDigest;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.UUID;
import java.util.concurrent.ConcurrentHashMap;
import org.json.JSONArray;
import org.json.JSONObject;

final class Passkeys {
    static final String TYPE = "androidx.credentials.TYPE_PUBLIC_KEY_CREDENTIAL";
    private static final String REQUEST_JSON = "androidx.credentials.BUNDLE_KEY_REQUEST_JSON";
    private static final String CLIENT_DATA_HASH = "androidx.credentials.BUNDLE_KEY_CLIENT_DATA_HASH";
    private static final String AUTH_JSON = "androidx.credentials.BUNDLE_KEY_AUTHENTICATION_RESPONSE_JSON";
    private static final String REG_JSON = "androidx.credentials.BUNDLE_KEY_REGISTRATION_RESPONSE_JSON";
    private static final String DOM_GET = "androidx.credentials.TYPE_GET_PUBLIC_KEY_CREDENTIAL_DOM_EXCEPTION/androidx.credentials.";
    private static final String DOM_CREATE = "androidx.credentials.TYPE_CREATE_PUBLIC_KEY_CREDENTIAL_DOM_EXCEPTION/androidx.credentials.";
    private static final String HINT = "androidx.credentials.provider.credentialEntry.";
    private static final String CREATE_HINT = "androidx.credentials.provider.createEntry.";
    private static final long TIMEOUT_MS = 120_000;
    private static final long LOOK_MS = 1000;

    static final String GET = "passkeyGet", CREATE = "passkeyCreate";

    private static final AutofillPending pending = new AutofillPending();
    private static final Map<String, PasskeyAsker> askers = new ConcurrentHashMap<>();
    private static final Object lock = new Object();

    private static File store(Context c) {
        return new File(c.getFilesDir(), "passkeys.json");
    }

    static JSONArray load(Context c) {
        synchronized (lock) {
            try {
                return new JSONArray(new String(Files.readAllBytes(store(c).toPath()), StandardCharsets.UTF_8));
            } catch (Exception e) {
                return new JSONArray();
            }
        }
    }

    private static void save(Context c, JSONArray a) throws Exception {
        synchronized (lock) {
            File tmp = new File(c.getFilesDir(), "passkeys.json.tmp");
            Files.write(tmp.toPath(), a.toString().getBytes(StandardCharsets.UTF_8));
            if (!tmp.renameTo(store(c))) throw new Server.Failure("internal", "cannot save passkeys");
        }
    }

    static JSONObject sync(Context c, JSONObject p) throws Exception {
        JSONArray in = Limits.items(p, "passkeys");
        JSONArray out = new JSONArray();
        for (int i = 0; i < in.length(); i++) {
            JSONObject k = in.getJSONObject(i);
            JSONObject r = new JSONObject();
            r.put("id", b64(k, "id"));
            r.put("rpId", Limits.id(k, "rpId"));
            r.put("userName", Limits.text(k, "userName"));
            if (k.has("userDisplayName")) r.put("userDisplayName", Limits.text(k, "userDisplayName"));
            r.put("userHandle", b64(k, "userHandle"));
            if (k.has("users")) r.put("users", users(k));
            if (k.has("lastUsed")) r.put("lastUsed", k.getLong("lastUsed"));
            out.put(r);
        }
        save(c, out);
        return new JSONObject().put("count", out.length());
    }

    private static JSONArray users(JSONObject k) throws Server.Failure {
        JSONArray in = k.optJSONArray("users"), out = new JSONArray();
        if (in == null || in.length() > Limits.ITEMS) throw new Server.Failure("bad_params", "users must be an array of at most " + Limits.ITEMS);
        for (int i = 0; i < in.length(); i++) {
            int user = in.optInt(i, -1);
            if (user < 0 || user > Apps.MAX_USER) throw new Server.Failure("bad_params", "users must hold numbers from 0 to " + Apps.MAX_USER);
            out.put(user);
        }
        return out;
    }

    private static boolean offered(JSONObject k, int user) {
        JSONArray users = k.optJSONArray("users");
        if (users == null) return !k.has("users");
        for (int i = 0; i < users.length(); i++) if (users.optInt(i, -1) == user) return true;
        return false;
    }

    static JSONObject list(Context c) throws Exception {
        return new JSONObject().put("passkeys", load(c));
    }

    static JSONObject respond(JSONObject p) throws Exception {
        String id = Limits.id(p, "requestId");
        PasskeyAsker asker = askers.get(id);
        if (asker != null && !asker.waits(procs(), tasks())) cancel(id);
        if (asker == null || !pending.deliver(id, p)) throw new Server.Failure("nothing_pending", "no passkey request " + id);
        return new JSONObject().put("answered", true);
    }

    private static void cancel(String id) {
        if (pending.cancel(id)) Server.emit("passkey.cancel", obj("requestId", id));
    }

    private static List<PasskeyAsker.Proc> procs() {
        List<PasskeyAsker.Proc> out = new ArrayList<>();
        List<ActivityManager.RunningAppProcessInfo> all = App.instance.getSystemService(ActivityManager.class).getRunningAppProcesses();
        if (all != null) for (ActivityManager.RunningAppProcessInfo i : all) out.add(new PasskeyAsker.Proc(i.pid, i.uid, i.importance));
        return out;
    }

    private static List<PasskeyAsker.Task> tasks() {
        List<PasskeyAsker.Task> out = new ArrayList<>();
        for (ActivityManager.RunningTaskInfo t : App.instance.getSystemService(ActivityManager.class).getRunningTasks(100)) {
            out.add(new PasskeyAsker.Task(t.taskId, Browser.user(t), t.baseActivity == null ? null : t.baseActivity.getPackageName(),
                    t.baseIntent.getAction()));
        }
        return out;
    }

    private static JSONObject obj(String k, Object v) {
        try {
            return new JSONObject().put(k, v);
        } catch (Exception e) {
            return new JSONObject();
        }
    }

    private static String b64(JSONObject o, String key) throws Server.Failure {
        String s = Limits.id(o, key);
        try {
            Base64.decode(s, Base64.URL_SAFE);
        } catch (IllegalArgumentException e) {
            throw new Server.Failure("bad_params", key + " must be base64url");
        }
        return s;
    }

    static String b64(byte[] b) {
        return Base64.encodeToString(b, Base64.URL_SAFE | Base64.NO_PADDING | Base64.NO_WRAP);
    }

    private static boolean ready() {
        App a = App.instance;
        return a != null && a.server != null && a.server.hasClients();
    }

    private static String origin(CallingAppInfo info, boolean[] honoured) throws Exception {
        if (info.getOrigin() != null) {
            if (!trustedChromium(info)) throw new Prompt.Answer("not_allowed");
            honoured[0] = true;
            return info.getOrigin();
        }
        honoured[0] = false;
        SigningInfo s = info.getSigningInfo();
        Signature[] now = s == null ? null : s.getApkContentsSigners();
        if (now == null || now.length == 0) throw new Prompt.Answer("not_allowed");
        return "android:apk-key-hash:" + b64(MessageDigest.getInstance("SHA-256").digest(now[0].toByteArray()));
    }

    private static boolean trustedChromium(CallingAppInfo info) {
        SigningInfo s = info.getSigningInfo();
        Signature[] now = s == null ? null : s.getApkContentsSigners();
        if (now == null || now.length == 0) return false;
        List<String> hashes = new ArrayList<>(now.length);
        for (Signature sig : now) hashes.add(Export.sha256(sig));
        return TrustedChromium.matches(info.getPackageName(), hashes);
    }

    static Bundle fromClone(int user, String method, Bundle in) {
        if (App.instance == null) return null;
        Bundle out = new Bundle();
        if (method.equals(GET)) {
            BeginGetCredentialRequest req = in.getParcelable("request", BeginGetCredentialRequest.class);
            if (req != null) out.putParcelable("response", offers(App.instance, user, req));
        } else {
            BeginCreateCredentialRequest req = in.getParcelable("request", BeginCreateCredentialRequest.class);
            if (req != null) out.putParcelable("response", place(App.instance, user, req));
        }
        return out;
    }

    private static BeginGetCredentialResponse offers(Context c, int user, BeginGetCredentialRequest req) {
        BeginGetCredentialResponse.Builder b = new BeginGetCredentialResponse.Builder();
        if (!ready()) return b.build();
        JSONArray keys = load(c);
        int n = 0;
        for (BeginGetCredentialOption o : req.getBeginGetCredentialOptions()) {
            if (!TYPE.equals(o.getType())) continue;
            try {
                JSONObject r = new JSONObject(o.getCandidateQueryData().getString(REQUEST_JSON, "{}"));
                String rp = r.optString("rpId");
                JSONArray allow = r.optJSONArray("allowCredentials");
                for (int i = 0; i < keys.length(); i++) {
                    JSONObject k = keys.getJSONObject(i);
                    if (!k.getString("rpId").equals(rp) || !offered(k, user) || !Provider.allowed(allow, k.getString("id"))) continue;
                    Intent in = new Intent(c, Prompt.class).putExtra("credentialId", k.getString("id")).putExtra("user", user)
                            .putExtra("rpId", rp).putExtra("userHandle", k.getString("userHandle"))
                            .setData(Uri.parse("popcan://passkey/" + user + "/" + n));
                    PendingIntent pi = PendingIntent.getActivity(c, n++, in, PendingIntent.FLAG_MUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
                    b.addCredentialEntry(new CredentialEntry(o, Provider.entry(c, o, k, pi)));
                }
            } catch (Exception e) {
                Log.w(App.TAG, "passkey begin get: " + e);
            }
        }
        Passwords.offer(c, user, req, b);
        return b.build();
    }

    private static BeginCreateCredentialResponse place(Context c, int user, BeginCreateCredentialRequest req) {
        BeginCreateCredentialResponse.Builder b = new BeginCreateCredentialResponse.Builder();
        if (!ready()) return b.build();
        if (Passwords.TYPE.equals(req.getType()) && Passwords.savable(user, c, req)) return b.addCreateEntry(createEntry(c, Passwords.create(c, user))).build();
        if (!TYPE.equals(req.getType())) return b.build();
        Intent in = new Intent(c, Prompt.class).putExtra("create", true).putExtra("user", user)
                .setData(Uri.parse("popcan://passkey/" + user + "/create"));
        PendingIntent pi = PendingIntent.getActivity(c, 1 << 20, in, PendingIntent.FLAG_MUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
        return b.addCreateEntry(createEntry(c, pi)).build();
    }

    private static CreateEntry createEntry(Context c, PendingIntent pi) {
        Slice.Builder s = new Slice.Builder(Uri.EMPTY, new SliceSpec("CreateEntry", 1));
        s.addText(c.getString(R.string.app_name), null, List.of(CREATE_HINT + "SLICE_HINT_USER_PROVIDER_ACCOUNT_NAME"));
        s.addIcon(Icon.createWithResource(c, R.drawable.logo), null, List.of(CREATE_HINT + "SLICE_HINT_PROFILE_ICON"));
        s.addAction(pi, new Slice.Builder(s).addHints(List.of(CREATE_HINT + "SLICE_HINT_PENDING_INTENT")).build(), null);
        s.addText("false", null, List.of(CREATE_HINT + "SLICE_HINT_AUTO_SELECT_ALLOWED"));
        return new CreateEntry(s.build());
    }

    public static class Provider extends CredentialProviderService {
        @Override
        public void onBeginGetCredential(BeginGetCredentialRequest req, CancellationSignal cancel,
                OutcomeReceiver<BeginGetCredentialResponse, android.credentials.GetCredentialException> cb) {
            new Thread(() -> cb.onResult(offered(req)), "popcan-credentials").start();
        }

        private BeginGetCredentialResponse offered(BeginGetCredentialRequest req) {
            if (Clones.user() == 0) return offers(this, 0, req);
            Bundle in = new Bundle();
            in.putParcelable("request", req);
            Bundle out = Clones.ask(this, GET, in);
            BeginGetCredentialResponse r = out == null ? null : out.getParcelable("response", BeginGetCredentialResponse.class);
            return r == null ? new BeginGetCredentialResponse.Builder().build() : r;
        }

        private static boolean allowed(JSONArray allow, String id) {
            if (allow == null || allow.length() == 0) return true;
            for (int i = 0; i < allow.length(); i++) {
                JSONObject a = allow.optJSONObject(i);
                if (a != null && id.equals(a.optString("id"))) return true;
            }
            return false;
        }

        static Slice entry(Context c, BeginGetCredentialOption o, JSONObject k, PendingIntent pi) {
            return entry(c, o, TYPE, R.string.device_passkeys_passkey, k, pi);
        }

        static Slice entry(Context c, BeginGetCredentialOption o, String type, int kind, JSONObject k, PendingIntent pi) {
            Slice.Builder s = new Slice.Builder(Uri.EMPTY, new SliceSpec(type, 1));
            s.addText(o.getId(), null, List.of(HINT + "SLICE_HINT_OPTION_ID"));
            s.addText(k.optString("id"), null, List.of(HINT + "SLICE_HINT_DEDUPLICATION_ID"));
            s.addText("false", null, List.of(HINT + "SLICE_HINT_IS_DEFAULT_ICON_PREFERRED"));
            s.addText(c.getString(kind), null, List.of(HINT + "SLICE_HINT_TYPE_DISPLAY_NAME"));
            s.addText(k.optString("userName"), null, List.of(HINT + "SLICE_HINT_USER_NAME"));
            if (k.has("userDisplayName")) {
                s.addText(k.optString("userDisplayName"), null, List.of(HINT + "SLICE_HINT_CREDENTIAL_TYPE_DISPLAY_NAME"));
            }
            s.addText("false", null, List.of(HINT + "SLICE_HINT_AUTO_ALLOWED"));
            s.addIcon(Icon.createWithResource(c, R.drawable.logo), null, List.of(HINT + "SLICE_HINT_PROFILE_ICON"));
            if (k.has("lastUsed")) s.addLong(k.optLong("lastUsed"), null, List.of(HINT + "SLICE_HINT_LAST_USED_TIME_MILLIS"));
            s.addAction(pi, new Slice.Builder(s).addHints(List.of(HINT + "SLICE_HINT_PENDING_INTENT")).build(), null);
            return s.build();
        }

        @Override
        public void onBeginCreateCredential(BeginCreateCredentialRequest req, CancellationSignal cancel,
                OutcomeReceiver<BeginCreateCredentialResponse, android.credentials.CreateCredentialException> cb) {
            new Thread(() -> cb.onResult(placed(req)), "popcan-credentials").start();
        }

        private BeginCreateCredentialResponse placed(BeginCreateCredentialRequest req) {
            if (Clones.user() == 0) return place(this, 0, req);
            Bundle in = new Bundle();
            in.putParcelable("request", req);
            Bundle out = Clones.ask(this, CREATE, in);
            BeginCreateCredentialResponse r = out == null ? null : out.getParcelable("response", BeginCreateCredentialResponse.class);
            return r == null ? new BeginCreateCredentialResponse.Builder().build() : r;
        }

        @Override
        public void onClearCredentialState(ClearCredentialStateRequest req, CancellationSignal cancel,
                OutcomeReceiver<Void, android.credentials.ClearCredentialStateException> cb) {
            cb.onResult(null);
        }
    }

    public static class Prompt extends Activity {
        private volatile String requestId;
        private int user;

        @Override
        protected void onCreate(Bundle state) {
            super.onCreate(state);
            Intent in = getIntent();
            requestId = UUID.randomUUID().toString();
            user = in.getIntExtra("user", 0);
            boolean registered = pending.register(requestId);
            boolean create = in.getBooleanExtra("create", false);
            Thread t = new Thread(() -> {
                Intent result = new Intent();
                try {
                    if (!registered) throw new Answer("unknown");
                    if (create) create(in, result);
                    else get(in, result);
                    setResult(RESULT_OK, result);
                } catch (Exception e) {
                    Log.w(App.TAG, "passkey: " + e);
                    if (create) {
                        result.putExtra(CredentialProviderService.EXTRA_CREATE_CREDENTIAL_EXCEPTION,
                                new CreateCredentialException(createError(e), e.getMessage()));
                    } else {
                        result.putExtra(CredentialProviderService.EXTRA_GET_CREDENTIAL_EXCEPTION,
                                new GetCredentialException(getError(e), e.getMessage()));
                    }
                    setResult(RESULT_OK, result);
                } finally {
                    askers.remove(requestId);
                    pending.cancel(requestId);
                    runOnUiThread(this::finish);
                }
            }, "popcan-passkey");
            t.start();
        }

        @Override
        protected void onDestroy() {
            super.onDestroy();
            cancel(requestId);
        }

        private JSONObject ask(String name, JSONObject data) throws Exception {
            PasskeyAsker asker = new PasskeyAsker(Apps.packageUid(this, data.getString("package"), user), procs(), tasks());
            askers.put(requestId, asker);
            data.put("requestId", requestId);
            if (user != 0) data.put("androidUser", user);
            Server.emit(name, data);
            Object r = null;
            for (long end = SystemClock.elapsedRealtime() + TIMEOUT_MS; r == null; r = pending.await(requestId, LOOK_MS)) {
                if (!pending.open(requestId)) throw new Answer("cancelled");
                boolean late = SystemClock.elapsedRealtime() >= end;
                if (!late && asker.waits(procs(), tasks())) continue;
                cancel(requestId);
                throw new Answer(late ? "timeout" : "cancelled");
            }
            JSONObject answer = (JSONObject) r;
            if (answer.has("error")) throw new Answer(answer.optString("error"));
            return answer;
        }

        private static final class Answer extends Exception {
            Answer(String code) {
                super(code);
            }
        }

        private static String getError(Exception e) {
            String c = e instanceof Answer ? e.getMessage() : "unknown";
            switch (c) {
                case "cancelled":
                case "timeout":
                    return GetCredentialException.TYPE_USER_CANCELED;
                case "not_allowed":
                    return DOM_GET + "TYPE_NOT_ALLOWED_ERROR";
                default:
                    return GetCredentialException.TYPE_UNKNOWN;
            }
        }

        private static String createError(Exception e) {
            String c = e instanceof Answer ? e.getMessage() : "unknown";
            switch (c) {
                case "cancelled":
                case "timeout":
                    return CreateCredentialException.TYPE_USER_CANCELED;
                case "not_allowed":
                    return DOM_CREATE + "TYPE_NOT_ALLOWED_ERROR";
                case "excluded":
                    return DOM_CREATE + "TYPE_INVALID_STATE_ERROR";
                case "not_supported":
                    return DOM_CREATE + "TYPE_NOT_SUPPORTED_ERROR";
                default:
                    return CreateCredentialException.TYPE_UNKNOWN;
            }
        }

        private static JSONObject clientData(String type, String challenge, CallingAppInfo info, String origin, boolean originHonoured) throws Exception {
            JSONObject c = new JSONObject();
            c.put("type", type).put("challenge", challenge).put("origin", origin);
            if (!originHonoured) c.put("androidPackageName", info.getPackageName());
            return c;
        }

        private static byte[] hash(Bundle data, byte[] clientDataJson) throws Exception {
            byte[] given = data.getByteArray(CLIENT_DATA_HASH);
            return given != null ? given : MessageDigest.getInstance("SHA-256").digest(clientDataJson);
        }

        private void get(Intent in, Intent result) throws Exception {
            GetCredentialRequest req = in.getParcelableExtra(CredentialProviderService.EXTRA_GET_CREDENTIAL_REQUEST,
                    GetCredentialRequest.class);
            if (req == null) throw new Answer("unknown");
            String credentialId = in.getStringExtra("credentialId");
            Bundle data = null;
            for (android.credentials.CredentialOption o : req.getCredentialOptions()) {
                if (TYPE.equals(o.getType())) data = o.getCredentialRetrievalData();
            }
            if (data == null) throw new Answer("unknown");
            JSONObject r = new JSONObject(data.getString(REQUEST_JSON, "{}"));
            CallingAppInfo info = req.getCallingAppInfo();
            boolean[] honoured = {false};
            String origin = origin(info, honoured);
            byte[] cd = clientData("webauthn.get", r.optString("challenge"), info, origin, honoured[0]).toString().getBytes(StandardCharsets.UTF_8);
            JSONObject ask = new JSONObject();
            ask.put("credentialId", credentialId).put("rpId", in.getStringExtra("rpId")).put("origin", origin)
                    .put("package", info.getPackageName()).put("clientDataHash", b64(hash(data, cd)))
                    .put("userVerification", r.optString("userVerification", "preferred"));
            JSONObject a = ask("passkey.get", ask);
            JSONObject resp = new JSONObject();
            resp.put("clientDataJSON", b64(cd));
            resp.put("authenticatorData", b64(a, "authenticatorData"));
            resp.put("signature", b64(a, "signature"));
            resp.put("userHandle", a.has("userHandle") ? b64(a, "userHandle") : in.getStringExtra("userHandle"));
            JSONObject json = new JSONObject().put("id", credentialId).put("rawId", credentialId).put("type", "public-key")
                    .put("authenticatorAttachment", "platform").put("response", resp).put("clientExtensionResults", new JSONObject());
            Bundle b = new Bundle();
            b.putString(AUTH_JSON, json.toString());
            result.putExtra(CredentialProviderService.EXTRA_GET_CREDENTIAL_RESPONSE, new GetCredentialResponse(new Credential(TYPE, b)));
            touch(credentialId);
        }

        private void touch(String id) {
            synchronized (lock) {
                touchLocked(id);
            }
        }

        private void touchLocked(String id) {
            try {
                JSONArray keys = load(this);
                for (int i = 0; i < keys.length(); i++) {
                    if (id.equals(keys.getJSONObject(i).optString("id"))) keys.getJSONObject(i).put("lastUsed", System.currentTimeMillis());
                }
                save(this, keys);
            } catch (Exception e) {
                Log.w(App.TAG, "passkey last used: " + e);
            }
        }

        private void create(Intent in, Intent result) throws Exception {
            CreateCredentialRequest req = in.getParcelableExtra(CredentialProviderService.EXTRA_CREATE_CREDENTIAL_REQUEST,
                    CreateCredentialRequest.class);
            if (req == null || !TYPE.equals(req.getType())) throw new Answer("not_supported");
            Bundle data = req.getData();
            JSONObject r = new JSONObject(data.getString(REQUEST_JSON, "{}"));
            CallingAppInfo info = req.getCallingAppInfo();
            boolean[] honoured = {false};
            String origin = origin(info, honoured);
            JSONObject rp = r.optJSONObject("rp"), account = r.optJSONObject("user");
            if (rp == null || account == null || rp.optString("id").isEmpty()) throw new Answer("not_supported");
            byte[] cd = clientData("webauthn.create", r.optString("challenge"), info, origin, honoured[0]).toString().getBytes(StandardCharsets.UTF_8);
            JSONObject ask = new JSONObject();
            ask.put("rp", rp).put("user", account).put("origin", origin).put("package", info.getPackageName())
                    .put("clientDataHash", b64(hash(data, cd)))
                    .put("pubKeyCredParams", r.optJSONArray("pubKeyCredParams") == null ? new JSONArray() : r.optJSONArray("pubKeyCredParams"))
                    .put("excludeCredentials", r.optJSONArray("excludeCredentials") == null ? new JSONArray() : r.optJSONArray("excludeCredentials"))
                    .put("authenticatorSelection", r.optJSONObject("authenticatorSelection") == null ? new JSONObject() : r.optJSONObject("authenticatorSelection"))
                    .put("attestation", r.optString("attestation", "none"));
            JSONObject a = ask("passkey.create", ask);
            String id = b64(a, "credentialId");
            JSONObject resp = new JSONObject();
            resp.put("clientDataJSON", b64(cd));
            resp.put("attestationObject", b64(a, "attestationObject"));
            resp.put("authenticatorData", b64(a, "authenticatorData"));
            resp.put("publicKey", b64(a, "publicKey"));
            resp.put("publicKeyAlgorithm", a.getInt("publicKeyAlgorithm"));
            resp.put("transports", new JSONArray().put("internal").put("hybrid"));
            JSONObject json = new JSONObject().put("id", id).put("rawId", id).put("type", "public-key")
                    .put("authenticatorAttachment", "platform").put("response", resp)
                    .put("clientExtensionResults", new JSONObject().put("credProps", new JSONObject().put("rk", true)));
            Bundle b = new Bundle();
            b.putString(REG_JSON, json.toString());
            result.putExtra(CredentialProviderService.EXTRA_CREATE_CREDENTIAL_RESPONSE, new CreateCredentialResponse(b));
            JSONObject k = new JSONObject().put("id", id).put("rpId", rp.getString("id")).put("userName", account.optString("name"))
                    .put("userHandle", account.optString("id")).put("lastUsed", System.currentTimeMillis());
            if (account.has("displayName")) k.put("userDisplayName", account.optString("displayName"));
            if (user != 0) k.put("users", new JSONArray().put(user));
            synchronized (lock) {
                JSONArray keys = load(this);
                for (int i = 0; i < keys.length(); i++) {
                    if (id.equals(keys.getJSONObject(i).optString("id"))) return;
                }
                keys.put(k);
                save(this, keys);
            }
        }
    }
}
