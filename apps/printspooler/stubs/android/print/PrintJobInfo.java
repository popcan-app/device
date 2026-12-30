package android.print;

import android.os.Parcel;
import android.os.Parcelable;

public final class PrintJobInfo implements Parcelable {
    public static final int STATE_CREATED = 1;
    public static final int STATE_STARTED = 3;
    public static final int STATE_COMPLETED = 5;
    public static final int STATE_FAILED = 6;
    public static final int STATE_CANCELED = 7;

    public PrintJobInfo(PrintJobInfo other) {
        throw new RuntimeException("Stub!");
    }

    public native PrintJobId getId();

    public native String getLabel();

    public native int getState();

    public native void setState(int state);

    public native int getAppId();

    public native PrintAttributes getAttributes();

    public native void setAttributes(PrintAttributes attributes);

    public native void setDocumentInfo(PrintDocumentInfo info);

    public native void setCancelling(boolean cancelling);

    @Override
    public native int describeContents();

    @Override
    public native void writeToParcel(Parcel dest, int flags);
}
