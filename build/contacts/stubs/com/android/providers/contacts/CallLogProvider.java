package com.android.providers.contacts;

import android.content.ContentProvider;
import android.database.Cursor;
import android.net.Uri;

public abstract class CallLogProvider extends ContentProvider {
    public Cursor queryStock(Uri uri, String[] projection, String selection, String[] selectionArgs, String sortOrder) {
        throw new RuntimeException("stub");
    }
}
