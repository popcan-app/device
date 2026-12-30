package com.android.server.pm;

import android.os.Bundle;
import java.util.Map;

public final class PopcanBrowser {
    // build/chromium/policies.sh reads these lines: one entry each.
    static final Map<String, Object> POLICIES = Map.ofEntries(
            Map.entry("DnsOverHttpsMode", "off"),
            Map.entry("URLBlocklist", "[\"chrome://policy/test\"]"),
            Map.entry("GeminiSettings", 1),
            Map.entry("GeminiActOnWebSettings", 1),
            Map.entry("AIModeSettings", 1),
            Map.entry("SearchContentSharingSettings", 1),
            Map.entry("ThirdPartyAiChatSettings", 1),
            Map.entry("GenAILocalFoundationalModelSettings", 1),
            Map.entry("GeminiSparkSettings", 1),
            Map.entry("AutofillGenAiSettings", 2),
            Map.entry("FindsSettings", 2),
            Map.entry("EditBookmarksEnabled", false),
            Map.entry("BrowserSignin", 0),
            Map.entry("TranslateEnabled", false),
            Map.entry("SearchSuggestEnabled", false),
            Map.entry("ContextualSearchEnabled", false),
            Map.entry("NTPContentSuggestionsEnabled", false),
            Map.entry("ShoppingListEnabled", false),
            Map.entry("ListenToThisPageEnabled", false),
            Map.entry("MetricsReportingEnabled", false),
            Map.entry("UrlKeyedAnonymizedDataCollectionEnabled", false));

    private PopcanBrowser() {}

    public static Bundle restrictions(Bundle base, String pkg) {
        if (!PopcanServices.BROWSER.equals(pkg)) return base;
        Bundle fixed = base == null ? new Bundle() : new Bundle(base);
        for (Map.Entry<String, Object> e : POLICIES.entrySet()) {
            Object v = e.getValue();
            if (v instanceof Boolean) fixed.putBoolean(e.getKey(), (Boolean) v);
            else if (v instanceof Integer) fixed.putInt(e.getKey(), (Integer) v);
            else fixed.putString(e.getKey(), (String) v);
        }
        return fixed;
    }
}
