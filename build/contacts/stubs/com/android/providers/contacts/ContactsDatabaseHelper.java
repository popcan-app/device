package com.android.providers.contacts;

import android.content.Context;
import android.database.sqlite.SQLiteDatabase;
import android.database.sqlite.SQLiteOpenHelper;

public abstract class ContactsDatabaseHelper extends SQLiteOpenHelper {
    ContactsDatabaseHelper(Context c) {
        super(c, null, null, 1);
    }

    public void onOpenStock(SQLiteDatabase db) {
        throw new RuntimeException("stub");
    }
}
