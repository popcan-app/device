package com.android.providers.contacts;

import android.content.ContentProvider;
import android.content.ContentValues;
import android.content.res.AssetFileDescriptor;
import android.database.Cursor;
import android.net.Uri;
import android.os.Bundle;
import android.os.CancellationSignal;
import java.io.FileNotFoundException;

public abstract class ContactsProvider2 extends ContentProvider {
    public boolean onCreateStock() {
        throw new RuntimeException("stub");
    }

    public Bundle callStock(String method, String arg, Bundle extras) {
        throw new RuntimeException("stub");
    }

    public AssetFileDescriptor openAssetFileLocalStock(Uri uri, String mode) throws FileNotFoundException {
        throw new RuntimeException("stub");
    }

    public Cursor queryStock(Uri uri, String[] projection, String selection, String[] selectionArgs, String sortOrder, CancellationSignal cancel) {
        throw new RuntimeException("stub");
    }

    public Uri insertInTransactionStock(Uri uri, ContentValues values) {
        throw new RuntimeException("stub");
    }

    public int updateInTransactionStock(Uri uri, ContentValues values, String selection, String[] selectionArgs) {
        throw new RuntimeException("stub");
    }

    public int deleteInTransactionStock(Uri uri, String selection, String[] selectionArgs) {
        throw new RuntimeException("stub");
    }

    public int updateRawContactsStock(ContentValues values, String selection, String[] selectionArgs, boolean callerIsSyncAdapter, boolean applyDefaultAccount) {
        throw new RuntimeException("stub");
    }

    public int deleteRawContactStock(long rawContactId, long contactId, boolean callerIsSyncAdapter) {
        throw new RuntimeException("stub");
    }
}
