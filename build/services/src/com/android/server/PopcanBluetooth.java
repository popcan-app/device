package com.android.server;

import android.bluetooth.BluetoothAdapter;
import android.bluetooth.BluetoothDevice;
import android.bluetooth.IBluetoothActivityEnergyInfoListener;
import android.bluetooth.IBluetoothManagerCallback;
import android.bluetooth.le.IScannerCallback;
import android.bluetooth.le.ScanRecord;
import android.bluetooth.le.ScanResult;
import android.bluetooth.le.ScanSettings;
import android.content.AttributionSource;
import android.content.Context;
import android.os.Handler;
import android.os.HandlerThread;
import android.os.IBinder;
import android.os.ParcelUuid;
import android.os.RemoteCallbackList;
import android.os.RemoteException;
import android.os.SystemClock;
import android.os.SystemProperties;
import android.os.WorkSource;
import java.lang.reflect.Constructor;
import java.lang.reflect.Method;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.atomic.AtomicInteger;

public final class PopcanBluetooth {
    private static final String SERVICE_CLASS = "com.android.server.bluetooth.BluetoothService";
    private static final String ADAPTER_ADDRESS = "02:00:00:00:00:00";
    private static final int STATE_OFF = BluetoothAdapter.STATE_OFF;
    private static final int STATE_ON = BluetoothAdapter.STATE_ON;
    private static final int BOND_NONE = 10;
    private static final int BOND_BONDED = 12;

    static final class DeviceSpec {
        final String name;
        final String address;
        final int btClass;
        final int type;
        final int battery;
        final String[] uuids;
        final int rssi;

        DeviceSpec(String name, String address, int btClass, int type, int battery, String[] uuids, int rssi) {
            this.name = name;
            this.address = address;
            this.btClass = btClass;
            this.type = type;
            this.battery = battery;
            this.uuids = uuids;
            this.rssi = rssi;
        }
    }

    private static final DeviceSpec[] BONDED_POOL = {
        new DeviceSpec("Wireless Earbuds", null, 0x240418, 3, 85, new String[] {"0000110b-0000-1000-8000-00805f9b34fb", "0000111e-0000-1000-8000-00805f9b34fb"}, -52),
        new DeviceSpec("Hands-Free Audio", null, 0x240408, 1, 100, new String[] {"0000111e-0000-1000-8000-00805f9b34fb", "0000110b-0000-1000-8000-00805f9b34fb"}, -48),
        new DeviceSpec("Fitness Band", null, 0x000704, 2, 72, new String[] {"0000180d-0000-1000-8000-00805f9b34fb"}, -61),
        new DeviceSpec("Portable Speaker", null, 0x240414, 3, 90, new String[] {"0000110b-0000-1000-8000-00805f9b34fb"}, -55),
        new DeviceSpec("Wireless Headphones", null, 0x240418, 3, 80, new String[] {"0000110b-0000-1000-8000-00805f9b34fb", "0000110e-0000-1000-8000-00805f9b34fb"}, -50),
    };

    private static final String[] BLE_NAMES = {"Smart Sensor", "Fitness Tracker", "Audio Receiver"};

    private static volatile int adapterState = STATE_ON;
    private static volatile String customName;
    private static IBinder adapterBinder;
    private static IBinder scanBinder;
    private static IBinder gattBinder;
    private static IBinder managerBinder;
    private static Handler handler;
    private static RemoteCallbackList<IBluetoothManagerCallback> callbacks;
    private static final ConcurrentHashMap<Integer, IScannerCallback> scanners = new ConcurrentHashMap<>();
    private static final AtomicInteger nextScanner = new AtomicInteger(1);
    private static Map<String, DeviceSpec> bondedByAddr = Map.of();
    private static List<BluetoothDevice> bondedDevices = List.of();
    private static List<DeviceSpec> bleSpecs = List.of();

    private static volatile Constructor<BluetoothDevice> deviceCtor;
    private static volatile Method parseScanRecord;
    private static volatile Constructor<ScanResult> scanResultCtor;

    private PopcanBluetooth() {}

    public static SystemService tryStart(SystemServiceManager ssm, String className) {
        if (!SERVICE_CLASS.equals(className)) return null;
        return ssm.startService(Service.class);
    }

    public static final class Service extends SystemService {
        public Service(Context context) {
            super(context);
        }

        @Override
        public void onStart() {
            initOnce();
            publishBinderService("bluetooth_manager", managerBinder);
        }
    }

