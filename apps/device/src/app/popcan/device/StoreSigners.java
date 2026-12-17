package app.popcan.device;

import java.util.Collection;
import java.util.Set;

final class StoreSigners {
    final Set<String> current;
    final Set<String> lineage;

    StoreSigners(Collection<String> current, Collection<String> lineage) {
        this.current = Set.copyOf(current);
        this.lineage = Set.copyOf(lineage);
    }

    boolean known(Collection<String> named) {
        if (current.isEmpty()) return false;
        if (current.size() > 1) return named.containsAll(current);
        for (String cert : named) if (current.contains(cert) || lineage.contains(cert)) return true;
        return false;
    }

    boolean replaces(StoreSigners installed) {
        if (current.isEmpty() || installed.current.isEmpty()) return false;
        if (current.size() > 1 || installed.current.size() > 1) return current.equals(installed.current);
        String old = installed.current.iterator().next();
        return current.contains(old) || lineage.contains(old);
    }
}
