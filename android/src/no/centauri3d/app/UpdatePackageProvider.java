package no.centauri3d.app;

import android.content.ContentProvider;
import android.content.ContentValues;
import android.content.Context;
import android.database.Cursor;
import android.database.MatrixCursor;
import android.net.Uri;
import android.os.ParcelFileDescriptor;
import android.provider.OpenableColumns;

import java.io.File;
import java.io.FileNotFoundException;

public final class UpdatePackageProvider extends ContentProvider {
    static final String MIME = "application/vnd.android.package-archive";
    private static final String NAME = "Centauri3D-update.apk";

    static File file(Context context) { return new File(context.getCacheDir(),NAME); }
    static Uri uri(Context context) {
        return Uri.parse("content://"+context.getPackageName()+".updates/"+NAME);
    }

    @Override public boolean onCreate() { return true; }

    @Override public ParcelFileDescriptor openFile(Uri uri,String mode) throws FileNotFoundException {
        if (!uri(getContext()).equals(uri) || !"r".equals(mode)) throw new FileNotFoundException();
        return ParcelFileDescriptor.open(file(getContext()),ParcelFileDescriptor.MODE_READ_ONLY);
    }

    @Override public String getType(Uri uri) { return uri(getContext()).equals(uri)?MIME:null; }

    @Override public Cursor query(Uri uri,String[] projection,String selection,String[] args,String order) {
        if (!uri(getContext()).equals(uri)) return null;
        String[] columns=projection==null?new String[]{OpenableColumns.DISPLAY_NAME,OpenableColumns.SIZE}:projection;
        Object[] values=new Object[columns.length];
        for (int i=0;i<columns.length;i++) {
            if (OpenableColumns.DISPLAY_NAME.equals(columns[i])) values[i]=NAME;
            if (OpenableColumns.SIZE.equals(columns[i])) values[i]=file(getContext()).length();
        }
        MatrixCursor result=new MatrixCursor(columns);
        result.addRow(values);
        return result;
    }

    @Override public Uri insert(Uri uri,ContentValues values) { throw new UnsupportedOperationException(); }
    @Override public int update(Uri uri,ContentValues values,String where,String[] args) { throw new UnsupportedOperationException(); }
    @Override public int delete(Uri uri,String where,String[] args) { throw new UnsupportedOperationException(); }
}
