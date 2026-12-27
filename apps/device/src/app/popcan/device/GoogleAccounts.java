package app.popcan.device;

import android.accounts.Account;
import android.accounts.AccountManager;
import android.accounts.AuthenticatorDescription;
import android.accounts.AuthenticatorException;
import android.accounts.OperationCanceledException;
import android.app.ActivityOptions;
import android.content.Context;
import android.content.Intent;
import android.os.Bundle;
import android.os.SystemClock;
import java.io.IOException;
import java.util.concurrent.TimeUnit;
import org.json.JSONArray;
import org.json.JSONObject;

final class GoogleAccounts {
    static final String TYPE = "com.google";
    private static final long TIMEOUT_MS = 30000;

    private GoogleAccounts() {}

    static JSONObject list(Context c) throws Exception {
        require();
        JSONArray out = new JSONArray();
        for (Account a : AccountManager.get(c).getAccountsByType(TYPE)) out.put(new JSONObject().put("email", a.name));
        return new JSONObject().put("accounts", out);
    }

    static JSONObject add(Context c, JSONObject p) throws Exception {
        require();
        if (!(p.opt("display") instanceof Number)) throw new Server.Failure("bad_params", "display is required");
        int id = p.getInt("display");
        if (!Displays.exists(c, id)) throw new Server.Failure("not_found", "no display " + id);
        if ("off".equals(DeviceControl.gcmMode(c))) throw new Server.Failure("rejected", "microG's push mode is off, so it can't register the phone; change it with device.gcm");
        known(c);
        Bundle b = result(AccountManager.get(c).addAccount(TYPE, null, null, null, null, null, null));
        Intent i = b.getParcelable(AccountManager.KEY_INTENT, Intent.class);
        if (i == null) throw new Server.Failure("rejected", "microG has no sign-in screen");
        i.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
        Browser.sawApp(Services.GMS, id);
        Hwc.boost(id);
        c.startActivity(i, ActivityOptions.makeBasic().setLaunchDisplayId(id).toBundle());
        return new JSONObject().put("display", id).put("component", i.getComponent() == null ? "" : i.getComponent().flattenToShortString());
    }

    static JSONObject remove(Context c, JSONObject p) throws Exception {
        require();
        String email = Limits.id(p, "email");
        AccountManager am = AccountManager.get(c);
        for (Account a : am.getAccountsByType(TYPE)) {
            if (!a.name.equalsIgnoreCase(email)) continue;
            known(c);
            Bundle b = result(am.removeAccount(a, null, null, null));
            if (!b.getBoolean(AccountManager.KEY_BOOLEAN_RESULT)) throw new Server.Failure("rejected", "microG keeps the account");
            return list(c);
        }
        throw new Server.Failure("not_found", "no such Google account");
    }

    private static void known(Context c) throws Exception {
        long deadline = SystemClock.uptimeMillis() + TIMEOUT_MS;
        while (true) {
            for (AuthenticatorDescription d : AccountManager.get(c).getAuthenticatorTypes()) if (TYPE.equals(d.type)) return;
            if (SystemClock.uptimeMillis() > deadline) throw new Server.Failure("timeout", "Android did not register microG's accounts");
            SystemClock.sleep(50);
        }
    }

    private static void require() throws Server.Failure {
        Services.require();
        if (!Services.microg()) throw new Server.Failure("rejected", "microG is off; turn it on with services.configure");
    }

    private static Bundle result(android.accounts.AccountManagerFuture<Bundle> f) throws Exception {
        try {
            return f.getResult(TIMEOUT_MS, TimeUnit.MILLISECONDS);
        } catch (OperationCanceledException e) {
            throw new Server.Failure("timeout", "microG did not answer");
        } catch (AuthenticatorException | IOException e) {
            throw new Server.Failure("rejected", "microG refused: " + e.getClass().getSimpleName());
        }
    }
}
