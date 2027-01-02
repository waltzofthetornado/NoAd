package com.noad.app;

import android.content.ContentProvider;
import android.content.ContentValues;
import android.database.Cursor;
import android.database.MatrixCursor;
import android.net.Uri;
import android.os.ParcelFileDescriptor;
import android.provider.OpenableColumns;
import java.io.File;
import java.io.FileNotFoundException;

/** Private, read-only URI grant to the Android installer for one verified APK. */
public final class UpdateProvider extends ContentProvider {
    static final Uri URI = Uri.parse("content://com.noad.app.updates/NoAd.apk");
    static final String TYPE = "application/vnd.android.package-archive";
    public boolean onCreate() { return true; }
    private File file() { return new File(getContext().getCacheDir(), "updates/verified.apk"); }
    public String getType(Uri uri) { return URI.equals(uri) ? TYPE : null; }
    public ParcelFileDescriptor openFile(Uri uri, String mode) throws FileNotFoundException {
        if (!URI.equals(uri) || !"r".equals(mode)) throw new FileNotFoundException();
        return ParcelFileDescriptor.open(file(), ParcelFileDescriptor.MODE_READ_ONLY);
    }
    public Cursor query(Uri uri, String[] columns, String selection, String[] args, String sort) {
        if (!URI.equals(uri)) return null;
        if (columns == null) columns = new String[]{OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE};
        MatrixCursor c = new MatrixCursor(columns);
        MatrixCursor.RowBuilder row = c.newRow();
        for (String name : columns) {
            if (OpenableColumns.DISPLAY_NAME.equals(name)) row.add("NoAd.apk");
            else if (OpenableColumns.SIZE.equals(name)) row.add(file().length());
            else row.add(null);
        }
        return c;
    }
    public Uri insert(Uri u, ContentValues v) { throw new UnsupportedOperationException(); }
    public int update(Uri u, ContentValues v, String s, String[] a) { throw new UnsupportedOperationException(); }
    public int delete(Uri u, String s, String[] a) { throw new UnsupportedOperationException(); }
}
