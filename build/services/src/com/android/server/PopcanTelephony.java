package com.android.server;

import android.content.BroadcastReceiver;
import android.content.ContentResolver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.os.IBinder;
import android.os.ResultReceiver;
import android.os.ServiceManager;
import android.os.SystemProperties;
import android.telephony.ServiceState;
import android.telephony.SubscriptionInfo;
import java.lang.reflect.Field;
import java.lang.reflect.Method;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.util.Collections;
import java.util.HashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.TimeZone;
import java.util.concurrent.atomic.AtomicLong;

public final class PopcanTelephony {
    private static final String DEFAULT_CARRIER_NAME = "Mobile";
    private static final String ACTION_SIM_CHANGED = "app.popcan.device.SIM_CHANGED";
    private static final String SETTING_SIM = "popcan_sim";
    private static final String PROP_SEQ = "sys.popcan.sim.seq";
    private static final int SIM_STATE_ABSENT = 1;
    private static final int SIM_STATE_READY = 5;
    private static final int PHONE_TYPE_GSM = 1;
    private static final int DATA_DISCONNECTED = 0;
    private static final int DATA_CONNECTED = 2;
    private static final int NETWORK_TYPE_UNKNOWN = 0;
    private static final int NETWORK_TYPE_LTE = 13;
    private static final int RADIO_POWER_ON = 1;
    private static final int RIL_RADIO_TECH_LTE = 14;

    static final class Carrier {
        final String iso;
        final String mcc;
        final String mnc;

        Carrier(String iso, String mcc, String mnc) {
            this.iso = iso;
            this.mcc = mcc;
            this.mnc = mnc;
        }

        String numeric() {
            return mcc + mnc;
        }
    }

    static final class SimSpec {
        final boolean absent;
        final String iso;
        final String mcc;
        final String mnc;
        final String operator;
        final String phoneNumber;
        final boolean override;

        SimSpec(boolean absent, String iso, String mcc, String mnc, String operator, String phoneNumber, boolean override) {
            this.absent = absent;
            this.iso = iso;
            this.mcc = mcc;
            this.mnc = mnc;
            this.operator = operator;
            this.phoneNumber = phoneNumber;
            this.override = override;
        }

        Carrier carrier() {
            return new Carrier(iso, mcc, mnc);
        }

        String numeric() {
            return mcc + mnc;
        }
    }

    private static final Carrier DEFAULT_CARRIER = new Carrier("us", "310", "260");
    private static volatile boolean tablesLoaded;
    private static volatile Map<String, Carrier> byIso = Map.of();
    private static volatile Map<String, String> byMcc = Map.of();

    private static volatile boolean started;
    private static volatile Context appContext;
    private static final AtomicLong seq = new AtomicLong();
    private static volatile SimSpec current = new SimSpec(false, DEFAULT_CARRIER.iso, DEFAULT_CARRIER.mcc, DEFAULT_CARRIER.mnc, DEFAULT_CARRIER_NAME, "", false);
    private static volatile String iccid = "";
    private static volatile String imsi = "";
    private static volatile SubscriptionInfo subInfo;

    private PopcanTelephony() {}

    public static void onTelephonyRegistryRunning(TelephonyRegistry registry) {
        if (registry == null || registry.mContext == null) return;
        start(registry.mContext);
    }

