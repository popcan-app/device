package app.popcan.device;

import android.content.Context;
import android.content.SharedPreferences;
import android.os.SystemClock;
import android.text.InputType;
import android.view.KeyEvent;
import android.view.inputmethod.EditorInfo;
import android.view.inputmethod.ExtractedText;
import android.view.inputmethod.ExtractedTextRequest;
import android.view.inputmethod.InputBinding;
import android.view.inputmethod.InputConnection;
import java.util.concurrent.Callable;
import java.util.concurrent.FutureTask;
import java.util.concurrent.TimeUnit;
import org.json.JSONException;
import org.json.JSONObject;

final class Ime {
    private static final String PREFS = "ime";
    private static final String KEYS = "; an app that reads keys itself takes them from input.key";
    private static final Object lock = new Object();
    private static JSONObject editor;
    private static boolean shown;

    private Ime() {}

    static int insetPx(Context c) {
        return prefs(c).getInt("inset_px", 0);
    }

    private static SharedPreferences prefs(Context c) {
        return c.createDeviceProtectedStorageContext().getSharedPreferences(PREFS, Context.MODE_PRIVATE);
    }

    static String editorPackage() {
        JSONObject e = editor;
        return e == null ? null : e.optString("package", null);
    }

    /** The app Android has connected to the keyboard, with or without a text field; -1 for none. */
    static int boundUid() throws Exception {
        return onMain(() -> bound(Keyboard.current));
    }

    private static int bound(Keyboard k) {
        InputBinding b = k == null ? null : k.getCurrentInputBinding();
        return b == null ? -1 : b.getUid();
    }

    static JSONObject state() throws JSONException {
        App app = App.instance;
        JSONObject s = new JSONObject();
        synchronized (lock) {
            s.put("active", editor != null);
            s.put("shown", shown);
            if (editor != null) s.put("editor", editor);
        }
        s.put("insetPx", insetPx(app));
        s.put("suppressed", suppressed(app));
        s.put("density", app.getResources().getDisplayMetrics().density);
        return s;
    }

    static JSONObject setInset(JSONObject p) throws Exception {
        App app = App.instance;
        int px;
        if (p.has("px")) {
            px = p.getInt("px");
        } else if (p.has("dp")) {
            px = Math.round((float) p.getDouble("dp") * app.getResources().getDisplayMetrics().density);
        } else {
            throw new Server.Failure("bad_params", "px or dp is required");
        }
        if (px < 0 || px > app.getResources().getDisplayMetrics().heightPixels) {
            throw new Server.Failure("bad_params", "inset out of range");
        }
        prefs(app).edit().putInt("inset_px", px).commit();
        onMain(() -> {
            Keyboard k = Keyboard.current;
            if (k != null) k.applyInset();
            return null;
        });
        return new JSONObject().put("insetPx", px);
    }

    static boolean suppressed(Context c) {
        return prefs(c).getBoolean("suppress", false);
    }

    static JSONObject suppress(JSONObject p) throws Exception {
        Object v = p.opt("on");
        if (!(v instanceof Boolean)) throw new Server.Failure("bad_params", "on must be true or false");
        boolean on = (Boolean) v;
        App app = App.instance;
        prefs(app).edit().putBoolean("suppress", on).commit();
        onMain(() -> {
            Keyboard k = Keyboard.current;
            if (k != null) k.suppress(on);
            return null;
        });
        return new JSONObject().put("suppressed", on);
    }

    static JSONObject commit(JSONObject p) throws Exception {
        String text = p.getString("text");
        if (p.has("display")) {
            int display = p.getInt("display");
            if (!editorMatchesDisplay(display)) {
                if (Ui.commitOnDisplay(display, text)) return new JSONObject();
                throw new Server.Failure("no_editor", "no text field has focus on display " + display + KEYS);
            }
        }
        int cursor = p.optInt("cursor", 1);
        return result(ic -> ic.commitText(text, cursor));
    }

    static JSONObject compose(JSONObject p) throws Exception {
        requireDisplayMatch(p);
        String text = p.getString("text");
        int cursor = p.optInt("cursor", 1);
        return result(ic -> ic.setComposingText(text, cursor));
    }

    static JSONObject finishCompose(JSONObject p) throws Exception {
        requireDisplayMatch(p);
        return result(InputConnection::finishComposingText);
    }

    static JSONObject delete(JSONObject p) throws Exception {
        requireDisplayMatch(p);
        int before = p.optInt("before", 1);
        int after = p.optInt("after", 0);
        return result(ic -> ic.deleteSurroundingTextInCodePoints(before, after));
    }