    static List<DeviceSpec> selectBonded(String serial) {
        byte[] hash = sha256(serial + ":bt");
        int first = (hash[0] & 0xff) % BONDED_POOL.length;
        int second = (first + 1 + ((hash[1] & 0xff) % (BONDED_POOL.length - 1))) % BONDED_POOL.length;
        return List.of(
                withMac(BONDED_POOL[first], macFromHash(hash, 2)),
                withMac(BONDED_POOL[second], macFromHash(hash, 8)));
    }

    static List<DeviceSpec> buildBleSpecs(String serial) {
        byte[] hash = sha256(serial + ":ble");
        List<DeviceSpec> out = new ArrayList<>(BLE_NAMES.length);
        for (int i = 0; i < BLE_NAMES.length; i++) {
            int rssi = -58 - ((hash[12 + i] & 0xff) % 18);
            out.add(new DeviceSpec(BLE_NAMES[i], macFromHash(hash, i * 4), 0, 2, -1, new String[0], rssi));
        }
        return List.copyOf(out);
    }

    static byte[] adBytesForName(String name) {
        byte[] nb = name.getBytes(StandardCharsets.UTF_8);
        int max = Math.min(nb.length, 24);
        byte[] ad = new byte[5 + max];
        ad[0] = 2;
        ad[1] = 0x01;
        ad[2] = 0x06;
        ad[3] = (byte) (max + 1);
        ad[4] = 0x09;
        System.arraycopy(nb, 0, ad, 5, max);
        return ad;
    }

    private static DeviceSpec withMac(DeviceSpec base, String mac) {
        return new DeviceSpec(base.name, mac, base.btClass, base.type, base.battery, base.uuids, base.rssi);
    }

    private static String macFromHash(byte[] h, int offset) {
        int b0 = (h[offset % h.length] & 0xfe) | 0x02;
        return String.format(Locale.ROOT, "%02X:%02X:%02X:%02X:%02X:%02X",
                b0, h[(offset + 1) % h.length] & 0xff, h[(offset + 2) % h.length] & 0xff,
                h[(offset + 3) % h.length] & 0xff, h[(offset + 4) % h.length] & 0xff, h[(offset + 5) % h.length] & 0xff);
    }

    private static byte[] sha256(String s) {
        try {
            return MessageDigest.getInstance("SHA-256").digest(s.getBytes(StandardCharsets.UTF_8));
        } catch (Exception e) {
            return new byte[32];
        }
    }

    private static synchronized void initOnce() {
        if (managerBinder != null) return;
        callbacks = new RemoteCallbackList<>();
        HandlerThread t = new HandlerThread("popcan-bt");
        t.start();
        handler = new Handler(t.getLooper());
        String serial = SystemProperties.get("ro.serialno", "popcan");
        if (serial.isEmpty()) serial = "popcan";
        List<DeviceSpec> bonded = selectBonded(serial);
        Map<String, DeviceSpec> map = new ConcurrentHashMap<>();
        List<BluetoothDevice> devs = new ArrayList<>(bonded.size());
        for (DeviceSpec s : bonded) {
            map.put(s.address, s);
            BluetoothDevice d = newDevice(s.address);
            if (d != null) devs.add(d);
        }
        bondedByAddr = map;
        bondedDevices = List.copyOf(devs);
        bleSpecs = buildBleSpecs(serial);
        try {
            scanBinder = newStub("com.android.server.PopcanBluetoothScanStub");
            gattBinder = newStub("com.android.server.PopcanBluetoothGattStub");
            adapterBinder = newStub("com.android.server.PopcanBluetoothAdapterStub");
            managerBinder = newStub("com.android.server.PopcanBluetoothManagerStub");
        } catch (Throwable ignored) {
        }
    }

    private static IBinder newStub(String cls) throws Exception {
        return (IBinder) Class.forName(cls).getDeclaredConstructor().newInstance();
    }

    private static BluetoothDevice newDevice(String mac) {
        try {
            Constructor<BluetoothDevice> ctor = deviceCtor;
            if (ctor == null) {
                ctor = BluetoothDevice.class.getDeclaredConstructor(String.class);
                ctor.setAccessible(true);
                deviceCtor = ctor;
            }
            return ctor.newInstance(mac);
        } catch (Throwable t) {
            return null;
        }
    }

