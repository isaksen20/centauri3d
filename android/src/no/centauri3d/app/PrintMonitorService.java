package no.centauri3d.app;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.Service;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.content.pm.ServiceInfo;
import android.graphics.Bitmap;
import android.graphics.BitmapFactory;
import android.media.AudioAttributes;
import android.media.RingtoneManager;
import android.os.Build;
import android.os.Handler;
import android.os.IBinder;
import android.os.Looper;
import android.os.SystemClock;
import android.service.notification.StatusBarNotification;
import android.view.View;
import android.widget.RemoteViews;

import java.util.Date;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

import mobile.Local;
import mobile.Mobile;
import mobile.Remote;
import org.json.JSONArray;
import org.json.JSONObject;

public final class PrintMonitorService extends Service {
    static final String PRINTER = "monitoredPrinter";
    static final String ENABLED = "printNotifications";
    private static final String MONITOR = "print_monitor", ALERTS = "print_events", JOB_EVENTS = "print_job_events";
    private static final String STOP = "no.centauri3d.app.STOP_MONITOR";
    private static final int LIVE_ID=1284, ALERT_ID=1285, JOB_EVENT_ID=1287, FAILURE_ID=1288;
    private static final long STATUS_INTERVAL=6000, PHOTO_INTERVAL=30000;
    static boolean appVisible;
    private static String monitoredPrinterID;

    static boolean isMonitoring(String id) { return id.equals(monitoredPrinterID); }

    static boolean isPrinting(JSONObject status) {
        return "printing".equals(string(status,"state")) && string(status,"job_outcome").isEmpty();
    }

    private final Handler handler=new Handler(Looper.getMainLooper());
    private final ExecutorService statusWorker=Executors.newSingleThreadExecutor();
    private final ExecutorService photoWorker=Executors.newSingleThreadExecutor();
    private NotificationManager notifications;
    private SharedPreferences prefs;
    private Monitor target;
    private boolean foreground;
    private String language;
    private Context strings;

    private static final class Monitor {
        final String id, name, kind;
        final boolean remoteMode;
        final PrintMonitorState state=new PrintMonitorState();
        final CanvasRunout canvas=new CanvasRunout();
        final String address, pin, sealed;
        private Local local;
        private Remote remote;
        String summary="";
        String warning="";
        long nextPhoto;
        long photoAt;
        Bitmap image;
        boolean camera, photoPending;
        int statusFailures;
        int quietSamples;
        boolean capturingEvent;

        Monitor(Intent intent, SharedPreferences prefs) {
            id=intent.getStringExtra(PRINTER);
            name=intent.getStringExtra("printerName");
            kind=intent.getStringExtra("printerKind");
            remoteMode=intent.getBooleanExtra("remoteMode",false);
            address=prefs.getString("address","");
            pin=prefs.getString("pin","");
            sealed=prefs.getString("secret","");
        }

        boolean matches(Monitor other) {
            return id.equals(other.id) && remoteMode==other.remoteMode && address.equals(other.address) && sealed.equals(other.sealed);
        }

        private synchronized void connect(Diagnostics app) throws Exception {
            if (remoteMode && remote==null) remote=Mobile.connect(address,pin,Vault.open(sealed));
            if (!remoteMode && local==null) local=app.localConnection();
        }

        String call(Diagnostics app,String request) throws Exception {
            connect(app);
            return remoteMode?remote.call(request,id,"{}"):local.call(request,id,"{}");
        }

        byte[] failurePhoto(Diagnostics app,String event) throws Exception {
            connect(app);
            return remote.failureImage(id,event);
        }

        byte[] photo(Diagnostics app) throws Exception {
            connect(app);
            return remoteMode?remote.photo(id):local.photo(id);
        }
    }

    @Override public void onCreate() {
        super.onCreate();
        prefs=getSharedPreferences("centauri3d",MODE_PRIVATE);
        notifications=getSystemService(NotificationManager.class);
        refreshLanguage();
    }