    static JSONObject select(JSONObject p) throws Exception {
        requireDisplayMatch(p);
        int start = p.getInt("start");
        int end = p.optInt("end", start);
        return result(ic -> ic.setSelection(start, end));
    }

    static JSONObject key(JSONObject p) throws Exception {
        requireDisplayMatch(p);
        int code = p.getInt("code");
        int meta = p.optInt("meta", 0);
        String action = p.optString("action", "press");
        int repeat = Math.max(1, p.optInt("repeat", 1));
        return result(false, ic -> {
            boolean ok = true;
            for (int i = 0; i < repeat; i++) {
                long t = SystemClock.uptimeMillis();
                if (!action.equals("up")) ok &= ic.sendKeyEvent(new KeyEvent(t, t, KeyEvent.ACTION_DOWN, code, 0, meta));
                if (!action.equals("down")) ok &= ic.sendKeyEvent(new KeyEvent(t, t, KeyEvent.ACTION_UP, code, 0, meta));
            }
            return ok;
        });
    }

    static JSONObject action(JSONObject p) throws Exception {
        requireDisplayMatch(p);
        int id;
        if (p.has("action")) {
            id = p.getInt("action");
        } else {
            synchronized (lock) {
                id = editor == null ? EditorInfo.IME_ACTION_DONE : editor.optInt("actionId", EditorInfo.IME_ACTION_DONE);
            }
        }
        int actionId = id;
        return result(ic -> ic.performEditorAction(actionId));
    }

    static JSONObject text(JSONObject p) throws Exception {
        requireDisplayMatch(p);
        int max = p.optInt("max", 4096);
        return onMain(() -> {
            InputConnection ic = connection();
            ExtractedTextRequest req = new ExtractedTextRequest();
            req.hintMaxChars = max;
            ExtractedText et = ic.getExtractedText(req, 0);
            JSONObject r = new JSONObject();
            if (et != null && et.text != null) {
                r.put("text", et.text.toString());
                r.put("selectionStart", et.selectionStart + et.startOffset);
                r.put("selectionEnd", et.selectionEnd + et.startOffset);
            } else {
                CharSequence before = ic.getTextBeforeCursor(max, 0);
                CharSequence after = ic.getTextAfterCursor(max, 0);
                r.put("before", before == null ? "" : before.toString());
                r.put("after", after == null ? "" : after.toString());
            }
            return r;
        });
    }

    static JSONObject hide(JSONObject p) throws Exception {
        return onMain(() -> {
            Keyboard k = Keyboard.current;
            if (k == null) throw new Server.Failure("no_editor", "the keyboard is not running");
            k.requestHideSelf(0);
            return new JSONObject();
        });
    }

    interface Op {
        boolean run(InputConnection ic) throws Exception;
    }

    private static JSONObject result(Op op) throws Exception {
        return result(Agents.asking(), op);
    }

    private static JSONObject result(boolean field, Op op) throws Exception {
        Integer checked = Agents.typingInto();
        return onMain(() -> {
            InputConnection ic = connection();
            if (checked != null && checked != bound(Keyboard.current)) {
                throw new Server.Failure("rejected", "another app took the keyboard meanwhile");
            }
            if (field && standIn(ic)) throw new Server.Failure("no_editor", "no text field has focus" + KEYS);
            boolean ok = op.run(ic);
            if (!ok) throw new Server.Failure("rejected", "the editor rejected the call");
            return new JSONObject();
        });
    }

    private static boolean editorMatchesDisplay(int display) {
        String top = Browser.topPackage(App.instance, display);
        if (top == null) return false;
        synchronized (lock) {
            return editor != null && top.equals(editor.optString("package"));
        }
    }

    private static void requireDisplayMatch(JSONObject p) throws Server.Failure {
        if (!p.has("display")) return;
        int display = p.optInt("display", 0);
        if (!editorMatchesDisplay(display)) {
            throw new Server.Failure("no_editor", "no text field has focus on display " + display + KEYS);
        }
    }

    /** Without a text field Android connects the keyboard to a stand-in, which takes every text and at most presses keys. */
    private static boolean standIn(InputConnection ic) {
        InputBinding b = Keyboard.current.getCurrentInputBinding();
        return b != null && b.getConnection() == ic;
    }

