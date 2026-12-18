package app.popcan.device;

import java.util.ArrayList;
import java.util.List;

final class AutofillFields {
    static final class Field {
        final String hint;
        final String type;
        final String value;

        Field(String hint, String type, String value) {
            this.hint = hint;
            this.type = type;
            this.value = value;
        }
    }

    private AutofillFields() {}

    static List<Field> normalize(List<Field> in, int maxCount, int maxHint, int maxValue) {
        List<Field> out = new ArrayList<>();
        if (in == null) return out;
        for (Field f : in) {
            if (out.size() >= maxCount) break;
            if (f == null) continue;
            String hint = cap(f.hint, maxHint);
            String type = cap(f.type, maxHint);
            String value = cap(f.value, maxValue);
            if (hint.isEmpty() && type.isEmpty() && value.isEmpty()) continue;
            out.add(new Field(hint, type, value));
        }
        return out;
    }

    static String cap(String s, int max) {
        if (s == null) return "";
        String t = s.replace("\0", "");
        return t.length() > max ? t.substring(0, max) : t;
    }
}
