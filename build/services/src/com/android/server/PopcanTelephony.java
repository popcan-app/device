package com.android.server;

import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.os.IBinder;
import android.os.ServiceManager;
import android.os.SystemProperties;
import android.telephony.ServiceState;
import android.telephony.SubscriptionInfo;
import java.lang.reflect.Method;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.util.Collections;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.TimeZone;

public final class PopcanTelephony {
    private static final String CARRIER = "Mobile";
    private static final int SIM_STATE_READY = 5;
    private static final int SIM_STATE_ABSENT = 1;
    private static final int PHONE_TYPE_GSM = 1;
    private static final int NETWORK_TYPE_LTE = 13;
    private static final int DATA_CONNECTED = 2;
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

    private static final Map<String, Carrier> BY_COUNTRY = Map.ofEntries(
            Map.entry("us", new Carrier("us", "310", "260")),
            Map.entry("gb", new Carrier("gb", "234", "15")),
            Map.entry("uk", new Carrier("gb", "234", "15")),
            Map.entry("de", new Carrier("de", "262", "01")),
            Map.entry("fr", new Carrier("fr", "208", "01")),
            Map.entry("nl", new Carrier("nl", "204", "08")),
            Map.entry("es", new Carrier("es", "214", "07")),
            Map.entry("it", new Carrier("it", "222", "10")),
            Map.entry("pl", new Carrier("pl", "260", "03")),
            Map.entry("ua", new Carrier("ua", "255", "01")),
            Map.entry("ca", new Carrier("ca", "302", "220")),
            Map.entry("au", new Carrier("au", "505", "01")),
            Map.entry("jp", new Carrier("jp", "440", "10")),
            Map.entry("kr", new Carrier("kr", "450", "05")),
            Map.entry("br", new Carrier("br", "724", "05")),
            Map.entry("in", new Carrier("in", "404", "10")),
            Map.entry("sg", new Carrier("sg", "525", "01")),
            Map.entry("ch", new Carrier("ch", "228", "01")),
            Map.entry("se", new Carrier("se", "240", "01")),
            Map.entry("at", new Carrier("at", "232", "01")),
            Map.entry("be", new Carrier("be", "206", "01")));

    private static final Carrier DEFAULT_CARRIER = new Carrier("us", "310", "260");

    private static final Map<String, String> BY_TZ_CITY = Map.ofEntries(
            Map.entry("Europe/London", "gb"),
            Map.entry("Europe/Berlin", "de"),
            Map.entry("Europe/Paris", "fr"),
            Map.entry("Europe/Amsterdam", "nl"),
            Map.entry("Europe/Madrid", "es"),
            Map.entry("Europe/Rome", "it"),
            Map.entry("Europe/Warsaw", "pl"),
            Map.entry("Europe/Kyiv", "ua"),
            Map.entry("Europe/Kiev", "ua"),
            Map.entry("Europe/Zurich", "ch"),
            Map.entry("Europe/Stockholm", "se"),
            Map.entry("Europe/Vienna", "at"),
            Map.entry("Europe/Brussels", "be"),
            Map.entry("America/Toronto", "ca"),
            Map.entry("America/Vancouver", "ca"),
            Map.entry("America/Sao_Paulo", "br"),
            Map.entry("Australia/Sydney", "au"),
            Map.entry("Asia/Tokyo", "jp"),
            Map.entry("Asia/Seoul", "kr"),
            Map.entry("Asia/Kolkata", "in"),
            Map.entry("Asia/Singapore", "sg"));