    private static ScanResult newScanResult(DeviceSpec s) {
        try {
            Method parse = parseScanRecord;
            if (parse == null) {
                parse = ScanRecord.class.getDeclaredMethod("parseFromBytes", byte[].class);
                parse.setAccessible(true);
                parseScanRecord = parse;
            }
            Constructor<ScanResult> ctor = scanResultCtor;
            if (ctor == null) {
                ctor = ScanResult.class.getDeclaredConstructor(
                        BluetoothDevice.class, int.class, int.class, int.class, int.class,
                        int.class, int.class, int.class, ScanRecord.class, long.class);
                ctor.setAccessible(true);
                scanResultCtor = ctor;
            }
            BluetoothDevice dev = newDevice(s.address);
            ScanRecord rec = (ScanRecord) parse.invoke(null, adBytesForName(s.name));
            return ctor.newInstance(dev, 0x1b, 1, 0, 255, 127, s.rssi, 0, rec, SystemClock.elapsedRealtimeNanos());
        } catch (Throwable t) {
            return null;
        }
    }

    static String adapterName() {
        String custom = customName;
        if (custom != null && !custom.isEmpty()) return custom;
        String devName = SystemProperties.get("ro.popcan.device_name", "");
        if (!devName.isEmpty()) return devName;
        String defName = SystemProperties.get("bluetooth.device.default_name", "Android");
        return defName.isEmpty() ? "Android" : defName;
    }

    private static void setAdapterState(int next) {
        adapterState = next;
        RemoteCallbackList<IBluetoothManagerCallback> list = callbacks;
        if (list == null) return;
        int n = list.beginBroadcast();
        for (int i = 0; i < n; i++) {
            try {
                IBluetoothManagerCallback cb = list.getBroadcastItem(i);
                if (next == STATE_ON) cb.onBluetoothServiceUp(adapterBinder);
            } catch (RemoteException ignored) {
            }
        }
        list.finishBroadcast();
    }

    public static final class ManagerHandlers {
        private ManagerHandlers() {}

        public static IBinder registerAdapter(IBluetoothManagerCallback callback) {
            RemoteCallbackList<IBluetoothManagerCallback> list = callbacks;
            if (callback != null && list != null) {
                list.register(callback);
                IBinder b = adapterBinder;
                if (adapterState == STATE_ON && b != null) {
                    Handler h = handler;
                    if (h != null) {
                        h.post(() -> {
                            try {
                                callback.onBluetoothServiceUp(b);
                            } catch (RemoteException ignored) {
                            }
                        });
                    }
                }
            }
            return adapterBinder;
        }

        public static void unregisterAdapter(IBluetoothManagerCallback callback) {
            RemoteCallbackList<IBluetoothManagerCallback> list = callbacks;
            if (callback != null && list != null) list.unregister(callback);
        }

        public static int getState() {
            return adapterState;
        }

        public static String getName(AttributionSource attr) {
            return adapterName();
        }

        public static String getAddress(AttributionSource attr) {
            return ADAPTER_ADDRESS;
        }

        public static boolean isBleScanAvailable() {
            return true;
        }

        public static boolean enable(AttributionSource attr) {
            setAdapterState(STATE_ON);
            return true;
        }

        public static boolean enableNoAutoConnect(AttributionSource attr) {
            setAdapterState(STATE_ON);
            return true;
        }

        public static boolean enableBle(AttributionSource attr, IBinder token) {
            setAdapterState(STATE_ON);
            return true;
        }

        public static boolean disable(AttributionSource attr, boolean persist) {
            setAdapterState(STATE_OFF);
            return true;
        }

        public static boolean disableBle(AttributionSource attr, IBinder token) {
            return true;
        }
    }

    public static final class AdapterHandlers {
        private AdapterHandlers() {}

        // Battery statistics wait for this answer, and a shutdown waits for them.
        public static void requestActivityInfo(IBluetoothActivityEnergyInfoListener listener, AttributionSource attr)
                throws RemoteException {
            listener.onBluetoothActivityEnergyInfoAvailable(null);
        }

        public static int getState() {
            return adapterState;
        }

        public static String getName(AttributionSource attr) {
            return adapterName();
        }

        public static boolean setName(String name, AttributionSource attr) {
            customName = name;
            return true;
        }

        public static String getAddress(AttributionSource attr) {
            return ADAPTER_ADDRESS;
        }

        public static String getIdentityAddress(String address) {
            return address != null ? address : ADAPTER_ADDRESS;
        }

        public static List<BluetoothDevice> getBondedDevices(AttributionSource attr) {
            return adapterState == STATE_ON ? bondedDevices : List.of();
        }

