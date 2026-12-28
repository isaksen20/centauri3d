package no.centauri3d.app;

import android.content.ContentProvider;
import android.content.ContentValues;
import android.content.Context;
import android.database.Cursor;
import android.database.MatrixCursor;
import android.net.Uri;
import android.os.ParcelFileDescriptor;
import android.provider.OpenableColumns;
import android.util.AtomicFile;
import java.io.File;
import java.io.FileNotFoundException;
import java.io.FileOutputStream;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.util.UUID;
import java.util.concurrent.TimeUnit;

public final class DebugReportProvider extends ContentProvider {
    private static final String NAME="Centauri3D-debug.txt";

    private static File directory(Context context) { return new File(context.getCacheDir(),"debug-reports"); }

    private File file(Uri uri) {
        if (!"content".equals(uri.getScheme()) || !(getContext().getPackageName()+".debug").equals(uri.getAuthority()) ||
                uri.getPathSegments().size()!=2 || !NAME.equals(uri.getLastPathSegment())) return null;
        String key=uri.getPathSegments().get(0);
        return key.matches("[a-f0-9-]{36}")?new File(directory(getContext()),key+".txt"):null;
    }

    static Uri write(Context context,String report) throws IOException {
        clean(context,System.currentTimeMillis()-TimeUnit.DAYS.toMillis(7));
        File directory=directory(context);
        if (!directory.isDirectory() && !directory.mkdir()) throw new IOException();
        String key=UUID.randomUUID().toString();
        AtomicFile snapshot=new AtomicFile(new File(directory,key+".txt"));
        FileOutputStream output=snapshot.startWrite();
        try {
            output.write(report.getBytes(StandardCharsets.UTF_8));
            snapshot.finishWrite(output);
        } catch (IOException error) {
            snapshot.failWrite(output);
            throw error;
        }
        return new Uri.Builder().scheme("content").authority(context.getPackageName()+".debug")
                .appendPath(key).appendPath(NAME).build();
    }

    private static void clean(Context context,long cutoff) {
        File[] reports=directory(context).listFiles();
        if (reports!=null) for (File report:reports) if (report.lastModified()<cutoff) report.delete();
    }

    static void clear(Context context) { clean(context,Long.MAX_VALUE); }

    @Override public boolean onCreate() { return true; }

    @Override public ParcelFileDescriptor openFile(Uri requested,String mode) throws FileNotFoundException {
        File report=file(requested);
        if (report==null || !"r".equals(mode)) throw new FileNotFoundException();
        return ParcelFileDescriptor.open(report,ParcelFileDescriptor.MODE_READ_ONLY);
    }

    @Override public String getType(Uri requested) { return file(requested)==null?null:"text/plain"; }

    @Override public Cursor query(Uri requested,String[] projection,String selection,String[] args,String order) {
        File report=file(requested);
        if (report==null || !report.isFile()) return null;
        String[] columns=projection==null?new String[]{OpenableColumns.DISPLAY_NAME,OpenableColumns.SIZE}:projection;
        Object[] values=new Object[columns.length];
        for (int i=0;i<columns.length;i++) {
            if (OpenableColumns.DISPLAY_NAME.equals(columns[i])) values[i]=NAME;
            if (OpenableColumns.SIZE.equals(columns[i])) values[i]=report.length();
        }
        MatrixCursor result=new MatrixCursor(columns);
        result.addRow(values);
        return result;
    }

    @Override public Uri insert(Uri uri,ContentValues values) { throw new UnsupportedOperationException(); }
    @Override public int update(Uri uri,ContentValues values,String s,String[] args) { throw new UnsupportedOperationException(); }
    @Override public int delete(Uri uri,String s,String[] args) { throw new UnsupportedOperationException(); }
}