    private static volatile boolean started;
    private static volatile Carrier carrier = DEFAULT_CARRIER;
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
        try {
            c.getApplicationContext().registerReceiver(new BroadcastReceiver() {
                @Override
                public void onReceive(Context ctx, Intent intent) {
                    refresh(true);
                }
            }, f);
        } catch (Throwable ignored) {
        }
    }

    static Carrier resolveCarrier(String localeCountry, String tzId) {
        String code = localeCountry == null ? "" : localeCountry.trim().toLowerCase(Locale.ROOT);
        if (code.isEmpty() && tzId != null) {
            String mapped = BY_TZ_CITY.get(tzId);
            if (mapped != null) code = mapped;
        }
        Carrier c = BY_COUNTRY.get(code);
        if (c != null) return c;
        if (code.length() == 2 && Character.isLetter(code.charAt(0)) && Character.isLetter(code.charAt(1))) {
            int mccVal = 200 + ((code.charAt(0) - 'a') * 26 + (code.charAt(1) - 'a')) % 590;
            return new Carrier(code, String.format(Locale.ROOT, "%03d", mccVal), "01");
        }
        return DEFAULT_CARRIER;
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
        Carrier c = resolveCarrier(Locale.getDefault().getCountry(), TimeZone.getDefault().getID());
        String serial = syncProps ? SystemProperties.get("ro.serialno", "popcan") : "popcan";
        if (serial.isEmpty()) serial = "popcan";
        carrier = c;
        iccid = buildIccid(serial, c);
        imsi = buildImsi(serial, c);
        subInfo = buildSubInfo(c, iccid);
        if (!syncProps) return;
        setProp("gsm.sim.state", "LOADED");
        setProp("gsm.current.phone-type", "1");
        setProp("gsm.network.type", "LTE");
        setProp("gsm.sim.operator.numeric", c.numeric());
        setProp("gsm.sim.operator.alpha", CARRIER);
        setProp("gsm.sim.operator.iso-country", c.iso);
        setProp("gsm.operator.numeric", c.numeric());
        setProp("gsm.operator.alpha", CARRIER);
        setProp("gsm.operator.iso-country", c.iso);
        setProp("gsm.operator.isroaming", "false");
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

    private static SubscriptionInfo buildSubInfo(Carrier c, String simIccid) {
        try {
            Class<?> bc = Class.forName("android.telephony.SubscriptionInfo$Builder");
            Object b = bc.getConstructor().newInstance();
            bc.getMethod("setId", int.class).invoke(b, 1);
            bc.getMethod("setIccId", String.class).invoke(b, simIccid);
            bc.getMethod("setSimSlotIndex", int.class).invoke(b, 0);
            bc.getMethod("setPortIndex", int.class).invoke(b, 0);
            bc.getMethod("setCardId", int.class).invoke(b, 0);
            bc.getMethod("setCardString", String.class).invoke(b, simIccid);
            bc.getMethod("setDisplayName", CharSequence.class).invoke(b, CARRIER);
            bc.getMethod("setCarrierName", CharSequence.class).invoke(b, CARRIER);
            bc.getMethod("setMcc", String.class).invoke(b, c.mcc);
            bc.getMethod("setMnc", String.class).invoke(b, c.mnc);
            bc.getMethod("setCountryIso", String.class).invoke(b, c.iso);
            bc.getMethod("setIconTint", int.class).invoke(b, 0xFF3F7DE8);
            bc.getMethod("setUiccApplicationsEnabled", boolean.class).invoke(b, true);
            return (SubscriptionInfo) bc.getMethod("build").invoke(b);
        } catch (Throwable t) {
            return null;
        }
    }

    private static ServiceState buildServiceState(Carrier c) {
        ServiceState ss = new ServiceState();
        ss.setState(ServiceState.STATE_IN_SERVICE);
        ss.setOperatorName(CARRIER, CARRIER, c.numeric());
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
            return slotIndex == 0 ? SIM_STATE_READY : SIM_STATE_ABSENT;
        }

        public static boolean hasIccCard() {
            return true;
        }

        public static boolean hasIccCardUsingSlotIndex(int slotIndex) {
            return slotIndex == 0;
        }

        public static int getActivePhoneType() {
            return PHONE_TYPE_GSM;
        }

        public static int getActivePhoneTypeForSlot(int slotIndex) {
            return PHONE_TYPE_GSM;
        }

        public static int getDataNetworkType(String pkg, String feat) {
            return NETWORK_TYPE_LTE;
        }

        public static int getDataNetworkTypeForSubscriber(int subId, String pkg, String feat) {
            return NETWORK_TYPE_LTE;
        }

        public static int getNetworkTypeForSubscriber(int subId, String pkg, String feat) {
            return NETWORK_TYPE_LTE;
        }

        public static int getVoiceNetworkTypeForSubscriber(int subId, String pkg, String feat) {
            return NETWORK_TYPE_LTE;
        }

        public static int getDataState() {
            return DATA_CONNECTED;
        }

        public static int getDataStateForSubId(int subId) {
            return DATA_CONNECTED;
        }

        public static boolean isDataEnabled(int subId) {
            return true;
        }

        public static boolean getDataEnabled(int subId) {
            return true;
        }

        public static boolean isDataEnabledForReason(int subId, int reason) {
            return true;
        }

        public static boolean isDataEnabledForApn(int subId, int apnType, String callingPkg) {
            return true;
        }

        public static boolean isUserDataEnabled(int subId) {
            return true;
        }

        public static boolean isDataConnectivityPossible(int subId) {
            return true;
        }

        public static boolean isRadioOn(String pkg) {
            return true;
        }

        public static boolean isRadioOnForSubscriber(int subId, String pkg) {
            return true;
        }

        public static boolean isRadioOnWithFeature(String pkg, String feat) {
            return true;
        }

        public static boolean isRadioOnForSubscriberWithFeature(int subId, String pkg, String feat) {
            return true;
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
            return carrier.iso;
        }

        public static String getSubscriptionCarrierName(int subId) {
            return CARRIER;
        }

        public static String getSubscriptionSpecificCarrierName(int subId) {
            return CARRIER;
        }

        public static ServiceState getServiceStateForSlot(int slot, boolean renounceFine, boolean renounceCoarse, String pkg, String feat) {
            return buildServiceState(carrier);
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
            return iccid.equals(id) ? subInfo : null;
        }

        public static int getActiveSubInfoCount(String callingPkg, String callingFeature, boolean forAllProfiles) {
            return 1;
        }

        public static int getActiveSubInfoCountMax() {
            return 1;
        }

        public static int[] getActiveSubIdList(boolean visibleOnly) {
            return new int[] {1};
        }

        public static int getDefaultSubId() {
            return 1;
        }

        public static int getDefaultSubIdAsUser(int userId) {
            return 1;
        }

        public static int getDefaultDataSubId() {
            return 1;
        }

        public static int getActiveDataSubscriptionId() {
            return 1;
        }

        public static int getPreferredDataSubscriptionId() {
            return 1;
        }

        public static int getDefaultVoiceSubId() {
            return 1;
        }

        public static int getDefaultVoiceSubIdAsUser(int userId) {
            return 1;
        }

        public static int getDefaultSmsSubId() {
            return 1;
        }

        public static int getDefaultSmsSubIdAsUser(int userId) {
            return 1;
        }

        public static int getSlotIndex(int subId) {
            return subId == 1 ? 0 : -1;
        }

        public static int getSubId(int slotIndex) {
            return slotIndex == 0 ? 1 : -1;
        }

        public static int getPhoneId(int subId) {
            return subId == 1 ? 0 : -1;
        }

        public static int getEnabledSubscriptionId(int slotIndex) {
            return slotIndex == 0 ? 1 : -1;
        }

        public static boolean isActiveSubId(int subId, String callingPkg, String callingFeature) {
            return subId == 1;
        }

        public static boolean isSubscriptionEnabled(int subId) {
            return subId == 1;
        }
    }

    public static final class InfoHandlers {
        private InfoHandlers() {}

        public static String getIccSerialNumber(String callingPkg) {
            return iccid;
        }

        public static String getIccSerialNumberWithFeature(String callingPkg, String callingFeature) {
            return iccid;
        }

        public static String getIccSerialNumberForSubscriber(int subId, String callingPkg, String callingFeature) {
            return iccid;
        }

        public static String getSubscriberId(String callingPkg) {
            return imsi;
        }

        public static String getSubscriberIdWithFeature(String callingPkg, String callingFeature) {
            return imsi;
        }

        public static String getSubscriberIdForSubscriber(int subId, String callingPkg, String callingFeature) {
            return imsi;
        }
    }
}