    public static synchronized void start(Context c) {
        if (started) return;
        started = true;
        appContext = c != null ? c.getApplicationContext() : null;
        if (appContext == null) appContext = c;
        refresh(true);
        try {
            ServiceManager.addService("phone", newStub("com.android.server.PopcanTelephonyStub"));
            ServiceManager.addService("isub", newStub("com.android.server.PopcanSubStub"));
            ServiceManager.addService("iphonesubinfo", newStub("com.android.server.PopcanPhoneSubInfoStub"));
        } catch (Throwable ignored) {
        }
        IntentFilter f = new IntentFilter();
        f.addAction(Intent.ACTION_LOCALE_CHANGED);
        f.addAction(Intent.ACTION_TIMEZONE_CHANGED);
        f.addAction(Intent.ACTION_BOOT_COMPLETED);
        f.addAction(ACTION_SIM_CHANGED);
        try {
            appContext.registerReceiver(new BroadcastReceiver() {
                @Override
                public void onReceive(Context ctx, Intent intent) {
                    refresh(true);
                }
            }, f, Context.RECEIVER_EXPORTED);
        } catch (Throwable t) {
            android.util.Log.w("PopcanTelephony", "registerReceiver failed", t);
        }
    }

    private static void ensureTables() {
        if (tablesLoaded) return;
        synchronized (PopcanTelephony.class) {
            if (tablesLoaded) return;
            Map<String, Carrier> isoMap = new HashMap<>();
            Map<String, String> mccMap = new HashMap<>();
            try {
                Class<?> mt = Class.forName("com.android.internal.telephony.MccTable");
                Field tbl = mt.getDeclaredField("sTable");
                tbl.setAccessible(true);
                Object raw = tbl.get(null);
                if (raw instanceof Iterable<?>) {
                    Field fIso = null;
                    Field fMcc = null;
                    Field fDigits = null;
                    for (Object item : (Iterable<?>) raw) {
                        if (item == null) continue;
                        if (fIso == null) {
                            Class<?> ec = item.getClass();
                            fIso = ec.getDeclaredField("mIso");
                            fMcc = ec.getDeclaredField("mMcc");
                            fDigits = ec.getDeclaredField("mSmallestDigitsMnc");
                            fIso.setAccessible(true);
                            fMcc.setAccessible(true);
                            fDigits.setAccessible(true);
                        }
                        Object isoObj = fIso.get(item);
                        if (!(isoObj instanceof String)) continue;
                        String iso = cleanIso((String) isoObj);
                        int mccInt = fMcc.getInt(item);
                        int digits = fDigits.getInt(item);
                        if (iso.isEmpty() || mccInt < 200 || mccInt > 999) continue;
                        String mcc = String.format(Locale.ROOT, "%03d", mccInt);
                        String mnc = digits == 3 ? "260" : "01";
                        isoMap.putIfAbsent(iso, new Carrier(iso, mcc, mnc));
                        mccMap.putIfAbsent(mcc, iso);
                    }
                }
            } catch (Throwable ignored) {
            }
            byIso = Map.copyOf(isoMap);
            byMcc = Map.copyOf(mccMap);
            tablesLoaded = true;
        }
    }

    private static String cleanIso(String s) {
        if (s == null) return "";
        String t = s.trim().toLowerCase(Locale.ROOT);
        if (t.length() != 2) return "";
        char a = t.charAt(0), b = t.charAt(1);
        return (a >= 'a' && a <= 'z' && b >= 'a' && b <= 'z') ? t : "";
    }

    static String tzCountry(String tzId) {
        if (tzId == null || tzId.isEmpty()) return "";
        try {
            Class<?> tz = Class.forName("android.icu.util.TimeZone");
            Object region = tz.getMethod("getRegion", String.class).invoke(null, tzId);
            if (region instanceof String) return cleanIso((String) region);
        } catch (Throwable ignored) {
        }
        return "";
    }

    static Carrier resolveCarrier(String localeCountry, String tzId) {
        return resolveSpec("", localeCountry, tzId).carrier();
    }