    private static InputConnection connection() throws Server.Failure {
        Keyboard k = Keyboard.current;
        InputConnection ic = k == null ? null : k.getCurrentInputConnection();
        if (ic == null || k.getCurrentInputEditorInfo() == null) throw new Server.Failure("no_editor", "no text field has focus" + KEYS);
        return ic;
    }

    private static <T> T onMain(Callable<T> c) throws Exception {
        FutureTask<T> task = new FutureTask<>(c);
        App.instance.main.post(task);
        try {
            return task.get(5, TimeUnit.SECONDS);
        } catch (java.util.concurrent.ExecutionException e) {
            Throwable cause = e.getCause();
            if (cause instanceof Exception) throw (Exception) cause;
            throw e;
        }
    }

    static void started(EditorInfo info, boolean restarting) {
        JSONObject e = new JSONObject();
        try {
            int type = info.inputType;
            e.put("package", info.packageName);
            e.put("fieldId", info.fieldId);
            e.put("inputType", type);
            e.put("class", inputClass(type));
            e.put("variation", type & InputType.TYPE_MASK_VARIATION);
            e.put("flags", type & InputType.TYPE_MASK_FLAGS);
            e.put("multiLine", (type & InputType.TYPE_TEXT_FLAG_MULTI_LINE) != 0);
            e.put("password", isPassword(type));
            e.put("imeOptions", info.imeOptions);
            int action = info.imeOptions & EditorInfo.IME_MASK_ACTION;
            if (info.actionId != 0) action = info.actionId;
            e.put("actionId", action);
            e.put("action", actionName(info.imeOptions & EditorInfo.IME_MASK_ACTION));
            e.put("noEnterAction", (info.imeOptions & EditorInfo.IME_FLAG_NO_ENTER_ACTION) != 0);
            if (info.actionLabel != null) e.put("actionLabel", info.actionLabel.toString());
            if (info.hintText != null) e.put("hint", info.hintText.toString());
            if (info.label != null) e.put("label", info.label.toString());
            if (info.hintLocales != null && !info.hintLocales.isEmpty()) e.put("locales", info.hintLocales.toLanguageTags());
            e.put("selectionStart", info.initialSelStart);
            e.put("selectionEnd", info.initialSelEnd);
            e.put("restarting", restarting);
        } catch (JSONException ignored) {
        }
        synchronized (lock) {
            editor = e;
        }
        emit("ime.start", e);
    }

    static void finished() {
        synchronized (lock) {
            if (editor == null) return;
            editor = null;
        }
        emit("ime.finish", null);
    }

    static void visibility(boolean v) {
        synchronized (lock) {
            shown = v;
        }
        emit(v ? "ime.shown" : "ime.hidden", null);
    }

    static void selection(int start, int end, int composingStart, int composingEnd) {
        try {
            emit("ime.selection", new JSONObject().put("start", start).put("end", end)
                    .put("composingStart", composingStart).put("composingEnd", composingEnd));
        } catch (JSONException ignored) {
        }
    }

    private static void emit(String name, JSONObject data) {
        App app = App.instance;
        if (app != null && app.server != null) app.server.event(name, data);
    }

    private static String inputClass(int type) {
        switch (type & InputType.TYPE_MASK_CLASS) {
            case InputType.TYPE_CLASS_TEXT:
                return "text";
            case InputType.TYPE_CLASS_NUMBER:
                return "number";
            case InputType.TYPE_CLASS_PHONE:
                return "phone";
            case InputType.TYPE_CLASS_DATETIME:
                return "datetime";
            default:
                return "none";
        }
    }

    private static boolean isPassword(int type) {
        int v = type & (InputType.TYPE_MASK_CLASS | InputType.TYPE_MASK_VARIATION);
        return v == (InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_PASSWORD)
                || v == (InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_VISIBLE_PASSWORD)
                || v == (InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_WEB_PASSWORD)
                || v == (InputType.TYPE_CLASS_NUMBER | InputType.TYPE_NUMBER_VARIATION_PASSWORD);
    }

    private static String actionName(int a) {
        switch (a) {
            case EditorInfo.IME_ACTION_GO:
                return "go";
            case EditorInfo.IME_ACTION_SEARCH:
                return "search";
            case EditorInfo.IME_ACTION_SEND:
                return "send";
            case EditorInfo.IME_ACTION_NEXT:
                return "next";
            case EditorInfo.IME_ACTION_DONE:
                return "done";
            case EditorInfo.IME_ACTION_PREVIOUS:
                return "previous";
            case EditorInfo.IME_ACTION_NONE:
                return "none";
            default:
                return "unspecified";
        }
    }
}
