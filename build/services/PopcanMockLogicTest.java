package com.android.server;

import java.util.List;

public final class PopcanMockLogicTest {
    public static void main(String[] args) {
        PopcanTelephony.Carrier de = PopcanTelephony.resolveCarrier("DE", "");
        check("de".equals(de.iso) && "262".equals(de.mcc) && "01".equals(de.mnc), "DE carrier");
        PopcanTelephony.Carrier tzUa = PopcanTelephony.resolveCarrier("", "Europe/Kyiv");
        check("ua".equals(tzUa.iso) && "255".equals(tzUa.mcc), "TZ carrier");
        String iccid = PopcanTelephony.buildIccid("seed-1", de);
        check(iccid.length() == 19 && iccid.startsWith("89262"), "iccid format: " + iccid);
        String imsi = PopcanTelephony.buildImsi("seed-1", de);
        check(imsi.length() == 15 && imsi.startsWith("26201"), "imsi format: " + imsi);

        List<PopcanBluetooth.DeviceSpec> btA = PopcanBluetooth.selectBonded("serial-A");
        List<PopcanBluetooth.DeviceSpec> btA2 = PopcanBluetooth.selectBonded("serial-A");
        check(btA.size() == 2 && !btA.get(0).name.equals(btA.get(1).name), "bonded pair distinct");
        check(btA.get(0).address.equals(btA2.get(0).address), "bonded deterministic");
        check((Integer.parseInt(btA.get(0).address.substring(0, 2), 16) & 0x03) == 0x02, "locally administered MAC");
        for (PopcanBluetooth.DeviceSpec d : btA) checkNeutral(d.name);

        List<PopcanBluetooth.DeviceSpec> ble = PopcanBluetooth.buildBleSpecs("serial-A");
        check(ble.size() == 3, "ble specs count");
        for (PopcanBluetooth.DeviceSpec d : ble) {
            checkNeutral(d.name);
            byte[] ad = PopcanBluetooth.adBytesForName(d.name);
            check(ad[0] == 2 && ad[1] == 1 && ad[2] == 6 && ad[4] == 9, "ble ad framing");
        }
    }

    private static void checkNeutral(String name) {
        String low = name.toLowerCase(java.util.Locale.ROOT);
        for (String brand : new String[] {"apple", "airpods", "samsung", "galaxy", "sony", "bose", "jbl", "xiaomi", "huawei", "garmin"}) {
            check(!low.contains(brand), "brand name in " + name);
        }
    }

    private static void check(boolean cond, String msg) {
        if (!cond) throw new AssertionError(msg);
    }
}