    private void refreshLanguage() {
        String selected=AppLanguage.current(this);
        if (selected.equals(language)) return;
        language=selected;
        strings=AppLanguage.wrap(this,selected);
        if (Build.VERSION.SDK_INT>=26) {
            notifications.createNotificationChannel(new NotificationChannel(MONITOR,text(R.string.lopende_utskriftsstatus),NotificationManager.IMPORTANCE_LOW));
            notifications.createNotificationChannel(new NotificationChannel(ALERTS,text(R.string.pause_fullfort_og_skriverfeil),NotificationManager.IMPORTANCE_HIGH));
            NotificationChannel jobEvents=new NotificationChannel(JOB_EVENTS,text(R.string.utskriftsvarsler),NotificationManager.IMPORTANCE_HIGH);
            jobEvents.enableVibration(true);
            jobEvents.setSound(RingtoneManager.getDefaultUri(RingtoneManager.TYPE_NOTIFICATION),
                    new AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_NOTIFICATION).build());
            notifications.createNotificationChannel(jobEvents);
        }
    }

    private String text(int id) { return strings.getString(id); }
    @Override public int onStartCommand(Intent intent,int flags,int startId) {
        if (intent!=null && STOP.equals(intent.getAction())) {
            prefs.edit().putBoolean(ENABLED,false).apply();
            stopSelf();
            return START_NOT_STICKY;
        }
        if (intent==null || intent.getStringExtra(PRINTER)==null || !prefs.getBoolean(ENABLED,true)) {
            stopSelf();
            return START_NOT_STICKY;
        }
        JSONObject snapshot;
        try { snapshot=new JSONObject(intent.getStringExtra("printSnapshot")); }
        catch (Exception invalid) { snapshot=new JSONObject(); }
        if (!isPrinting(snapshot)) {
            if (target==null) stopSelf();
            return START_NOT_STICKY;
        }
        Monitor next=new Monitor(intent,prefs);
        if (foreground && target!=null && target.matches(next)) return START_NOT_STICKY;
        target=next;
        monitoredPrinterID=next.id;
        refreshLanguage();
        next.summary=text(R.string.skriver_ut);
        next.state.update("printing","",string(snapshot,"job_id"),string(snapshot,"filename"),
                snapshot.optDouble("progress"),"",false,false);
        handler.removeCallbacksAndMessages(null);
        Notification notification=liveNotification(next);
        if (!foreground) {
            if (Build.VERSION.SDK_INT>=34) startForeground(LIVE_ID,notification,ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE);
            else startForeground(LIVE_ID,notification);
            foreground=true;
        } else notifications.notify(LIVE_ID,notification);
        poll(next);
        return START_NOT_STICKY;
    }

    private void poll(Monitor monitor) {
        if (target!=monitor) return;
        String previousID=monitor.state.tracking?monitor.state.jobId:"";
        statusWorker.execute(() -> {
            try {
                JSONObject status=new JSONObject(monitor.call((Diagnostics)getApplication(),"status"));
                if ("cc1".equals(monitor.kind) && !previousID.isEmpty() && "idle".equals(status.optString("state"))
                        && string(status,"job_outcome").isEmpty()) {
                    try {
                        JSONArray history=new JSONArray(monitor.call((Diagnostics)getApplication(),"history"));
                        for (int i=0;i<history.length();i++) {
                            JSONObject job=history.optJSONObject(i);
                            if (job!=null && previousID.equals(string(job,"id"))) {
                                status.put("job_id",previousID);
                                status.put("job_outcome",string(job,"state"));
                                status.put("warning",string(job,"warning"));
                                break;
                            }
                        }
                    } catch (Exception ignored) {}
                }
                JSONObject caps=status.optJSONObject("caps");
                JSONObject canvas=null;
                String printerState=status.optString("state");
                if (caps!=null && caps.optBoolean("canvas") &&
                        (printerState.equals("printing") || printerState.equals("paused") || printerState.equals("busy"))) {
                    try { canvas=new JSONObject(monitor.call((Diagnostics)getApplication(),"canvas")); }
                    catch (Exception unavailable) { ((Diagnostics)getApplication()).error("Kunne ikke lese CANVAS for varsler",unavailable); }
                }
                JSONObject sample=canvas;
                handler.post(() -> updateStatus(monitor,status,sample));
            } catch (Exception error) {
                handler.post(() -> connectionFailure(monitor));
            }
        });
    }

    private void updateStatus(Monitor monitor,JSONObject value,JSONObject canvas) {
        if (target!=monitor) return;
        refreshLanguage();
        monitor.statusFailures=0;
        String state=string(value,"state"), outcome=string(value,"job_outcome");
        String file=string(value,"filename");
        String warning=string(value,"warning");
        JSONObject failure=value.optJSONObject("failure_detection");
        boolean failurePause="print_failure".equals(string(value,"pause_reason"));
        String reason=warning.toLowerCase(Locale.ROOT);
        boolean runout="filament_runout".equals(string(value,"pause_reason")) || reason.contains("filament runout")
                || reason.contains("out of filament") || reason.contains("filament ran out");
        long now=SystemClock.elapsedRealtime();
        List<CanvasRunout.Slot> empty=monitor.canvas.sample(canvas,now);
        CanvasRunout.Slot cause=state.equals("paused") && (runout || warning.isEmpty())?monitor.canvas.pauseCause(runout,now):null;
        if (cause!=null) runout=true;
        int signal=monitor.state.update(state,outcome,string(value,"job_id"),file,value.optDouble("progress"),warning,runout,
                "octoprint".equals(monitor.kind));
        warning=cause!=null?emptySlot(cause,canvas):
                runout && warning.isEmpty()?text(R.string.tomt_for_filament):BackendMessages.render(strings,warning);
        ArrayList<String> notices=new ArrayList<>();
        for (CanvasRunout.Slot slot:empty) {
            if (cause==null || cause.key()!=slot.key()) notices.add(emptySlot(slot,canvas));
        }
        if (!notices.isEmpty()) publishAlert(monitor,String.join(" · ",notices),"");
        if (failurePause) warning=text(R.string.failure_detected);
        boolean failureAlert=publishFailure(monitor,failure,failurePause);
        monitor.warning=warning;
        if (outcome.equals("complete") || signal==R.string.utskrift_fullfort) monitor.summary=text(R.string.utskrift_fullfort);
        else if (outcome.equals("cancelled")) monitor.summary=text(R.string.utskrift_avbrutt);
        else if (outcome.equals("error")) monitor.summary=text(R.string.utskriften_stoppet_med_feil);
        else switch (state) {
            case "printing": monitor.summary=text(R.string.skriver_ut); break;
            case "paused": monitor.summary=runout?text(R.string.pa_pause_tomt_for_filament):text(R.string.utskrift_pa_pause); break;
            case "error": monitor.summary=text(R.string.skriverfeil); break;
            case "offline": monitor.summary=text(R.string.skriveren_er_frakoblet); break;
            case "busy": monitor.summary=text(R.string.skriveren_arbeider); break;
            case "idle": monitor.summary=text(R.string.klar_venter_pa_utskrift); break;
            default: monitor.summary=text(R.string.venter_pa_skriverstatus);
        }
        JSONObject caps=value.optJSONObject("caps");
        if (caps!=null && !state.equals("offline")) {
            monitor.camera=caps.optBoolean("camera");
            if (!monitor.camera) monitor.image=null;
        }
        if (isPrinting(value)) {
            monitor.quietSamples=0;
            if (signal!=0) publishAlert(monitor,text(signal),warning);
            if (foreground) {
                notifications.notify(LIVE_ID,liveNotification(monitor));
                maybePhoto(monitor);
            }
        } else {
            removeOngoing();
            if (failurePause && failureAlert) return;
            if (signal!=0) {
                publishJobEvent(monitor,signal,warning);
                return;
            }
            // An idle snapshot can precede the CC1 history entry.
            if (!monitor.state.tracking || ++monitor.quietSamples>=5) {
                stopSelf();
                return;
            }
        }
        handler.postDelayed(() -> poll(monitor),STATUS_INTERVAL);
    }

    private String emptySlot(CanvasRunout.Slot slot,JSONObject canvas) {
        JSONArray units=canvas==null?null:canvas.optJSONArray("canvas_list");
        if (slot.unit>0 || (units!=null && units.length()>1))
            return strings.getString(R.string.canvas_unit_slot_empty,slot.unit+1,slot.tray+1);
        return strings.getString(R.string.canvas_slot_empty,slot.tray+1);
    }

    private void removeOngoing() {
        if (!foreground) return;
        stopForeground(STOP_FOREGROUND_REMOVE);
        foreground=false;
        monitoredPrinterID=null;
    }

    private void connectionFailure(Monitor monitor) {
        if (target!=monitor) return;
        refreshLanguage();
        monitor.statusFailures++;
        monitor.summary=text(R.string.mistet_kontakt_med_skriveren);
        monitor.warning=text(R.string.prover_a_koble_til_igjen);
        if (monitor.statusFailures>=3) {
            removeOngoing();
            if (monitor.state.tracking) publishAlert(monitor,text(R.string.mistet_kontakt_med_skriveren),monitor.warning);
            stopSelf();
            return;
        }
        if (foreground) notifications.notify(LIVE_ID,liveNotification(monitor));
        handler.postDelayed(() -> poll(monitor),STATUS_INTERVAL);
    }

    private void maybePhoto(Monitor monitor) {
        long now=SystemClock.elapsedRealtime();
        if (target!=monitor || !foreground || appVisible || !monitor.camera || monitor.photoPending || now<monitor.nextPhoto) return;
        monitor.nextPhoto=now+PHOTO_INTERVAL;
        monitor.photoPending=true;
        handler.postDelayed(() -> maybePhoto(monitor),PHOTO_INTERVAL);
        photoWorker.execute(() -> {
            Bitmap frame=readPhoto(monitor,480);
            handler.post(() -> {
                if (target!=monitor || !foreground) return;
                monitor.photoPending=false;
                if (frame!=null) showPhoto(monitor,frame);
            });
        });
    }

    private Bitmap readPhoto(Monitor monitor,int targetSize) {
        return readPhoto(monitor,targetSize,"");
    }

    private Bitmap readPhoto(Monitor monitor,int targetSize,String failureEvent) {
        try {
            Diagnostics app=(Diagnostics)getApplication();
            byte[] bytes=failureEvent.isEmpty()?monitor.photo(app):monitor.failurePhoto(app,failureEvent);
            BitmapFactory.Options options=new BitmapFactory.Options();
            options.inJustDecodeBounds=true;
            BitmapFactory.decodeByteArray(bytes,0,bytes.length,options);
            int width=Math.max(options.outWidth,options.outHeight);
            if (options.outWidth<1 || options.outHeight<1 || width>8192) return null;
            int scale=(width+targetSize-1)/targetSize;
            options.inSampleSize=scale>1?Integer.highestOneBit(scale-1)<<1:1;
            options.inJustDecodeBounds=false;
            return BitmapFactory.decodeByteArray(bytes,0,bytes.length,options);
        } catch (Exception | OutOfMemoryError ignored) {
            return null;
        }
    }

    private void showPhoto(Monitor monitor,Bitmap frame) {
        monitor.image=frame;
        monitor.photoAt=System.currentTimeMillis();
        notifications.notify(LIVE_ID,liveNotification(monitor));
    }

    private void publishJobEvent(Monitor monitor,int signal,String reason) {
        String name=monitor.state.filename.isEmpty()?monitor.name:monitor.state.filename;
        String title=text(signal);
        String detail=signal==R.string.utskrift_fullfort?name:
                (reason.isEmpty()?text(R.string.print_reason_unknown):reason)+"\n"+name;
        notifications.notify(monitor.id,JOB_EVENT_ID,alertBuilder(JOB_EVENTS,monitor,title,detail)
                .setStyle(new Notification.BigTextStyle().bigText(detail)).build());
        if (!monitor.camera) {
            stopSelf();
            return;
        }
        monitor.capturingEvent=true;
        handler.postDelayed(() -> {
            if (target==monitor && monitor.capturingEvent) stopSelf();
        },18000);
        captureJobEvent(monitor,title,detail,true);
    }

    private void captureJobEvent(Monitor monitor,String title,String detail,boolean retry) {
        if (target!=monitor || !monitor.capturingEvent) return;
        photoWorker.execute(() -> {
            Bitmap frame=readPhoto(monitor,720);
            handler.post(() -> {
                if (target!=monitor || !monitor.capturingEvent) return;
                if (frame==null) {
                    if (retry) handler.postDelayed(() -> captureJobEvent(monitor,title,detail,false),1500);
                    else stopSelf();
                    return;
                }
                monitor.capturingEvent=false;
                for (StatusBarNotification active : notifications.getActiveNotifications()) {
                    if (active.getId()!=JOB_EVENT_ID || !monitor.id.equals(active.getTag())) continue;
                    Notification.BigPictureStyle picture=new Notification.BigPictureStyle()
                            .bigPicture(frame).setSummaryText(detail);
                    if (Build.VERSION.SDK_INT>=31) picture.showBigPictureWhenCollapsed(true);
                    notifications.notify(monitor.id,JOB_EVENT_ID,
                            alertBuilder(JOB_EVENTS,monitor,title,detail).setOnlyAlertOnce(true).setStyle(picture).build());
                    break;
                }
                stopSelf();
            });
        });
    }

    private Notification liveNotification(Monitor monitor) {
        int progress=monitor.state.progress;
        String progressText=progress<0?"":progress+" % · ";
        String detail=monitor.warning.isEmpty()?monitor.summary:monitor.summary+" · "+monitor.warning;
        Notification.Builder builder=builder(MONITOR).setContentTitle(monitor.name)
                .setContentText(progressText+detail).setContentIntent(openPrinter(monitor))
                .setOngoing(true).setOnlyAlertOnce(true).setShowWhen(false);
        if (Build.VERSION.SDK_INT>=31) builder.setForegroundServiceBehavior(Notification.FOREGROUND_SERVICE_IMMEDIATE);
        if (progress>=0) builder.setProgress(100,progress,false);
        Intent stop=new Intent(this,PrintMonitorService.class).setAction(STOP);
        builder.addAction(new Notification.Action.Builder(null,text(R.string.stopp_overvaking),
                PendingIntent.getService(this,0,stop,PendingIntent.FLAG_IMMUTABLE)).build());
        if (monitor.image!=null) {
            RemoteViews expanded=new RemoteViews(getPackageName(),R.layout.print_notification);
            expanded.setTextViewText(R.id.print_status,progressText+detail);
            expanded.setProgressBar(R.id.print_progress,100,Math.max(0,progress),false);
            expanded.setViewVisibility(R.id.print_progress,progress<0?View.GONE:View.VISIBLE);
            expanded.setImageViewBitmap(R.id.print_image,monitor.image);
            expanded.setContentDescription(R.id.print_image,text(R.string.siste_kamerabilde));
            expanded.setTextViewText(R.id.print_photo_time,(text(R.string.kamerabilde)+" ")+android.text.format.DateFormat.getTimeFormat(strings).format(new Date(monitor.photoAt)));
            builder.setCustomBigContentView(expanded).setStyle(new Notification.DecoratedCustomViewStyle());
        } else builder.setStyle(new Notification.BigTextStyle().bigText(progressText+detail));
        return builder.build();
    }

    private boolean publishFailure(Monitor monitor,JSONObject event,boolean paused) {
        if (event==null || !monitor.remoteMode) return false;
        String id=string(event,"id");
        String key="failureSeen."+monitor.address+"."+monitor.id;
        if (id.isEmpty() || id.equals(prefs.getString(key,""))) return false;
        prefs.edit().putString(key,id).apply();
        String title=text(R.string.failure_detected);
        String pause=string(event,"pause");
        String file=string(event,"file");
        String action=paused?text(R.string.utskrift_pa_pause):
                pause.equals("requested")?text(R.string.failure_pause_requested):
                pause.equals("failed")?text(R.string.failure_pause_failed):"";
        String detail=action.isEmpty()?file:file+"\n"+action;
        notifications.notify(monitor.id,FAILURE_ID,alertBuilder(ALERTS,monitor,title,detail)
                .setStyle(new Notification.BigTextStyle().bigText(detail)).build());
        if (paused) {
            handler.postDelayed(() -> { if (target==monitor) stopSelf(); },18000);
        }
        photoWorker.execute(() -> {
            Bitmap image=readPhoto(monitor,720,id);
            handler.post(() -> {
                if (target!=monitor) return;
                if (image!=null) {
                    for (StatusBarNotification active : notifications.getActiveNotifications()) {
                        if (active.getId()!=FAILURE_ID || !monitor.id.equals(active.getTag())) continue;
                        notifications.notify(monitor.id,FAILURE_ID,alertBuilder(ALERTS,monitor,title,detail)
                                .setOnlyAlertOnce(true)
                                .setStyle(new Notification.BigPictureStyle().bigPicture(image).setSummaryText(detail)).build());
                        break;
                    }
                }
                if (paused) stopSelf();
            });
        });
        return true;
    }

    private void publishAlert(Monitor monitor,String title,String reason) {
        String file=monitor.state.filename;
        String detail=(file.isEmpty()?monitor.name:file);
        if (!reason.isEmpty()) detail+="\n"+reason;
        notifications.notify(monitor.id,ALERT_ID,alertBuilder(ALERTS,monitor,title,detail)
                .setStyle(new Notification.BigTextStyle().bigText(detail)).build());
    }

    private Notification.Builder alertBuilder(String channel,Monitor monitor,String title,String detail) {
        Notification.Builder builder=builder(channel).setContentTitle(title).setContentText(detail)
                .setContentIntent(openPrinter(monitor)).setCategory(Notification.CATEGORY_STATUS).setAutoCancel(true);
        if (Build.VERSION.SDK_INT<26) builder.setPriority(Notification.PRIORITY_HIGH).setDefaults(Notification.DEFAULT_ALL);
        return builder;
    }

    private Notification.Builder builder(String channel) {
        Notification.Builder builder=Build.VERSION.SDK_INT>=26?new Notification.Builder(this,channel):new Notification.Builder(this);
        return builder.setSmallIcon(R.drawable.ic_print_notification).setVisibility(Notification.VISIBILITY_PRIVATE);
    }

    private PendingIntent openPrinter(Monitor monitor) {
        Intent open=new Intent(this,MainActivity.class)
                .addFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP|Intent.FLAG_ACTIVITY_SINGLE_TOP)
                .putExtra(PRINTER,monitor.id).putExtra("remoteMode",monitor.remoteMode);
        return PendingIntent.getActivity(this,monitor.id.hashCode(),open,PendingIntent.FLAG_IMMUTABLE|PendingIntent.FLAG_UPDATE_CURRENT);
    }

    private static String string(JSONObject object,String key) {
        return object.isNull(key)?"":object.optString(key);
    }

    @Override public void onDestroy() {
        target=null;
        handler.removeCallbacksAndMessages(null);
        statusWorker.shutdownNow();
        photoWorker.shutdownNow();
        removeOngoing();
        super.onDestroy();
    }

    @Override public IBinder onBind(Intent intent) { return null; }
}
