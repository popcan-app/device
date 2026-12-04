package app.popcan.device;

import android.accounts.AbstractAccountAuthenticator;
import android.accounts.Account;
import android.accounts.AccountAuthenticatorResponse;
import android.accounts.AccountManager;
import android.app.Service;
import android.content.AbstractThreadedSyncAdapter;
import android.content.ContentProviderClient;
import android.content.ContentResolver;
import android.content.Context;
import android.content.Intent;
import android.content.SyncResult;
import android.os.Bundle;
import android.os.IBinder;

final class Accounts {
    static final String TYPE = "app.popcan.device";
    static final String NAME = "Popcan";
    static final Account ACCOUNT = new Account(NAME, TYPE);

    static void ensure(Context c) {
        AccountManager am = AccountManager.get(c);
        if (am.getAccountsByType(TYPE).length == 0) am.addAccountExplicitly(ACCOUNT, null, null);
        for (String authority : new String[] {"com.android.contacts", "com.android.calendar"}) {
            ContentResolver.setIsSyncable(ACCOUNT, authority, 0);
        }
    }

    public static class AuthenticatorService extends Service {
        private Authenticator authenticator;

        @Override
        public void onCreate() {
            authenticator = new Authenticator(this);
        }

        @Override
        public IBinder onBind(Intent intent) {
            return authenticator.getIBinder();
        }
    }

    public static class SyncService extends Service {
        private Adapter adapter;

        @Override
        public void onCreate() {
            adapter = new Adapter(this);
        }

        @Override
        public IBinder onBind(Intent intent) {
            return adapter.getSyncAdapterBinder();
        }
    }

    public static class ContactsSyncService extends SyncService {}

    public static class CalendarSyncService extends SyncService {}

    private static final class Adapter extends AbstractThreadedSyncAdapter {
        Adapter(Context c) {
            super(c, false);
        }

        @Override
        public void onPerformSync(Account a, Bundle extras, String authority, ContentProviderClient p, SyncResult r) {}
    }

    private static final class Authenticator extends AbstractAccountAuthenticator {
        Authenticator(Context c) {
            super(c);
        }

        private static Bundle unsupported() {
            Bundle b = new Bundle();
            b.putInt(AccountManager.KEY_ERROR_CODE, AccountManager.ERROR_CODE_UNSUPPORTED_OPERATION);
            b.putString(AccountManager.KEY_ERROR_MESSAGE, "managed by Popcan");
            return b;
        }

        @Override
        public Bundle editProperties(AccountAuthenticatorResponse r, String t) {
            return unsupported();
        }

        @Override
        public Bundle addAccount(AccountAuthenticatorResponse r, String t, String tt, String[] f, Bundle o) {
            return unsupported();
        }

        @Override
        public Bundle confirmCredentials(AccountAuthenticatorResponse r, Account a, Bundle o) {
            return unsupported();
        }

        @Override
        public Bundle getAuthToken(AccountAuthenticatorResponse r, Account a, String t, Bundle o) {
            return unsupported();
        }

        @Override
        public String getAuthTokenLabel(String t) {
            return null;
        }

        @Override
        public Bundle updateCredentials(AccountAuthenticatorResponse r, Account a, String t, Bundle o) {
            return unsupported();
        }

        @Override
        public Bundle hasFeatures(AccountAuthenticatorResponse r, Account a, String[] f) {
            Bundle b = new Bundle();
            b.putBoolean(AccountManager.KEY_BOOLEAN_RESULT, false);
            return b;
        }
    }
}