    static SimSpec resolveSpec(String rawOverride, String localeCountry, String tzId) {
        ensureTables();
        Map<String, String> ov = parseOverride(rawOverride);
        boolean hasOverride = !ov.isEmpty();
        boolean absent = "1".equals(ov.get("absent")) || "true".equalsIgnoreCase(ov.get("absent"));

        String ovCountry = cleanIso(ov.get("country"));
        String ovMcc = cleanDigits(ov.get("mcc"), 3, 3);
        String ovMnc = cleanDigits(ov.get("mnc"), 2, 3);

        String iso;
        if (!ovCountry.isEmpty()) {
            iso = ovCountry;
        } else if (!ovMcc.isEmpty()) {
            iso = byMcc.getOrDefault(ovMcc, DEFAULT_CARRIER.iso);
        } else {
            String tzIso = tzCountry(tzId);
            String locIso = cleanIso(localeCountry);
            if (!tzIso.isEmpty() && (locIso.isEmpty() || ("us".equals(locIso) && !"us".equals(tzIso)))) {
                iso = tzIso;
            } else if (!locIso.isEmpty()) {
                iso = locIso;
            } else {
                iso = DEFAULT_CARRIER.iso;
            }
        }

        Carrier base = byIso.get(iso);
        if (base == null) {
            if (!iso.isEmpty() && !"us".equals(iso)) {
                int mccVal = 200 + ((iso.charAt(0) - 'a') * 26 + (iso.charAt(1) - 'a')) % 590;
                base = new Carrier(iso, String.format(Locale.ROOT, "%03d", mccVal), "01");
            } else {
                base = DEFAULT_CARRIER;
            }
        }

        String mcc = ovMcc.isEmpty() ? base.mcc : ovMcc;
        String mnc = ovMnc.isEmpty() ? base.mnc : ovMnc;
        String op = ov.getOrDefault("operator", "").trim();
        if (op.isEmpty()) op = DEFAULT_CARRIER_NAME;
        String phone = ov.getOrDefault("phoneNumber", "").trim();
        return new SimSpec(absent, iso, mcc, mnc, op, phone, hasOverride);
    }

    private static Map<String, String> parseOverride(String raw) {
        if (raw == null || raw.trim().isEmpty()) return Map.of();
        Map<String, String> out = new HashMap<>();
        for (String line : raw.split("\n")) {
            int eq = line.indexOf('=');
            if (eq <= 0) continue;
            String k = line.substring(0, eq).trim();
            String v = line.substring(eq + 1).trim();
            if (!k.isEmpty() && !v.isEmpty()) out.put(k, v);
        }
        return out;
    }

    private static String cleanDigits(String s, int minLen, int maxLen) {
        if (s == null) return "";
        String t = s.trim();
        if (t.length() < minLen || t.length() > maxLen) return "";
        for (int i = 0; i < t.length(); i++) {
            char c = t.charAt(i);
            if (c < '0' || c > '9') return "";
        }
        return t;
    }

    private static String readOverride() {
        Context c = appContext;
        if (c == null) return "";
        try {
            Class<?> sg = Class.forName("android.provider.Settings$Global");
            Object val = sg.getMethod("getString", ContentResolver.class, String.class)
                    .invoke(null, c.getContentResolver(), SETTING_SIM);
            return val instanceof String ? (String) val : "";
        } catch (Throwable ignored) {
            return "";
        }
    }

    static String buildIccid(String seed, Carrier c) {
        String digits = digestDigits(seed + ":iccid", 13);
        String body = "89" + c.mcc + digits;
        if (body.length() > 18) body = body.substring(0, 18);
        return body + luhnDigit(body);
    }

    static String buildImsi(String seed, Carrier c) {
        int need = 15 - c.numeric().length();
        return c.numeric() + digestDigits(seed + ":imsi", Math.max(1, need));
    }

    private static int luhnDigit(String s) {
        int sum = 0;
        boolean dbl = true;
        for (int i = s.length() - 1; i >= 0; i--) {
            int d = s.charAt(i) - '0';
            if (dbl) {
                d *= 2;
                if (d > 9) d -= 9;
            }
            sum += d;
            dbl = !dbl;
        }
        return (10 - (sum % 10)) % 10;
    }