        public static int getBondState(BluetoothDevice device, AttributionSource attr) {
            if (device == null || adapterState != STATE_ON) return BOND_NONE;
            return bondedByAddr.containsKey(device.getAddress()) ? BOND_BONDED : BOND_NONE;
        }

        public static String getRemoteName(BluetoothDevice device, AttributionSource attr) {
            if (device == null) return null;
            String addr = device.getAddress();
            DeviceSpec b = bondedByAddr.get(addr);
            if (b != null) return b.name;
            for (DeviceSpec s : bleSpecs) {
                if (s.address.equals(addr)) return s.name;
            }
            return null;
        }

        public static String getRemoteAlias(BluetoothDevice device, AttributionSource attr) {
            return getRemoteName(device, attr);
        }

        public static int getRemoteClass(BluetoothDevice device, AttributionSource attr) {
            if (device == null) return 0;
            DeviceSpec b = bondedByAddr.get(device.getAddress());
            return b != null ? b.btClass : 0x001f00;
        }

        public static int getRemoteType(BluetoothDevice device, AttributionSource attr) {
            if (device == null) return 0;
            DeviceSpec b = bondedByAddr.get(device.getAddress());
            return b != null ? b.type : 2;
        }

        public static List<ParcelUuid> getRemoteUuids(BluetoothDevice device, AttributionSource attr) {
            if (device == null) return List.of();
            DeviceSpec b = bondedByAddr.get(device.getAddress());
            if (b == null) return List.of();
            List<ParcelUuid> out = new ArrayList<>(b.uuids.length);
            for (String u : b.uuids) out.add(ParcelUuid.fromString(u));
            return out;
        }

        public static int getBatteryLevel(BluetoothDevice device, AttributionSource attr) {
            if (device == null) return -1;
            DeviceSpec b = bondedByAddr.get(device.getAddress());
            return b != null ? b.battery : -1;
        }

        public static int getAdapterConnectionState() {
            return 0;
        }

        public static int getProfileConnectionState(int profile, AttributionSource attr) {
            return 0;
        }

        public static int getConnectionState(BluetoothDevice device, AttributionSource attr) {
            return 0;
        }

        public static boolean isLe2MPhySupported() {
            return true;
        }

        public static boolean isMultiAdvertisementSupported() {
            return true;
        }

        public static boolean isOffloadedFilteringSupported() {
            return true;
        }

        public static boolean isOffloadedScanBatchingSupported() {
            return true;
        }

        public static int getLeMaximumAdvertisingDataLength() {
            return 31;
        }

        public static IBinder getBluetoothScan() {
            return scanBinder;
        }

        public static IBinder getBluetoothGatt() {
            return gattBinder;
        }
    }

    public static final class ScanHandlers {
        private ScanHandlers() {}

        public static void registerScanner(IScannerCallback callback, WorkSource ws, AttributionSource attr) {
            int id = nextScanner.getAndIncrement();
            if (callback != null) {
                scanners.put(id, callback);
                Handler h = handler;
                if (h != null) {
                    h.post(() -> {
                        try {
                            callback.onScannerRegistered(0, id);
                        } catch (RemoteException ignored) {
                        }
                    });
                }
            }
        }

        public static void unregisterScanner(int scannerId, AttributionSource attr) {
            scanners.remove(scannerId);
            Handler h = handler;
            if (h != null) h.removeCallbacksAndMessages(Integer.valueOf(scannerId));
        }

        public static void startScan(int scannerId, ScanSettings settings, List filters, AttributionSource attr) {
            IScannerCallback cb = scanners.get(scannerId);
            Handler h = handler;
            if (cb == null || h == null || adapterState != STATE_ON) return;
            Integer token = Integer.valueOf(scannerId);
            h.postAtTime(() -> {
                if (scanners.get(scannerId) == null) return;
                for (DeviceSpec s : bleSpecs) {
                    ScanResult r = newScanResult(s);
                    if (r == null) continue;
                    try {
                        cb.onScanResult(r);
                    } catch (RemoteException ignored) {
                        scanners.remove(scannerId);
                        return;
                    }
                }
            }, token, SystemClock.uptimeMillis() + 50);
        }

        public static void stopScan(int scannerId, AttributionSource attr) {
            Handler h = handler;
            if (h != null) h.removeCallbacksAndMessages(Integer.valueOf(scannerId));
        }

        public static int numHwTrackFiltersAvailable(AttributionSource attr) {
            return 16;
        }
    }
}
