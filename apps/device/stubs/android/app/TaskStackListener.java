package android.app;

public abstract class TaskStackListener extends android.os.Binder {
    public void onActivityRestartAttempt(ActivityManager.RunningTaskInfo task, boolean homeTaskVisible, boolean clearedTask, boolean wasVisible) throws android.os.RemoteException {}
}