    private static String digestDigits(String seed, int count) {
        try {
            byte[] h = MessageDigest.getInstance("SHA-256").digest(seed.getBytes(StandardCharsets.UTF_8));
            StringBuilder sb = new StringBuilder(count);
            for (int i = 0; sb.length() < count; i++) {
                int v = h[i % h.length] & 0xff;
                sb.append((char) ('0' + (v % 10)));
            }
            return sb.toString();
        } catch (Exception e) {
            return "0".repeat(count);
        }
    }

    private static void refresh(boolean syncProps) {
        String locCountry = Locale.getDefault().getCountry();
        String tzId = TimeZone.getDefault().getID();
        if (syncProps) {
            String propTz = SystemProperties.get("persist.sys.timezone", "");
            if (!propTz.isEmpty()) tzId = propTz;
            String propLoc = SystemProperties.get("persist.sys.locale", "");
            if (!propLoc.isEmpty()) {
                String c = Locale.forLanguageTag(propLoc).getCountry();
                if (!c.isEmpty()) locCountry = c;
            }
            Context ctx = appContext;
            if (ctx != null && propLoc.isEmpty()) {
                try {
                    android.os.LocaleList ll = ctx.getResources().getConfiguration().getLocales();
                    if (ll != null && !ll.isEmpty() && !ll.get(0).getCountry().isEmpty()) {
                        locCountry = ll.get(0).getCountry();
                    }
                } catch (Throwable ignored) {
                }
            }
        }
        SimSpec spec = resolveSpec(readOverride(), locCountry, tzId);
        String serial = syncProps ? SystemProperties.get("ro.serialno", "popcan") : "popcan";
        if (serial.isEmpty()) serial = "popcan";
        current = spec;
        if (spec.absent) {
            iccid = "";
            imsi = "";
            subInfo = null;
        } else {
            Carrier c = spec.carrier();
            iccid = buildIccid(serial, c);
            imsi = buildImsi(serial, c);
            subInfo = buildSubInfo(spec, iccid);
        }
        if (!syncProps) return;
        if (spec.absent) {
            setProp("gsm.sim.state", "ABSENT");
            setProp("gsm.current.phone-type", "1");
            setProp("gsm.network.type", "Unknown");
            setProp("gsm.sim.operator.numeric", "");
            setProp("gsm.sim.operator.alpha", "");
            setProp("gsm.sim.operator.iso-country", "");
            setProp("gsm.operator.numeric", "");
            setProp("gsm.operator.alpha", "");
            setProp("gsm.operator.iso-country", "");
            setProp("gsm.operator.isroaming", "false");
        } else {
            setProp("gsm.sim.state", "LOADED");
            setProp("gsm.current.phone-type", "1");
            setProp("gsm.network.type", "LTE");
            setProp("gsm.sim.operator.numeric", spec.numeric());
            setProp("gsm.sim.operator.alpha", spec.operator);
            setProp("gsm.sim.operator.iso-country", spec.iso);
            setProp("gsm.operator.numeric", spec.numeric());
            setProp("gsm.operator.alpha", spec.operator);
            setProp("gsm.operator.iso-country", spec.iso);
            setProp("gsm.operator.isroaming", "false");
        }
        setProp(PROP_SEQ, Long.toString(seq.incrementAndGet()));
    }

    private static void setProp(String k, String v) {
        try {
            SystemProperties.set(k, v);
        } catch (Throwable ignored) {
        }
    }

    private static IBinder newStub(String cls) throws Exception {
        return (IBinder) Class.forName(cls).getDeclaredConstructor().newInstance();
    }

