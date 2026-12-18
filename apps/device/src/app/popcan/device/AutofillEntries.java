package app.popcan.device;

import java.util.ArrayList;
import java.util.List;

final class AutofillEntries {
    static final class Entry {
        final String id;
        final String label;
        final String username;

        Entry(String id, String label, String username) {
            this.id = id;
            this.label = label;
            this.username = username;
        }
    }

    private AutofillEntries() {}

    static List<Entry> normalize(List<Entry> in, int maxCount, int maxId, int maxLabel, int maxUsername) {
        List<Entry> out = new ArrayList<>();
        if (in == null) return out;
        for (Entry e : in) {
            if (out.size() >= maxCount) break;
            if (e == null || e.id == null) continue;
            String id = e.id.replace("\0", "");
            if (id.isEmpty() || id.length() > maxId) continue;
            out.add(new Entry(id, AutofillFields.cap(e.label, maxLabel), AutofillFields.cap(e.username, maxUsername)));
        }
        return out;
    }
}
