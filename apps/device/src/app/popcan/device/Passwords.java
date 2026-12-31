package app.popcan.device;

import android.app.Activity;
import android.app.PendingIntent;
import android.content.Context;
import android.content.Intent;
import android.content.pm.SigningInfo;
import android.credentials.CreateCredentialException;
import android.credentials.CreateCredentialResponse;
import android.credentials.Credential;
import android.credentials.GetCredentialException;
import android.credentials.GetCredentialResponse;
import android.net.Uri;
import android.os.Bundle;
import android.service.credentials.BeginCreateCredentialRequest;
import android.service.credentials.BeginGetCredentialOption;
import android.service.credentials.BeginGetCredentialRequest;
import android.service.credentials.BeginGetCredentialResponse;
import android.service.credentials.CallingAppInfo;
import android.service.credentials.CreateCredentialRequest;
import android.service.credentials.CredentialEntry;
import android.service.credentials.CredentialProviderService;
import android.service.credentials.GetCredentialRequest;
import android.util.Log;
import java.util.ArrayList;
import java.util.List;
import java.util.UUID;
import org.json.JSONObject;

/** Passwords in Android's Credential Manager: the logins, their rules and the way to the server are those of Autofill. */
final class Passwords {
    static final String TYPE = Credential.TYPE_PASSWORD_CREDENTIAL;
    private static final String ID = "androidx.credentials.BUNDLE_KEY_ID", PASSWORD = "androidx.credentials.BUNDLE_KEY_PASSWORD";
    private static final String ALLOWED_IDS = "androidx.credentials.BUNDLE_KEY_ALLOWED_USER_IDS";
    /** Android gives a provider 3 s for its entries. */
    private static final long LOOK_MS = 2000;

    private Passwords() {}

    /** Null for an app that names a site without being our browser. */
    private static Autofill.Asker asker(int user, CallingAppInfo info) throws Exception {
        if (info == null) return null;
        SigningInfo s = info.getSigningInfo();
        Autofill.Asker who = new Autofill.Asker(user, info.getPackageName(), s == null ? null : s.getApkContentsSigners(), info.getOrigin());
        boolean browser = TrustedChromium.matches(who.pkg, who.hex);
        return who.hex.isEmpty() || browser == who.webDomain.isEmpty() || info.getOrigin() != null && !browser ? null : who;
    }

    static void offer(Context c, int user, BeginGetCredentialRequest req, BeginGetCredentialResponse.Builder b) {
        List<BeginGetCredentialOption> wanted = new ArrayList<>();
        for (BeginGetCredentialOption o : req.getBeginGetCredentialOptions()) if (TYPE.equals(o.getType())) wanted.add(o);
        if (wanted.isEmpty()) return;
        try {
            Autofill.Asker who = asker(user, req.getCallingAppInfo());
            if (who == null) return;
            String requestId = UUID.randomUUID().toString();
            List<AutofillFields.Field> fields = List.of(new AutofillFields.Field(AutofillTargets.USERNAME, "", ""), new AutofillFields.Field(AutofillTargets.PASSWORD, "", ""));
            Autofill.Offer offer = Autofill.look(requestId, who, fields, LOOK_MS);
            if (offer == null) return;
            int n = 0;
            for (BeginGetCredentialOption o : wanted) {
                List<String> allowed = o.getCandidateQueryData().getStringArrayList(ALLOWED_IDS);
                for (AutofillEntries.Entry e : offer.entries) {
                    if (allowed != null && !allowed.isEmpty() && !allowed.contains(e.username)) continue;
                    String name = e.username.isEmpty() ? e.label : e.username;
                    if (name.isEmpty()) continue;
                    Intent in = new Intent(c, Prompt.class).putExtra("requestId", requestId).putExtra("entryId", e.id).putExtra("user", user)
                            .putExtra("package", who.pkg).putExtra("site", who.webDomain).putExtra("name", name)
                            .setData(Uri.parse("popcan://password/" + user + "/" + n));
                    PendingIntent pi = PendingIntent.getActivity(c, n++, in, PendingIntent.FLAG_MUTABLE | PendingIntent.FLAG_CANCEL_CURRENT);
                    JSONObject shown = new JSONObject().put("id", e.id).put("userName", name).put("userDisplayName", e.label);
                    b.addCredentialEntry(new CredentialEntry(o, Passkeys.Provider.entry(c, o, TYPE, R.string.device_passwords_password, shown, pi)));
                }
            }
        } catch (Exception e) {
            Log.w(App.TAG, "password begin get: " + e);
        }
    }