    private static SubscriptionInfo buildSubInfo(SimSpec spec, String simIccid) {
        try {
            Class<?> bc = Class.forName("android.telephony.SubscriptionInfo$Builder");
            Object b = bc.getConstructor().newInstance();
            bc.getMethod("setId", int.class).invoke(b, 1);
            bc.getMethod("setIccId", String.class).invoke(b, simIccid);
            bc.getMethod("setSimSlotIndex", int.class).invoke(b, 0);
            bc.getMethod("setPortIndex", int.class).invoke(b, 0);
            bc.getMethod("setCardId", int.class).invoke(b, 0);
            bc.getMethod("setCardString", String.class).invoke(b, simIccid);
            bc.getMethod("setDisplayName", CharSequence.class).invoke(b, spec.operator);
            bc.getMethod("setCarrierName", CharSequence.class).invoke(b, spec.operator);
            bc.getMethod("setMcc", String.class).invoke(b, spec.mcc);
            bc.getMethod("setMnc", String.class).invoke(b, spec.mnc);
            bc.getMethod("setCountryIso", String.class).invoke(b, spec.iso);
            bc.getMethod("setNumber", String.class).invoke(b, spec.phoneNumber);
            bc.getMethod("setIconTint", int.class).invoke(b, 0xFF3F7DE8);
            bc.getMethod("setUiccApplicationsEnabled", boolean.class).invoke(b, true);
            return (SubscriptionInfo) bc.getMethod("build").invoke(b);
        } catch (Throwable t) {
            return null;
        }
    }

    private static ServiceState buildServiceState(SimSpec spec) {
        ServiceState ss = new ServiceState();
        if (spec.absent) {
            ss.setState(ServiceState.STATE_OUT_OF_SERVICE);
            ss.setRoaming(false);
            invokeInt(ss, "setVoiceRegState", ServiceState.STATE_OUT_OF_SERVICE);
            invokeInt(ss, "setDataRegState", ServiceState.STATE_OUT_OF_SERVICE);
            return ss;
        }
        ss.setState(ServiceState.STATE_IN_SERVICE);
        ss.setOperatorName(spec.operator, spec.operator, spec.numeric());
        ss.setRoaming(false);
        invokeInt(ss, "setVoiceRegState", ServiceState.STATE_IN_SERVICE);
        invokeInt(ss, "setDataRegState", ServiceState.STATE_IN_SERVICE);
        invokeInt(ss, "setRilVoiceRadioTechnology", RIL_RADIO_TECH_LTE);
        invokeInt(ss, "setRilDataRadioTechnology", RIL_RADIO_TECH_LTE);
        return ss;
    }

    private static void invokeInt(Object target, String name, int arg) {
        try {
            Method m = target.getClass().getMethod(name, int.class);
            m.invoke(target, arg);
        } catch (Throwable ignored) {
        }
    }

    public static final class PhoneHandlers {
        private PhoneHandlers() {}

        public static int getSimStateForSlotIndex(int slotIndex) {
            return (!current.absent && slotIndex == 0) ? SIM_STATE_READY : SIM_STATE_ABSENT;
        }

        public static boolean hasIccCard() {
            return !current.absent;
        }

        public static boolean hasIccCardUsingSlotIndex(int slotIndex) {
            return !current.absent && slotIndex == 0;
        }

        public static int getActivePhoneType() {
            return PHONE_TYPE_GSM;
        }

        public static int getActivePhoneTypeForSlot(int slotIndex) {
            return PHONE_TYPE_GSM;
        }

        public static int getDataNetworkType(String pkg, String feat) {
            return current.absent ? NETWORK_TYPE_UNKNOWN : NETWORK_TYPE_LTE;
        }

        public static int getDataNetworkTypeForSubscriber(int subId, String pkg, String feat) {
            return current.absent ? NETWORK_TYPE_UNKNOWN : NETWORK_TYPE_LTE;
        }

        public static int getNetworkTypeForSubscriber(int subId, String pkg, String feat) {
            return current.absent ? NETWORK_TYPE_UNKNOWN : NETWORK_TYPE_LTE;
        }

        public static int getVoiceNetworkTypeForSubscriber(int subId, String pkg, String feat) {
            return current.absent ? NETWORK_TYPE_UNKNOWN : NETWORK_TYPE_LTE;
        }

