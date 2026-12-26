package com.android.internal.pm.pkg.component;

public class ParsedActivityImpl implements ParsedActivity {
    private int maxRecents;

    public int getMaxRecents() {
        return maxRecents;
    }

    public ParsedActivityImpl setMaxRecents(int value) {
        maxRecents = value;
        return this;
    }
}
