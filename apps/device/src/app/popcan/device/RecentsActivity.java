package app.popcan.device;

import android.app.Activity;
import android.app.ActivityManager;
import android.content.ComponentName;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.graphics.drawable.Drawable;
import android.os.Bundle;
import android.util.Log;
import android.util.TypedValue;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.widget.BaseAdapter;
import android.widget.Button;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ListView;
import android.widget.TextView;
import java.lang.ref.WeakReference;
import java.util.ArrayList;
import java.util.List;

public class RecentsActivity extends Activity {
    private static WeakReference<RecentsActivity> visible = new WeakReference<>(null);
    private final List<ActivityManager.RecentTaskInfo> tasks = new ArrayList<>();
    private BaseAdapter adapter;
    private TextView empty;

    static void toggle(Context c, boolean show) {
        App.instance.main.post(() -> {
            RecentsActivity r = visible.get();
            if (r != null && !show) {
                r.goHome();
                return;
            }
            c.startActivity(new Intent(c, RecentsActivity.class).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK));
        });
    }

    static void dismiss() {
        App.instance.main.post(() -> {
            RecentsActivity r = visible.get();
            if (r != null) r.finish();
        });
    }

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        int pad = dp(16);
        LinearLayout root = new LinearLayout(this);
        root.setOrientation(LinearLayout.VERTICAL);
        root.setPadding(pad, pad, pad, pad);
        ListView list = new ListView(this);
        empty = new TextView(this);
        empty.setText(R.string.device_recents_empty);
        empty.setGravity(Gravity.CENTER);
        empty.setTextColor(getColor(R.color.ink));
        adapter = new Adapter();
        list.setAdapter(adapter);
        list.setOnItemClickListener((parent, view, pos, id) -> open(tasks.get(pos)));
        list.setOnItemLongClickListener((parent, view, pos, id) -> {
            remove(tasks.get(pos).taskId);
            refresh();
            return true;
        });
        Button clear = new Button(this);
        clear.setText(R.string.device_recents_clear_all);
        clear.setOnClickListener(v -> {
            for (ActivityManager.RecentTaskInfo t : new ArrayList<>(tasks)) remove(t.taskId);
            goHome();
        });
        root.addView(list, new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1));
        root.addView(empty, new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 0));
        root.addView(clear, new LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT));
        setContentView(root);
    }

    @Override
    protected void onResume() {
        super.onResume();
        visible = new WeakReference<>(this);
        refresh();
    }

    @Override
    protected void onPause() {
        super.onPause();
        if (visible.get() == this) visible = new WeakReference<>(null);
    }

    @Override
    public void onBackPressed() {
        goHome();
    }

    private void goHome() {
        startActivity(new Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_HOME).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK));
        finish();
    }

    @SuppressWarnings("deprecation")
    private void refresh() {
        tasks.clear();
        ActivityManager am = getSystemService(ActivityManager.class);
        for (ActivityManager.RecentTaskInfo t : am.getRecentTasks(64, ActivityManager.RECENT_IGNORE_UNAVAILABLE)) {
            ComponentName c = t.baseIntent.getComponent();
            if (c == null || c.getPackageName().equals(getPackageName())) continue;
            if (t.baseIntent.hasCategory(Intent.CATEGORY_HOME)) continue;
            tasks.add(t);
        }
        adapter.notifyDataSetChanged();
        empty.setVisibility(tasks.isEmpty() ? View.VISIBLE : View.GONE);
        empty.setLayoutParams(new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, tasks.isEmpty() ? dp(96) : 0));
    }

    private void open(ActivityManager.RecentTaskInfo t) {
        ActivityManager am = getSystemService(ActivityManager.class);
        ComponentName top = t.topActivity != null ? t.topActivity : t.baseIntent.getComponent();
        Starts.watch(App.instance, top, Browser.user(t), t.isRunning ? Browser.display(t) : getDisplay().getDisplayId());
        if (t.isRunning) {
            am.moveTaskToFront(t.taskId, 0);
        } else {
            try {
                startActivity(new Intent(t.baseIntent).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK));
            } catch (RuntimeException e) {
                Log.w(App.TAG, "open task " + t.taskId + ": " + e);
            }
        }
        finish();
    }

    private static void remove(int taskId) {
        try {
            Object service = Class.forName("android.app.ActivityTaskManager").getMethod("getService").invoke(null);
            service.getClass().getMethod("removeTask", int.class).invoke(service, taskId);
        } catch (ReflectiveOperationException e) {
            Log.w(App.TAG, "remove task " + taskId + ": " + e);
        }
    }

    private int dp(int v) {
        return Math.round(TypedValue.applyDimension(TypedValue.COMPLEX_UNIT_DIP, v, getResources().getDisplayMetrics()));
    }

    private final class Adapter extends BaseAdapter {
        @Override
        public int getCount() {
            return tasks.size();
        }

        @Override
        public Object getItem(int i) {
            return tasks.get(i);
        }

        @Override
        public long getItemId(int i) {
            return tasks.get(i).taskId;
        }

        @Override
        public View getView(int i, View view, ViewGroup parent) {
            ActivityManager.RecentTaskInfo t = tasks.get(i);
            LinearLayout row = new LinearLayout(RecentsActivity.this);
            row.setGravity(Gravity.CENTER_VERTICAL);
            row.setPadding(0, dp(12), 0, dp(12));
            ImageView icon = new ImageView(RecentsActivity.this);
            TextView label = new TextView(RecentsActivity.this);
            label.setTextColor(getColor(R.color.ink));
            label.setTextSize(TypedValue.COMPLEX_UNIT_SP, 16);
            label.setPadding(dp(16), 0, 0, 0);
            PackageManager pm = getPackageManager();
            ComponentName c = t.baseIntent.getComponent();
            try {
                Drawable d = pm.getApplicationIcon(c.getPackageName());
                icon.setImageDrawable(d);
                label.setText(pm.getApplicationLabel(pm.getApplicationInfo(c.getPackageName(), 0)));
            } catch (PackageManager.NameNotFoundException e) {
                label.setText(c.getPackageName());
            }
            row.addView(icon, new LinearLayout.LayoutParams(dp(40), dp(40)));
            row.addView(label);
            return row;
        }
    }
}
