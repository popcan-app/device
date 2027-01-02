package app.popcan.probe;

import android.app.Activity;
import android.app.Application;
import android.content.Context;
import android.content.Intent;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.os.Process;
import android.os.SystemClock;
import android.util.Log;
import android.view.MotionEvent;

/** Apps that end at their start, each in a process of its own. */
public final class Ends {
    static final class Refused extends RuntimeException {
        Refused(String why) {
            super(why);
        }
    }

    public static final class App extends Application {
        @Override
        protected void attachBaseContext(Context c) {
            super.attachBaseContext(c);
            boolean refuses = getProcessName().endsWith(":refuse");
            if (!refuses && !getProcessName().endsWith(":quit")) return;
            startActivity(new Intent(c, Never.class).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TASK));
            if (refuses) throw new Refused("no");
            System.exit(0);
        }
    }

    public static class Crash extends Activity {
        @Override
        protected void onCreate(Bundle state) {
            super.onCreate(state);
            throw new Refused("nothing of this may leave the phone: secret@example.com");
        }
    }

    public static class Plain extends Activity {
        @Override
        protected void onCreate(Bundle state) {
            super.onCreate(state);
            throw new IllegalStateException("plain");
        }
    }

    public static class Missing extends Activity {
        @Override
        protected void onCreate(Bundle state) {
            super.onCreate(state);
            System.loadLibrary("popcan_not_there");
        }
    }

    public static class Refuse extends Activity {}

    public static class Quit extends Activity {}

    public static class Never extends Activity {}

    public static class Slow extends Activity {
        @Override
        protected void onCreate(Bundle state) {
            super.onCreate(state);
            SystemClock.sleep(6000);
            throw new Refused("slow");
        }
    }

    public static class Late extends Activity {
        @Override
        protected void onCreate(Bundle state) {
            super.onCreate(state);
            SystemClock.sleep(6000);
            Log.i("PopcanProbe", "late is there");
        }
    }

    public static class Again extends Activity {
        @Override
        protected void onCreate(Bundle state) {
            super.onCreate(state);
            startActivity(new Intent(this, Back.class).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TASK));
            new Handler(Looper.getMainLooper()).postDelayed(() -> Process.killProcess(Process.myPid()), 50);
        }
    }

    public static class Back extends Activity {
        @Override
        protected void onCreate(Bundle state) {
            super.onCreate(state);
            Log.i("PopcanProbe", "back is there");
        }
    }

    public static class Door extends Activity {
        @Override
        protected void onCreate(Bundle state) {
            super.onCreate(state);
            startActivity(new Intent(android.provider.Settings.ACTION_SETTINGS).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK));
            finish();
        }
    }

    public static class Leave extends Activity {
        @Override
        public boolean onTouchEvent(MotionEvent e) {
            if (e.getAction() != MotionEvent.ACTION_UP) return true;
            System.exit(0);
            return true;
        }
    }

    public static class Pass extends Activity {
        @Override
        protected void onCreate(Bundle state) {
            super.onCreate(state);
            startActivity(new Intent(android.provider.Settings.ACTION_SETTINGS).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK));
            new Handler(Looper.getMainLooper()).postDelayed(() -> System.exit(0), 50);
        }
    }

    public static class Over extends Activity {
        @Override
        protected void onCreate(Bundle state) {
            super.onCreate(state);
            startActivity(second("MainActivity"));
            new Handler(Looper.getMainLooper()).postDelayed(() -> System.exit(0), 50);
        }
    }

    public static class Hurry extends Activity {
        @Override
        protected void onCreate(Bundle state) {
            super.onCreate(state);
            startActivity(second("MainActivity"));
            System.exit(0);
        }
    }

    public static class Page extends Activity {
        @Override
        protected void onCreate(Bundle state) {
            super.onCreate(state);
            startActivity(second("Ends$Back"));
            new Handler(Looper.getMainLooper()).postDelayed(() -> System.exit(0), 50);
        }
    }

    public static class Exit extends Activity {
        @Override
        protected void onCreate(Bundle state) {
            super.onCreate(state);
            new Handler(Looper.getMainLooper()).postDelayed(() -> System.exit(0), 300);
        }
    }

    public static class Shut extends Activity {
        @Override
        protected void onCreate(Bundle state) {
            super.onCreate(state);
            finishAndRemoveTask();
            System.exit(0);
        }
    }

    private static Intent second(String activity) {
        return new Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_LAUNCHER).setClassName("app.popcan.probe.second", "app.popcan.probe." + activity).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
    }

    private Ends() {}
}
