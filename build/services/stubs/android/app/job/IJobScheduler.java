package android.app.job;

import android.content.pm.ParceledListSlice;
import android.os.IBinder;
import android.os.RemoteException;

public interface IJobScheduler {
    ParceledListSlice<JobInfo> getAllPendingJobsInNamespace(String namespace) throws RemoteException;

    abstract class Stub {
        public static IJobScheduler asInterface(IBinder b) {
            throw new RuntimeException("stub");
        }
    }
}
