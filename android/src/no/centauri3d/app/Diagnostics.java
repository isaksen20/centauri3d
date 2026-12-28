package no.centauri3d.app;

import android.app.ActivityManager;
import android.app.Application;
import android.app.ApplicationExitInfo;
import android.content.SharedPreferences;
import android.os.Build;

import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.RandomAccessFile;
import java.nio.charset.StandardCharsets;
import java.text.SimpleDateFormat;
import java.util.Date;
import java.util.List;
import java.util.Locale;
import mobile.Local;
import mobile.Mobile;

public final class Diagnostics extends Application {
    private static final int MAX_LOG_BYTES = 96 * 1024;
    private File log;
    private SharedPreferences settings;
    private Local local;

    @Override public void onCreate() {
        super.onCreate();
        settings=getSharedPreferences("diagnostics",MODE_PRIVATE);
        log=new File(getFilesDir(),"diagnostics.txt");
        Thread.UncaughtExceptionHandler original=Thread.getDefaultUncaughtExceptionHandler();
        if (original!=null) Thread.setDefaultUncaughtExceptionHandler((thread,error) -> {
            try { append("Appkrasj",error); }
            finally { original.uncaughtException(thread,error); }
        });
        importExitReason();
    }

    boolean enabled() { return settings.getBoolean("enabled",false); }
    synchronized Local localConnection() throws Exception {
        if (local==null) local=Mobile.open(new File(getFilesDir(),"printers.json").getAbsolutePath());
        return local;
    }
    void setEnabled(boolean enabled) {
        settings.edit().putBoolean("enabled",enabled).apply();
        append(enabled?"Detaljert logging slått på":"Detaljert logging slått av",null);
    }
    void event(String event) { if (enabled()) append(event,null); }
    void error(String event,Throwable cause) { if (enabled()) append(event,cause); }

    private void importExitReason() {
        if (Build.VERSION.SDK_INT<30) return;
        try {
            ActivityManager manager=getSystemService(ActivityManager.class);
            if (manager==null) return;
            List<ApplicationExitInfo> exits=manager.getHistoricalProcessExitReasons(getPackageName(),0,5);
            long latest=settings.getLong("reportedExit",0);
            for (int i=exits.size()-1;i>=0;i--) {
                ApplicationExitInfo exit=exits.get(i);
                if (exit.getTimestamp()<=latest) continue;
                switch(exit.getReason()) {
                    case ApplicationExitInfo.REASON_ANR:append("Android avsluttet appen fordi den ikke svarte",null);break;
                    case ApplicationExitInfo.REASON_LOW_MEMORY:append("Android avsluttet appen på grunn av lite minne",null);break;
                    case ApplicationExitInfo.REASON_CRASH_NATIVE:append("Android registrerte et krasj i innebygd kode",null);break;
                    case ApplicationExitInfo.REASON_CRASH:append("Android registrerte et appkrasj",null);break;
                    default:break;
                }
                latest=Math.max(latest,exit.getTimestamp());
            }
            settings.edit().putLong("reportedExit",latest).apply();
        } catch (RuntimeException ignored) { }
    }

    private synchronized void append(String event,Throwable error) {
        if (log==null) return;
        StringBuilder text=new StringBuilder();
        String date=new SimpleDateFormat("yyyy-MM-dd HH:mm:ss",Locale.ROOT).format(new Date());
        text.append(date).append("  ").append(event);
        if (error!=null) {
            text.append(" [").append(error.getClass().getName()).append("]");
            StackTraceElement[] frames=error.getStackTrace();
            for (int i=0;i<Math.min(frames.length,24);i++) text.append("\n    ").append(frames[i]);
        }
        text.append('\n');
        byte[] bytes=text.toString().getBytes(StandardCharsets.UTF_8);
        try {
            if (log.length()+bytes.length>MAX_LOG_BYTES) retainTail(MAX_LOG_BYTES/2);
            try (FileOutputStream out=new FileOutputStream(log,true)) { out.write(bytes); }
        } catch (IOException ignored) { }
    }

    private void retainTail(int bytes) throws IOException {
        try (RandomAccessFile file=new RandomAccessFile(log,"rw")) {
            long size=file.length();
            byte[] tail=new byte[(int)Math.min(size,bytes)];
            file.seek(size-tail.length);
            file.readFully(tail);
            int start=0;
            while (start<tail.length && tail[start++]!='\n') {}
            file.seek(0);
            file.write(tail,start,tail.length-start);
            file.setLength(tail.length-start);
        }
    }

    synchronized String report() {
        String version="";
        try { version=getPackageManager().getPackageInfo(getPackageName(),0).versionName; }
        catch (android.content.pm.PackageManager.NameNotFoundException ignored) {}
        String header="Centauri3D "+version+"\nAndroid "+Build.VERSION.RELEASE+" (API "+Build.VERSION.SDK_INT+")\n";
        try (RandomAccessFile file=new RandomAccessFile(log,"r")) {
            int count=(int)Math.min(file.length(),MAX_LOG_BYTES);
            byte[] bytes=new byte[count];
            file.seek(file.length()-count);
            file.readFully(bytes);
            return header+"\n"+new String(bytes,StandardCharsets.UTF_8);
        } catch (IOException e) {
            return header+"\nIngen hendelser registrert.";
        }
    }

    synchronized void clear() {
        DebugReportProvider.clear(this);
        try (FileOutputStream out=new FileOutputStream(log)) {
            // Opening without append truncates the diagnostics file.
        } catch (IOException ignored) {}
    }
}