    static boolean savable(int user, Context c, BeginCreateCredentialRequest req) {
        try {
            Autofill.Asker who = asker(user, req.getCallingAppInfo());
            if (who == null || !who.savable(c)) return false;
            Autofill.Offer offer = Autofill.look(UUID.randomUUID().toString(), who, List.of(), LOOK_MS);
            return offer != null && offer.save;
        } catch (Exception e) {
            Log.w(App.TAG, "password begin create: " + e);
            return false;
        }
    }

    static PendingIntent create(Context c, int user) {
        Intent in = new Intent(c, Prompt.class).putExtra("create", true).putExtra("user", user).setData(Uri.parse("popcan://password/" + user + "/create"));
        return PendingIntent.getActivity(c, 1 << 20, in, PendingIntent.FLAG_MUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
    }

    public static class Prompt extends Activity {
        private volatile String requestId;

        @Override
        protected void onCreate(Bundle state) {
            super.onCreate(state);
            Intent in = getIntent();
            boolean create = in.getBooleanExtra("create", false);
            requestId = create ? UUID.randomUUID().toString() : in.getStringExtra("requestId");
            boolean open = create || Autofill.begin(requestId);
            new Thread(() -> {
                if (create) create(in);
                else get(in, open);
            }, "popcan-password").start();
        }

        @Override
        protected void onDestroy() {
            super.onDestroy();
            Autofill.stop(requestId);
        }

        private void get(Intent in, boolean open) {
            String entryId = in.getStringExtra("entryId"), failed = "failed";
            JSONObject login = null;
            Intent result = new Intent();
            try {
                GetCredentialRequest req = in.getParcelableExtra(CredentialProviderService.EXTRA_GET_CREDENTIAL_REQUEST, GetCredentialRequest.class);
                Autofill.Asker who = req == null || !open ? null : asker(in.getIntExtra("user", 0), req.getCallingAppInfo());
                if (who != null && who.pkg.equals(in.getStringExtra("package")) && who.webDomain.equals(in.getStringExtra("site"))) login = Autofill.fetch(requestId, entryId);
                String password = login == null ? "" : login.optString("password", "");
                if (password.isEmpty()) {
                    failed = "no_value";
                } else {
                    Bundle b = new Bundle();
                    b.putString(ID, login.optString("username", in.getStringExtra("name")));
                    b.putString(PASSWORD, password);
                    result.putExtra(CredentialProviderService.EXTRA_GET_CREDENTIAL_RESPONSE, new GetCredentialResponse(new Credential(TYPE, b)));
                    failed = null;
                }
            } catch (Exception e) {
                Log.w(App.TAG, "password get: " + e.getClass().getSimpleName());
            } finally {
                Autofill.end(requestId);
            }
            if (failed != null) result.putExtra(CredentialProviderService.EXTRA_GET_CREDENTIAL_EXCEPTION, new GetCredentialException(GetCredentialException.TYPE_NO_CREDENTIAL));
            boolean given = login != null;
            String reason = failed;
            runOnUiThread(() -> {
                boolean gone = isFinishing() || isDestroyed();
                setResult(RESULT_OK, result);
                finish();
                if (given) Autofill.done(requestId, entryId, reason != null ? reason : gone ? "gone" : null);
            });
        }

        private void create(Intent in) {
            String error = Autofill.UNKNOWN;
            try {
                CreateCredentialRequest req = in.getParcelableExtra(CredentialProviderService.EXTRA_CREATE_CREDENTIAL_REQUEST, CreateCredentialRequest.class);
                Autofill.Asker who = req == null || !TYPE.equals(req.getType()) ? null : asker(in.getIntExtra("user", 0), req.getCallingAppInfo());
                String name = req == null ? "" : req.getData().getString(ID, "").trim(), password = req == null ? "" : req.getData().getString(PASSWORD, "");
                if (who != null && who.savable(this) && AutofillSaves.worth(name, password)) error = Autofill.keep(requestId, who, name, password);
            } catch (Exception e) {
                Log.w(App.TAG, "password create: " + e.getClass().getSimpleName());
            }
            Intent result = new Intent();
            if (error == null) {
                result.putExtra(CredentialProviderService.EXTRA_CREATE_CREDENTIAL_RESPONSE, new CreateCredentialResponse(new Bundle()));
            } else {
                boolean no = error.equals(Autofill.DECLINED) || error.equals(Autofill.TIMEOUT);
                result.putExtra(CredentialProviderService.EXTRA_CREATE_CREDENTIAL_EXCEPTION,
                        new CreateCredentialException(no ? CreateCredentialException.TYPE_USER_CANCELED : CreateCredentialException.TYPE_UNKNOWN));
            }
            runOnUiThread(() -> {
                setResult(RESULT_OK, result);
                finish();
            });
        }
    }
}
