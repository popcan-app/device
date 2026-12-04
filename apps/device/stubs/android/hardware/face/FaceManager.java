package android.hardware.face;

import android.os.CancellationSignal;
import java.util.List;

public class FaceManager {
    public void enroll(int userId, byte[] hardwareAuthToken, CancellationSignal cancel, EnrollmentCallback callback,
            int[] disabledFeatures) {}
    public void removeAll(int userId, RemovalCallback callback) {}
    public List<Face> getEnrolledFaces(int userId) { return null; }
    public boolean isHardwareDetected() { return false; }

    public abstract static class EnrollmentCallback {
        public void onEnrollmentError(int errMsgId, CharSequence errString) {}
        public void onEnrollmentHelp(int helpMsgId, CharSequence helpString) {}
        public void onEnrollmentProgress(int remaining) {}
    }

    public abstract static class RemovalCallback {
        public void onRemovalError(Face face, int errMsgId, CharSequence errString) {}
        public void onRemovalSucceeded(Face face, int remaining) {}
    }
}
