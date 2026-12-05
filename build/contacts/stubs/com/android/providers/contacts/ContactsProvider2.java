package com.android.providers.contacts;

import android.content.ContentProvider;
import android.content.res.AssetFileDescriptor;
import android.net.Uri;
import android.os.Bundle;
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
}