        public static int getDataState() {
            return current.absent ? DATA_DISCONNECTED : DATA_CONNECTED;
        }

        public static int getDataStateForSubId(int subId) {
            return current.absent ? DATA_DISCONNECTED : DATA_CONNECTED;
        }

        public static boolean isDataEnabled(int subId) {
            return !current.absent;
        }

        public static boolean getDataEnabled(int subId) {
            return !current.absent;
        }

        public static boolean isDataEnabledForReason(int subId, int reason) {
            return !current.absent;
        }

        public static boolean isDataEnabledForApn(int subId, int apnType, String callingPkg) {
            return !current.absent;
        }

        public static boolean isUserDataEnabled(int subId) {
            return !current.absent;
        }

        public static boolean isDataConnectivityPossible(int subId) {
            return !current.absent;
        }

        public static boolean isRadioOn(String pkg) {
            return !current.absent;
        }

        public static boolean isRadioOnForSubscriber(int subId, String pkg) {
            return !current.absent;
        }

        public static boolean isRadioOnWithFeature(String pkg, String feat) {
            return !current.absent;
        }

        public static boolean isRadioOnForSubscriberWithFeature(int subId, String pkg, String feat) {
            return !current.absent;
        }

        public static int getRadioPowerState(int slot, String pkg, String feat) {
            return RADIO_POWER_ON;
        }

        public static int getCallState() {
            return 0;
        }

        public static int getCallStateForSubscription(int subId, String pkg, String feat) {
            return 0;
        }

        public static int getNumberOfModemsWithSimultaneousDataConnections(int subId, String pkg, String feat) {
            return 1;
        }

        public static String getNetworkCountryIsoForPhone(int phoneId) {
            return current.absent ? "" : current.iso;
        }

        public static String getSubscriptionCarrierName(int subId) {
            return current.absent ? "" : current.operator;
        }

        public static String getSubscriptionSpecificCarrierName(int subId) {
            return current.absent ? "" : current.operator;
        }

        public static ServiceState getServiceStateForSlot(int slot, boolean renounceFine, boolean renounceCoarse, String pkg, String feat) {
            return buildServiceState(current);
        }

        // Battery statistics wait for this answer, and a shutdown waits for them.
        public static void requestModemActivityInfo(ResultReceiver result) {
            result.send(0, null);
        }
    }

    public static final class SubHandlers {
        private SubHandlers() {}

        public static List<SubscriptionInfo> getActiveSubscriptionInfoList(String callingPkg, String callingFeature, boolean forAllProfiles) {
            SubscriptionInfo info = subInfo;
            return info != null ? List.of(info) : Collections.emptyList();
        }

        public static List<SubscriptionInfo> getAllSubInfoList(String callingPkg, String callingFeature) {
            return getActiveSubscriptionInfoList(callingPkg, callingFeature, true);
        }

        public static List<SubscriptionInfo> getAvailableSubscriptionInfoList(String callingPkg, String callingFeature) {
            return getActiveSubscriptionInfoList(callingPkg, callingFeature, true);
        }

        public static SubscriptionInfo getActiveSubscriptionInfo(int subId, String callingPkg, String callingFeature) {
            return subId == 1 ? subInfo : null;
        }

        public static SubscriptionInfo getActiveSubscriptionInfoForSimSlotIndex(int slotIndex, String callingPkg, String callingFeature) {
            return slotIndex == 0 ? subInfo : null;
        }

        public static SubscriptionInfo getActiveSubscriptionInfoForIccId(String id, String callingPkg, String callingFeature) {
            return (!current.absent && iccid.equals(id)) ? subInfo : null;
        }

        public static int getActiveSubInfoCount(String callingPkg, String callingFeature, boolean forAllProfiles) {
            return subInfo != null ? 1 : 0;
        }

