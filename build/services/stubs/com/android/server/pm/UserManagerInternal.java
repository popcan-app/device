package com.android.server.pm;

import android.content.pm.UserInfo;

public abstract class UserManagerInternal {
    public abstract UserInfo getUserInfo(int userId);
}
