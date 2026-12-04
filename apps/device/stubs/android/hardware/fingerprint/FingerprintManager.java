package android.hardware.fingerprint;

import android.os.CancellationSignal;
import java.util.List;

public class FingerprintManager {
    public void enroll(byte[] hardwareAuthToken, CancellationSignal cancel, int userId, EnrollmentCallback callback,
            int enrollReason, FingerprintEnrollOptions options) {}
    public void removeAll(int userId, RemovalCallback callback) {}
    public List<Fingerprint> getEnrolledFingerprints(int userId) { return null; }
    public boolean isHardwareDetected() { return false; }

    public abstract static class EnrollmentCallback {
        public void onEnrollmentError(int errMsgId, CharSequence errString) {}
        public void onEnrollmentHelp(int helpMsgId, CharSequence helpString) {}
        public void onEnrollmentProgress(int remaining) {}
    }

    public abstract static class RemovalCallback {
        public void onRemovalError(Fingerprint fp, int errMsgId, CharSequence errString) {}
        public void onRemovalSucceeded(Fingerprint fp, int remaining) {}
    }
}