        public static int getActiveSubInfoCountMax() {
            return 1;
        }

        public static int[] getActiveSubIdList(boolean visibleOnly) {
            return subInfo != null ? new int[] {1} : new int[0];
        }

        public static int getDefaultSubId() {
            return subInfo != null ? 1 : -1;
        }

        public static int getDefaultSubIdAsUser(int userId) {
            return subInfo != null ? 1 : -1;
        }

        public static int getDefaultDataSubId() {
            return subInfo != null ? 1 : -1;
        }

        public static int getActiveDataSubscriptionId() {
            return subInfo != null ? 1 : -1;
        }

        public static int getPreferredDataSubscriptionId() {
            return subInfo != null ? 1 : -1;
        }

        public static int getDefaultVoiceSubId() {
            return subInfo != null ? 1 : -1;
        }

        public static int getDefaultVoiceSubIdAsUser(int userId) {
            return subInfo != null ? 1 : -1;
        }

        public static int getDefaultSmsSubId() {
            return subInfo != null ? 1 : -1;
        }

        public static int getDefaultSmsSubIdAsUser(int userId) {
            return subInfo != null ? 1 : -1;
        }

        public static int getSlotIndex(int subId) {
            return (subInfo != null && subId == 1) ? 0 : -1;
        }

        public static int getSubId(int slotIndex) {
            return (subInfo != null && slotIndex == 0) ? 1 : -1;
        }

        public static int getPhoneId(int subId) {
            return (subInfo != null && subId == 1) ? 0 : -1;
        }

        public static int getEnabledSubscriptionId(int slotIndex) {
            return (subInfo != null && slotIndex == 0) ? 1 : -1;
        }

        public static boolean isActiveSubId(int subId, String callingPkg, String callingFeature) {
            return subInfo != null && subId == 1;
        }

        public static boolean isSubscriptionEnabled(int subId) {
            return subInfo != null && subId == 1;
        }

        public static String getPhoneNumber(int subId, int source, String callingPkg, String callingFeature) {
            return (current.absent || subId != 1) ? "" : current.phoneNumber;
        }

        public static String getPhoneNumberFromFirstAvailableSource(int subId, String callingPkg, String callingFeature) {
            return (current.absent || subId != 1) ? "" : current.phoneNumber;
        }
    }

    public static final class InfoHandlers {
        private InfoHandlers() {}

        public static String getIccSerialNumber(String callingPkg) {
            return current.absent ? null : iccid;
        }

        public static String getIccSerialNumberWithFeature(String callingPkg, String callingFeature) {
            return current.absent ? null : iccid;
        }

        public static String getIccSerialNumberForSubscriber(int subId, String callingPkg, String callingFeature) {
            return current.absent ? null : iccid;
        }

        public static String getSubscriberId(String callingPkg) {
            return current.absent ? null : imsi;
        }

        public static String getSubscriberIdWithFeature(String callingPkg, String callingFeature) {
            return current.absent ? null : imsi;
        }

        public static String getSubscriberIdForSubscriber(int subId, String callingPkg, String callingFeature) {
            return current.absent ? null : imsi;
        }

        public static String getLine1Number(String callingPkg, String callingFeature) {
            return current.absent || current.phoneNumber.isEmpty() ? null : current.phoneNumber;
        }

        public static String getLine1NumberForSubscriber(int subId, String callingPkg, String callingFeature) {
            return current.absent || subId != 1 || current.phoneNumber.isEmpty() ? null : current.phoneNumber;
        }

        public static String getMsisdn(String callingPkg, String callingFeature) {
            return current.absent || current.phoneNumber.isEmpty() ? null : current.phoneNumber;
        }

        public static String getMsisdnForSubscriber(int subId, String callingPkg, String callingFeature) {
            return current.absent || subId != 1 || current.phoneNumber.isEmpty() ? null : current.phoneNumber;
        }
    }
}
