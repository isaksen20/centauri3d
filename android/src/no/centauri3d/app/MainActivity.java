package no.centauri3d.app;

import android.app.Activity;
import android.app.AlertDialog;
import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.ActivityNotFoundException;
import android.content.Intent;
import android.content.Context;
import android.content.SharedPreferences;
import android.content.pm.PackageManager;
import android.content.pm.PackageInfo;
import android.content.pm.Signature;
import android.content.res.ColorStateList;
import android.content.res.Configuration;
import android.database.Cursor;
import android.graphics.Bitmap;
import android.graphics.BitmapFactory;
import android.graphics.Color;
import android.graphics.Insets;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.net.Uri;
import android.net.ConnectivityManager;
import android.net.LinkAddress;
import android.net.LinkProperties;
import android.net.Network;
import android.net.NetworkCapabilities;
import android.os.Bundle;
import android.os.Build;
import android.os.Handler;
import android.os.Looper;
import android.provider.OpenableColumns;
import android.provider.DocumentsContract;
import android.text.InputType;
import android.view.Gravity;
import android.view.DragEvent;
import android.graphics.Rect;
import android.content.ClipData;
import android.text.Editable;
import android.text.TextWatcher;
import android.view.View;
import android.view.WindowInsets;
import android.view.inputmethod.EditorInfo;
import android.view.inputmethod.InputMethodManager;
import android.widget.*;

import java.io.File;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.InputStream;
import java.io.OutputStream;
import java.util.ArrayList;
import java.util.Date;
import java.util.Iterator;
import java.util.Arrays;
import java.util.HashMap;
import java.util.HashSet;
import java.util.concurrent.atomic.AtomicBoolean;
import java.util.Locale;
import java.util.concurrent.Callable;
import java.util.function.IntSupplier;
import java.util.function.Consumer;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

import mobile.Camera;
import mobile.Local;
import mobile.Mobile;
import mobile.Pairing;
import mobile.Remote;
import org.json.JSONArray;
import org.json.JSONObject;
import org.json.JSONException;

public final class MainActivity extends Activity {
    private static final int BG = 0xff0c100d, PANEL = 0xff161d17, EDGE = 0xff29372b;
    private static final int TEXT = 0xfff1f6ed, MUTED = 0xffa5b5a5, GREEN = 0xff36f34f, RED = 0xffffa79c;
    private static final int PICK_FILE = 40, SCAN_PAIR = 41, SAVE_VIDEO = 42, PRINT_PERMISSION = 43, INSTALL_PERMISSION = 44;
    private static final int PICK_SLICE_MODEL = 45, PICK_SLICE_PROFILE = 46, SAVE_SLICE = 47;
    private static final int WALL_STREAM_LIMIT = 6;
    private SlicePick pendingSlice;
    private SliceDraft sliceDraft;
    private BuildPlateView sliceViewer;
    private JSONObject sliceStatus;
    private final ArrayList<Button> sliceTransfers=new ArrayList<>();
    private boolean checkingSlicePrinter, checkingSliceJob, slicePrinterIdle, revealSlicePreview;
    private final Handler timer = new Handler(Looper.getMainLooper());
    private final ExecutorService worker = Executors.newFixedThreadPool(3);
    private final ExecutorService cameraWorker = Executors.newSingleThreadExecutor();
    private final ExecutorService wallCameraWorker = Executors.newFixedThreadPool(WALL_STREAM_LIMIT);
    private Diagnostics diagnostics;
    private long lastMemoryReport;
    private String scannedServer = "";
    private final ArrayList<Runnable> overviewUpdates = new ArrayList<>();
    private String overviewLayout = "";
    private SharedPreferences prefs;
    private Local local;
    private Remote remote;
    private boolean useRemote;
    private boolean visible;
    private boolean busy;
    private boolean refreshing;
    private Camera camera;
    private boolean cameraPreview;
    private Bitmap lastCameraFrame;
    private final Runnable wallRefresh=this::pollCameraWall;
    private final ArrayList<WallCameraTile> wallCameras=new ArrayList<>();
    private LinearLayout wallGrid;
    private TextView wallHint;
    private int waitWallSources;
    private boolean wallRoomOnly, wallViewerRoom;
    private String wallViewerId="";

    private boolean editingTiles;
    private boolean draggingTile;
    private int movementStep=1;
    private int motionCameraZoom;
    private final HashMap<String,PrinterSummary> printerSummaries = new HashMap<>();
    private final HashSet<String> pendingSummaries = new HashSet<>();
    private final ArrayList<Runnable> controlRefresh = new ArrayList<>();
    private long page;
    private String screen = "welcome";
    private String printerId = "";
    private JSONObject printer = new JSONObject();
    private JSONObject status = new JSONObject();
    private JSONArray printers = new JSONArray();
    private LinearLayout root, body, bottomNav;
    private ScrollView scroll;
    private TextView notice, linkStatus, operationNotice;
    private ImageView image;
    private String connectionNote = "";
    private Uri pendingFile;
    private String pendingPrinter;
    private String pendingVideo, pendingVideoPrinter;
    private boolean pendingVideoRemote;
    private Switch monitorSwitch;
    private String notificationPrinter="";
    private FrameLayout fullscreenCamera;
    private CameraZoom fullscreenZoom;
    private int cameraWindowFlags, normalCameraPosition;
    private final ArrayList<View> cameraHiddenViews=new ArrayList<>();
    private boolean notificationMode;
    private Runnable closeFailureSettings=this::showSettings;
    private LinearLayout updateSummary;
    private final Runnable serverStagePoll=this::refreshServerStage;
    private final Runnable nodeStagePoll=this::refreshNodeStage;
    private JSONObject appUpdate, serverUpdate;
    private JSONObject nodeUpdate;
    private String nodeUpdateID="", nodeUpdateName="", nodeUpdateAddress="", nodeUpdateError="";
    private boolean maintenancePowerQueued;
    private String appUpdateError="", serverUpdateError="";
    private long nextUpdateCheck;
    private boolean checkingUpdates;
    private Remote checkedServer;
    private boolean reopenSettings;
    private final Runnable clock = new Runnable() {
        @Override public void run() {
            if (!visible) return;
            if (screen.equals("printers")) refreshPrinterSummaries();
            else if (screen.equals("overview") || screen.equals("control")) refresh(false);
            else if (screen.equals("slicer")) refreshSlicer();
            else if (screen.equals("canvas")) refreshCanvas(false);
            if (diagnostics.enabled() && screen.equals("overview")) {
                long now=android.os.SystemClock.elapsedRealtime();
                if (now-lastMemoryReport>=30000) {
                    Runtime java=Runtime.getRuntime();
                    long used=(java.totalMemory()-java.freeMemory())/(1024*1024);
                    long nativeHeap=android.os.Debug.getNativeHeapAllocatedSize()/(1024*1024);
                    diagnostics.event("Oversikt: Java-minne "+used+" MB, innebygd minne "+nativeHeap+" MB");
                    lastMemoryReport=now;
                }
            }
            timer.postDelayed(this,4200);
        }
    };

    @Override protected void attachBaseContext(Context base) {
        super.attachBaseContext(AppLanguage.wrap(base));
    }

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        if (state!=null) {
            pendingVideo=state.getString("video");
            pendingVideoPrinter=state.getString("videoPrinter");
            pendingVideoRemote=state.getBoolean("videoRemote");
        }
        if (Build.VERSION.SDK_INT>=30) getWindow().setDecorFitsSystemWindows(false);
        getWindow().setStatusBarColor(BG);
        getWindow().setNavigationBarColor(BG);
        prefs = getSharedPreferences("centauri3d", MODE_PRIVATE);
        diagnostics=(Diagnostics)getApplication();
        readNotificationTarget(getIntent());
        try {
            local = diagnostics.localConnection();
        } catch (Exception e) {
            connectionNote = message(e);
        }
        String mode = prefs.getString("mode", "");
        if (mode.equals("local") && local != null) {
            enter(false);
        } else if (mode.equals("remote")) {
            try {
                remote = Mobile.connect(prefs.getString("address", ""), prefs.getString("pin", ""),
                        Vault.open(prefs.getString("secret", "")));
                enter(true);
            } catch (Exception e) {
                connectionNote = getString(R.string.serveren_ma_pares_pa_nytt);
                welcome();
            }
        } else {
            welcome();
        }
        if (AppLanguage.firstRun(this)) pickLanguage(true);
        else if (state!=null && state.getBoolean("reopenSettings")) showSettings();
        else if (getIntent().getBooleanExtra("showUpdates",false)) updatesPage();
    }

    @Override protected void onStart() {
        super.onStart();
        PrintMonitorService.appVisible=true;
    }
    @Override protected void onStop() {
        PrintMonitorService.appVisible=false;
        super.onStop();
    }

    @Override protected void onResume() {
        super.onResume();
        visible = true;
        if (monitorSwitch!=null && screen.equals("overview"))
            monitorSwitch.setChecked(monitorEnabled());
        checkUpdates(screen.equals("updates"));
        if (screen.equals("node-updates")) refreshNodeStage();
        if (screen.equals("camera")) startCamera(false);
        else if (screen.equals("overview") || screen.equals("control")) updatePreview();
        else if (screen.equals("camera-wall")) timer.post(wallRefresh);
        else if (screen.equals("wall-viewer")) startWallViewer();
        if (sliceViewer!=null) sliceViewer.onResume();
        timer.post(clock);
    }

    @Override protected void onNewIntent(Intent intent) {
        super.onNewIntent(intent);
        if (intent.getBooleanExtra("showUpdates",false)) {
            updatesPage();
            return;
        }
        readNotificationTarget(intent);
        if (!notificationPrinter.isEmpty() && useRemote==notificationMode) {
            if (printerId.equals(notificationPrinter)) {
                notificationPrinter="";
                dashboard("overview");
            } else showPrinters();
        }
    }

    private void readNotificationTarget(Intent intent) {
        String id=intent.getStringExtra(PrintMonitorService.PRINTER);
        notificationPrinter=id==null?"":id;
        notificationMode=intent.getBooleanExtra("remoteMode",false);
    }
    @Override protected void onPause() {
        visible = false;
        timer.removeCallbacks(clock);
        timer.removeCallbacks(wallRefresh);
        timer.removeCallbacks(serverStagePoll);
        timer.removeCallbacks(nodeStagePoll);
        if (sliceViewer!=null) sliceViewer.onPause();
        stopWallCameras();
        stopCamera();
        super.onPause();
    }
    @Override protected void onDestroy() {
        stopCamera();
        stopWallCameras();
        if (sliceDraft!=null) sliceDraft.file.delete();
        cameraWorker.shutdownNow();
        wallCameraWorker.shutdownNow();
        worker.shutdownNow();
        super.onDestroy();
    }
    @Override public void onConfigurationChanged(Configuration configuration) {
        super.onConfigurationChanged(configuration);
        if (screen.equals("overview")) renderOverview();
    }
    @Override public void onBackPressed() {
        if (fullscreenCamera!=null) {
            leaveFullscreenCamera();
            return;
        }
        switch (screen) {
            case "welcome": super.onBackPressed(); break;
            case "overview": case "add": case "discover": case "printer-profile": showPrinters(); break;
            case "updates": closeUpdates(); break;
            case "camera-wall": showPrinters(); break;
            case "wall-viewer": showCameraWall(wallRoomOnly); break;
            case "settings": closeSettings(); break;
            case "failure-settings": closeFailureSettings.run(); break;
            case "printers": case "pair": case "local-pair": case "find-server": case "diagnostics": welcome(); break;
            default: dashboard("overview"); break;
        }
    }

    private int dp(float size) { return Math.round(size * getResources().getDisplayMetrics().density); }
    private LinearLayout column() { LinearLayout l = new LinearLayout(this); l.setOrientation(LinearLayout.VERTICAL); return l; }
    private LinearLayout row() { LinearLayout l = new LinearLayout(this); l.setGravity(Gravity.CENTER_VERTICAL); return l; }
    private GradientDrawable shape(int fill, int border, int radius) {
        GradientDrawable d = new GradientDrawable();
        d.setColor(fill);
        d.setCornerRadius(dp(radius));
        if (border != 0) d.setStroke(dp(1), border);
        return d;
    }
    private TextView text(String value, int sp, int color, boolean bold) {
        TextView v = new TextView(this);
        v.setText(value);
        v.setTextSize(sp);
        v.setTextColor(color);
        if (bold) v.setTypeface(Typeface.create("sans-serif-medium", Typeface.NORMAL));
        return v;
    }
    private void space(LinearLayout parent, int height) { parent.addView(new View(this), 1, dp(height)); }
    private void label(LinearLayout parent, String value) {
        TextView label = text(value, 12, MUTED, true);
        label.setLetterSpacing(.11f);
        parent.addView(label);
        space(parent, 8);
    }
    private void paragraph(LinearLayout parent, String value) { parent.addView(text(value, 14, MUTED, false)); }
    private LinearLayout card(LinearLayout parent) {
        LinearLayout card = column();
        card.setPadding(dp(15), dp(14), dp(15), dp(14));
        card.setBackground(shape(PANEL, EDGE, 17));
        LinearLayout.LayoutParams params = new LinearLayout.LayoutParams(-1, -2);
        params.bottomMargin = dp(10);
        parent.addView(card, params);
        return card;
    }
    private Button button(String caption, boolean accent, Runnable work) {
        Button b = new Button(this);
        b.setText(caption);
        b.setTag(caption);
        b.setAllCaps(false);
        b.setTextSize(14);
        b.setMinHeight(dp(46));
        b.setMinimumHeight(dp(46));
        b.setMinimumWidth(0);
        b.setMinWidth(0);
        b.setPadding(dp(10), dp(7), dp(10), dp(7));
        b.setTextColor(accent ? BG : TEXT);
        b.setBackground(new android.graphics.drawable.RippleDrawable(
                ColorStateList.valueOf(accent ? 0x33000000 : 0x2c36f34f),
                shape(accent ? GREEN : PANEL, accent ? 0 : EDGE, 12), null));
        b.setOnClickListener(v -> work.run());
        return b;
    }
    private Button full(LinearLayout target, String caption, boolean accent, Runnable work) {
        LinearLayout.LayoutParams params = new LinearLayout.LayoutParams(-1,-2);
        params.bottomMargin = dp(8);
        Button item=button(caption,accent,work);
        target.addView(item,params);
        return item;
    }
    private void tile(LinearLayout line, String caption, boolean accent, Runnable work) {
        LinearLayout.LayoutParams params = new LinearLayout.LayoutParams(0,-2,1);
        if (line.getChildCount() > 0) params.leftMargin = dp(6);
        line.addView(button(caption,accent,work),params);
    }

    private void scaffold(String name, String eyebrow, String title, Runnable back) {
        timer.removeCallbacks(wallRefresh);
        stopWallCameras();
        wallCameras.clear();
        waitWallSources=0;
        wallGrid=null;
        wallHint=null;
        leaveFullscreenCamera();
        stopCamera();
        sliceViewer=null;
        sliceStatus=null;
        slicePrinterIdle=false;
        sliceTransfers.clear();
        if (!screen.equals(name)) editingTiles=false;
        image=null;
        notice=null;
        if (!name.equals("camera") && !name.equals("overview")) lastCameraFrame=null;
        page++;
        screen = name;
        updateSummary=null;
        diagnostics.event("Visning: "+name);
        overviewUpdates.clear();
        overviewLayout="";
        root = column();
        bottomNav=null;
        root.setBackgroundColor(BG);
        root.setOnApplyWindowInsetsListener((v, insets) -> {
            if (Build.VERSION.SDK_INT>=30) {
                int types=WindowInsets.Type.systemBars()|WindowInsets.Type.displayCutout()|WindowInsets.Type.ime();
                Insets padding=insets.getInsets(types);
                v.setPadding(padding.left,padding.top,padding.right,padding.bottom);
                if (bottomNav!=null && fullscreenCamera==null) bottomNav.setVisibility(insets.isVisible(WindowInsets.Type.ime())?View.GONE:View.VISIBLE);
            } else {
                v.setPadding(insets.getSystemWindowInsetLeft(),insets.getSystemWindowInsetTop(),
                        insets.getSystemWindowInsetRight(),insets.getStableInsetBottom());
            }
            return insets;
        });
        setContentView(root);
        root.requestApplyInsets();

        LinearLayout bar = row();
        bar.setPadding(dp(16), dp(11), dp(16), dp(8));
        if (back != null) {
            ImageButton nav = new ImageButton(this);
            nav.setImageResource(R.drawable.ic_back);
            nav.setScaleType(ImageView.ScaleType.CENTER);
            nav.setPadding(0,0,0,0);
            nav.setBackground(new android.graphics.drawable.RippleDrawable(
                    ColorStateList.valueOf(0x2c36f34f), shape(PANEL, EDGE, 12), null));
            nav.setContentDescription(getString(R.string.tilbake));
            nav.setOnClickListener(v -> back.run());
            bar.addView(nav, dp(48), dp(46));
            View gap = new View(this);
            bar.addView(gap, dp(11), 1);
        } else {
            ImageView mark = new ImageView(this);
            mark.setImageResource(R.drawable.centauri3d_logo);
            mark.setScaleType(ImageView.ScaleType.FIT_CENTER);
            bar.addView(mark, dp(43), dp(43));
            bar.addView(new View(this), dp(8), 1);
        }
        LinearLayout headings = column();
        TextView kicker = text(eyebrow, 10, GREEN, true);
        kicker.setLetterSpacing(.17f);
        headings.addView(kicker);
        TextView headline = text(title, 23, TEXT, true);
        headline.setMaxLines(2);
        headings.addView(headline);
        bar.addView(headings, new LinearLayout.LayoutParams(0,-2,1));
        root.addView(bar);

        scroll = new ScrollView(this);
        scroll.setFillViewport(true);
        body = column();
        body.setPadding(dp(16), dp(10), dp(16), dp(10));
        scroll.addView(body);
        root.addView(scroll, new LinearLayout.LayoutParams(-1,0,1));
        operationNotice = text("", 13, GREEN, true);
        operationNotice.setPadding(dp(16), dp(3), dp(16), dp(5));
        operationNotice.setVisibility(View.GONE);
        root.addView(operationNotice);
        if (busy) showOperation(getString(R.string.arbeider));
    }
    private void showOperation(String message) {
        if (operationNotice == null) return;
        operationNotice.setText(message);
        operationNotice.setVisibility(message.isEmpty() ? View.GONE : View.VISIBLE);
    }

    private void welcome() {
        scaffold("welcome",getString(R.string.heading_3d_utskrift),"Centauri3D",null);
        space(body, 8);
        LinearLayout card = card(body);
        card.addView(text(getString(R.string.velg_tilkobling), 21, TEXT, true));
        space(card,7);
        paragraph(card,getString(R.string.styr_skriveren_pa_hjemmenettet_eller_koble_til));
        space(card,14);
        full(card,getString(R.string.lokalt_nettverk),true,() -> {
            if (local == null) { showError(connectionNote); return; }
            prefs.edit().putString("mode","local").apply();
            enter(false);
        });
        full(card,prefs.contains("secret") ? getString(R.string.bruk_paret_server) : getString(R.string.par_med_server),false,() -> {
            if (prefs.contains("secret")) {
                try {
                    remote = Mobile.connect(prefs.getString("address",""),prefs.getString("pin",""),
                            Vault.open(prefs.getString("secret","")));
                    prefs.edit().putString("mode","remote").apply();
                    enter(true);
                    return;
                } catch (Exception ignored) { connectionNote = getString(R.string.par_serveren_pa_nytt); }
            }
            localPair("");
        });
        full(body,getString(R.string.diagnostikk),false,() -> diagnosticsPage(this::welcome));
        full(body,getString(R.string.innstillinger),false,this::showSettings);
        addUpdateSummary();
        if (!connectionNote.isEmpty()) paragraph(body,connectionNote);
    }

    private EditText input(LinearLayout parent, String title, String placeholder, String value, boolean secret) {
        parent.addView(text(title, 13, MUTED, true));
        space(parent,4);
        EditText field = new EditText(this);
        field.setSingleLine();
        field.setTextColor(TEXT);
        field.setHintTextColor(MUTED);
        field.setTextSize(16);
        int type = InputType.TYPE_CLASS_TEXT | (secret ? InputType.TYPE_TEXT_VARIATION_PASSWORD :
                InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS);
        field.setInputType(type);
        field.setBackground(shape(BG, EDGE, 10));
        field.setPadding(dp(11),dp(9),dp(11),dp(9));
        field.setMinHeight(dp(45));
        field.setHint(placeholder);
        field.setText(value);
        parent.addView(field,new LinearLayout.LayoutParams(-1,-2));
        space(parent,10);
        return field;
    }
    private void manualPair(String selectedAddress) {
        scaffold("pair",getString(R.string.heading_fjerntilgang),getString(R.string.manuell_paring),() -> localPair(selectedAddress));
        LinearLayout c = card(body);
        EditText address = input(c,getString(R.string.adresse),"skriver.mittdomene.no:8553",selectedAddress.isEmpty()?prefs.getString("address",""):selectedAddress,false);
        EditText user = input(c,getString(R.string.brukernavn),"admin","",false);
        EditText password = input(c,getString(R.string.passord),"","",true);
        EditText pin = input(c,getString(R.string.serverens_fingeravtrykk),getString(R.string.text_64_tegn_fra_serveren),prefs.getString("pin",""),false);
        full(c,getString(R.string.par_server),true,() -> {
            String endpoint = value(address), fingerprint = value(pin), name = value(user), pw = password.getText().toString();
            operation(getString(R.string.parer_med_server),() -> {
                Remote next = Mobile.connect(endpoint,fingerprint,"");
                String key = next.pair(name,pw);
                String sealed;
                try { sealed = Vault.seal(key); }
                catch (Exception e) { try { next.logout(); } catch (Exception ignored) {} throw e; }
                prefs.edit().putString("address",endpoint).putString("pin",fingerprint)
                        .putString("secret",sealed).putString("mode","remote").apply();
                return next;
            }, next -> { remote = next; enter(true); });
        });
        paragraph(body,getString(R.string.bruk_fingeravtrykket_som_vises_pa_din_debian));
    }
    private void localPair(String address) {
        scaffold("local-pair","SERVER",getString(R.string.par_med_server),this::welcome);
        LinearLayout c=card(body);
        if (!address.isEmpty()) {
            c.addView(text(address,17,TEXT,true));
            space(c,6);
        }
        full(c,getString(R.string.finn_server_pa_lokalnettet),false,this::findServers);
        full(c,getString(R.string.skann_qr_kode),true,() -> {
            scannedServer=address;
            startActivityForResult(new Intent(this,QrScanActivity.class),SCAN_PAIR);
        });
        paragraph(c,getString(R.string.lag_en_engangskode_pa_serveren_med_centauri3d));
        space(c,10);
        EditText code=input(c,getString(R.string.engangskode),getString(R.string.lim_inn_koden_fra_serveren),"",true);
        full(c,getString(R.string.bruk_engangskode),false,() -> useInvitation(value(code),address));
        full(body,getString(R.string.par_manuelt),false,() -> manualPair(address));
    }

    private void findServers() {
        scaffold("find-server",getString(R.string.heading_lokalt_nettverk),getString(R.string.finn_server),() -> localPair(""));
        paragraph(body,getString(R.string.leter_etter_centauri3d_servere));
        long token=page;
        async(() -> new JSONArray(Mobile.discoverServers(lanAddresses())), list -> {
            if (page!=token) return;
            body.removeAllViews();
            if (list.length()==0) paragraph(body,getString(R.string.fant_ingen_server_pa_samme_lokalnett));
            for (int i=0;i<list.length();i++) {
                JSONObject offer=list.optJSONObject(i);
                if (offer==null) continue;
                String address=offer.optString("address");
                String name=offer.optString("name");
                LinearLayout c=card(body);
                full(c,name.isEmpty()?getString(R.string.centauri3d_server):name,true,() -> localPair(address));
                paragraph(c,address);
            }
            space(body,8);
            full(body,getString(R.string.skann_eller_lim_inn_kode),false,() -> localPair(""));
            full(body,getString(R.string.par_manuelt),false,() -> manualPair(""));
        }, error -> {
            if (page!=token) return;
            body.removeAllViews();
            paragraph(body,message(error));
            full(body,getString(R.string.skann_eller_lim_inn_kode),true,() -> localPair(""));
            full(body,getString(R.string.par_manuelt),false,() -> manualPair(""));
        });
    }

    private void useInvitation(String code,String address) {
        operation(getString(R.string.parer_lokalt),() -> {
            Pairing result=Mobile.pairLocal(code,address);
            String endpoint=result.getAddress(), pin=result.getFingerprint();
            Remote connection=Mobile.connect(endpoint,pin,result.getToken());
            String sealed;
            try {
                sealed=Vault.seal(result.getToken());
                if (!prefs.edit().putString("address",endpoint).putString("pin",pin).putString("secret",sealed)
                        .putString("mode","remote").commit()) throw new IllegalStateException(getString(R.string.kunne_ikke_lagre_paringen));
            } catch (Exception e) {
                try { connection.logout(); } catch (Exception ignored) {}
                throw e;
            }
            return connection;
        },connection -> { remote=connection;enter(true); });
    }

    private void diagnosticsPage(Runnable back) {
        scaffold("diagnostics","APP",getString(R.string.diagnostikk),back);
        LinearLayout c=card(body);
        Switch detailed=new Switch(this);
        detailed.setText(getString(R.string.detaljert_logging));
        detailed.setTextColor(TEXT);
        detailed.setChecked(diagnostics.enabled());
        detailed.setThumbTintList(toggleColors());
        detailed.setMinHeight(dp(46));
        c.addView(detailed);
        Switch preview=new Switch(this);
        preview.setText(getString(R.string.kameraforhandsvisning));
        preview.setTextColor(TEXT);
        preview.setChecked(prefs.getBoolean("cameraPreview",true));
        preview.setThumbTintList(toggleColors());
        preview.setMinHeight(dp(46));
        c.addView(preview);
        preview.setOnCheckedChangeListener((button,checked) -> prefs.edit().putBoolean("cameraPreview",checked).apply());
        paragraph(c,getString(R.string.loggen_lagres_pa_telefonen_bruk_del_rapport));
        space(c,8);
        TextView report=text(diagnostics.report(),13,MUTED,false);
        report.setTextIsSelectable(true);
        detailed.setOnCheckedChangeListener((button,checked) -> {
            diagnostics.setEnabled(checked);
            report.setText(diagnostics.report());
        });
        full(c,getString(R.string.del_rapport),true,() -> {
            Intent intent=new Intent(Intent.ACTION_SEND).setType("text/plain")
                    .putExtra(Intent.EXTRA_SUBJECT,getString(R.string.centauri3d_diagnostikk))
                    .putExtra(Intent.EXTRA_TEXT,diagnostics.report());
            startActivity(Intent.createChooser(intent,getString(R.string.del_rapport)));
        });
        full(c,"Oppdater rapport",false,() -> report.setText(diagnostics.report()));
        full(c,getString(R.string.tom_rapport),false,() -> confirm(getString(R.string.tom_rapport),getString(R.string.diagnostikkloggen_pa_denne_telefonen_fjernes),() -> {
            diagnostics.clear();
            report.setText(diagnostics.report());
        }));
        body.addView(report);
    }

    private String value(EditText field) { return field.getText().toString().trim(); }

    private void enter(boolean remoteMode) {
        if (visible && useRemote!=remoteMode) stopService(new Intent(this,PrintMonitorService.class));
        useRemote = remoteMode;
        printerId = "";
        lastCameraFrame = null;
        status = new JSONObject();
        printers = new JSONArray();
        showPrinters();
        checkUpdates(false);
    }
    private void showPrinters() {
        scaffold("printers",modeName(),getString(R.string.skrivere),this::welcome);
        renderPrinters();
        long token = page;
        boolean mode = useRemote;
        async(() -> new JSONArray(call(mode,"printers","",null)), list -> {
            if (page != token) return;
            printers = list;
            renderPrinters();
            if (!notificationPrinter.isEmpty() && notificationMode==mode) {
                String target=notificationPrinter;
                notificationPrinter="";
                for (int i=0;i<list.length();i++) {
                    JSONObject item=list.optJSONObject(i);
                    if (item!=null && target.equals(item.optString("id"))) {
                        select(item);
                        break;
                    }
                }
            }
        }, e -> { if (page == token) showError(message(e)); });
    }
    private void renderPrinters() {
        body.removeAllViews();
        printerSummaries.clear();
        label(body, getString(R.string.heading_dine_skrivere));
        if (printers.length() == 0) {
            LinearLayout c = card(body);
            c.addView(text(getString(R.string.ingen_skrivere_lagt_til),17,TEXT,true));
            space(c,5);
            paragraph(c,useRemote ? getString(R.string.soket_kjores_pa_nettverket_der_serveren_star) : getString(R.string.sok_pa_wi_fi_eller_skriv_inn));
        }
        for (int i=0;i<printers.length();i++) {
            JSONObject item = printers.optJSONObject(i);
            if (item == null) continue;
            LinearLayout c = card(body);
            LinearLayout actions=row();
            tile(actions,item.optString("name"),false,() -> select(item));
            Button menu=button("⋯",false,() -> printerMenu(item));
            menu.setContentDescription(getString(R.string.printer_actions,item.optString("name")));
            LinearLayout.LayoutParams menuSize=new LinearLayout.LayoutParams(dp(48),-2);
            menuSize.leftMargin=dp(8);
            actions.addView(menu,menuSize);
            c.addView(actions);
            space(c,5);
            paragraph(c,model(item.optString("kind")) + "  ·  " + item.optString("address"));
            space(c,6);
            printerSummaries.put(item.optString("id"),new PrinterSummary(c));
        }
        if (useRemote && remote!=null) {
            LinearLayout cameraLinks=card(body);
            full(cameraLinks,getString(R.string.camera_wall),true,() -> showCameraWall(false));
            full(cameraLinks,getString(R.string.camera_paired_server),false,() -> showCameraWall(true));
        }
        LinearLayout tools = row();
        tile(tools,getString(R.string.sok_pa_nettverket),true,this::discover);
        tile(tools,getString(R.string.oppgi_ip),false,() -> add(new JSONObject()));
        body.addView(tools);
        full(body,getString(R.string.usb_printer_add),false,this::addUSBManually);
        space(body,12);
        refreshPrinterSummaries();
        full(body,getString(R.string.diagnostikk),false,() -> diagnosticsPage(this::showPrinters));
        full(body,getString(R.string.innstillinger),false,this::showSettings);
        addUpdateSummary();
        if (useRemote) {
            full(body,getString(R.string.par_pa_nytt),false,() -> localPair(""));
            full(body,getString(R.string.fjern_serverparing),false,() -> confirm(getString(R.string.fjern_serverparing),
                    getString(R.string.denne_telefonen_mister_tilgangen_til_serveren),() -> operation(getString(R.string.fjerner_paring),() -> {
                        remote.logout();
                        return true;
                    }, done -> forget())));
            full(body,getString(R.string.glem_server_pa_telefonen),false,() -> confirm(getString(R.string.glem_server_pa_telefonen),
                    getString(R.string.paringen_pa_serveren_utloper_etter_90_dager),this::forget));
        }
    }
    private final class PrinterSummary {
        final TextView description;
        final TextView remaining;
        final ProgressBar progress;
        PrinterSummary(LinearLayout card) {
            description=text(getString(R.string.henter_status),14,MUTED,true);
            remaining=text("",13,MUTED,false);
            progress=progressBar();
            card.addView(description);
            card.addView(progress,new LinearLayout.LayoutParams(-1,dp(12)));
            card.addView(remaining);
            progress.setVisibility(View.GONE);
            remaining.setVisibility(View.GONE);
        }
        void display(JSONObject current) {
            String state=current.optString("state");
            double pct=current.optDouble("progress");
            boolean running=state.equals("printing")||state.equals("paused");
            description.setText(stateLabel(state)+(running&&Double.isFinite(pct)?"  ·  "+Math.round(pct)+" %":""));
            description.setTextColor(running||state.equals("idle") ? GREEN : MUTED);
            progress.setVisibility(running&&Double.isFinite(pct)?View.VISIBLE:View.GONE);
            if (Double.isFinite(pct)) progress.setProgress((int)Math.round(Math.max(0,Math.min(100,pct))));
            double eta=current.optDouble("remaining");
            remaining.setVisibility(running?View.VISIBLE:View.GONE);
            remaining.setText(Double.isFinite(eta) ? getString(current.optBoolean("remaining_estimated")?R.string.remaining_estimate:R.string.remaining_time,duration(eta)) : getString(R.string.gjenstaende_tid_ukjent));
        }
        void offline() {
            description.setText(getString(R.string.frakoblet));
            description.setTextColor(MUTED);
            progress.setVisibility(View.GONE);
            remaining.setVisibility(View.GONE);
        }
    }

    private ProgressBar progressBar() {
        ProgressBar bar=new ProgressBar(this,null,android.R.attr.progressBarStyleHorizontal);
        bar.setProgressTintList(ColorStateList.valueOf(GREEN));
        bar.setProgressBackgroundTintList(ColorStateList.valueOf(EDGE));
        return bar;
    }

    private void refreshPrinterSummaries() {
        if (!screen.equals("printers")) return;
        boolean mode=useRemote;
        long token=page;
        for (String id:printerSummaries.keySet()) {
            String request=token+":"+id;
            if (!pendingSummaries.add(request)) continue;
            async(() -> new JSONObject(call(mode,"status",id,null)), result -> {
                pendingSummaries.remove(request);
                PrinterSummary shown=printerSummaries.get(id);
                if (page==token && shown!=null) {
                    shown.display(result);
                    if (id.equals(printerId)) startPrintMonitor(result);
                }
            }, e -> {
                pendingSummaries.remove(request);
                PrinterSummary shown=printerSummaries.get(id);
                if (page==token && shown!=null) shown.offline();
            });
        }
    }

    private void forget() {
        stopService(new Intent(this,PrintMonitorService.class));
        prefs.edit().remove("secret").remove("mode").remove("address").remove("pin").apply();
        remote = null;
        serverUpdate=null;
        welcome();
    }

    private void addUpdateSummary() {
        updateSummary=column();
        body.addView(updateSummary);
        renderUpdateSummary();
    }

    private void renderUpdateSummary() {
        if (updateSummary==null) return;
        updateSummary.removeAllViews();
        String appLatest=availableVersion(appUpdate), serverLatest=useRemote?availableVersion(serverUpdate):"";
        if (!appLatest.isEmpty()) paragraph(updateSummary,(getString(R.string.appversjon)+" ")+appLatest+(" "+getString(R.string.er_tilgjengelig)));
        if (!serverLatest.isEmpty()) paragraph(updateSummary,(getString(R.string.serveroppdatering)+" ")+serverLatest+(" "+getString(R.string.er_tilgjengelig)));
        full(updateSummary,getString(R.string.oppdateringer),!appLatest.isEmpty()||!serverLatest.isEmpty(),this::updatesPage);
    }

    private static String availableVersion(JSONObject status) {
        JSONObject latest=status==null?null:status.optJSONObject("latest");
        return latest!=null && status.optBoolean("available")?latest.optString("version"):"";
    }

    private void updatesPage() {
        maintenancePowerQueued=false;
        scaffold("updates","CENTAURI3D",getString(R.string.oppdateringer),this::closeUpdates);
        showUpdateDetails();
        checkUpdates(true);
    }

    private void closeUpdates() {
        if (prefs.contains("mode")) showPrinters();
        else welcome();
    }

    private void closeSettings() {
        if (prefs.contains("mode")) showPrinters();
        else welcome();
    }

    private int tileColumnCount() {
        return prefs.getInt("tileColumns",2)==1 ? 1 : 2;
    }

    private void showSettings() {
        scaffold("settings","Centauri3D",getString(R.string.innstillinger),this::closeSettings);
        LinearLayout card=card(body);
        String selected=AppLanguage.choice(this);
        String language=AppLanguage.SYSTEM.equals(selected)?getString(R.string.systemsprak):AppLanguage.choices.get(selected);
        label(card,getString(R.string.sprak));
        paragraph(card,language==null?getString(R.string.systemsprak):language);
        full(card,getString(R.string.velg_sprak),true,() -> pickLanguage(false));
        LinearLayout layout=card(body);
        label(layout,getString(R.string.tile_layout));
        full(layout,getString(tileColumnCount()==2?R.string.tile_two_columns:R.string.tile_one_column),false,() ->
                new AlertDialog.Builder(this).setTitle(R.string.tile_layout)
                        .setSingleChoiceItems(new String[]{getString(R.string.tile_one_column),getString(R.string.tile_two_columns)},
                                tileColumnCount()-1,(dialog,which) -> {
                                    prefs.edit().putInt("tileColumns",which+1).apply();
                                    dialog.dismiss();
                                    showSettings();
                                })
                        .setNegativeButton(android.R.string.cancel,null).show());
        if (useRemote && remote!=null && printers.length()>0) {
            LinearLayout detection=card(body);
            label(detection,getString(R.string.failure_settings_title));
            for (int i=0;i<printers.length();i++) {
                JSONObject item=printers.optJSONObject(i);
                if (item!=null) full(detection,item.optString("name"),false,() -> showFailureSettings(item,this::showSettings));
            }
        }
        LinearLayout debug=card(body);
        label(debug,getString(R.string.diagnostikk));
        Switch enabled=new Switch(this);
        enabled.setText(R.string.debug_enable);
        enabled.setTextColor(TEXT);
        enabled.setThumbTintList(toggleColors());
        enabled.setMinHeight(dp(48));
        enabled.setChecked(diagnostics.enabled());
        enabled.setOnCheckedChangeListener((button,checked) -> diagnostics.setEnabled(checked));
        debug.addView(enabled);
        full(debug,getString(R.string.debug_send),false,this::sendDebugReport);
    }

    private void showFailureSettings(JSONObject item,Runnable back) {
        Remote connection=remote;
        if (!useRemote || connection==null) return;
        String id=item.optString("id");
        closeFailureSettings=back;
        scaffold("failure-settings",item.optString("name"),getString(R.string.failure_settings_title),back);
        long view=page;
        operation(getString(R.string.failure_settings_title),() -> new JSONObject(connection.failureSettings(id)),result -> {
            if (view==page && connection==remote) renderFailureSettings(connection,id,result);
        });
    }

    private void renderFailureSettings(Remote connection,String id,JSONObject response) throws Exception {
        JSONObject settings=response.getJSONObject("settings");
        boolean ready=response.getBoolean("ready");
        body.removeAllViews();
        LinearLayout form=card(body);
        if (!ready) {
            paragraph(form,getString(R.string.failure_setup_required));
            TextView command=text("sudo /usr/lib/centauri3d/install-failure-detection",14,TEXT,false);
            command.setTextIsSelectable(true);
            form.addView(command);
            full(form,getString(R.string.failure_recheck_install),false,() ->
                    operation(getString(R.string.failure_settings_title),
                            () -> new JSONObject(connection.failureSettings(id)),
                            updated -> renderFailureSettings(connection,id,updated)));
            space(form,10);
        }
        Switch enabled=new Switch(this);
        enabled.setText(R.string.failure_enabled);
        enabled.setTextColor(TEXT);
        enabled.setThumbTintList(toggleColors());
        enabled.setMinHeight(dp(48));
        enabled.setChecked(settings.getBoolean("Enabled"));
        enabled.setEnabled(ready || enabled.isChecked());
        if (!ready) enabled.setOnCheckedChangeListener((button,checked) -> button.setEnabled(checked));
        form.addView(enabled);
        space(form,8);
        Spinner mode=failureChoice(form,R.string.failure_action,
                new int[]{R.string.failure_notify_only,R.string.failure_notify_pause},
                settings.getString("Mode").equals("pause")?1:0);
        String[] crops={"center","left","right"};
        String crop=settings.getString("Crop");
        Spinner region=failureChoice(form,R.string.failure_crop,
                new int[]{R.string.failure_center,R.string.failure_left,R.string.failure_right},
                crop.equals("left")?1:crop.equals("right")?2:0);
        EditText interval=failureNumber(form,R.string.failure_interval,settings.getInt("Interval"));
        EditText threshold=failureNumber(form,R.string.failure_pause_score,settings.getInt("PauseThreshold"));
        EditText immediate=failureNumber(form,R.string.failure_immediate_score,settings.getInt("ImmediateThreshold"));
        paragraph(form,getString(R.string.failure_threshold_help));
        full(form,getString(R.string.lagre),true,() -> {
            int seconds=boundedFailureNumber(interval,1,60);
            int pause=boundedFailureNumber(threshold,1,100);
            int urgent=boundedFailureNumber(immediate,1,100);
            if (seconds<0 || pause<0 || urgent<0) return;
            if (urgent<pause) {
                immediate.setError(getString(R.string.failure_threshold_help));
                immediate.requestFocus();
                return;
            }
            JSONObject next=json("Enabled",enabled.isChecked(),"Mode",mode.getSelectedItemPosition()==1?"pause":"notify",
                    "Crop",crops[region.getSelectedItemPosition()],"Interval",seconds,"PauseThreshold",pause,"ImmediateThreshold",urgent);
            operation(getString(R.string.lagre),() -> new JSONObject(connection.saveFailureSettings(id,next.toString())),saved -> {
                renderFailureSettings(connection,id,saved);
                Toast.makeText(this,R.string.failure_saved,Toast.LENGTH_SHORT).show();
            });
        });
    }

    private Spinner failureChoice(LinearLayout parent,int title,int[] labels,int selected) {
        label(parent,getString(title));
        ArrayList<String> display=new ArrayList<>();
        for (int entry:labels) display.add(getString(entry));
        ArrayAdapter<String> adapter=new ArrayAdapter<>(this,android.R.layout.simple_spinner_item,display);
        adapter.setDropDownViewResource(android.R.layout.simple_spinner_dropdown_item);
        Spinner picker=new Spinner(this);
        picker.setAdapter(adapter);
        picker.setSelection(selected);
        picker.setContentDescription(getString(title));
        parent.addView(picker,new LinearLayout.LayoutParams(-1,dp(48)));
        space(parent,8);
        return picker;
    }

    private EditText failureNumber(LinearLayout parent,int title,int value) {
        EditText field=input(parent,getString(title),"",Integer.toString(value),false);
        field.setInputType(InputType.TYPE_CLASS_NUMBER);
        field.setContentDescription(getString(title));
        return field;
    }

    private int boundedFailureNumber(EditText field,int minimum,int maximum) {
        int number=-1;
        try { number=Integer.parseInt(value(field)); }
        catch (NumberFormatException ignored) {}
        if (number>=minimum && number<=maximum) return number;
        field.setError(getString(R.string.failure_input_range,minimum,maximum));
        return -1;
    }

    private void sendDebugReport() {
        final String address="debug@blolab.eu";
        Intent emailOnly=new Intent(Intent.ACTION_SENDTO,Uri.fromParts("mailto",address,null));
        ArrayList<String> clients=new ArrayList<>();
        ArrayList<String> labels=new ArrayList<>();
        PackageManager packages=getPackageManager();
        for (android.content.pm.ResolveInfo handler:packages.queryIntentActivities(emailOnly,PackageManager.MATCH_DEFAULT_ONLY)) {
            String client=handler.activityInfo.packageName;
            Intent send=new Intent(Intent.ACTION_SEND).setType("text/plain").setPackage(client);
            if (!clients.contains(client) && send.resolveActivity(packages)!=null) {
                clients.add(client);
                labels.add(handler.loadLabel(packages).toString());
            }
        }
        if (clients.isEmpty()) {
            showError(getString(R.string.debug_no_email));
        } else if (clients.size()==1) {
            composeDebugEmail(address,clients.get(0));
        } else {
            new AlertDialog.Builder(this).setTitle(R.string.debug_send)
                    .setItems(labels.toArray(new String[0]),(dialog,index) -> composeDebugEmail(address,clients.get(index)))
                    .setNegativeButton(android.R.string.cancel,null).show();
        }
    }

    private void composeDebugEmail(String address,String client) {
        operation(getString(R.string.debug_send),() -> DebugReportProvider.write(this,diagnostics.report()),attachment -> {
            Intent email=new Intent(Intent.ACTION_SEND).setType("text/plain").setPackage(client)
                    .putExtra(Intent.EXTRA_EMAIL,new String[]{address})
                    .putExtra(Intent.EXTRA_SUBJECT,getString(R.string.centauri3d_diagnostikk))
                    .putExtra(Intent.EXTRA_STREAM,attachment);
            email.setClipData(ClipData.newRawUri("Centauri3D-debug.txt",attachment));
            email.addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION);
            try { startActivity(email); }
            catch (android.content.ActivityNotFoundException missing) { showError(getString(R.string.debug_no_email)); }
        });
    }

    private void pickLanguage(boolean firstRun) {
        Context labels=firstRun?AppLanguage.wrap(this,"en"):this;
        LinearLayout content=column();
        content.setPadding(dp(18),dp(6),dp(18),0);
        paragraph(content,labels.getString(R.string.du_kan_endre_sprak_senere_i_innstillinger));
        ArrayList<String> tags=new ArrayList<>();
        tags.add(AppLanguage.SYSTEM);
        tags.addAll(AppLanguage.choices.keySet());
        ArrayList<String> names=new ArrayList<>();
        names.add(labels.getString(R.string.systemsprak));
        names.addAll(AppLanguage.choices.values());
        String selected=firstRun?AppLanguage.resolve(AppLanguage.systemTag()):AppLanguage.choice(this);
        ListView list=new ListView(this);
        list.setChoiceMode(ListView.CHOICE_MODE_SINGLE);
        list.setAdapter(new ArrayAdapter<>(this,android.R.layout.simple_list_item_single_choice,names));
        list.setItemChecked(Math.max(0,tags.indexOf(selected)),true);
        int height=Math.min(415,Math.max(130,getResources().getConfiguration().screenHeightDp-190));
        content.addView(list,new LinearLayout.LayoutParams(-1,dp(height)));
        AlertDialog.Builder picker=new AlertDialog.Builder(this).setTitle(labels.getString(R.string.velg_sprak))
                .setView(content).setCancelable(!firstRun)
                .setPositiveButton(labels.getString(firstRun?R.string.fortsett:R.string.lagre),null);
        if (!firstRun) picker.setNegativeButton(R.string.avbryt,null);
        AlertDialog dialog=picker.show();
        if (!firstRun) dialog.getButton(AlertDialog.BUTTON_NEGATIVE).setAllCaps(false);
        dialog.getButton(AlertDialog.BUTTON_POSITIVE).setAllCaps(false);
        dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener(v -> {
            int index=list.getCheckedItemPosition();
            if (index<0 || !AppLanguage.save(this,tags.get(index))) {
                Toast.makeText(this,labels.getString(R.string.kunne_ikke_lagre_sprakvalget),Toast.LENGTH_LONG).show();
                return;
            }
            reopenSettings=!firstRun;
            dialog.dismiss();
            recreate();
        });
    }

    private void showUpdateDetails() {
        timer.removeCallbacks(serverStagePoll);
        body.removeAllViews();
        LinearLayout app=card(body);
        label(app,"ANDROID");
        paragraph(app,(getString(R.string.installert_versjon)+" ")+installedVersion());
        String latest=availableVersion(appUpdate);
        if (!latest.isEmpty()) {
            paragraph(app,(getString(R.string.versjon)+" ")+latest+(" "+getString(R.string.er_tilgjengelig)));
            full(app,getString(R.string.last_ned_og_installer),true,this::downloadAppUpdate);
        } else paragraph(app,!appUpdateError.isEmpty()?appUpdateError:appUpdate==null?getString(R.string.henter_oppdateringsstatus):getString(R.string.appen_er_oppdatert));
        if (useRemote && remote!=null) {
            LinearLayout server=card(body);
            label(server,getString(R.string.heading_paret_server));
            JSONObject report=checkedServer==remote?serverUpdate:null;
            String problem=report==null?serverUpdateError:report.optString("update_error");
            String address=prefs.getString("address", "");
            showHostUpdate(server,report,"",address.isEmpty()?getString(R.string.paired_server_target):address,problem,serverStagePoll);
            if (report!=null) {
                showServerReleaseInfo(server,report,availableVersion(report));
                showMaintenanceNodes(report.optJSONArray("nodes"));
                showAddonUpdates(report.optJSONArray("addons"));
            }
        }
        full(body,checkingUpdates?getString(R.string.sjekker):getString(R.string.sjekk_etter_oppdateringer),false,() -> checkUpdates(true));
    }

    private void showAddonUpdates(JSONArray addons) {
        if (addons==null) return;
        LinearLayout section=null;
        boolean working=false;
        for (int i=0;i<addons.length();i++) {
            JSONObject addon=addons.optJSONObject(i);
            if (addon==null) continue;
            String available=addon.optString("available"), phase=addon.optString("phase");
            boolean pending=phase.equals("waiting") || phase.equals("installing");
            if (available.isEmpty() && !pending && !phase.equals("failed")) continue;
            if (section==null) {
                section=card(body);
                label(section,getString(R.string.addon_updates));
            }
            String host=addon.optString("host");
            String name=addon.optString("name")+(host.isEmpty()?"":" · "+host);
            String version=addon.optString("installed")+(available.isEmpty()?"":" → "+available);
            paragraph(section,name+" · "+version);
            if (pending) {
                working=true;
                paragraph(section,getString(phase.equals("waiting")?R.string.addon_waiting:R.string.addon_installing));
            } else if (!addon.optString("message").isEmpty()) {
                paragraph(section,BackendMessages.render(this,addon.optString("message")));
            }
            if (!available.isEmpty() && addon.optBoolean("can_update") && !pending) {
                full(section,getString(R.string.addon_update),true,
                        () -> confirmAddonUpdate(name,available,addon.optString("node"),addon.optString("id")));
            }
        }
        if (working) {
            timer.removeCallbacks(serverStagePoll);
            timer.postDelayed(serverStagePoll,2500);
        }
    }

    private void confirmAddonUpdate(String name, String version, String node, String addon) {
        Remote connection=remote;
        if (!useRemote || connection==null || busy) return;
        confirm(name+" "+version,getString(R.string.addon_waiting),() ->
                operation(getString(R.string.addon_update),() -> {
                    connection.installAddonUpdate(node,addon);
                    return true;
                }, done -> refreshServerStage()));
    }

    private void showMaintenanceNodes(JSONArray nodes) {
        if (nodes==null || nodes.length()==0) return;
        LinearLayout section=card(body);
        label(section,getString(R.string.maintenance_nodes));
        for (int i=0;i<nodes.length();i++) {
            JSONObject node=nodes.optJSONObject(i);
            if (node==null || node.optString("id").isEmpty()) continue;
            String id=node.optString("id"), name=node.optString("name"), address=node.optString("address");
            if (!address.isEmpty()) name+=" · "+address;
            String target=name;
            full(section,target,false,() -> openNodeMaintenance(id,target,address));
        }
    }

    private void openNodeMaintenance(String id, String name, String address) {
        if (!useRemote || remote==null) return;
        nodeUpdateID=id;
        nodeUpdateName=name;
        nodeUpdateAddress=address;
        nodeUpdate=null;
        nodeUpdateError="";
        maintenancePowerQueued=false;
        scaffold("node-updates",name,getString(R.string.oppdateringer),this::updatesPage);
        showNodeMaintenance();
        refreshNodeStage();
    }

    private void showNodeMaintenance() {
        timer.removeCallbacks(nodeStagePoll);
        body.removeAllViews();
        String problem=nodeUpdate==null?nodeUpdateError:nodeUpdate.optString("problem");
        showHostUpdate(card(body),nodeUpdate,nodeUpdateID,nodeUpdateName,problem,nodeStagePoll);
        full(body,getString(R.string.node_access),false,this::openNodeAccess);
        if (!nodeUpdateAddress.isEmpty()) full(body,getString(R.string.node_ssh_terminal),false,this::openNodeSSH);
        full(body,getString(R.string.sjekk_etter_oppdateringer),false,this::refreshNodeStage);
    }

    private void openNodeSSH() {
        String host=nodeUpdateAddress;
        if (!host.matches("[0-9.]+")) return;
        Uri target=new Uri.Builder().scheme("ssh").authority(host).build();
        try { startActivity(new Intent(Intent.ACTION_VIEW,target)); }
        catch (ActivityNotFoundException e) { showError(getString(R.string.node_ssh_unavailable,host)); }
    }

    private void openNodeAccess() {
        if (busy || !useRemote || remote==null) return;
        String id=nodeUpdateID;
        Remote connection=remote;
        operation(getString(R.string.node_access),() -> new JSONObject(connection.nodeAccess(id)),
                access -> showNodeAccess(connection,id,access));
    }

    private void showNodeAccess(Remote connection, String id, JSONObject access) {
        LinearLayout form=new LinearLayout(this);
        form.setOrientation(LinearLayout.VERTICAL);
        form.setPadding(dp(24),dp(8),dp(24),0);
        CheckBox maintenance=nodeAccessOption(form,R.string.node_access_maintenance,access.optBoolean("maintenance"));
        CheckBox install=nodeAccessOption(form,R.string.node_access_install,access.optBoolean("install"));
        CheckBox shutdown=nodeAccessOption(form,R.string.node_access_shutdown,access.optBoolean("shutdown"));
        maintenance.setOnCheckedChangeListener((button,checked) -> {
            install.setEnabled(checked);
            shutdown.setEnabled(checked);
            if (!checked) { install.setChecked(false); shutdown.setChecked(false); }
        });
        install.setEnabled(maintenance.isChecked());
        shutdown.setEnabled(maintenance.isChecked());
        EditText nodePassword=input(form,getString(R.string.node_access_password),"","",true);
        nodePassword.setSaveEnabled(false);
        ScrollView scroll=new ScrollView(this);
        scroll.addView(form);
        AlertDialog dialog=new AlertDialog.Builder(this).setTitle(R.string.node_access).setView(scroll)
                .setNegativeButton(R.string.avbryt,null).setPositiveButton(R.string.lagre,null).create();
        dialog.setOnShowListener(ignored -> dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener(button -> {
            if (busy || connection!=remote || !id.equals(nodeUpdateID) || nodePassword.length()==0) return;
            String nodeKey=nodePassword.getText().toString();
            boolean allowMaintenance=maintenance.isChecked(), allowInstall=install.isChecked(), allowShutdown=shutdown.isChecked();
            nodePassword.getText().clear();
            dialog.dismiss();
            operation(getString(R.string.node_access),() -> {
                connection.setNodeAccess(id,nodeKey,allowMaintenance,allowInstall,allowShutdown);
                return true;
            }, saved -> refreshNodeStage());
        }));
        dialog.show();
    }

    private CheckBox nodeAccessOption(LinearLayout form, int label, boolean value) {
        CheckBox field=new CheckBox(this);
        field.setText(label);
        field.setChecked(value);
        form.addView(field);
        return field;
    }

    private void refreshNodeStage() {
        if (!screen.equals("node-updates") || !visible || !useRemote || remote==null || busy) return;
        Remote connection=remote;
        long opened=page;
        String id=nodeUpdateID;
        async(() -> new JSONObject(connection.nodeUpdate(id)), report -> {
            if (opened!=page || connection!=remote) return;
            nodeUpdate=report;
            nodeUpdateError="";
            showNodeMaintenance();
        }, error -> {
            if (opened!=page || connection!=remote) return;
            nodeUpdate=null;
            nodeUpdateError=message(error);
            showNodeMaintenance();
            if (!maintenancePowerQueued) timer.postDelayed(nodeStagePoll,5000);
        });
    }

    private void showHostUpdate(LinearLayout server, JSONObject report, String nodeID, String name, String problem, Runnable poll) {
        if (report!=null) paragraph(server,getString(R.string.server_running_version,report.optString("installed")));
        if (maintenancePowerQueued) {
            paragraph(server,getString(R.string.host_shutdown_queued,name));
            return;
        }
        boolean node=!nodeID.isEmpty();
        String serverLatest=node && report!=null?report.optString("update"):availableVersion(report);
        JSONObject stage=report==null?null:report.optJSONObject("stage");
        JSONObject install=report==null?null:report.optJSONObject("install");
        JSONObject automatic=report==null?null:report.optJSONObject("auto");
        String installPhase=install==null?"":install.optString("phase");
        String installFailure=install==null?"":install.optString("failure");
        boolean canStage=report!=null && (node || report.optBoolean("can_stage"));
        boolean canInstall=report!=null && report.optBoolean("can_install");
        boolean canStart=report!=null && report.optBoolean("can_start");
        String phase=stage==null?"":stage.optString("phase");
        String autoPhase=automatic==null?"":automatic.optString("phase");
        boolean autoBusy=autoPhase.equals("queued") || autoPhase.equals("preparing") || autoPhase.equals("waiting") || autoPhase.equals("submitting");
        if (installPhase.equals("restart_required")) {
            String target=install.optString("version");
            paragraph(server,getString(R.string.server_restart_required,target));
            if (canInstall) full(server,getString(R.string.server_activate_restart),true,() -> requestHostAction(nodeID,name,"activate",target));
        } else if (installPhase.equals("installing") || installPhase.equals("activating")) {
            int text=installFailure.equals("rolling_back")?R.string.server_rolling_back:
                    installPhase.equals("installing")?R.string.server_installing:R.string.server_activating;
            paragraph(server,getString(text));
            timer.postDelayed(poll,3000);
        } else if (installPhase.equals("recovery")) {
            paragraph(server,getString(R.string.server_recovery_required));
        } else if (phase.equals("checking") || phase.equals("downloading")) {
            long bytes=stage.optLong("received");
            long size=stage.optLong("size");
            int percent=(int)(100*Math.min(Math.max(bytes,0),Math.max(size,1))/Math.max(size,1));
            paragraph(server,size>0?getString(R.string.server_stage_progress,percent):getString(R.string.server_stage_checking));
            timer.postDelayed(poll,3000);
        } else if (autoBusy) {
            paragraph(server,getString(autoPhase.equals("waiting")?R.string.server_auto_waiting:R.string.server_auto_preparing));
            timer.postDelayed(poll,3000);
        } else if (canStart && (!serverLatest.isEmpty() || phase.equals("ready"))) {
            String target=serverLatest.isEmpty()?stage.optString("version"):serverLatest;
            paragraph(server,getString(R.string.server_available,target));
            full(server,getString(R.string.server_auto_start),true,() -> requestHostAction(nodeID,name,"start",target));
        } else if (phase.equals("ready")) {
            String target=stage.optString("version");
            if (canInstall) {
                paragraph(server,getString(R.string.server_install_ready,target));
                full(server,getString(R.string.server_install),true,() -> requestHostAction(nodeID,name,"install",target));
            } else paragraph(server,getString(R.string.server_stage_ready,target));
            if (canStage && !serverLatest.isEmpty() && !target.equals(serverLatest)) {
                paragraph(server,getString(R.string.server_available,serverLatest));
                full(server,getString(R.string.server_stage),true,() -> requestHostAction(nodeID,name,"stage",""));
            }
        } else if (phase.equals("failed")) {
            paragraph(server,getString(R.string.server_stage_failed));
            if (canStage) full(server,getString(R.string.server_stage),true,() -> requestHostAction(nodeID,name,"stage",""));
        } else if (!serverLatest.isEmpty()) {
            if (canStage) {
                paragraph(server,getString(R.string.server_available,serverLatest));
                full(server,getString(R.string.server_stage),true,() -> requestHostAction(nodeID,name,"stage",""));
            } else paragraph(server,(getString(R.string.versjon)+" ")+serverLatest+(" "+getString(R.string.er_tilgjengelig_velg_oppdateringer_last_ned_oppdatering)));
        } else if (!problem.isEmpty()) paragraph(server,BackendMessages.render(this,problem));
        else paragraph(server,report==null?getString(R.string.henter_serverstatus):getString(R.string.serveren_er_oppdatert));
        if (installFailure.equals("rolled_back"))
            paragraph(server,getString(R.string.server_rolled_back,install.optString("version"),install.optString("previous")));
        else if (installPhase.equals("failed")) paragraph(server,getString(installFailure.equals("previous_package")
                ?R.string.server_previous_package_missing:installFailure.equals("apt")?R.string.server_apt_failed:R.string.server_install_failed));
        else if (installPhase.equals("complete")) paragraph(server,getString(R.string.server_install_complete,install.optString("version")));
        else if (installPhase.equals("up_to_date")) paragraph(server,getString(R.string.server_apt_up_to_date));
        if (autoPhase.equals("failed")) paragraph(server,BackendMessages.render(this,automatic.optString("problem")));
        if (report==null) return;
        boolean blocked=installPhase.equals("restart_required") || installPhase.equals("recovery")
                || installPhase.equals("installing") || installPhase.equals("activating")
                || phase.equals("checking") || phase.equals("downloading");
        if (blocked) return;
        if (!node && !autoBusy && report.optBoolean("can_apt_upgrade"))
            full(server,getString(R.string.server_apt_upgrade),false,() -> requestHostAction(nodeID,name,"apt-upgrade",""));
        else if (!node && !autoBusy && canInstall && report.has("can_apt_upgrade"))
            paragraph(server,getString(R.string.server_apt_setup));
        if (report.optBoolean("reboot"))
            full(server,getString(R.string.host_reboot),false,() -> requestHostAction(nodeID,name,"reboot",""));
        if (report.optBoolean("shutdown"))
            full(server,getString(R.string.host_shutdown),false,() -> requestHostAction(nodeID,name,"shutdown",""));
        else if (node && report.has("allow_shutdown") && !report.optBoolean("allow_shutdown"))
            paragraph(server,getString(R.string.node_allow_shutdown_help));
        else if (!node && report.has("shutdown") && !report.optBoolean("reboot"))
            paragraph(server,getString(R.string.host_power_enable_help));
    }

    private void showServerReleaseInfo(LinearLayout server, JSONObject report, String latest) {
        JSONObject platform=report.optJSONObject("platform");
        if (platform!=null) {
            String linux=platform.optString("linux"), arch=platform.optString("architecture");
            if (!arch.isEmpty()) paragraph(server,linux.isEmpty()?arch:linux+" · "+arch);
        }
        JSONObject asset=report.optJSONObject("latest");
        if (latest.isEmpty() || asset==null || asset.optLong("size")<=0) return;
        paragraph(server,asset.optString("file")+" · "+android.text.format.Formatter.formatFileSize(this,asset.optLong("size")));
        String notes=report.optString("notes");
        if (!notes.isEmpty()) full(server,getString(R.string.server_release_notes),false,() ->
                new AlertDialog.Builder(this).setTitle(R.string.server_release_notes).setMessage(notes).setPositiveButton("OK",null).show());
    }

    private void requestHostAction(String nodeID, String name, String action, String target) {
        if (busy || !useRemote || remote==null || (nodeID.isEmpty() && checkedServer!=remote)) return;
        Remote connection=remote;
        long opened=page;
        boolean node=!nodeID.isEmpty();
        Runnable poll=node?nodeStagePoll:serverStagePoll;
        int title;
        switch (action) {
            case "reboot": title=R.string.host_reboot; break;
            case "shutdown": title=R.string.host_shutdown; break;
            case "install": title=R.string.server_install; break;
            case "activate": title=R.string.server_activate_restart; break;
            case "start": title=R.string.server_auto_start; break;
            case "apt-upgrade": title=R.string.server_apt_upgrade; break;
            default: title=R.string.server_stage;
        }
        LinearLayout form=new LinearLayout(this);
        form.setOrientation(LinearLayout.VERTICAL);
        form.setPadding(dp(24),dp(8),dp(24),0);
        if (action.equals("activate")) paragraph(form,getString(R.string.server_restart_required,target));
        else if (action.equals("start")) paragraph(form,getString(R.string.server_auto_confirm,target));
        else if (action.equals("apt-upgrade")) paragraph(form,getString(R.string.server_apt_confirm));
        else if (action.equals("reboot")) paragraph(form,getString(R.string.host_confirm_reboot,name));
        else if (action.equals("shutdown")) paragraph(form,getString(R.string.host_confirm_shutdown,name));
        boolean power=action.equals("reboot") || action.equals("shutdown");
        EditText field=power?input(form,getString(R.string.server_admin_password),"","",true):null;
        if (field!=null) field.setSaveEnabled(false);
        AlertDialog dialog=new AlertDialog.Builder(this).setTitle(getString(title)+" · "+name).setView(form)
                .setNegativeButton(R.string.avbryt,null).setPositiveButton(R.string.bekreft,null).create();
        dialog.setOnShowListener(shown -> dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener(button -> {
            if ((field!=null && field.length()==0) || connection!=remote || !useRemote || opened!=page) return;
            String password=field==null?"":field.getText().toString();
            if (field!=null) field.getText().clear();
            dialog.dismiss();
            timer.removeCallbacks(poll);
            busy=true;
            showOperation(getString(title));
            async(() -> {
                if (node) connection.nodeUpdateAction(nodeID,action,target,password);
                else connection.serverUpdateAction(action,target,password);
                return true;
            }, done -> finishHostRequest(connection,opened,poll,node,name,action,""),
                    error -> finishHostRequest(connection,opened,poll,node,name,action,message(error)));
        }));
        dialog.show();
    }

    private void finishHostRequest(Remote connection, long opened, Runnable poll, boolean node, String name, String action, String error) {
        busy=false;
        showOperation("");
        if (connection!=remote || !useRemote || opened!=page) return;
        timer.removeCallbacks(poll);
        if (!error.isEmpty()) showError(error);
        else if (action.equals("shutdown")) {
            maintenancePowerQueued=true;
            if (node) showNodeMaintenance();
            else showUpdateDetails();
            return;
        } else if (action.equals("reboot")) {
            Toast.makeText(this,getString(R.string.host_reboot_queued,name),Toast.LENGTH_LONG).show();
        }
        timer.postDelayed(poll,1200);
    }

    private void refreshServerStage() {
        if (!screen.equals("updates") || !useRemote || remote==null || !visible || checkingUpdates || busy) return;
        Remote connection=remote;
        async(() -> new JSONObject(connection.serverUpdate()), report -> {
            if (!screen.equals("updates") || connection!=remote || !useRemote) return;
            serverUpdate=report;
            serverUpdateError="";
            checkedServer=connection;
            showServerUpdateAlert();
            showUpdateDetails();
        }, error -> {
            if (screen.equals("updates") && connection==remote)
                timer.postDelayed(serverStagePoll,5000);
        });
    }

    private String installedVersion() {
        try { return getPackageManager().getPackageInfo(getPackageName(),0).versionName; }
        catch (PackageManager.NameNotFoundException impossible) { throw new IllegalStateException(impossible); }
    }

    private void checkUpdates(boolean force) {
        Remote paired=useRemote?remote:null;
        long now=android.os.SystemClock.elapsedRealtime();
        if (checkingUpdates || (!force && now<nextUpdateCheck && paired==checkedServer)) return;
        checkingUpdates=true;
        if (screen.equals("updates")) showUpdateDetails();
        async(() -> {
            JSONObject report=new JSONObject();
            try { report.put("app",new JSONObject(Mobile.appUpdate(installedVersion(),force))); }
            catch (Exception e) { report.put("appError",message(e)); }
            if (paired!=null) {
                try { report.put("server",new JSONObject(paired.serverUpdate())); }
                catch (Exception e) {
                    String error=message(e);
                    report.put("serverError","Serveren svarte HTTP 404".equals(e.getMessage())
                            ?getString(R.string.denne_serverversjonen_stotter_ikke_oppdateringssjekk_enna_installer):error);
                }
            }
            return report;
        }, report -> {
            checkingUpdates=false;
            checkedServer=paired;
            nextUpdateCheck=android.os.SystemClock.elapsedRealtime()+30*60*1000;
            appUpdate=report.optJSONObject("app");
            appUpdateError=report.optString("appError");
            if (paired==(useRemote?remote:null)) {
                serverUpdate=report.optJSONObject("server");
                serverUpdateError=report.optString("serverError");
                showServerUpdateAlert();
            }
            renderUpdateSummary();
            if (screen.equals("updates")) showUpdateDetails();
            if (paired!=(useRemote?remote:null)) checkUpdates(false);
        }, error -> {
            checkingUpdates=false;
            if (screen.equals("updates")) showUpdateDetails();
        });
    }

    private void showServerUpdateAlert() {
        if (serverUpdate==null || !hasNotificationPermission()) return;
        String version=availableVersion(serverUpdate);
        JSONObject install=serverUpdate.optJSONObject("install");
        boolean rolledBack=install!=null && install.optString("failure").equals("rolled_back");
        NotificationManager manager=getSystemService(NotificationManager.class);
        if (version.isEmpty() && !rolledBack) {
            manager.cancel(1286);
            return;
        }
        String identity=prefs.getString("address","")+"|"+prefs.getString("pin","");
        String marker=identity+"|"+(rolledBack?"rollback|"+install.optString("version"):version);
        if (marker.equals(prefs.getString("notifiedServerUpdate",""))) return;
        if (!manager.areNotificationsEnabled()) return;
        String channel="server_updates";
        if (Build.VERSION.SDK_INT>=26)
            manager.createNotificationChannel(new NotificationChannel(channel,getString(R.string.serveroppdateringer),NotificationManager.IMPORTANCE_DEFAULT));
        Notification.Builder notification=Build.VERSION.SDK_INT>=26?new Notification.Builder(this,channel):new Notification.Builder(this);
        Intent open=new Intent(this,MainActivity.class).addFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP|Intent.FLAG_ACTIVITY_SINGLE_TOP)
                .putExtra("showUpdates",true);
        manager.notify(1286,notification.setSmallIcon(R.drawable.ic_print_notification).setContentTitle(getString(R.string.centauri3d_serveroppdatering))
                .setContentText(rolledBack?getString(R.string.server_rolled_back,install.optString("version"),install.optString("previous"))
                        :getString(R.string.server_available,version)).setAutoCancel(true)
                .setContentIntent(PendingIntent.getActivity(this,1286,open,PendingIntent.FLAG_IMMUTABLE|PendingIntent.FLAG_UPDATE_CURRENT)).build());
        prefs.edit().putString("notifiedServerUpdate",marker).apply();
    }

    private void downloadAppUpdate() {
        File apk=UpdatePackageProvider.file(this);
        operation(getString(R.string.laster_ned_og_kontrollerer_apk),() -> {
            Mobile.downloadUpdate(installedVersion(),apk.getAbsolutePath());
            try { validateUpdatePackage(apk); }
            catch (Exception error) { apk.delete(); throw error; }
            return true;
        }, done -> {
            if (Build.VERSION.SDK_INT>=26 && !getPackageManager().canRequestPackageInstalls()) {
                Intent settings=new Intent(android.provider.Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,Uri.parse("package:"+getPackageName()));
                startActivityForResult(settings,INSTALL_PERMISSION);
            } else launchPackageInstaller();
        });
    }

    private void validateUpdatePackage(File file) throws Exception {
        PackageManager pm=getPackageManager();
        int signatures=Build.VERSION.SDK_INT>=28?PackageManager.GET_SIGNING_CERTIFICATES:PackageManager.GET_SIGNATURES;
        PackageInfo installed=pm.getPackageInfo(getPackageName(),signatures);
        PackageInfo archive=pm.getPackageArchiveInfo(file.getAbsolutePath(),signatures);
        if (archive==null || !getPackageName().equals(archive.packageName))
            throw new IllegalStateException(getString(R.string.den_nedlastede_apk_en_har_feil_pakkenavn));
        Signature[] expected=Build.VERSION.SDK_INT>=28 && installed.signingInfo!=null?installed.signingInfo.getApkContentsSigners():installed.signatures;
        Signature[] received=Build.VERSION.SDK_INT>=28 && archive.signingInfo!=null?archive.signingInfo.getApkContentsSigners():archive.signatures;
        if (expected==null || expected.length==0 || !Arrays.equals(expected,received))
            throw new IllegalStateException(getString(R.string.oppdateringen_er_signert_med_en_annen_nokkel));
        long current=Build.VERSION.SDK_INT>=28?installed.getLongVersionCode():installed.versionCode;
        long next=Build.VERSION.SDK_INT>=28?archive.getLongVersionCode():archive.versionCode;
        if (next<=current) throw new IllegalStateException(getString(R.string.den_nedlastede_apk_en_har_ikke_et));
    }

    private void launchPackageInstaller() {
        if (!UpdatePackageProvider.file(this).isFile()) return;
        Intent install=new Intent(Intent.ACTION_VIEW).setDataAndType(UpdatePackageProvider.uri(this),UpdatePackageProvider.MIME)
                .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION);
        try { startActivity(install); }
        catch (android.content.ActivityNotFoundException e) { showError(getString(R.string.android_fant_ingen_pakkeinstallator)); }
    }
    private String modeName() { return useRemote ? getString(R.string.heading_paret_server) : getString(R.string.heading_lokalt_nettverk); }
    private String model(String kind) {
        switch (kind) {
            case "cc1": return "ELEGOO SDCP";
            case "moonraker": return "Klipper";
            case "octoprint": return "OctoPrint";
            case "marlin": return "Marlin USB";
            case "reprap": return "RepRapFirmware";
            default: return kind;
        }
    }
    private void select(JSONObject item) {
        lastCameraFrame=null;
        if (!printerId.equals(item.optString("id"))) {
            canvasSelections.clear();
            motionCameraZoom=0;
        }
        printer = item;
        printerId = item.optString("id");
        status = new JSONObject();
        dashboard("overview");
        refresh(true);
        if (!monitorEnabled() && Build.VERSION.SDK_INT>=33 && prefs.getBoolean(PrintMonitorService.ENABLED,true)
                && !prefs.getBoolean("askedPrintNotifications",false)) requestPrintNotifications();
    }

    private boolean hasNotificationPermission() {
        return Build.VERSION.SDK_INT<33 || checkSelfPermission(android.Manifest.permission.POST_NOTIFICATIONS)==PackageManager.PERMISSION_GRANTED;
    }

    private boolean monitorEnabled() {
        return prefs.getBoolean(PrintMonitorService.ENABLED,true) && hasNotificationPermission();
    }

    private void requestPrintNotifications() {
        if (Build.VERSION.SDK_INT<33 || hasNotificationPermission()) return;
        prefs.edit().putBoolean("askedPrintNotifications",true).apply();
        requestPermissions(new String[]{android.Manifest.permission.POST_NOTIFICATIONS},PRINT_PERMISSION);
    }

    private void startPrintMonitor(JSONObject snapshot) {
        if (!visible || printerId.isEmpty() || !monitorEnabled() || !PrintMonitorService.isPrinting(snapshot)
                || PrintMonitorService.isMonitoring(printerId)) return;
        Intent request=new Intent(this,PrintMonitorService.class)
                .putExtra(PrintMonitorService.PRINTER,printerId).putExtra("printerName",printer.optString("name",getString(R.string.skriver)))
                .putExtra("printerKind",printer.optString("kind")).putExtra("remoteMode",useRemote)
                .putExtra("printSnapshot",snapshot.toString());
        try {
            if (Build.VERSION.SDK_INT>=26) startForegroundService(request);
            else startService(request);
        } catch (IllegalStateException | SecurityException error) {
            diagnostics.error("Kunne ikke starte utskriftsvarsler",error);
        }
    }

    @Override public void onRequestPermissionsResult(int request,String[] permissions,int[] result) {
        super.onRequestPermissionsResult(request,permissions,result);
        if (request!=PRINT_PERMISSION) return;
        if (hasNotificationPermission()) startPrintMonitor(status);
        if (monitorSwitch!=null && screen.equals("overview")) monitorSwitch.setChecked(monitorEnabled());
    }
    private void printerMenu(JSONObject item) {
        String[] actions={getString(R.string.printer_profile),getString(R.string.rename_printer),getString(R.string.fjern)};
        new AlertDialog.Builder(this).setTitle(item.optString("name")).setItems(actions,(dialog,index) -> {
            if (index==0) editPrinterProfile(item,false);
            else if (index==1) renamePrinter(item);
            else removePrinter(item);
        }).show();
    }

    private void finishAddingPrinter(JSONObject item) {
        if (item.optJSONObject("profile")!=null) select(item);
        else editPrinterProfile(item,true);
    }

    private void editPrinterProfile(JSONObject item,boolean setup) {
        boolean mode=useRemote;
        String id=item.optString("id");
        JSONObject stored=item.optJSONObject("profile");
        JSONObject profile=stored==null?new JSONObject():stored;
        Runnable back=setup?() -> select(item):this::showPrinters;
        scaffold("printer-profile",item.optString("name"),getString(R.string.printer_profile),back);
        LinearLayout section=card(body);
        if (setup) {
            paragraph(section,getString(R.string.profile_setup_intro));
            full(section,getString(R.string.profile_setup_later),false,back);
        }
        paragraph(section,getString(R.string.profile_hint));
        Button fetchSuggestion=full(section,getString(R.string.profile_fetch),false,() -> {});
        TextView sourceLabel=text("",13,MUTED,false);
        sourceLabel.setVisibility(View.GONE);
        section.addView(sourceLabel);
        EditText model=input(section,getString(R.string.profile_model),"",profile.optString("model"),false);
        LinearLayout dimensions=row();
        EditText[] sizes=new EditText[3];
        String[] axes={"x","y","z"};
        for (int i=0;i<axes.length;i++) {
            LinearLayout cell=column();
            LinearLayout.LayoutParams size=new LinearLayout.LayoutParams(0,-2,1);
            if (i>0) size.leftMargin=dp(6);
            dimensions.addView(cell,size);
            sizes[i]=profileNumber(cell,axes[i].toUpperCase(Locale.ROOT)+" (mm)",profile,axes[i],true);
        }
        section.addView(dimensions);
        String[] shapes={"rectangle","circle"}, origins={"corner","center"};
        String[] kinematics={"","cartesian","corexy","delta","other"};
        Spinner shape=profileChoice(section,R.string.profile_shape,shapes,profile.optString("shape"),
                R.string.profile_rectangle,R.string.profile_circle);
        Spinner origin=profileChoice(section,R.string.profile_origin,origins,profile.optString("origin"),
                R.string.profile_corner,R.string.profile_center);
        EditText offsetX=profileOffset(section,R.string.profile_offset_x,profile,"origin_x");
        EditText offsetY=profileOffset(section,R.string.profile_offset_y,profile,"origin_y");
        paragraph(section,getString(R.string.profile_offset_hint));
        full(section,getString(R.string.profile_offset_reset),false,() -> {
            offsetX.setText("");
            offsetY.setText("");
        });
        Spinner mechanics=profileChoice(section,R.string.profile_kinematics,kinematics,profile.optString("kinematics"),
                R.string.profile_unspecified,R.string.profile_cartesian,R.string.profile_corexy,R.string.profile_delta,R.string.profile_other);
        EditText extruders=profileNumber(section,getString(R.string.profile_extruders),profile,"extruders",false);
        EditText nozzle=profileNumber(section,getString(R.string.profile_nozzle),profile,"nozzle",true);
        CheckBox bed=new CheckBox(this), chamber=new CheckBox(this);
        bed.setText(R.string.profile_heated_bed);
        bed.setTextColor(TEXT);
        bed.setChecked(profile.optBoolean("heated_bed"));
        chamber.setText(R.string.profile_heated_chamber);
        chamber.setTextColor(TEXT);
        chamber.setChecked(profile.optBoolean("heated_chamber"));
        section.addView(bed);
        section.addView(chamber);
        JSONObject savedLimits=profile.optJSONObject("limits");
        String[] limitKeys={"x_min","x_max","y_min","y_max","z_min","z_max","nozzle_max","bed_max","chamber_max"};
        int[] temperatureLabels={R.string.profile_nozzle_max,R.string.profile_bed_max,R.string.profile_chamber_max};
        EditText[] limitFields=new EditText[limitKeys.length];
        LinearLayout limitPanel=column();
        full(section,getString(R.string.profile_limits),false,() ->
                limitPanel.setVisibility(limitPanel.getVisibility()==View.VISIBLE?View.GONE:View.VISIBLE));
        section.addView(limitPanel);
        limitPanel.setVisibility(View.GONE);
        paragraph(limitPanel,getString(R.string.profile_limits_hint));
        for (int i=0;i<axes.length;i++) {
            String axis=axes[i].toUpperCase(Locale.ROOT);
            limitFields[i*2]=profileLimit(limitPanel,getString(R.string.profile_axis_min,axis),savedLimits,limitKeys[i*2]);
            limitFields[i*2+1]=profileLimit(limitPanel,getString(R.string.profile_axis_max,axis),savedLimits,limitKeys[i*2+1]);
        }
        for (int i=0;i<temperatureLabels.length;i++) {
            int index=axes.length*2+i;
            limitFields[index]=profileLimit(limitPanel,getString(temperatureLabels[i]),savedLimits,limitKeys[index]);
        }
        PrinterPlatePreview plate=new PrinterPlatePreview(this,GREEN);
        section.addView(plate,new LinearLayout.LayoutParams(-1,dp(144)));
        TextView volume=text("",13,MUTED,false);
        volume.setGravity(Gravity.CENTER);
        section.addView(volume);
        Runnable preview=() -> {
            double x=profileDecimal(sizes[0]), y=profileDecimal(sizes[1]), z=profileDecimal(sizes[2]);
            double dx=profileOffsetValue(offsetX), dy=profileOffsetValue(offsetY);
            boolean round=shape.getSelectedItemPosition()==1;
            boolean valid=x>=1&&x<=3000 && y>=1&&y<=3000 && z>=1&&z<=3000 && (!round||x==y)
                    && Math.abs(dx)<=3000 && Math.abs(dy)<=3000;
            plate.setVisibility(valid?View.VISIBLE:View.GONE);
            volume.setVisibility(valid?View.VISIBLE:View.GONE);
            if (valid) {
                plate.setPlate(x,y,round,origin.getSelectedItemPosition()==1,dx,dy);
                java.text.NumberFormat format=java.text.NumberFormat.getNumberInstance(getResources().getConfiguration().getLocales().get(0));
                format.setMaximumFractionDigits(2);
                volume.setText(format.format(x)+" × "+format.format(y)+" × "+format.format(z)+" mm (X × Y × Z)");
            }
        };
        for (EditText field:new EditText[]{sizes[0],sizes[1],sizes[2],offsetX,offsetY}) field.addTextChangedListener(new TextWatcher() {
            @Override public void beforeTextChanged(CharSequence s,int start,int count,int after) {}
            @Override public void onTextChanged(CharSequence s,int start,int before,int count) { preview.run(); }
            @Override public void afterTextChanged(Editable s) {}
        });
        AdapterView.OnItemSelectedListener selection=new AdapterView.OnItemSelectedListener() {
            @Override public void onItemSelected(AdapterView<?> parent,View view,int position,long id) { preview.run(); }
            @Override public void onNothingSelected(AdapterView<?> parent) {}
        };
        shape.setOnItemSelectedListener(selection);
        origin.setOnItemSelectedListener(selection);
        preview.run();
        fetchSuggestion.setOnClickListener(view -> {
            long openPage=page;
            operation(getString(R.string.profile_fetch),
                    () -> new JSONObject(call(mode,"printer_profile_suggest",id,null)), report -> {
                        if (page!=openPage) return;
                        JSONObject fields=report.getJSONObject("fields");
                        String source=profileSource(report.optString("source"));
                        String suggested=fields.has("x")? source+" · "+fields.optString("x")+" × "+fields.optString("y")
                                +" × "+fields.optString("z")+" mm":source;
                        new AlertDialog.Builder(this).setTitle(R.string.profile_fetch)
                                .setMessage(suggested+"\n\n"+getString(R.string.profile_review))
                                .setNegativeButton(R.string.avbryt,null)
                                .setPositiveButton(R.string.profile_use,(dialog,which) -> {
                                    if (fields.has("model")) model.setText(fields.optString("model"));
                                    for (int i=0;i<axes.length;i++) {
                                        if (fields.has(axes[i])) sizes[i].setText(fields.optString(axes[i]));
                                    }
                                    selectProfileSuggestion(shape,shapes,fields.optString("shape"));
                                    selectProfileSuggestion(origin,origins,fields.optString("origin"));
                                    if (fields.has("kinematics"))
                                        selectProfileSuggestion(mechanics,kinematics,fields.optString("kinematics"));
                                    if (fields.has("extruders")) extruders.setText(fields.optString("extruders"));
                                    if (fields.has("nozzle")) nozzle.setText(fields.optString("nozzle"));
                                    if (fields.has("heated_bed")) bed.setChecked(fields.optBoolean("heated_bed"));
                                    if (fields.has("heated_chamber")) chamber.setChecked(fields.optBoolean("heated_chamber"));
                                    JSONObject suggestedLimits=fields.optJSONObject("limits");
                                    if (suggestedLimits!=null) {
                                        for (int i=0;i<limitKeys.length;i++) {
                                            if (suggestedLimits.has(limitKeys[i])) limitFields[i].setText(suggestedLimits.optString(limitKeys[i]));
                                        }
                                        limitPanel.setVisibility(View.VISIBLE);
                                    }
                                    sourceLabel.setText(suggested);
                                    sourceLabel.setVisibility(View.VISIBLE);
                                    preview.run();
                                }).show();
                    });
        });
        full(section,getString(R.string.lagre),true,() -> {
            for (EditText field:new EditText[]{offsetX,offsetY}) {
                if (!(Math.abs(profileOffsetValue(field))<=3000)) {
                    field.setError(getString(R.string.profile_offset_error));
                    field.requestFocus();
                    return;
                }
            }
            ArrayList<Object> limits=new ArrayList<>();
            for (int i=0;i<axes.length;i++) {
                EditText low=limitFields[i*2], high=limitFields[i*2+1];
                boolean hasLow=!value(low).isEmpty(), hasHigh=!value(high).isEmpty();
                if (!hasLow && !hasHigh) continue;
                double min=profileOffsetValue(low), max=profileOffsetValue(high);
                if (!hasLow || !hasHigh || !(Math.abs(min)<=10000 && Math.abs(max)<=10000 && min<max)) {
                    limitPanel.setVisibility(View.VISIBLE);
                    EditText invalid=hasLow?high:low;
                    invalid.setError(getString(R.string.profile_axis_error));
                    invalid.requestFocus();
                    return;
                }
                limits.add(limitKeys[i*2]);
                limits.add(min);
                limits.add(limitKeys[i*2+1]);
                limits.add(max);
            }
            for (int i=axes.length*2;i<limitKeys.length;i++) {
                EditText field=limitFields[i];
                if (value(field).isEmpty()) continue;
                double maximum=profileOffsetValue(field);
                if (!(maximum>=1 && maximum<=1000)) {
                    limitPanel.setVisibility(View.VISIBLE);
                    field.setError(getString(R.string.profile_temperature_error));
                    field.requestFocus();
                    return;
                }
                limits.add(limitKeys[i]);
                limits.add(maximum);
            }
            JSONObject draft=json("model",value(model),"x",profileDecimal(sizes[0]),"y",profileDecimal(sizes[1]),
                    "z",profileDecimal(sizes[2]),"shape",shapes[shape.getSelectedItemPosition()],
                    "origin",origins[origin.getSelectedItemPosition()],"kinematics",kinematics[mechanics.getSelectedItemPosition()],
                    "origin_x",profileOffsetValue(offsetX),"origin_y",profileOffsetValue(offsetY),
                    "extruders",(int)profileDecimal(extruders),"nozzle",profileDecimal(nozzle),
                    "heated_bed",bed.isChecked(),"heated_chamber",chamber.isChecked(),"limits",json(limits.toArray()));
            operation(getString(R.string.lagre),() -> new JSONObject(call(mode,"printer_profile",id,json("profile",draft))),reply -> {
                if (!limits.isEmpty() && reply.getJSONObject("profile").optJSONObject("limits")==null) {
                    showError(getString(R.string.profile_limits_update_server));
                    return;
                }
                if (setup) select(reply);
                else showPrinters();
            });
        });
        if (stored!=null) full(section,getString(R.string.profile_remove),false,() -> confirm(getString(R.string.profile_remove),
                getString(R.string.profile_remove_confirm),() -> operation(getString(R.string.profile_remove),
                        () -> call(mode,"printer_profile",id,json("profile",JSONObject.NULL)),reply -> showPrinters())));
    }

    private String profileSource(String source) {
        switch (source) {
            case "cc1": return "CC1";
            case "elegoo_cc1_specs": return getString(R.string.profile_source_elegoo);
            case "moonraker": return getString(R.string.profile_source_moonraker);
            case "octoprint": return getString(R.string.profile_source_octoprint);
            case "reprap": return getString(R.string.profile_source_reprap);
            default: return getString(R.string.skriver);
        }
    }

    private void selectProfileSuggestion(Spinner spinner,String[] choices,String value) {
        int position=Arrays.asList(choices).indexOf(value);
        if (position>=0) spinner.setSelection(position);
    }

    private EditText profileNumber(LinearLayout form,String label,JSONObject profile,String key,boolean decimal) {
        EditText field=input(form,label,"",profile.optString(key),false);
        field.setInputType(InputType.TYPE_CLASS_NUMBER|(decimal?InputType.TYPE_NUMBER_FLAG_DECIMAL:0));
        return field;
    }

    private double profileDecimal(EditText field) {
        try {
            double number=Double.parseDouble(value(field).replace(',','.'));
            return Double.isFinite(number)?number:0;
        } catch (NumberFormatException error) {
            return 0;
        }
    }

    private EditText profileOffset(LinearLayout form,int label,JSONObject profile,String key) {
        return profileLimit(form,getString(label),profile,key);
    }

    private EditText profileLimit(LinearLayout form,String label,JSONObject profile,String key) {
        EditText field=input(form,label,"",profile==null?"":profile.optString(key),false);
        field.setKeyListener(android.text.method.DigitsKeyListener.getInstance("0123456789-.,"));
        field.setRawInputType(InputType.TYPE_CLASS_NUMBER|InputType.TYPE_NUMBER_FLAG_DECIMAL|InputType.TYPE_NUMBER_FLAG_SIGNED);
        return field;
    }

    private double profileOffsetValue(EditText field) {
        String entry=value(field);
        if (entry.isEmpty()) return 0;
        try {
            return Double.parseDouble(entry.replace(',','.'));
        } catch (NumberFormatException error) {
            return Double.NaN;
        }
    }

    private Spinner profileChoice(LinearLayout parent,int label,String[] values,String current,int... titles) {
        parent.addView(text(getString(label),13,MUTED,true));
        Spinner chooser=new Spinner(this);
        ArrayList<String> labels=new ArrayList<>();
        for (int title:titles) labels.add(getString(title));
        ArrayAdapter<String> options=new ArrayAdapter<>(this,android.R.layout.simple_spinner_item,labels);
        options.setDropDownViewResource(android.R.layout.simple_spinner_dropdown_item);
        chooser.setAdapter(options);
        chooser.setSelection(Math.max(0,Arrays.asList(values).indexOf(current)));
        parent.addView(chooser,new LinearLayout.LayoutParams(-1,dp(46)));
        return chooser;
    }

    private void renamePrinter(JSONObject item) {
        boolean mode=useRemote;
        String id=item.optString("id");
        EditText input=new EditText(this);
        input.setSingleLine(true);
        input.setText(item.optString("name"));
        input.selectAll();
        AlertDialog dialog=new AlertDialog.Builder(this).setTitle(R.string.rename_printer).setView(input)
                .setNegativeButton(R.string.tilbake,null).setPositiveButton(R.string.lagre,null).create();
        dialog.setOnShowListener(ignored -> dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener(view -> {
            String name=input.getText().toString().trim();
            if (name.isEmpty() || name.codePointCount(0,name.length())>100) {
                input.setError(getString(R.string.printer_name_required));
                return;
            }
            dialog.dismiss();
            operation(getString(R.string.lagre),() -> call(mode,"rename",id,json("name",name)), value -> showPrinters());
        }));
        dialog.show();
    }

    private void removePrinter(JSONObject item) {
        boolean mode = useRemote;
        confirm((getString(R.string.fjern)+" ") + item.optString("name"), getString(R.string.skriveren_fjernes_fra_listen),() ->
                operation(getString(R.string.fjerner_skriver),() -> call(mode,"remove",item.optString("id"),null),
                        result -> {
                            if (printerId.equals(item.optString("id"))) {
                                printerId="";
                                stopService(new Intent(this,PrintMonitorService.class));
                            }
                            showPrinters();
                        }));
    }
    private void discover() {
        scaffold("discover",modeName(),getString(R.string.sok_etter_skrivere),this::showPrinters);
        paragraph(body,getString(R.string.leter_etter_cc1_klipper_og_octoprint));
        boolean mode = useRemote;
        long token = page;
        async(() -> new JSONArray(mode ? call(true,"discover","",null) : local.discover(lanAddresses())), list -> {
            if (page != token) return;
            body.removeAllViews();
            if (list.length()==0) {
                paragraph(body,getString(R.string.fant_ingen_skrivere_kontroller_at_skriveren_er));
                space(body,10);
            }
            for (int i=0;i<list.length();i++) {
                JSONObject item = list.optJSONObject(i);
                if (item != null) full(body,item.optString("name")+"  ·  "+item.optString("address"),
                        false,() -> {
                            if ("marlin".equals(item.optString("kind"))) beginUSBPair(item.optString("address"),item.optString("name"));
                            else add(item);
                        });
            }
            full(body,getString(R.string.usb_printer_add),false,this::addUSBManually);
            full(body,getString(R.string.oppgi_ip_manuelt),true,() -> add(new JSONObject()));
        }, e -> { if (page == token) { body.removeAllViews(); paragraph(body,message(e));
            full(body,getString(R.string.oppgi_ip_manuelt),true,() -> add(new JSONObject())); } });
    }
    private String lanAddresses() {
        ConnectivityManager manager = getSystemService(ConnectivityManager.class);
        ArrayList<String> addresses = new ArrayList<>();
        if (manager == null) return "";
        for (Network network : manager.getAllNetworks()) {
            NetworkCapabilities caps = manager.getNetworkCapabilities(network);
            LinkProperties links = manager.getLinkProperties(network);
            if (caps == null || links == null || (!caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI)
                    && !caps.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET))) continue;
            for (LinkAddress address : links.getLinkAddresses()) {
                if (address.getAddress() instanceof java.net.Inet4Address) addresses.add(address.toString());
            }
        }
        return String.join(",", addresses);
    }

    private void addUSBManually() {
        scaffold("add",modeName(),getString(R.string.usb_printer_add),this::showPrinters);
        LinearLayout form=card(body);
        EditText address=input(form,getString(R.string.ip_adresse),"192.168.1.148","",false);
        EditText name=input(form,getString(R.string.visningsnavn),getString(R.string.valgfritt),"",false);
        full(form,getString(R.string.koble_til),true,() -> beginUSBPair(value(address),value(name)));
    }

    private void beginUSBPair(String address,String name) {
        final boolean mode=useRemote;
        operation(getString(R.string.kobler_til_skriver),() -> new JSONObject(call(mode,"usb_pair_start","",
                json("address",address,"name",name,"label","Centauri3D Android"))),request -> {
            scaffold("add",modeName(),getString(R.string.usb_printer_add),this::showPrinters);
            paragraph(body,getString(R.string.usb_printer_approve));
            String host=Uri.parse(request.optString("address")).getHost();
            if (host!=null && !host.isEmpty()) {
                Uri node=new Uri.Builder().scheme("https").encodedAuthority(host+":8554").path("/admin/usb").build();
                full(body,getString(R.string.usb_printer_open_node),true,() -> {
                    Intent open=new Intent(Intent.ACTION_VIEW,node);
                    if (open.resolveActivity(getPackageManager())!=null) startActivity(open);
                });
            }
            pollUSBPair(mode,request.getString("id"),page);
        });
    }

    private void pollUSBPair(boolean mode,String id,long currentPage) {
        if (page!=currentPage || isFinishing() || isDestroyed()) return;
        async(() -> new JSONObject(call(mode,"usb_pair_status",id,null)),result -> {
            if (page!=currentPage) return;
            switch (result.optString("state")) {
                case "approved": finishAddingPrinter(result.getJSONObject("printer")); break;
                case "denied": showError(getString(R.string.usb_printer_denied)); break;
                default: timer.postDelayed(() -> pollUSBPair(mode,id,currentPage),2000);
            }
        },error -> { if (page==currentPage) showError(message(error)); });
    }

    private void add(JSONObject found) {
        scaffold("add",modeName(),getString(R.string.legg_til_skriver),this::showPrinters);
        LinearLayout c = card(body);
        EditText address = input(c,getString(R.string.ip_adresse),"192.168.1.110",found.optString("address"),false);
        EditText name = input(c,getString(R.string.visningsnavn),getString(R.string.valgfritt),found.optString("name"),false);
        String[] labels = {getString(R.string.oppdag_automatisk),"Centauri Carbon 1","Klipper / Moonraker","OctoPrint",getString(R.string.reprap_beta)};
        String[] values = {"auto","cc1","moonraker","octoprint","reprap"};
        c.addView(text(getString(R.string.skrivertype),13,MUTED,true));
        Spinner kind = new Spinner(this);
        ArrayAdapter<String> choices = new ArrayAdapter<>(this,android.R.layout.simple_spinner_item,labels);
        choices.setDropDownViewResource(android.R.layout.simple_spinner_dropdown_item);
        kind.setAdapter(choices);
        for (int i=1;i<values.length;i++) if (values[i].equals(found.optString("kind"))) kind.setSelection(i);
        c.addView(kind,new LinearLayout.LayoutParams(-1,dp(46)));
        EditText key = input(c,getString(R.string.printer_access_key),getString(R.string.hvis_skriveren_krever_det),"",true);
        EditText camera = input(c,getString(R.string.kamerasti),getString(R.string.valgfritt_f_eks_webcam_action_snapshot),"",false);

        TextView testResult=text("",14,MUTED,false);
        full(c,getString(R.string.wizard_test_connection),false,() -> {
            JSONObject data=json("kind",values[kind.getSelectedItemPosition()],"address",value(address),
                    "name",value(name),"key",value(key),"camera",value(camera));
            boolean mode=useRemote;
            testResult.setText("");
            operation(getString(R.string.kobler_til_skriver),() -> new JSONObject(call(mode,"probe","",data)),report ->
                    testResult.setText(model(report.optString("kind"))+" · "+stateLabel(report.optString("state"))));
        });
        c.addView(testResult);
        full(c,getString(R.string.koble_til),true,() -> {
            JSONObject data = json("kind",values[kind.getSelectedItemPosition()],"address",value(address),
                    "name",value(name),"key",value(key),"camera",value(camera));
            boolean mode = useRemote;
            operation(getString(R.string.kobler_til_skriver),() -> new JSONObject(call(mode,"add","",data)),this::finishAddingPrinter);
        });
    }

    private void dashboard(String section) {
        scaffold(section,modeName(),printer.optString("name",getString(R.string.skriver)),
                section.equals("overview")?this::showPrinters:() -> dashboard("overview"));
        linkStatus = text("",12,MUTED,true);
        linkStatus.setPadding(dp(16),0,dp(16),dp(6));
        LinearLayout details=row();
        details.addView(linkStatus,new LinearLayout.LayoutParams(0,-2,1));
        if (section.equals("overview") && useRemote && remote!=null && status.optBoolean("printer_power")) {
            Button power=button("⏻",false,this::printerPower);
            power.setContentDescription(getString(R.string.printer_power));
            details.addView(power,new LinearLayout.LayoutParams(dp(48),-2));
        }
        if (section.equals("overview")) {
            Button arrange=button(editingTiles?getString(R.string.ferdig):getString(R.string.flytt_fliser),false,() -> {
                editingTiles=!editingTiles;
                dashboard("overview");
            });
            LinearLayout.LayoutParams size=new LinearLayout.LayoutParams(-2,-2);
            size.rightMargin=dp(16);
            details.addView(arrange,size);
        }
        root.addView(details,1);
        LinearLayout nav = row();
        nav.setPadding(dp(12),dp(6),dp(12),dp(8));
        tile(nav,getString(R.string.oversikt),section.equals("overview"),() -> dashboard("overview"));
        if (cap("files")) tile(nav,getString(R.string.filer),section.equals("files"),() -> dashboard("files"));
        if (cap("motion") || cap("fan") || cap("speed") || cap("light") || cap("emergency") || keys(status.optJSONObject("heaters"))>0)
            tile(nav,getString(R.string.styring),section.equals("control"),() -> dashboard("control"));
        if (useRemote && remote!=null) {
            if (section.equals("slicer")) {
                tile(nav,getString(R.string.slicer_title),true,() -> {});
            } else {
                final long view=page;
                final String id=printerId;
                final Remote connection=remote;
                async(() -> new JSONObject(connection.slicer(id)).optBoolean("enabled"), enabled -> {
                    if (view==page && connection==remote && enabled)
                        tile(nav,getString(R.string.slicer_title),false,() -> dashboard("slicer"));
                }, e -> {});
            }
        }
        bottomNav=nav;
        root.addView(nav);
        updateLink();
        switch (section) {
            case "overview": renderOverview(); break;
            case "control": renderControl(); break;
            case "files": loadFiles(); break;
            case "slicer": loadSlicer(); break;
            case "canvas": loadCanvas(); break;
            case "history": loadHistory(); break;
            case "timelapses": loadTimelapses(); break;
            case "camera": openCamera(); break;
            case "octoprint": loadOctoPrint(); break;
            default: break;
        }
    }
    private void updateLink() {
        if (linkStatus==null) return;
        String version = status.optString("firmware","");
        linkStatus.setText(model(printer.optString("kind"))+(version.isEmpty() ? "" : "  ·  "+version));
    }
    private boolean cap(String key) {
        JSONObject caps = status.optJSONObject("caps");
        return caps != null && caps.optBoolean(key);
    }
    private int keys(JSONObject object) { return object==null ? 0 : object.length(); }
    private boolean idle() { return status.optString("state").equals("idle"); }
    private void refresh(boolean first) {
        if ((!screen.equals("overview")&&!screen.equals("control")) || printerId.isEmpty() || busy || refreshing) return;
        refreshing = true;
        long token=page;
        boolean mode=useRemote;
        String id=printerId;
        async(() -> new JSONObject(call(mode,"status",id,null)), next -> {
            refreshing=false;
            if (token!=page) return;
            String previous = serialConnectionDetails();
            String previousState = status.optString("state");
            JSONObject before = status.optJSONObject("caps");
            boolean changedTools=status.optBoolean("printer_power")!=next.optBoolean("printer_power")
                    || status.optBoolean("octoprint_management")!=next.optBoolean("octoprint_management");
            status = next;
            startPrintMonitor(next);
            boolean recovered=!connectionNote.isEmpty();
            connectionNote = "";
            if (first || recovered) diagnostics.event("Skriverstatus mottatt");
            JSONObject after = status.optJSONObject("caps");
            if (first || changedTools || before==null || (after!=null && !before.toString().equals(after.toString()))) {
                dashboard(screen);
            } else {
                updateLink();
                if (screen.equals("overview")) {
                    if (!editingTiles && !draggingTile) {
                        if (!overviewLayout.equals(overviewStructure())) renderOverview();
                        else for (Runnable update:overviewUpdates) update.run();
                    }
                } else if (!previousState.equals(status.optString("state")) || !previous.equals(serialConnectionDetails())) renderControl();
                else for (Runnable update:controlRefresh) update.run();
            }
        }, e -> {
            refreshing=false;
            if (token!=page) return;
            if (connectionNote.isEmpty()) {
                diagnostics.error("Skriverstatus: tilkoblingen ble brutt",e);
                status=new JSONObject();
                connectionNote=message(e);
                dashboard("overview");
            }
        });
    }
    private String stateLabel(String state) {
        switch(state) {
            case "idle":return getString(R.string.klar);
            case "printing":return getString(R.string.skriver_ut);
            case "paused":return getString(R.string.pa_pause);
            case "busy":return getString(R.string.arbeider_112);
            case "offline":return getString(R.string.frakoblet);
            case "complete":case "completed":return getString(R.string.fullfort);
            case "cancelled":return getString(R.string.avbrutt);
            case "error":return getString(R.string.skriverfeil);
            default:return getString(R.string.venter_pa_status);
        }
    }
    private String duration(double seconds) {
        if (!Double.isFinite(seconds) || seconds < 0) return "—";
        int minutes = (int)(seconds/60);
        return minutes>=60 ? getString(R.string.duration_hours,minutes/60,minutes%60) : getString(R.string.duration_minutes,minutes);
    }
    private String display(JSONObject obj,String key) {
        return obj==null || obj.isNull(key) ? "" : obj.optString(key,"");
    }
    private String overviewStructure() {
        JSONObject temps=status.optJSONObject("temps");
        String sensors=keys(temps)>0?String.join(",",orderedTemperatures(temps)):"";
        return status.optString("state")+"|"+sensors+"|"+hasTelemetry()+"|"+activeModelFile()+"|"+serialConnectionDetails();
    }
    private boolean hasTelemetry() {
        return keys(status.optJSONObject("fans"))>0 || keys(status.optJSONObject("sensors"))>0
                || !display(status,"position").isEmpty() || !display(status,"speed").isEmpty()
                || status.optJSONObject("light")!=null;
    }
    private String activeModelFile() {
        String state=status.optString("state");
        if (!state.equals("printing") && !state.equals("paused") && !state.equals("busy")) return "";
        String name=display(status,"filename");
        return cc1() && name.startsWith("/local/")?name.substring(7):name;
    }

    private void addActiveModelImage(LinearLayout tile,String name) {
        final long view=page;
        final String id=printerId;
        final Remote connection=useRemote?remote:null;
        final Local localConnection=local;
        ImageView picture=previewPicture();
        picture.setVisibility(View.GONE);
        tile.addView(picture,new LinearLayout.LayoutParams(-1,dp(142)));
        async(() -> decodeFilePreview(connection!=null?connection.filePreview(id,name):localConnection.filePreview(id,name),512),
            bitmap -> {
                if (page!=view || !picture.isAttachedToWindow() || !name.equals(activeModelFile()) || bitmap==null) return;
                picture.setImageBitmap(bitmap);
                picture.setVisibility(View.VISIBLE);
                picture.setOnClickListener(v -> showFilePreview(name,bitmap));
            }, error -> {});
    }

    private void showText(TextView view,String value) {
        if (!android.text.TextUtils.equals(view.getText(),value)) view.setText(value);
        view.setVisibility(value.isEmpty()?View.GONE:View.VISIBLE);
    }
    private String serialConnectionDetails() {
        JSONObject connection = status.optJSONObject("usb_connection");
        return connection == null ? "" : connection.toString();
    }

    private void printerPower() {
        Remote connection=remote;
        String id=printerId;
        if (connection==null || id.isEmpty() || busy) return;
        boolean idle=idle();
        String[] options=idle ? new String[]{getString(R.string.printer_power_on),getString(R.string.printer_power_off)}
                : new String[]{getString(R.string.printer_power_on)};
        new AlertDialog.Builder(this).setTitle(R.string.printer_power).setItems(options,(dialog,index) -> {
            boolean on=index==0;
            Runnable send=() -> {
                if (connection!=remote || !id.equals(printerId)) return;
                operation(getString(R.string.printer_power),() -> {
                    connection.printerPower(id,on);
                    return true;
                }, done -> {
                    Toast.makeText(this,R.string.printer_power_sent,Toast.LENGTH_LONG).show();
                    refresh(false);
                });
            };
            if (on) send.run();
            else confirm(getString(R.string.printer_power_off),printer.optString("name"),send);
        }).show();
    }

    private void addSerialConnectionCard() {
        if (!status.optBoolean("usb_reconnect")) return;
        JSONObject connection = status.optJSONObject("usb_connection");
        boolean connecting = connection != null && connection.optBoolean("active");
        boolean connected=status.optString("state").equals("idle");
        if (!connecting && !connected && !status.optString("state").equals("offline")) return;
        LinearLayout panel = card(body);
        label(panel,getString(R.string.serial_connection_heading));
        if (connecting) {
            paragraph(panel,getString(R.string.kobler_til_skriver));
            return;
        }
        if (connection != null && !connection.optString("error").isEmpty()) {
            paragraph(panel,BackendMessages.render(this,connection.optString("error")));
        }
        final boolean mode = useRemote;
        final String id = printerId;
        if (connected) {
            full(panel,getString(R.string.disconnect_usb),false,() ->
                    operation(getString(R.string.disconnect_usb),
                            () -> call(mode,"disconnect-serial",id,null), result -> refresh(false)));
        } else {
            full(panel,getString(R.string.koble_til),true,() ->
                    operation(getString(R.string.kobler_til_skriver),
                            () -> call(mode,"connect-serial",id,null), result -> refresh(false)));
        }
    }

    private void renderOverview() {
        overviewLayout=overviewStructure();
        overviewUpdates.clear();
        int y=scroll.getScrollY();
        View previousFocus=body.findFocus();
        Object focusTag=previousFocus==null?null:previousFocus.getTag();
        body.removeAllViews();
        image=null;
        notice=null;
        if (!connectionNote.isEmpty()) {
            body.addView(text(connectionNote,14,RED,true));
            space(body,8);
            full(body,getString(R.string.prov_igjen),true,() -> refresh(true));
            return;
        }
        addSerialConnectionCard();
        boolean compact = tileColumnCount()==2;
        if (editingTiles) {
            paragraph(body,getString(R.string.hold_inne_og_dra_en_flis_eller));
            space(body,10);
        }
        LinearLayout left=body, right=body;
        if (compact && status.length()>0) {
            LinearLayout split=row();
            split.setGravity(Gravity.TOP);
            left=column(); right=column();
            split.addView(left,new LinearLayout.LayoutParams(0,-2,1));
            LinearLayout.LayoutParams p=new LinearLayout.LayoutParams(0,-2,1);
            p.leftMargin=dp(8);
            split.addView(right,p);
            body.addView(split);
        }
        HashMap<String,LinearLayout> tiles=new HashMap<>();
        LinearLayout job=overviewTile(tiles,"job",getString(R.string.utskrift));
        monitorSwitch=new Switch(this);
        monitorSwitch.setText(getString(R.string.utskriftsvarsler));
        monitorSwitch.setTextColor(TEXT);
        monitorSwitch.setThumbTintList(toggleColors());
        monitorSwitch.setMinHeight(dp(44));
        monitorSwitch.setChecked(monitorEnabled());
        monitorSwitch.setOnClickListener(view -> {
            boolean enabled=monitorSwitch.isChecked();
            prefs.edit().putBoolean(PrintMonitorService.ENABLED,enabled).apply();
            if (!enabled) stopService(new Intent(this,PrintMonitorService.class));
            else if (hasNotificationPermission()) startPrintMonitor(status);
            else {
                monitorSwitch.setChecked(false);
                requestPrintNotifications();
            }
        });
        job.addView(monitorSwitch);
        if (useRemote && remote!=null) {
            JSONObject selected=printer;
            full(job,getString(R.string.failure_settings_title),false,() -> showFailureSettings(selected,() -> dashboard("overview")));
        }
        String state=status.optString("state");
        TextView stateView=text(stateLabel(state),13,state.equals("error") ? RED : GREEN,true);
        job.addView(stateView);
        space(job,5);
        TextView file=text("",compact?16:20,TEXT,true);
        file.setMaxLines(2);
        file.setEllipsize(android.text.TextUtils.TruncateAt.END);
        job.addView(file);
        LinearLayout stats=column();
        space(stats,9);
        TextView percent=text("",compact?22:35,TEXT,true);
        stats.addView(percent);
        ProgressBar bar=progressBar();
        stats.addView(bar,new LinearLayout.LayoutParams(-1,dp(12)));
        TextView remaining=text("",14,MUTED,false);
        TextView layers=text("",14,MUTED,false);
        stats.addView(remaining);
        stats.addView(layers);
        job.addView(stats);
        TextView warning=text("",13,RED,true);
        job.addView(warning);
        overviewUpdates.add(() -> {
            showText(file,idle()?getString(R.string.ingen_aktiv_utskrift):display(status,"filename"));
            double progress=status.optDouble("progress");
            boolean active=!idle()&&Double.isFinite(progress);
            stats.setVisibility(active?View.VISIBLE:View.GONE);
            if (active) {
                showText(percent,String.format(getResources().getConfiguration().getLocales().get(0),"%.0f %%",progress));
                bar.setProgress((int)Math.round(Math.max(0,Math.min(100,progress))));
                String remain=duration(status.optDouble("remaining"));
                showText(remaining,remain.equals("—")?"":getString(status.optBoolean("remaining_estimated")?R.string.remaining_estimate:R.string.remaining_time,remain));
                String layer=display(status,"layer"), total=display(status,"layers");
                showText(layers,layer.isEmpty()||total.isEmpty()?"":getString(R.string.layer_count,layer,total));
            }
            showText(warning,BackendMessages.render(this,display(status,"warning")));
        });
        if (cap("printControl") && (state.equals("printing")||state.equals("paused")||state.equals("busy"))) {
            space(job,8);
            LinearLayout controls=row();
            if (state.equals("printing")) tile(controls,getString(R.string.pause),true,() -> action(json("command","pause")));
            if (state.equals("paused")) tile(controls,getString(R.string.fortsett),true,() -> confirm(getString(R.string.fortsett_utskrift),getString(R.string.skriveren_begynner_a_bevege_seg_igjen),() -> action(json("command","resume"))));
            tile(controls,getString(R.string.avbryt),false,this::cancelPrint);
            job.addView(controls);
        }
        String activeModel=activeModelFile();
        if (!activeModel.isEmpty() || editingTiles) {
            LinearLayout model=overviewTile(tiles,"model",getString(R.string.overview_active_model));
            label(model,getString(R.string.overview_active_model));
            if (!activeModel.isEmpty()) {
                paragraph(model,activeModel.substring(activeModel.lastIndexOf('/')+1));
                if (!editingTiles) addActiveModelImage(model,activeModel);
            }
        }
        JSONObject temps=status.optJSONObject("temps");
        if (keys(temps)>0) {
            LinearLayout c=overviewTile(tiles,"temps",getString(R.string.temperatur));
            label(c,getString(R.string.heading_temperatur));
            for (String name : orderedTemperatures(temps)) {
                LinearLayout r=row();
                TextView temperatureLabel=text(temperatureLabel(name),compact?12:14,MUTED,false);
                temperatureLabel.setGravity(Gravity.CENTER_VERTICAL);
                r.addView(temperatureLabel,new LinearLayout.LayoutParams(0,dp(32),1));
                TextView degrees=text("",compact?14:17,TEXT,true);
                r.addView(degrees);
                overviewUpdates.add(() -> {
                    JSONObject current=status.optJSONObject("temps");
                    JSONObject v=current==null?null:current.optJSONObject(name);
                    if (v==null) return;
                    double target=v.optDouble("target");
                    String line=String.format(getResources().getConfiguration().getLocales().get(0),"%.0f °C",v.optDouble("actual"));
                    if (Double.isFinite(target)&&target>0&&!compact)
                        line+=String.format(getResources().getConfiguration().getLocales().get(0),"  →  %.0f °C",target);
                    showText(degrees,line);
                });
                c.addView(r);
            }
        }
        if (cap("camera")) {
            LinearLayout c=overviewTile(tiles,"camera",getString(R.string.kamera));
            if (editingTiles) {
                paragraph(c,getString(R.string.kameraforhandsvisning));
            } else {
                LinearLayout heading=row();
                heading.addView(text(getString(R.string.kamera),15,TEXT,true),new LinearLayout.LayoutParams(0,-2,1));
                Button open=button(getString(R.string.apne),false,() -> dashboard("camera"));
                heading.addView(open);
                c.addView(heading);
                if (prefs.getBoolean("cameraPreview",true)) {
                    space(c,6);
                    cameraImage(c,true);
                }
            }
        }
        boolean octoManagement=useRemote && remote!=null && status.optBoolean("octoprint_management");
        if (cap("canvas") || cap("history") || cap("timelapse") || octoManagement) {
            LinearLayout c=overviewTile(tiles,"tools",getString(R.string.snarveier));
            LinearLayout actions=row();
            if (cap("canvas")) tile(actions,"CANVAS",false,() -> dashboard("canvas"));
            if (cap("history")) tile(actions,getString(R.string.historikk),false,() -> dashboard("history"));
            c.addView(actions);
            if (cap("timelapse")) full(c,getString(R.string.tidsforlop),false,() -> dashboard("timelapses"));
            if (octoManagement) full(c,getString(R.string.octo_plugins),false,() -> dashboard("octoprint"));
        }
        if (hasTelemetry()) {
            LinearLayout telemetry=overviewTile(tiles,"telemetry",getString(R.string.skriverdata));
            label(telemetry,getString(R.string.heading_skriverdata));
            TextView values=text("",14,MUTED,false);
            telemetry.addView(values);
            overviewUpdates.add(() -> showText(values,telemetryText()));
        }
        for (Runnable update:overviewUpdates) update.run();
        ArrayList<String> order=dashboardOrder();
        order.removeIf(key -> !tiles.containsKey(key));
        for (int index=0;index<order.size();index++) {
            String key=order.get(index);
            LinearLayout parent=index%2==0?left:right;
            LinearLayout holder=card(parent);
            LinearLayout content=tiles.get(key);
            if (editingTiles) addTileHandle(holder,key,index,order,String.valueOf(content.getTag()));
            else holder.addView(content);
        }
        scroll.setOnScrollChangeListener((v,x,top,oldX,oldY) -> updatePreview());
        scroll.post(() -> {
            if (!screen.equals("overview")) return;
            scroll.scrollTo(0,y);
            updatePreview();
            if (focusTag!=null) {
                View focus=body.findViewWithTag(focusTag);
                if (focus!=null) focus.requestFocus();
            }
        });
    }
    private String telemetryText() {
        ArrayList<String> lines=new ArrayList<>();
        String speed=display(status,"speed");
        if (!speed.isEmpty()) lines.add((getString(R.string.hastighet)+"  ")+speed+" %");
        String position=display(status,"position");
        if (!position.isEmpty()) lines.add((getString(R.string.posisjon)+"  ")+position);
        JSONObject light=status.optJSONObject("light");
        if (light!=null && light.has("SecondLight")) lines.add((getString(R.string.lys)+"  ")+(lightOn()?getString(R.string.pa):getString(R.string.av)));
        JSONObject fans=status.optJSONObject("fans");
        if (fans!=null) for (Iterator<String> it=fans.keys();it.hasNext();) {
            String key=it.next();
            lines.add(fanName(key)+"  "+Math.round(fans.optDouble(key))+" %");
        }
        JSONObject sensors=status.optJSONObject("sensors");
        if (sensors!=null) for (Iterator<String> it=sensors.keys();it.hasNext();) {
            String key=it.next();
            lines.add(key+"  "+(sensors.optBoolean(key)?getString(R.string.filament_registrert):getString(R.string.ingen_filament)));
        }
        return String.join("\n",lines);
    }

    private LinearLayout overviewTile(HashMap<String,LinearLayout> tiles,String key,String name) {
        LinearLayout content=column();
        content.setTag(name);
        tiles.put(key,content);
        return content;
    }

    private static final String DEFAULT_TILES="job,model,camera,temps,tools,telemetry";
    private String tilesKey() { return "tiles."+(useRemote?"remote.":"local.")+printerId; }
    private ArrayList<String> dashboardOrder() {
        ArrayList<String> order=new ArrayList<>();
        ArrayList<String> available=new ArrayList<>(Arrays.asList(DEFAULT_TILES.split(",")));
        for (String key:prefs.getString(tilesKey(),DEFAULT_TILES).split(",")) {
            if (available.remove(key)) order.add(key);
        }
        order.addAll(available);
        return order;
    }
    private void moveOverviewTile(String source,String target) {
        if (source.equals(target)) return;
        ArrayList<String> order=dashboardOrder();
        int to=order.indexOf(target);
        if (to<0||!order.remove(source)) return;
        order.add(to,source);
        prefs.edit().putString(tilesKey(),String.join(",",order)).apply();
        renderOverview();
    }
    private void addTileHandle(LinearLayout holder,String key,int index,ArrayList<String> order,String title) {
        LinearLayout handle=row();
        LinearLayout contentTitle=column();
        TextView name=text(title,13,GREEN,true);
        name.setContentDescription((getString(R.string.hold_inne_og_dra)+" ")+name.getText());
        name.setGravity(Gravity.CENTER_VERTICAL);
        contentTitle.addView(name,new LinearLayout.LayoutParams(-1,-1));
        handle.addView(contentTitle,new LinearLayout.LayoutParams(0,dp(46),1));
        for (int delta:new int[]{-1,1}) {
            int destination=index+delta;
            Button arrow=button(delta<0?"↑":"↓",false,() -> moveOverviewTile(key,order.get(destination)));
            arrow.setContentDescription(delta<0?getString(R.string.flytt_en_plass_tidligere):getString(R.string.flytt_en_plass_senere));
            arrow.setEnabled(destination>=0&&destination<order.size());
            arrow.setAlpha(arrow.isEnabled()?1f:.4f);
            LinearLayout.LayoutParams size=new LinearLayout.LayoutParams(dp(40),-2);
            size.leftMargin=dp(4);
            handle.addView(arrow,size);
        }
        name.setOnLongClickListener(v -> {
            draggingTile=true;
            boolean started=holder.startDragAndDrop(ClipData.newPlainText("flis",key),
                    new View.DragShadowBuilder(holder),key,0);
            if (!started) draggingTile=false;
            return started;
        });
        holder.setOnDragListener((view,event) -> {
            switch(event.getAction()) {
                case DragEvent.ACTION_DRAG_STARTED:return event.getLocalState() instanceof String;
                case DragEvent.ACTION_DRAG_ENTERED:view.setBackground(shape(PANEL,GREEN,17));return true;
                case DragEvent.ACTION_DRAG_EXITED:view.setBackground(shape(PANEL,EDGE,17));return true;
                case DragEvent.ACTION_DROP:
                    draggingTile=false;
                    moveOverviewTile((String)event.getLocalState(),key);
                    return true;
                case DragEvent.ACTION_DRAG_ENDED:
                    draggingTile=false;
                    view.setBackground(shape(PANEL,EDGE,17));
                    return true;
                default:return true;
            }
        });
        holder.addView(handle);
    }

    private ArrayList<String> orderedTemperatures(JSONObject temperatures) {
        ArrayList<String> names=new ArrayList<>();
        for (String name:new String[]{"Dyse","Byggeplate","Kammer"}) if (temperatures.has(name)) names.add(name);
        for (Iterator<String> i=temperatures.keys();i.hasNext();) { String name=i.next(); if (!names.contains(name)) names.add(name); }
        return names;
    }
    private String temperatureLabel(String name) {
        switch (name) {
            case "Dyse": return getString(R.string.dyse);
            case "Byggeplate": return getString(R.string.byggeplate);
            case "Kammer": return getString(R.string.kammer);
            default: return name;
        }
    }
    private String fanName(String name) {
        switch(name) {
            case "fan":case "ModelFan":return getString(R.string.delvifte);
            case "AuxiliaryFan":return getString(R.string.sidevifte);
            case "BoxFan":return getString(R.string.kammervifte);
            default:return name;
        }
    }
    private void cancelPrint() {
        confirm(getString(R.string.avbryt_utskrift),getString(R.string.utskriften_avsluttes_og_kan_ikke_fortsettes_fra),() -> action(json("command","cancel")));
    }

    private static final class SlicePick {
        String printer, machine="", process="", filament="", job="", file="";
        boolean embedded, arrange;
        Remote connection;
    }

    private static final class SliceDraft {
        final SlicePick owner;
        final String name;
        final File file;
        final BuildPlateView.Mesh mesh;
        final BuildPlateView.Pose pose=new BuildPlateView.Pose();
        String machine="";
        BuildPlateView.Bed bed;
        SliceDraft(SlicePick owner,String name,File file,BuildPlateView.Mesh mesh) {
            this.owner=owner; this.name=name; this.file=file; this.mesh=mesh;
        }
    }

    private void refreshSlicer() {
        final String id=printerId;
        final Remote connection=remote;
        final long view=page;
        if (connection==null || busy) return;
        if (!sliceTransfers.isEmpty() && !checkingSlicePrinter) {
            checkingSlicePrinter=true;
            async(() -> new JSONObject(connection.call("status",id,"")).optString("state"), state -> {
                checkingSlicePrinter=false;
                if (page==view && connection==remote) sliceAvailability(state.equals("idle"));
            }, error -> {
                checkingSlicePrinter=false;
                if (page==view && connection==remote) sliceAvailability(false);
            });
        }
        if (sliceStatus!=null && sliceStatus.optBoolean("busy") && !checkingSliceJob) {
            checkingSliceJob=true;
            async(() -> new JSONObject(connection.slicer(id)), next -> {
                checkingSliceJob=false;
                if (page==view && connection==remote && !next.optBoolean("busy")) renderSlicer(next);
            }, error -> checkingSliceJob=false);
        }
    }

    private void sliceAvailability(boolean idle) {
        slicePrinterIdle=idle;
        for (Button button:sliceTransfers) {
            button.setEnabled(idle);
            button.setAlpha(idle?1f:0.45f);
        }
    }

    private void loadSlicer() {
        long view=page;
        String id=printerId;
        Remote connection=remote;
        paragraph(body,getString(R.string.slicer_loading));
        async(() -> new JSONObject(connection.slicer(id)), value -> {
            if (page==view && connection==remote) renderSlicer(value);
        }, e -> {
            if (page==view) {
                body.removeAllViews();
                paragraph(body,getString(R.string.slicer_unavailable));
                full(body,getString(R.string.slicer_refresh),false,() -> dashboard("slicer"));
            }
        });
    }

    private void renderSlicer(JSONObject value) {
        sliceStatus=value;
        sliceViewer=null;
        sliceTransfers.clear();
        body.removeAllViews();
        if (!value.optBoolean("enabled")) {
            paragraph(body,getString(R.string.slicer_disabled));
            full(body,getString(R.string.slicer_refresh),false,() -> dashboard("slicer"));
            return;
        }
        if (value.optBoolean("low_ram"))
            paragraph(body,getString(R.string.slicer_low_ram,value.optInt("ram_mib")));
        if (!value.optBoolean("installed"))
            paragraph(body,getString(R.string.slicer_engine_missing));
        full(body,getString(R.string.slicer_import),false,() -> {
            SlicePick pick=newSlicePick();
            openSliceFile(pick,PICK_SLICE_PROFILE);
        });
        JSONObject job=value.optJSONObject("job");
        if (job!=null && job.optString("status").equals("done")) {
            LinearLayout result=card(body);
            label(result,getString(R.string.slicer_completed));
            paragraph(result,job.optString("name"));
            final String jobID=job.optString("id");
            JSONArray plates=job.optJSONArray("plates");
            if (plates!=null) for (int i=0;i<plates.length();i++) {
                String file=plates.optString(i);
                if (i==0) addSlicedPreview(result,jobID,file);
                else full(result,getString(R.string.slicer_show_preview,file),false,() -> openSlicedPreview(jobID,file));
                full(result,getString(R.string.slicer_download,file),false,() -> chooseSliceResult(jobID,file));
                if (cap("upload")) {
                    sliceTransfers.add(full(result,getString(R.string.slicer_send,file),false,
                            () -> sendSliceResult(newResult(jobID,file),false)));
                    if (cap("printControl")) sliceTransfers.add(full(result,getString(R.string.slicer_print,file),true,
                            () -> sendSliceResult(newResult(jobID,file),true)));
                }
            }
            full(result,getString(R.string.slicer_download,"3MF"),false,() -> chooseSliceResult(jobID,"result.3mf"));
            sliceAvailability(false);
            refreshSlicer();
        }
        if (job!=null && job.optString("status").equals("failed")) {
            label(body,getString(R.string.slicer_failed));
            paragraph(body,job.optString("error"));
        }
        if (value.optBoolean("busy")) {
            paragraph(body,getString(R.string.slicer_running));
            full(body,getString(R.string.slicer_refresh),false,() -> dashboard("slicer"));
            return;
        }
        JSONArray profiles=value.optJSONArray("profiles");
        ArrayList<String> machines=profileNames(profiles,"machine");
        ArrayList<String> processes=profileNames(profiles,"process");
        ArrayList<String> filaments=profileNames(profiles,"filament");
        if (machines.isEmpty()) {
            paragraph(body,getString(R.string.slicer_no_profiles));
            return;
        }
        if (!value.optBoolean("installed")) return;
        LinearLayout form=card(body);
        SliceDraft draft=sliceDraft!=null && sliceDraft.owner.connection==remote &&
                sliceDraft.owner.printer.equals(printerId)?sliceDraft:null;
        Spinner machine=sliceSpinner(form,R.string.slicer_machine,machines,"machine");
        Spinner process=sliceSpinner(form,R.string.slicer_process,processes,"process");
        Spinner filament=sliceSpinner(form,R.string.slicer_filament,filaments,"filament");
        CheckBox embedded=new CheckBox(this);
        embedded.setText(R.string.slicer_embedded);
        form.addView(embedded);
        embedded.setOnCheckedChangeListener((v,checked) -> { process.setEnabled(!checked); filament.setEnabled(!checked); });
        boolean isProject=draft!=null && draft.name.toLowerCase(Locale.ROOT).endsWith(".3mf");
        embedded.setVisibility(isProject?View.VISIBLE:View.GONE);
        embedded.setChecked(isProject);
        CheckBox arrange=new CheckBox(this);
        arrange.setText(R.string.slicer_arrange);
        arrange.setVisibility(draft!=null && draft.mesh==null?View.VISIBLE:View.GONE);
        form.addView(arrange);
        String printSettingsKey=sliceProfileKey("printSettings");
        full(form,getString(R.string.slicer_print_settings),false,() -> SlicePrintSettings.open(this,
                prefs.getString(printSettingsKey,"{}"), settings -> prefs.edit().putString(printSettingsKey,settings).apply()));
        full(form,getString(R.string.slicer_choose_model),false,() -> openSliceFile(newSlicePick(),PICK_SLICE_MODEL));
        if (draft==null) return;

        label(form,draft.name);
        LinearLayout preview=column();
        form.addView(preview);
        Runnable showBed=() -> {
            if (draft.mesh!=null) loadSliceBed(preview,draft,profileSelection(machine,machines));
        };
        machine.setOnItemSelectedListener(sliceSelectionListener(machine,machines,"machine",showBed));
        full(form,getString(R.string.slicer_slice),true,() -> {
            SlicePick pick=newSlicePick();
            pick.machine=profileSelection(machine,machines);
            pick.process=profileSelection(process,processes);
            pick.filament=profileSelection(filament,filaments);
            pick.embedded=embedded.isChecked();
            pick.arrange=arrange.isChecked();
            if (pick.machine.isEmpty() || (!pick.embedded && (pick.process.isEmpty() || pick.filament.isEmpty()))) {
                showError(getString(R.string.slicer_select_profiles));
                return;
            }
            if (isProject && !pick.embedded) {
                showError(getString(R.string.slicer_project_mode));
                return;
            }
            if (draft.mesh!=null && (draft.bed==null || !draft.machine.equals(pick.machine))) {
                showError(getString(R.string.slicer_bed_loading));
                return;
            }
            String placement="";
            if (draft.bed!=null && draft.bed.actual) {
                BuildPlateView.Pose pose=draft.pose;
                JSONArray rotation=new JSONArray(Arrays.asList(pose.angle[0],pose.angle[1],pose.angle[2]));
                placement=json("x",pose.x,"y",pose.y,"rotation",rotation).toString();
            }
            final String transform=placement;
            String settings=prefs.getString(printSettingsKey,"{}");
            operation(getString(R.string.slicer_loading),() -> new JSONObject(pick.connection.startConfiguredSlice(
                    pick.printer,draft.name,draft.file.getAbsolutePath(),pick.machine,pick.process,pick.filament,
                    pick.embedded,pick.arrange,transform,settings)),this::renderSlicer);
        });
    }

    private ImageView previewPicture() {
        ImageView picture=new ImageView(this);
        picture.setScaleType(ImageView.ScaleType.FIT_CENTER);
        return picture;
    }

    private void addSlicedPreview(LinearLayout parent,String job,String file) {
        long view=page;
        SlicePick pick=newResult(job,file);
        LinearLayout panel=column();
        parent.addView(panel);
        TextView progress=text(getString(R.string.slicer_rendering_preview),13,MUTED,false);
        panel.addView(progress);
        async(() -> getSlicedPreview(pick),bitmap -> {
            if (page!=view || !panel.isAttachedToWindow()) return;
            panel.removeAllViews();
            ImageView picture=previewPicture();
            picture.setImageBitmap(bitmap);
            picture.setContentDescription(getString(R.string.slicer_show_preview,file));
            picture.setOnClickListener(v -> showFilePreview(file,bitmap));
            panel.addView(picture,new LinearLayout.LayoutParams(-1,dp(174)));
            paragraph(panel,getString(R.string.slicer_preview_legend));
        },error -> {
            if (page!=view || !panel.isAttachedToWindow()) return;
            panel.removeAllViews();
            full(panel,getString(R.string.slicer_show_preview,file),false,() -> openSlicedPreview(job,file));
        });
    }

    private Bitmap getSlicedPreview(SlicePick pick) throws Exception {
        Bitmap bitmap=decodeFilePreview(pick.connection.slicePreview(pick.printer,pick.job,pick.file),768);
        if (bitmap==null) throw new IllegalStateException(getString(R.string.slicer_preview_error));
        return bitmap;
    }

    private void openSlicedPreview(String job,String file) {
        SlicePick pick=newResult(job,file);
        operation(getString(R.string.slicer_rendering_preview),() -> getSlicedPreview(pick),bitmap -> {
            LinearLayout content=column();
            ImageView picture=previewPicture();
            picture.setImageBitmap(bitmap);
            content.addView(picture,new LinearLayout.LayoutParams(-1,dp(236)));
            paragraph(content,getString(R.string.slicer_preview_legend));
            new AlertDialog.Builder(this).setTitle(file).setView(content).setPositiveButton(android.R.string.ok,null).show();
        });
    }

    private void loadSliceBed(LinearLayout preview,SliceDraft draft,String machine) {
        long view=page;
        sliceViewer=null;
        preview.removeAllViews();
        if (machine.isEmpty()) {
            draft.bed=null;
            paragraph(preview,getString(R.string.slicer_select_machine));
            return;
        }
        if (machine.equals(draft.machine) && draft.bed!=null) {
            showSliceBed(preview,draft);
            return;
        }
        draft.bed=null;
        draft.machine=machine;
        paragraph(preview,getString(R.string.slicer_bed_loading));
        async(() -> {
            JSONObject asset=new JSONObject(draft.owner.connection.sliceBed(draft.owner.printer,machine));
            BuildPlateView.Mesh bedMesh=null;
            String model=asset.optString("model");
            if (!model.isEmpty()) {
                File file=File.createTempFile("slicer-bed-",".stl",getCacheDir());
                try {
                    try (OutputStream output=new FileOutputStream(file)) {
                        output.write(android.util.Base64.decode(model,android.util.Base64.DEFAULT));
                    }
                    bedMesh=new BuildPlateView.Mesh(Mobile.modelMesh(file.getAbsolutePath()));
                } catch (Exception error) {
                    diagnostics.error("Byggeplate",error);
                } finally { file.delete(); }
            }
            return new BuildPlateView.Bed(asset.optJSONArray("outline"),bedMesh);
        }, bed -> {
            if (page!=view || draft!=sliceDraft || !machine.equals(draft.machine) || preview.getParent()==null ||
                    !preview.isAttachedToWindow()) return;
            draft.bed=bed;
            draft.pose.reset(bed);
            showSliceBed(preview,draft);
        }, error -> {
            if (page==view && draft==sliceDraft && machine.equals(draft.machine) && preview.isAttachedToWindow()) {
                preview.removeAllViews();
                paragraph(preview,message(error));
                full(preview,getString(R.string.slicer_refresh),false,() -> loadSliceBed(preview,draft,machine));
            }
        });
    }

    private void showSliceBed(LinearLayout preview,SliceDraft draft) {
        preview.removeAllViews();
        TextView coordinates=text("",12,MUTED,false);
        Runnable update=() -> {
            BuildPlateView.Pose pose=draft.pose;
            coordinates.setText(getString(R.string.slicer_coordinates,pose.x,pose.y,
                    pose.angle[0],pose.angle[1],pose.angle[2]));
        };
        BuildPlateView viewer=new BuildPlateView(this,draft.mesh,draft.bed,draft.pose,update);
        sliceViewer=viewer;
        viewer.setContentDescription(getString(R.string.slicer_preview));
        int width=getResources().getConfiguration().screenWidthDp;
        int height=Math.max(180,Math.min(270,(width-48)*4/5));
        if (draft.bed.actual) {
            LinearLayout tools=row();
            preview.addView(tools);
            addSliceTools(preview,tools,viewer);
        }
        preview.addView(viewer,new LinearLayout.LayoutParams(-1,dp(height)));
        if (draft.bed.actual) preview.addView(coordinates);
        else paragraph(preview,getString(R.string.slicer_generic_bed));
        paragraph(preview,getString(R.string.slicer_gestures));
        if (draft.bed.actual) full(preview,getString(R.string.slicer_reset_pose),false,viewer::reset);
        if (revealSlicePreview) {
            revealSlicePreview=false;
            ScrollView pageScroll=scroll;
            preview.post(() -> {
                if (scroll!=pageScroll || !preview.isAttachedToWindow()) return;
                int[] panel=new int[2], viewport=new int[2];
                preview.getLocationInWindow(panel);
                pageScroll.getLocationInWindow(viewport);
                pageScroll.smoothScrollBy(0,panel[1]-viewport[1]-dp(6));
            });
        }
    }

    private void addSliceTools(LinearLayout preview,LinearLayout tools,BuildPlateView viewer) {
        LinearLayout rotationControls=row();
        preview.addView(rotationControls);
        rotationControls.setVisibility(View.GONE);
        final int[] axis={2};
        tile(tools,getString(R.string.slicer_camera),false,() -> {
            viewer.mode(BuildPlateView.VIEW,axis[0]);
            rotationControls.setVisibility(View.GONE);
        });
        tile(tools,getString(R.string.slicer_move),false,() -> {
            viewer.mode(BuildPlateView.MOVE,axis[0]);
            rotationControls.setVisibility(View.GONE);
        });
        tile(tools,getString(R.string.slicer_rotate),false,() -> {
            viewer.mode(BuildPlateView.ROTATE,axis[0]);
            rotationControls.setVisibility(View.VISIBLE);
        });
        Spinner axes=new Spinner(this);
        ArrayAdapter<String> adapter=new ArrayAdapter<>(this,android.R.layout.simple_spinner_dropdown_item,new String[]{"X","Y","Z"});
        axes.setAdapter(adapter);
        axes.setSelection(axis[0]);
        axes.setContentDescription(getString(R.string.slicer_axis));
        rotationControls.addView(axes,new LinearLayout.LayoutParams(dp(60),dp(48)));
        axes.setOnItemSelectedListener(new AdapterView.OnItemSelectedListener() {
            @Override public void onItemSelected(AdapterView<?> parent,View view,int position,long id) {
                axis[0]=position;
                if (rotationControls.getVisibility()==View.VISIBLE) viewer.mode(BuildPlateView.ROTATE,axis[0]);
            }
            @Override public void onNothingSelected(AdapterView<?> parent) {}
        });
        tile(rotationControls,"−90°",false,() -> viewer.turn(axis[0],-90));
        tile(rotationControls,"+90°",false,() -> viewer.turn(axis[0],90));
    }

    private ArrayList<String> profileNames(JSONArray profiles,String kind) {
        ArrayList<String> names=new ArrayList<>();
        if (profiles!=null) for (int i=0;i<profiles.length();i++) {
            JSONObject p=profiles.optJSONObject(i);
            if (p!=null && kind.equals(p.optString("type"))) names.add(p.optString("name"));
        }
        return names;
    }

    private Spinner sliceSpinner(LinearLayout form,int title,ArrayList<String> values,String kind) {
        ArrayList<String> labels=new ArrayList<>();
        labels.add(getString(title));
        labels.addAll(values);
        Spinner picker=new Spinner(this);
        ArrayAdapter<String> choices=new ArrayAdapter<>(this,android.R.layout.simple_spinner_item,labels);
        choices.setDropDownViewResource(android.R.layout.simple_spinner_dropdown_item);
        picker.setAdapter(choices);
        picker.setSelection(values.indexOf(prefs.getString(sliceProfileKey(kind),""))+1);
        picker.setOnItemSelectedListener(sliceSelectionListener(picker,values,kind,() -> {}));
        picker.setContentDescription(getString(title));
        form.addView(picker,new LinearLayout.LayoutParams(-1,dp(48)));
        return picker;
    }

    private String sliceProfileKey(String kind) {
        return "slicer.profile."+printerId+"."+kind;
    }

    private AdapterView.OnItemSelectedListener sliceSelectionListener(Spinner picker,ArrayList<String> values,
                                                                     String kind,Runnable changed) {
        String key=sliceProfileKey(kind);
        return new AdapterView.OnItemSelectedListener() {
            @Override public void onItemSelected(AdapterView<?> parent,View view,int position,long id) {
                prefs.edit().putString(key,profileSelection(picker,values)).apply();
                changed.run();
            }
            @Override public void onNothingSelected(AdapterView<?> parent) {}
        };
    }

    private String profileSelection(Spinner spinner,ArrayList<String> names) {
        int position=spinner.getSelectedItemPosition()-1;
        return position>=0 && position<names.size()?names.get(position):"";
    }

    private SlicePick newSlicePick() {
        SlicePick pick=new SlicePick();
        pick.connection=remote;
        pick.printer=printerId;
        return pick;
    }

    private SlicePick newResult(String job,String file) {
        SlicePick pick=newSlicePick();
        pick.job=job;
        pick.file=file;
        return pick;
    }

    private void openSliceFile(SlicePick pick,int request) {
        if (busy) return;
        pendingSlice=pick;
        Intent intent=new Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("*/*");
        startActivityForResult(intent,request);
    }

    private void chooseSliceResult(String job,String file) {
        if (busy) return;
        pendingSlice=newResult(job,file);
        Intent intent=new Intent(Intent.ACTION_CREATE_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE)
                .setType("application/octet-stream").putExtra(Intent.EXTRA_TITLE,file);
        startActivityForResult(intent,SAVE_SLICE);
    }

    private void receiveSliceFile(SlicePick pick,Uri uri,boolean profiles) {
        if (busy) return;
        long token=page;
        busy=true;
        showOperation(getString(R.string.slicer_loading));
        async(() -> {
            String name=null;
            try (Cursor cursor=getContentResolver().query(uri,new String[]{OpenableColumns.DISPLAY_NAME},null,null,null)) {
                if (cursor!=null && cursor.moveToFirst()) name=cursor.getString(0);
            }
            if (name==null) throw new IllegalStateException(getString(R.string.kunne_ikke_apne_filen));
            String lower=name.toLowerCase(Locale.ROOT);
            if (!profiles && !lower.endsWith(".stl") && !lower.endsWith(".obj") && !lower.endsWith(".3mf"))
                throw new IllegalArgumentException(getString(R.string.slicer_model_formats));
            File file=File.createTempFile("slicer-in-",".tmp",getCacheDir());
            boolean keep=false;
            try {
                try (InputStream input=getContentResolver().openInputStream(uri); OutputStream output=new FileOutputStream(file)) {
                    if (input==null) throw new IllegalStateException(getString(R.string.kunne_ikke_apne_filen));
                    copySliceFile(input,output,profiles?12L<<20:96L<<20);
                }
                if (profiles) return new JSONObject(pick.connection.importSliceProfiles(pick.printer,name,file.getAbsolutePath()));
                BuildPlateView.Mesh mesh=lower.endsWith(".stl")?new BuildPlateView.Mesh(Mobile.modelMesh(file.getAbsolutePath())):null;
                keep=true;
                return new SliceDraft(pick,name,file,mesh);
            } finally { if (!keep) file.delete(); }
        }, result -> {
            busy=false;
            showOperation("");
            if (result instanceof SliceDraft) {
                SliceDraft selected=(SliceDraft)result;
                if (page!=token) { selected.file.delete(); return; }
                if (sliceDraft!=null) sliceDraft.file.delete();
                sliceDraft=selected;
                revealSlicePreview=selected.mesh!=null;
                if (sliceStatus!=null) renderSlicer(sliceStatus);
            } else if (page==token) renderSlicer((JSONObject)result);
        }, error -> {
            busy=false;
            showOperation("");
            if (page==token) showError(message(error));
        });
    }

    private void sendSliceResult(SlicePick pick,boolean print) {
        if (busy || !slicePrinterIdle) return;
        operation(getString(R.string.slicer_loading),() ->
                new JSONObject(pick.connection.sendSlice(pick.printer,pick.job,pick.file)).getString("name"),name -> {
            if (print) printFile(name);
            else Toast.makeText(this,getString(R.string.slicer_sent),Toast.LENGTH_LONG).show();
        });
    }

    private void saveSliceResult(SlicePick pick,Uri destination) {
        operation(getString(R.string.slicer_loading),() -> {
            File staged=File.createTempFile("slicer-out-",".tmp",getCacheDir());
            try {
                pick.connection.saveSlice(pick.printer,pick.job,pick.file,staged.getAbsolutePath());
                try (InputStream input=new FileInputStream(staged); OutputStream output=getContentResolver().openOutputStream(destination,"wt")) {
                    if (output==null) throw new IllegalStateException(getString(R.string.kunne_ikke_apne_valgt_lagringssted));
                    copySliceFile(input,output,256L<<20);
                }
            } finally { staged.delete(); }
            return true;
        },done -> Toast.makeText(this,getString(R.string.slicer_saved),Toast.LENGTH_LONG).show());
    }

    private void copySliceFile(InputStream input,OutputStream output,long limit) throws Exception {
        byte[] buffer=new byte[65536];
        long size=0;
        for (int read;(read=input.read(buffer))!=-1;) {
            size+=read;
            if (size>limit) throw new IllegalArgumentException(getString(R.string.slicer_file_large));
            output.write(buffer,0,read);
        }
    }

    private static final class FilePreview {
        final String name;
        final View card;
        final ImageView image;
        boolean requested;
        FilePreview(String name,View card,ImageView image) {
            this.name=name;
            this.card=card;
            this.image=image;
        }
    }

    private Bitmap decodeFilePreview(byte[] bytes,int pixels) {
        BitmapFactory.Options options=new BitmapFactory.Options();
        options.inJustDecodeBounds=true;
        BitmapFactory.decodeByteArray(bytes,0,bytes.length,options);
        if (options.outWidth<1 || options.outHeight<1 || options.outWidth>2048 || options.outHeight>2048) return null;
        options.inJustDecodeBounds=false;
        options.inSampleSize=1;
        while (Math.max(options.outWidth,options.outHeight)/options.inSampleSize>pixels) options.inSampleSize*=2;
        return BitmapFactory.decodeByteArray(bytes,0,bytes.length,options);
    }

    private void fetchVisiblePreviews(ArrayList<FilePreview> entries,long view,String id,Remote connection,
                                      AtomicBoolean loading) {
        if (view!=page || loading.get()) return;
        Rect bounds=new Rect();
        for (FilePreview entry:entries) {
            if (entry.requested || !entry.card.getGlobalVisibleRect(bounds)) continue;
            entry.requested=true;
            loading.set(true);
            async(() -> decodeFilePreview(connection!=null?connection.filePreview(id,entry.name):local.filePreview(id,entry.name),256),
                    preview -> {
                        loading.set(false);
                        if (view!=page) return;
                        if (preview!=null) {
                            entry.image.setImageBitmap(preview);
                            entry.image.setVisibility(View.VISIBLE);
                            entry.image.setOnClickListener(v -> operation(getString(R.string.slicer_loading),() ->
                                    decodeFilePreview(connection!=null?connection.filePreview(id,entry.name):local.filePreview(id,entry.name),1024),
                                    large -> showFilePreview(entry.name,large!=null?large:preview)));
                        }
                        fetchVisiblePreviews(entries,view,id,connection,loading);
                    }, e -> {
                        loading.set(false);
                        if (view==page) fetchVisiblePreviews(entries,view,id,connection,loading);
                    });
            return;
        }
    }

    private void showFilePreview(String name,Bitmap bitmap) {
        ImageView picture=new ImageView(this);
        picture.setAdjustViewBounds(true);
        picture.setMaxHeight(dp(360));
        picture.setScaleType(ImageView.ScaleType.FIT_CENTER);
        picture.setImageBitmap(bitmap);
        picture.setContentDescription(getString(R.string.file_preview));
        new AlertDialog.Builder(this).setTitle(name).setView(picture)
                .setPositiveButton(R.string.ferdig,null).show();
    }

    private void loadFiles() {
        if (cap("upload")) full(body,getString(R.string.last_opp_g_kode),true,() -> {
            if (busy) return;
            pendingPrinter=printerId;
            Intent intent=new Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("*/*");
            startActivityForResult(intent,PICK_FILE);
        });
        space(body,8);
        label(body,getString(R.string.heading_skriverens_filer));
        LinearLayout list=column();
        body.addView(list);
        paragraph(list,getString(R.string.henter_filer));
        final long view=page;
        final String id=printerId;
        final Remote connection=useRemote?remote:null;
        final ArrayList<FilePreview> previews=new ArrayList<>();
        final AtomicBoolean loadingPreview=new AtomicBoolean();
        final Runnable loadPreviews=() -> fetchVisiblePreviews(previews,view,id,connection,loadingPreview);
        scroll.setOnScrollChangeListener((v,x,y,oldX,oldY) -> loadPreviews.run());
        detail("files", data -> {
            JSONArray files = new JSONArray(data);
            list.removeAllViews();
            if (files.length()==0) paragraph(list,getString(R.string.ingen_g_kodefiler_funnet));
            for (int i=0;i<files.length();i++) {
                JSONObject item=files.optJSONObject(i);
                if (item==null) continue;
                String name=item.optString("name");
                LinearLayout c=card(list);
                TextView title=text(name,15,TEXT,true);
                title.setMaxLines(3);
                c.addView(title);
                if (item.optLong("size",0)>0)
                    paragraph(c,String.format(getResources().getConfiguration().getLocales().get(0),"%.1f MB",item.optLong("size")/1048576.0));
                ImageView preview=new ImageView(this);
                preview.setScaleType(ImageView.ScaleType.FIT_CENTER);
                preview.setContentDescription(getString(R.string.file_preview));
                preview.setVisibility(View.GONE);
                c.addView(preview,new LinearLayout.LayoutParams(-1,dp(110)));
                if (!cap("readOnly")) previews.add(new FilePreview(name,c,preview));
                LinearLayout line=row();
                if (cap("printControl")) tile(line,getString(R.string.skriv_ut),true,() -> printFile(name));
                if (!cap("readOnly")) tile(line,getString(R.string.slett),false,() -> confirm(getString(R.string.slett_fil),name,() -> action(json("command","delete","file",name))));
                space(c,7);
                c.addView(line);
            }
            list.post(loadPreviews);
        });
    }
    @Override protected void onActivityResult(int request,int result,Intent data) {
        super.onActivityResult(request,result,data);
        if (request==PICK_SLICE_MODEL || request==PICK_SLICE_PROFILE || request==SAVE_SLICE) {
            SlicePick pick=pendingSlice;
            pendingSlice=null;
            if (result==RESULT_OK && data!=null && data.getData()!=null && pick!=null &&
                    screen.equals("slicer") && pick.connection==remote && pick.printer.equals(printerId)) {
                if (request==SAVE_SLICE) saveSliceResult(pick,data.getData());
                else receiveSliceFile(pick,data.getData(),request==PICK_SLICE_PROFILE);
            }
            return;
        }
        if (request==INSTALL_PERMISSION) {
            if (Build.VERSION.SDK_INT>=26 && getPackageManager().canRequestPackageInstalls()) launchPackageInstaller();
            else showError(getString(R.string.tillat_installasjon_fra_centauri3d_for_a_apne));
            return;
        }
        if (request==SAVE_VIDEO) {
            if (result==RESULT_OK && data!=null && data.getData()!=null && pendingVideo!=null)
                saveVideo(data.getData(),pendingVideoPrinter,pendingVideo,pendingVideoRemote);
            pendingVideo=null;
            return;
        }
        if (request==SCAN_PAIR) {
            if (result==RESULT_OK && data!=null) useInvitation(data.getStringExtra(QrScanActivity.EXTRA_CODE),scannedServer);
            return;
        }
        if (request!=PICK_FILE||result!=RESULT_OK||data==null||!printerId.equals(pendingPrinter)) return;
        pendingFile=data.getData();
        if (pendingFile==null) return;
        String displayName="utskrift.gcode";
        try (Cursor cursor=getContentResolver().query(pendingFile,new String[]{OpenableColumns.DISPLAY_NAME},null,null,null)) {
            if (cursor!=null&&cursor.moveToFirst()&&cursor.getString(0)!=null) displayName=cursor.getString(0);
        } catch (RuntimeException ignored) {}
        final String name=displayName, id=printerId;
        final Uri uri=pendingFile;
        final boolean mode=useRemote;
        operation((getString(R.string.overforer)+" ")+name+" …",() -> {
            File staged=File.createTempFile("gcode-",".tmp",getCacheDir());
            try {
                try (InputStream input=getContentResolver().openInputStream(uri); FileOutputStream output=new FileOutputStream(staged)) {
                    if (input==null) throw new IllegalStateException(getString(R.string.kunne_ikke_apne_filen));
                    byte[] buffer=new byte[65536];
                    long bytes=0;
                    for (int n;(n=input.read(buffer))!=-1;) {
                        bytes+=n;
                        if (bytes>268435456L) throw new IllegalArgumentException(getString(R.string.filen_kan_vaere_opptil_256_mb));
                        output.write(buffer,0,n);
                    }
                }
                if (mode) remote.upload(id,name,staged.getAbsolutePath());
                else local.upload(id,name,staged.getAbsolutePath());
                return true;
            } finally { staged.delete(); }
        }, resultOk -> dashboard("files"));
    }

    private void printFile(String name) {
        if (!printer.optString("kind").equals("cc1")) {
            confirm(getString(R.string.start_utskrift),name,() -> action(json("command","start","file",name)));
            return;
        }
        if (cap("canvas")) {
            final boolean mode=useRemote;
            final String id=printerId;
            operation(getString(R.string.henter_farger_fra_g_kodefilen),() -> new JSONObject(call(mode,"print_options",id,json("file",name))),
                    options -> printOptions(name,options));
        }
        else printOptions(name,new JSONObject());
    }
    private void printOptions(String name,JSONObject options) {
        LinearLayout content=column();
        content.setPadding(dp(18),dp(8),dp(18),dp(10));
        paragraph(content,name);
        space(content,8);
        CheckBox calibrate=new CheckBox(this); calibrate.setText(getString(R.string.kjor_kalibrering)); content.addView(calibrate);
        CheckBox timelapse=new CheckBox(this); timelapse.setText(getString(R.string.ta_opp_tidsforlop));
        if (cap("timelapse") || cap("camera")) content.addView(timelapse);
        ArrayList<JSONObject> slots=slots(options.optJSONObject("canvas"));
        JSONArray colors=options.optJSONArray("colors");
        ArrayList<Spinner> selections=new ArrayList<>();
        if (colors!=null && colors.length()>0) {
            label(content,getString(R.string.heading_match_filfargene_med_canvas));
            if (slots.isEmpty()) paragraph(content,getString(R.string.sett_inn_filament_i_canvas_for_a));
            else for (int i=0;i<colors.length();i++) selections.add(addMapping(content,colors.optJSONObject(i),slots));
        }
        ScrollView wrapper=new ScrollView(this); wrapper.addView(content);
        AlertDialog dialog=new AlertDialog.Builder(this).setTitle(getString(R.string.start_utskrift)).setView(wrapper).setNegativeButton(getString(R.string.tilbake),null)
                .setPositiveButton(getString(R.string.start),null).show();
        Button start=dialog.getButton(AlertDialog.BUTTON_POSITIVE);
        start.setEnabled(colors==null || colors.length()==0 || !slots.isEmpty());
        start.setOnClickListener(view -> {
            JSONArray values=new JSONArray();
            for (Spinner selection:selections) {
                int position=selection.getSelectedItemPosition();
                if (position<1) {
                    Toast.makeText(this,getString(R.string.velg_et_canvas_spor_for_hver_filfarge),Toast.LENGTH_SHORT).show();
                    return;
                }
                JSONObject slot=slots.get(position-1);
                values.put(new JSONArray().put(slot.optInt("unit")).put(slot.optInt("tray")));
            }
            dialog.dismiss();
            action(json("command","start","file",name,"calibrate",calibrate.isChecked(),"timelapse",timelapse.isChecked(),"slots",values));
        });
    }
    private Spinner addMapping(LinearLayout mapping,JSONObject planned,ArrayList<JSONObject> slots) {
        String color=planned.optString("color");
        int tray=planned.optInt("planned_slot",-1), unit=planned.optInt("planned_unit",0);
        String title="T"+planned.optInt("tool")+"  ·  "+(color.isEmpty()?getString(R.string.farge_ukjent):color);
        if (tray>=0) title+=("  "+getString(R.string.planlagt_spor)+" ")+(tray+1);
        mapping.addView(swatchLabel(title,color));
        ArrayList<String> labels=new ArrayList<>();
        labels.add(getString(R.string.velg_montert_spole));
        for (JSONObject slot:slots) labels.add(slot.optString("label"));
        Spinner choice=new Spinner(this);
        ArrayAdapter<String> adapter=new ArrayAdapter<String>(this,android.R.layout.simple_spinner_dropdown_item,labels) {
            private View slotView(int position) {
                return swatchLabel(getItem(position),position==0?"":slots.get(position-1).optString("color"));
            }
            @Override public View getView(int position,View convert,android.view.ViewGroup parent) { return slotView(position); }
            @Override public View getDropDownView(int position,View convert,android.view.ViewGroup parent) { return slotView(position); }
        };
        choice.setAdapter(adapter);
        int match=0;
        for (int i=0;i<slots.size();i++) {
            JSONObject slot=slots.get(i);
            if (color.isEmpty() || !color.equalsIgnoreCase(slot.optString("color"))) continue;
            if (match==0) match=i+1;
            if (slot.optInt("unit")==unit && slot.optInt("tray")==tray) { match=i+1; break; }
        }
        choice.setSelection(match);
        choice.setContentDescription((getString(R.string.montert_spole_for)+" ")+title);
        mapping.addView(choice,new LinearLayout.LayoutParams(-1,dp(48)));
        space(mapping,8);
        return choice;
    }
    private View swatchLabel(String label,String color) {
        LinearLayout line=row();
        line.setGravity(Gravity.CENTER_VERTICAL);
        line.setMinimumHeight(dp(40));
        if (!color.isEmpty()) {
            int tint=MUTED;
            try { tint=Color.parseColor(color); } catch (IllegalArgumentException ignored) {}
            View swatch=new View(this);
            swatch.setBackground(shape(tint,MUTED,10));
            LinearLayout.LayoutParams size=new LinearLayout.LayoutParams(dp(19),dp(19));
            size.rightMargin=dp(8);
            line.addView(swatch,size);
        }
        line.addView(text(label,14,TEXT,false),new LinearLayout.LayoutParams(0,-2,1));
        return line;
    }
    private ArrayList<JSONObject> slots(JSONObject canvas) {
        ArrayList<JSONObject> choices=new ArrayList<>();
        if (canvas==null) return choices;
        JSONArray units=canvas.optJSONArray("canvas_list");
        if (units==null) return choices;
        for (int i=0;i<units.length();i++) {
            JSONObject unit=units.optJSONObject(i);
            if (unit==null || !(unit.optInt("connected")==1 || unit.optBoolean("connected"))) continue;
            JSONArray trays=unit.optJSONArray("tray_list");
            if (trays==null) continue;
            for (int j=0;j<trays.length();j++) {
                JSONObject tray=trays.optJSONObject(j);
                if (tray!=null && tray.optInt("status")>0) choices.add(json("unit",unit.optInt("canvas_id"),
                        "tray",tray.optInt("tray_id"),"color",display(tray,"filament_color"),
                        "label","CANVAS "+(i+1)+" · spor "+(j+1)+" · "+tray.optString("filament_type")));
            }
        }
        return choices;
    }

    private final HashMap<Integer,Integer> canvasSelections=new HashMap<>();
    private String canvasView="";
    private boolean fetchingCanvas;

    private void loadCanvas() {
        canvasView="";
        paragraph(body,getString(R.string.henter_filament));
        refreshCanvas(true);
    }

    private void refreshCanvas(boolean manual) {
        if (fetchingCanvas || busy) return;
        long view=page;
        boolean mode=useRemote;
        String id=printerId;
        fetchingCanvas=true;
        async(() -> {
            JSONObject current=new JSONObject(call(mode,"status",id,null));
            JSONObject data=new JSONObject(call(mode,"canvas",id,null));
            return new JSONObject[]{current,data};
        }, sample -> {
            fetchingCanvas=false;
            if (view!=page) return;
            status=sample[0];
            startPrintMonitor(status);
            JSONObject data=sample[1];
            String key=status.optString("state")+"|"+data;
            if (manual || !canvasView.equals(key)) {
                canvasView=key;
                renderCanvas(data);
            }
        }, error -> {
            fetchingCanvas=false;
            if (view!=page) return;
            status=new JSONObject();
            if (manual || !canvasView.equals("unavailable")) {
                canvasView="unavailable";
                body.removeAllViews();
                paragraph(body,message(error));
                full(body,getString(R.string.oppdater),false,() -> refreshCanvas(true));
            }
        });
    }

    private void renderCanvas(JSONObject data) {
        int position=scroll.getScrollY();
        body.removeAllViews();
        JSONArray units=data.optJSONArray("canvas_list");
        boolean found=false;
        if (units!=null) for (int i=0;i<units.length();i++) {
            JSONObject unit=units.optJSONObject(i);
            if (unit==null || !(unit.optInt("connected")==1 || unit.optBoolean("connected"))) continue;
            renderFeeder(i,unit,data);
            found=true;
        }
        if (!found) paragraph(body,getString(R.string.ingen_canvas_enheter_tilkoblet));
        else paragraph(body,getString(R.string.automatisk_pafyll)+"  "+
                ((data.optInt("auto_refill")==1 || data.optBoolean("auto_refill"))? getString(R.string.pa):getString(R.string.av)));
        space(body,8);
        full(body,getString(R.string.oppdater),false,() -> refreshCanvas(true));
        long view=page;
        scroll.post(() -> { if (view==page) scroll.scrollTo(0,position); });
    }

    private void renderFeeder(int index,JSONObject unit,JSONObject data) {
        LinearLayout display=card(body);
        label(display,"CANVAS "+(index+1));
        JSONArray list=unit.optJSONArray("tray_list");
        JSONObject[] slots=new JSONObject[4];
        int[] colors=new int[4];
        boolean[] filled=new boolean[4];
        int id=unit.optInt("canvas_id",index);
        int active=-1;
        int activeTray=data.optInt("active_tray_id",-1);
        if (list!=null) for (int i=0;i<list.length();i++) {
            JSONObject tray=list.optJSONObject(i);
            if (tray==null) continue;
            int slot=tray.optInt("tray_id",-1);
            if (slot>=0 && slot<slots.length) slots[slot]=tray;
        }
        for (int i=0;i<slots.length;i++) {
            if (slots[i]==null) slots[i]=new JSONObject();
            filled[i]=slots[i].optInt("status")>0;
            colors[i]=MUTED;
            String color=slots[i].optString("filament_color");
            try { colors[i]=Color.parseColor(color); }
            catch (IllegalArgumentException ignored) {}
            if (filled[i] && data.optInt("active_canvas_id",-1)==id && activeTray>=0 &&
                    slots[i].optInt("tray_id",-1)==activeTray) active=i;
        }
        final int loaded=active;
        final Button[] buttons=new Button[4];
        int initialSlot=canvasSelections.getOrDefault(id,Math.max(active,0));
        Button feed=button(getString(R.string.canvas_load_guide),false,() -> canvasFeedGuide(id,true));
        Button retract=button(getString(R.string.canvas_unload_guide),false,() -> canvasFeedGuide(id,false));
        Button resume=button(getString(R.string.fortsett_utskrift),true,() -> resumeFromCanvas(id));
        CanvasFeederView[] diagram=new CanvasFeederView[1];
        TextView heading=text("",18,TEXT,true);
        TextView details=text("",14,MUTED,false);
        int selected=initialSlot;
        java.util.function.IntConsumer select=slot -> {
            canvasSelections.put(id,slot);
            diagram[0].select(slot);
            JSONObject tray=slots[slot];
            String material=display(tray,"filament_type");
            heading.setText((getString(R.string.spor)+" ")+(slot+1)+"  ·  "+(!filled[slot]?getString(R.string.tomt):material.isEmpty()?getString(R.string.filament):material));
            ArrayList<String> tags=new ArrayList<>();
            if (filled[slot]) {
                tags.add(slot==loaded||tray.optInt("status")==2?getString(R.string.lastet):getString(R.string.filament_registrert));
                String brand=display(tray,"brand");
                if (!brand.isEmpty()) tags.add(brand);
                int min=tray.optInt("min_nozzle_temp"),max=tray.optInt("max_nozzle_temp");
                if (min>0&&max>=min) tags.add(min+"–"+max+" °C");
            }
            showText(details,String.join("  ·  ",tags));
            feed.setEnabled(tray.has("tray_id") && slot!=loaded);
            retract.setEnabled(slot==loaded);
            resume.setEnabled("paused".equals(status.optString("state")) && slot==loaded && tray.optInt("status")==2);
            for (int i=0;i<buttons.length;i++) {
                boolean current=i==slot;
                buttons[i].setSelected(current);
                buttons[i].setTextColor(current?BG:TEXT);
                buttons[i].setBackground(shape(current?GREEN:PANEL,current?0:EDGE,12));
            }
        };
        diagram[0]=new CanvasFeederView(this,colors,filled,active,selected,select);
        display.addView(diagram[0],new LinearLayout.LayoutParams(-1,dp(228)));
        space(display,8);
        LinearLayout controls=row();
        for (int i=0;i<buttons.length;i++) {
            final int slot=i;
            tile(controls,String.valueOf(i+1),false,() -> select.accept(slot));
            buttons[i]=(Button)controls.getChildAt(i);
            buttons[i].setContentDescription((getString(R.string.filamentspor)+" ")+(i+1));
        }
        display.addView(controls);
        space(display,10);
        display.addView(heading);
        display.addView(details);
        space(display,10);
        LinearLayout guide=row();
        guide.addView(feed,new LinearLayout.LayoutParams(0,-2,1));
        LinearLayout.LayoutParams retractSize=new LinearLayout.LayoutParams(0,-2,1);
        retractSize.leftMargin=dp(6);
        guide.addView(retract,retractSize);
        display.addView(guide);
        if ("paused".equals(status.optString("state"))) {
            display.addView(resume,new LinearLayout.LayoutParams(-1,-2));
            paragraph(display,getString(R.string.canvas_resume_waiting));
        }
        select.accept(selected);
    }

    private void canvasFeedGuide(int unit,boolean load) {
        int slot=canvasSelections.getOrDefault(unit,0)+1;
        int title=load?R.string.canvas_load_guide:R.string.canvas_unload_guide;
        int instructions=load?R.string.canvas_load_instructions:R.string.canvas_unload_instructions;
        new AlertDialog.Builder(this).setTitle(title).setMessage(getString(instructions,slot))
                .setPositiveButton(android.R.string.ok,(d,w) -> refreshCanvas(true)).show();
    }

    private void resumeFromCanvas(int unit) {
        int slot=canvasSelections.getOrDefault(unit,0);
        boolean mode=useRemote;
        String id=printerId,job=display(status,"job_id");
        confirm(getString(R.string.fortsett_utskrift),getString(R.string.canvas_resume_confirm,slot+1),() ->
                operation(getString(R.string.sender_til_skriveren),() -> {
                    JSONObject current=new JSONObject(call(mode,"status",id,null));
                    JSONObject feed=new JSONObject(call(mode,"canvas",id,null));
                    if (!"paused".equals(current.optString("state")) || (!job.isEmpty() && !job.equals(display(current,"job_id"))) ||
                            !isLoadedCanvasSlot(feed,unit,slot)) throw new IllegalStateException(getString(R.string.canvas_resume_waiting));
                    return call(mode,"action",id,json("command","resume"));
                },reply -> dashboard("overview")));
    }

    private static boolean isLoadedCanvasSlot(JSONObject feed,int unit,int slot) {
        if (feed.optInt("active_canvas_id",-1)!=unit || feed.optInt("active_tray_id",-1)!=slot) return false;
        JSONArray units=feed.optJSONArray("canvas_list");
        if (units!=null) for (int i=0;i<units.length();i++) {
            JSONObject item=units.optJSONObject(i);
            if (item==null || item.optInt("canvas_id",-1)!=unit || !(item.optBoolean("connected") || item.optInt("connected")==1)) continue;
            JSONArray trays=item.optJSONArray("tray_list");
            if (trays!=null) for (int j=0;j<trays.length();j++) {
                JSONObject tray=trays.optJSONObject(j);
                if (tray!=null && tray.optInt("tray_id",-1)==slot && tray.optInt("status")==2) return true;
            }
        }
        return false;
    }

    private void loadOctoPrint() {
        Remote connection=remote;
        String id=printerId;
        if (connection==null || !useRemote || id.isEmpty()) return;
        operation(getString(R.string.octo_loading),() -> new JSONObject(connection.octoPrint(id,"")),
                report -> renderOctoPrint(connection,id,report));
    }

    private void renderOctoPrint(Remote connection, String id, JSONObject report) {
        body.removeAllViews();
        LinearLayout settings=card(body);
        label(settings,"OctoPrint "+report.optString("version"));
        String port=report.optString("port");
        int baud=report.optInt("baud");
        if (!port.isEmpty()) paragraph(settings,port+(baud>0?" · "+baud+" baud":""));
        if (report.optBoolean("safe_mode")) paragraph(settings,getString(R.string.octo_safe_mode));
        CheckBox auto=new CheckBox(this);
        auto.setText(R.string.octo_autoconnect);
        auto.setChecked(report.optBoolean("auto_connect"));
        auto.setEnabled(report.optBoolean("can_change"));
        settings.addView(auto);
        if (report.optBoolean("can_change")) full(settings,getString(R.string.lagre),false,() ->
                octoAction(connection,id,json("action","autoconnect","auto_connect",auto.isChecked())));
        if (report.optBoolean("can_restart")) full(settings,getString(R.string.octo_restart),false,() ->
                confirm(getString(R.string.octo_restart),getString(R.string.octo_restart_message),
                        () -> octoAction(connection,id,json("action","restart"))));
        if (!report.optString("notice").isEmpty()) paragraph(settings,BackendMessages.render(this,report.optString("notice")));
        full(settings,getString(R.string.octo_refresh),false,this::loadOctoPrint);
        boolean canInstall=report.optBoolean("can_install");
        if (!canInstall) paragraph(settings,getString(R.string.octo_permission));

        JSONArray installed=report.optJSONArray("plugins");
        JSONArray catalog=report.optJSONArray("catalog");
        HashSet<String> known=new HashSet<>();
        label(body,getString(R.string.octo_plugins));
        if (installed!=null) {
            for (int i=0;i<installed.length();i++) {
                JSONObject plugin=installed.optJSONObject(i);
                if (plugin==null) continue;
                String key=plugin.optString("key"), name=plugin.optString("name",key);
                known.add(key);
                if (plugin.optBoolean("bundled")) continue;
                LinearLayout row=card(body);
                label(row,name+" "+plugin.optString("version"));
                paragraph(row,getString(plugin.optBoolean("enabled")?R.string.octo_enabled:R.string.octo_disabled));
                if (!plugin.optString("pending").isEmpty()) paragraph(row,getString(R.string.octo_pending));
                if (canInstall && plugin.optBoolean("can_toggle")) {
                    boolean enabled=plugin.optBoolean("enabled");
                    full(row,getString(enabled?R.string.octo_disable:R.string.octo_enable),false,() ->
                            octoAction(connection,id,json("action",enabled?"disable":"enable","plugin",key)));
                }
                if (canInstall && plugin.optBoolean("can_uninstall")) full(row,getString(R.string.octo_uninstall),false,() ->
                        confirm(getString(R.string.octo_uninstall),name,() ->
                                octoAction(connection,id,json("action","uninstall","plugin",key))));
            }
        }
        if (catalog!=null && canInstall) {
            for (int i=0;i<catalog.length();i++) {
                JSONObject plugin=catalog.optJSONObject(i);
                if (plugin==null || known.contains(plugin.optString("key"))) continue;
                String key=plugin.optString("key"), name=plugin.optString("name",key);
                LinearLayout row=card(body);
                label(row,name);
                if (key.equals("centauri3d_job_history")) paragraph(row,getString(R.string.octo_catalog_history));
                full(row,getString(R.string.octo_install),true,() -> confirm(getString(R.string.octo_install),name,() ->
                        octoAction(connection,id,json("action","install","plugin",key))));
            }
        }
    }

    private void octoAction(Remote connection, String id, JSONObject action) {
        if (connection!=remote || !id.equals(printerId)) return;
        operation(getString(R.string.octo_loading),() -> new JSONObject(connection.octoPrint(id,action.toString())),
                report -> {
                    if (action.optString("action").equals("restart")) {
                        Toast.makeText(this,R.string.octo_restart_message,Toast.LENGTH_SHORT).show();
                        long opened=page;
                        timer.postDelayed(() -> {
                            if (page==opened && screen.equals("octoprint")) loadOctoPrint();
                        },2000);
                    } else renderOctoPrint(connection,id,report);
                });
    }

    private void loadHistory() {
        paragraph(body,getString(R.string.henter_historikk));
        detail("history", value -> {
            JSONArray entries=new JSONArray(value);
            body.removeAllViews();
            label(body,getString(R.string.heading_utskriftshistorikk));
            if (entries.length()==0) paragraph(body,getString(R.string.ingen_historikk_tilgjengelig));
            for (int i=0;i<entries.length();i++) {
                JSONObject item=entries.optJSONObject(i);
                if (item==null) continue;
                LinearLayout c=card(body);
                c.addView(text(display(item,"name"),16,TEXT,true));
                String state=item.optString("state");
                if (!state.isEmpty()) paragraph(c,stateLabel(state)+"  ·  "+duration(item.optDouble("duration")));
                long time=item.optLong("time")*1000;
                if (time>0) paragraph(c,android.text.format.DateFormat.getDateFormat(this).format(new Date(time)));
            }
        });
    }
    private void loadTimelapses() {
        label(body,getString(R.string.heading_tidsforlop));
        paragraph(body,getString(R.string.nedlasting_er_tilgjengelig_nar_skriveren_er_ledig));
        LinearLayout list=column();
        body.addView(list);
        paragraph(list,getString(R.string.henter_opptak));
        detail("timelapses",value -> {
            JSONArray videos=new JSONArray(value);
            list.removeAllViews();
            if (videos.length()==0) paragraph(list,getString(R.string.ingen_tidsforlop_funnet));
            for (int i=0;i<videos.length();i++) {
                JSONObject item=videos.optJSONObject(i);
                if (item==null) continue;
                String name=display(item,"name");
                if (name.isEmpty()) continue;
                LinearLayout card=card(list);
                card.addView(text(name,15,TEXT,true));
                long time=item.optLong("time")*1000;
                if (time>0) paragraph(card,android.text.format.DateFormat.getDateFormat(this).format(new Date(time)));
                full(card,getString(R.string.last_ned_mp4),true,() -> chooseVideoDestination(name));
            }
        });
    }
    private void chooseVideoDestination(String name) {
        if (busy) return;
        pendingVideo=name;
        pendingVideoPrinter=printerId;
        pendingVideoRemote=useRemote;
        Intent intent=new Intent(Intent.ACTION_CREATE_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE)
                .setType("video/mp4").putExtra(Intent.EXTRA_TITLE,name);
        startActivityForResult(intent,SAVE_VIDEO);
    }
    @Override protected void onSaveInstanceState(Bundle state) {
        super.onSaveInstanceState(state);
        state.putBoolean("reopenSettings",reopenSettings || screen.equals("settings"));
        state.putString("video",pendingVideo);
        state.putString("videoPrinter",pendingVideoPrinter);
        state.putBoolean("videoRemote",pendingVideoRemote);
    }
    private void saveVideo(Uri uri,String id,String name,boolean mode) {
        operation(getString(R.string.laster_ned_tidsforlop),() -> {
            File staged=null;
            try {
                staged=File.createTempFile("timelapse-",".mp4",getCacheDir());
                if (mode) remote.downloadTimelapse(id,name,staged.getAbsolutePath());
                else local.downloadTimelapse(id,name,staged.getAbsolutePath());
                try (InputStream input=new FileInputStream(staged); OutputStream output=getContentResolver().openOutputStream(uri,"wt")) {
                    if (output==null) throw new IllegalStateException(getString(R.string.kunne_ikke_apne_valgt_lagringssted));
                    byte[] buffer=new byte[65536];
                    for (int n;(n=input.read(buffer))!=-1;) output.write(buffer,0,n);
                }
            } catch (Exception error) {
                try { DocumentsContract.deleteDocument(getContentResolver(),uri); } catch (Exception ignored) {}
                throw error;
            } finally {
                if (staged!=null) staged.delete();
            }
            return true;
        },done -> Toast.makeText(this,getString(R.string.videoen_er_lagret),Toast.LENGTH_LONG).show());
    }
    private void openCamera() {
        label(body,getString(R.string.heading_kamera));
        LinearLayout actions=row();
        tile(actions,getString(R.string.camera_fullscreen),false,() -> enterFullscreenCamera(printer.optString("name")));
        if (useRemote && !status.optString("camera_settings").isEmpty()) {
            Button gear=button("⚙",false,this::openCameraSettings);
            gear.setContentDescription(getString(R.string.camera_settings_shortcut));
            LinearLayout.LayoutParams size=new LinearLayout.LayoutParams(dp(48),-2);
            size.leftMargin=dp(6);
            actions.addView(gear,size);
        }
        body.addView(actions);
        cameraImage(body,false);
        startCamera(false);
    }

    private void openCameraSettings() {
        if (!useRemote || remote==null || busy) return;
        Remote connection=remote;
        String id=printerId;
        operation(getString(R.string.camera_settings_shortcut),() -> new JSONObject(connection.cameraSettings(id)),
                report -> showCameraSettings(connection,id,report));
    }

    private void showCameraSettings(Remote connection, String id, JSONObject report) throws JSONException {
        JSONObject current=report.getJSONObject("values");
        JSONObject edits=new JSONObject(current.toString());
        LinearLayout form=new LinearLayout(this);
        form.setOrientation(LinearLayout.VERTICAL);
        form.setPadding(dp(24),dp(8),dp(24),0);
        boolean canEdit=report.optBoolean("can_edit");
        addPictureSlider(form,edits,"brightness",R.string.picture_brightness,-30,30,canEdit);
        addPictureSlider(form,edits,"contrast",R.string.picture_contrast,50,150,canEdit);
        addPictureSlider(form,edits,"saturation",R.string.picture_saturation,0,180,canEdit);
        addPictureSlider(form,edits,"gamma",R.string.picture_gamma,50,250,canEdit);
        if (report.optBoolean("sensor_controls")) {
            addPictureToggle(form,edits,"auto_exposure",R.string.picture_auto_exposure,canEdit);
            addPictureToggle(form,edits,"white_balance",R.string.picture_white_balance,canEdit);
        }
        ScrollView scroll=new ScrollView(this);
        scroll.addView(form);
        AlertDialog.Builder builder=new AlertDialog.Builder(this).setTitle(R.string.camera_settings_shortcut).setView(scroll)
                .setNegativeButton(R.string.avbryt,null);
        if (!canEdit) {
            paragraph(form,getString(R.string.picture_node_permission));
            builder.show();
            return;
        }
        AlertDialog dialog=builder.setPositiveButton(R.string.lagre,null).setNeutralButton(R.string.picture_reset,null).create();
        dialog.setOnShowListener(ignored -> {
            dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener(button -> savePicture(dialog,connection,id,edits,false));
            dialog.getButton(AlertDialog.BUTTON_NEUTRAL).setOnClickListener(button -> savePicture(dialog,connection,id,edits,true));
        });
        dialog.show();
    }

    private void addPictureSlider(LinearLayout form, JSONObject edits, String key, int label, int min, int max, boolean canEdit) {
        TextView value=text("",14,TEXT,true);
        form.addView(value);
        SeekBar slider=new SeekBar(this);
        slider.setMax(max-min);
        slider.setProgress(Math.max(0,Math.min(max,edits.optInt(key))-min));
        slider.setEnabled(canEdit);
        slider.setContentDescription(getString(label));
        value.setText(getString(label)+" · "+(min+slider.getProgress())+" %");
        form.addView(slider,new LinearLayout.LayoutParams(-1,-2));
        slider.setOnSeekBarChangeListener(new SeekBar.OnSeekBarChangeListener() {
            @Override public void onProgressChanged(SeekBar bar,int position,boolean user) {
                int setting=min+position;
                value.setText(getString(label)+" · "+setting+" %");
                try { edits.put(key,setting); } catch (JSONException ignored) {}
            }
            @Override public void onStartTrackingTouch(SeekBar bar) {}
            @Override public void onStopTrackingTouch(SeekBar bar) {}
        });
    }

    private void addPictureToggle(LinearLayout form, JSONObject edits, String key, int label, boolean canEdit) {
        CheckBox option=new CheckBox(this);
        option.setText(label);
        option.setChecked(edits.optBoolean(key));
        option.setEnabled(canEdit);
        option.setOnCheckedChangeListener((button,checked) -> {
            try { edits.put(key,checked); } catch (JSONException ignored) {}
        });
        form.addView(option);
    }

    private void savePicture(AlertDialog dialog, Remote connection, String id, JSONObject values, boolean reset) {
        if (busy || connection!=remote || !id.equals(printerId)) return;
        dialog.dismiss();
        operation(getString(R.string.saving_camera_settings),() -> connection.saveCameraSettings(id,values.toString(),reset),saved -> {
            Toast.makeText(this,R.string.picture_saved,Toast.LENGTH_SHORT).show();
            if (screen.equals("camera")) {
                stopCamera();
                startCamera(false);
            }
        });
    }

    private void enterFullscreenCamera(String name) {
        if (fullscreenCamera!=null || image==null) return;
        for (int n=0;n<root.getChildCount();n++) {
            View child=root.getChildAt(n);
            if (child.getVisibility()==View.VISIBLE) {
                cameraHiddenViews.add(child);
                child.setVisibility(View.GONE);
            }
        }
        fullscreenCamera=new FrameLayout(this);
        fullscreenCamera.setBackgroundColor(Color.BLACK);
        normalCameraPosition=body.indexOfChild(image);
        body.removeView(image);
        body.removeView(notice);
        image.setAdjustViewBounds(false);
        fullscreenCamera.addView(image,new FrameLayout.LayoutParams(-1,-1));
        FrameLayout.LayoutParams note=new FrameLayout.LayoutParams(-1,-2,Gravity.BOTTOM);
        note.setMargins(dp(12),0,dp(12),dp(70));
        notice.setPadding(dp(10),dp(8),dp(10),dp(8));
        notice.setBackground(shape(PANEL,EDGE,8));
        fullscreenCamera.addView(notice,note);

        LinearLayout actions=row();
        actions.setPadding(dp(12),dp(8),dp(12),dp(8));
        actions.setBackgroundColor(0xcc0c100d);
        TextView title=text(name,16,TEXT,true);
        title.setSingleLine();
        title.setEllipsize(android.text.TextUtils.TruncateAt.END);
        actions.addView(title,new LinearLayout.LayoutParams(0,-2,1));
        actions.addView(button(getString(R.string.camera_exit_fullscreen),false,this::leaveFullscreenCamera));
        fullscreenCamera.addView(actions,new FrameLayout.LayoutParams(-1,-2,Gravity.TOP));
        LinearLayout zoom=row();
        Button out=button("−",false,() -> {}), in=button("+",false,() -> {});
        out.setContentDescription(getString(R.string.motion_zoom_out));
        in.setContentDescription(getString(R.string.motion_zoom_in));
        for (Button step:new Button[]{out,in}) {
            step.setTextSize(20);
            LinearLayout.LayoutParams size=new LinearLayout.LayoutParams(dp(50),dp(50));
            size.leftMargin=dp(6);
            zoom.addView(step,size);
        }
        FrameLayout.LayoutParams zoomLayout=new FrameLayout.LayoutParams(-2,-2,Gravity.BOTTOM|Gravity.END);
        zoomLayout.setMargins(dp(12),0,dp(12),dp(12));
        fullscreenCamera.addView(zoom,zoomLayout);
        fullscreenZoom=new CameraZoom(image,in,out);
        root.addView(fullscreenCamera,new LinearLayout.LayoutParams(-1,0,1));

        View decor=getWindow().getDecorView();
        cameraWindowFlags=decor.getSystemUiVisibility();
        if (Build.VERSION.SDK_INT>=30 && getWindow().getInsetsController()!=null) {
            getWindow().getInsetsController().setSystemBarsBehavior(
                    android.view.WindowInsetsController.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE);
            getWindow().getInsetsController().hide(WindowInsets.Type.statusBars()|WindowInsets.Type.navigationBars());
        } else {
            decor.setSystemUiVisibility(cameraWindowFlags|View.SYSTEM_UI_FLAG_FULLSCREEN|
                    View.SYSTEM_UI_FLAG_HIDE_NAVIGATION|View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY);
        }
    }

    private void leaveFullscreenCamera() {
        if (fullscreenCamera==null) return;
        fullscreenZoom.detach();
        fullscreenZoom=null;
        fullscreenCamera.removeView(image);
        fullscreenCamera.removeView(notice);
        root.removeView(fullscreenCamera);
        fullscreenCamera=null;
        image.setAdjustViewBounds(true);
        notice.setPadding(0,0,0,0);
        notice.setBackground(null);
        body.addView(image,normalCameraPosition,new LinearLayout.LayoutParams(-1,-2));
        body.addView(notice,normalCameraPosition+1);
        for (View child:cameraHiddenViews) child.setVisibility(View.VISIBLE);
        cameraHiddenViews.clear();

        if (Build.VERSION.SDK_INT>=30 && getWindow().getInsetsController()!=null) {
            getWindow().getInsetsController().setSystemBarsBehavior(android.view.WindowInsetsController.BEHAVIOR_DEFAULT);
            getWindow().getInsetsController().show(WindowInsets.Type.statusBars()|WindowInsets.Type.navigationBars());
        } else {
            getWindow().getDecorView().setSystemUiVisibility(cameraWindowFlags);
        }
        root.requestApplyInsets();
    }
    private static final class WallCameraTile {
        final String id, name;
        final boolean room;
        ImageView picture;
        TextView status;
        Camera camera;
        long retryAfter;

        WallCameraTile(String id,String name,boolean room) {
            this.id=id;
            this.name=name;
            this.room=room;
        }
    }

    private void showCameraWall(boolean roomOnly) {
        Remote connection=remote;
        if (!useRemote || connection==null) return;
        wallRoomOnly=roomOnly;
        scaffold("camera-wall",modeName(),getString(roomOnly?R.string.camera_paired_server:R.string.camera_wall),this::showPrinters);
        long opened=page;
        wallHint=text(getString(R.string.henter_kamerabilde),14,MUTED,false);
        body.addView(wallHint);
        wallGrid=column();
        body.addView(wallGrid);
        if (roomOnly) full(body,getString(R.string.camera_wall),true,() -> showCameraWall(false));
        full(body,getString(R.string.octo_refresh),false,() -> showCameraWall(roomOnly));
        if (roomOnly) paragraph(body,getString(R.string.room_camera_setup));
        waitWallSources=roomOnly?1:1+printers.length();
        async(() -> new JSONArray(connection.roomCameras()), cameras -> {
            if (opened!=page || connection!=remote) return;
            for (int i=0;i<cameras.length();i++) {
                JSONObject camera=cameras.optJSONObject(i);
                if (camera!=null && !camera.optString("id").isEmpty()) addWallCamera(camera,true);
            }
            completeWallDiscovery();
        }, error -> {
            if (opened!=page || connection!=remote) return;
            completeWallDiscovery();
            if (wallCameras.isEmpty()) {
                wallHint.setText(message(error));
                wallHint.setVisibility(View.VISIBLE);
            }
        });
        if (!roomOnly) for (int i=0;i<printers.length();i++) {
            JSONObject printer=printers.optJSONObject(i);
            if (printer==null) { completeWallDiscovery(); continue; }
            String id=printer.optString("id");
            async(() -> new JSONObject(connection.call("status",id,"{}")), report -> {
                if (opened!=page || connection!=remote) return;
                JSONObject caps=report.optJSONObject("caps");
                if (caps!=null && caps.optBoolean("camera")) addWallCamera(printer,false);
                completeWallDiscovery();
            }, error -> {
                if (opened==page && connection==remote) completeWallDiscovery();
            });
        }
        timer.post(wallRefresh);
    }

    private void completeWallDiscovery() {
        waitWallSources--;
        if (!wallCameras.isEmpty()) wallHint.setVisibility(View.GONE);
        else if (waitWallSources==0) wallHint.setText(getString(R.string.camera_wall_empty));
    }

    private void addWallCamera(JSONObject device, boolean room) {
        WallCameraTile tile=new WallCameraTile(device.optString("id"),device.optString("name"),room);
        int columns=tileColumnCount();
        int index=wallCameras.size();
        LinearLayout line;
        if (index%columns==0) {
            line=row();
            line.setGravity(Gravity.TOP);
            wallGrid.addView(line);
            if (columns>1) line.setWeightSum(columns);
        } else {
            line=(LinearLayout)wallGrid.getChildAt(wallGrid.getChildCount()-1);
        }
        LinearLayout panel=column();
        panel.setPadding(dp(7),dp(7),dp(7),dp(7));
        panel.setBackground(shape(PANEL,EDGE,12));
        LinearLayout.LayoutParams params=new LinearLayout.LayoutParams(0,-2,1);
        params.setMargins(dp(3),dp(4),dp(3),dp(4));
        line.addView(panel,params);
        label(panel,tile.name);
        tile.picture=new ImageView(this);
        tile.picture.setAdjustViewBounds(true);
        tile.picture.setScaleType(ImageView.ScaleType.FIT_CENTER);
        // Reserve space for the first frame while the stream opens.
        tile.picture.setMinimumHeight(dp(columns>1?104:166));
        tile.picture.setBackground(shape(BG,EDGE,8));
        tile.picture.setContentDescription(tile.name);
        tile.picture.setOnClickListener(view -> openWallCamera(tile));
        panel.addView(tile.picture,new LinearLayout.LayoutParams(-1,-2));
        tile.status=text(getString(R.string.henter_kamerabilde),12,MUTED,false);
        panel.addView(tile.status);
        wallCameras.add(tile);
    }

    private void pollCameraWall() {
        Remote connection=remote;
        if (!visible || !screen.equals("camera-wall") || connection==null) return;
        int active=0;
        Rect bounds=new Rect();
        for (WallCameraTile tile:wallCameras) {
            if (tile.camera==null) continue;
            if (tile.picture.getGlobalVisibleRect(bounds) && bounds.height()>=dp(24)) active++;
            else stopWallCamera(tile);
        }
        long now=android.os.SystemClock.elapsedRealtime();
        for (WallCameraTile tile:wallCameras) {
            if (active>=WALL_STREAM_LIMIT) break;
            if (tile.camera!=null || now<tile.retryAfter || !tile.picture.getGlobalVisibleRect(bounds) || bounds.height()<dp(24)) continue;
            startWallCamera(connection,tile);
            active++;
        }
        timer.postDelayed(wallRefresh,300);
    }

    private void startWallCamera(Remote connection,WallCameraTile tile) {
        Camera active=tile.room?connection.roomCamera(tile.id):connection.camera(tile.id,true);
        tile.camera=active;
        streamFrames(wallCameraWorker,active,420,frame -> {
            if (tile.camera!=active || frame==null) return;
            if (tile.picture.getMinimumHeight()>0) tile.picture.setMinimumHeight(0);
            tile.picture.setImageBitmap(frame);
            tile.status.setVisibility(View.GONE);
        }, error -> {
            if (tile.camera!=active) return;
            stopWallCamera(tile);
            tile.retryAfter=android.os.SystemClock.elapsedRealtime()+(error instanceof OutOfMemoryError?5000:1500);
            tile.status.setText(getString(R.string.camera_wall_stale));
            tile.status.setVisibility(View.VISIBLE);
        });
    }

    private void stopWallCamera(WallCameraTile tile) {
        Camera active=tile.camera;
        tile.camera=null;
        if (active!=null) active.close();
    }

    private void stopWallCameras() {
        for (WallCameraTile tile:wallCameras) stopWallCamera(tile);
    }

    private void openWallCamera(WallCameraTile tile) {
        boolean returnToRoom=wallRoomOnly;
        wallViewerId=tile.id;
        wallViewerRoom=tile.room;
        scaffold("wall-viewer",modeName(),tile.name,() -> showCameraWall(returnToRoom));
        full(body,getString(R.string.camera_fullscreen),false,() -> enterFullscreenCamera(tile.name));
        cameraImage(body,false);
        startWallViewer();
    }

    private void startWallViewer() {
        if (!visible || remote==null || camera!=null || wallViewerId.isEmpty()) return;
        Camera source=wallViewerRoom?remote.roomCamera(wallViewerId):remote.camera(wallViewerId,false);
        runCamera(source,false);
    }

    private void cameraImage(LinearLayout container, boolean preview) {
        image=new ImageView(this);
        image.setAdjustViewBounds(!preview);
        image.setScaleType(preview?ImageView.ScaleType.CENTER_CROP:ImageView.ScaleType.FIT_CENTER);
        image.setBackground(shape(BG,EDGE,12));
        image.setContentDescription(preview?getString(R.string.apne_skriverens_kamera):getString(R.string.skriverens_kamera));
        if (lastCameraFrame!=null) image.setImageBitmap(lastCameraFrame);
        if (preview) {
            image.setOnClickListener(v -> dashboard("camera"));
            image.addOnLayoutChangeListener((view,l,t,r,b,ol,ot,or,ob) -> {
                if (view==image) updatePreview();
            });
        }
        container.addView(image,new LinearLayout.LayoutParams(-1,preview?dp(120):-2));
        notice=text(getString(R.string.henter_kamerabilde),13,MUTED,false);
        notice.setVisibility(lastCameraFrame==null?View.VISIBLE:View.GONE);
        container.addView(notice);
    }
    private void updatePreview() {
        if (!visible||(!screen.equals("overview")&&!screen.equals("control"))) return;
        Rect measured=new Rect();
        if (image!=null && cap("camera") && !editingTiles && image.getGlobalVisibleRect(measured) && measured.height()>=dp(24)) {
            startCamera(true);
        } else if (cameraPreview) {
            stopCamera();
        }
    }
    private void stopCamera() {
        Camera previous=camera;
        camera=null;
        if (previous!=null) previous.close();
    }
    private void startCamera(boolean preview) {
        if (!visible||!cap("camera")||camera!=null) return;
        Camera active=useRemote?remote.camera(printerId,preview):local.camera(printerId,preview);
        runCamera(active,preview);
    }

    private void runCamera(Camera active, boolean preview) {
        camera=active;
        cameraPreview=preview;
        diagnostics.event(preview?"Kamera: åpner forhåndsvisning":"Kamera: åpner full visning");
        long token=page;
        streamFrames(cameraWorker,active,preview?560:1400,frame -> {
            if (camera!=active||image==null||frame==null) return;
            lastCameraFrame=frame;
            image.setImageBitmap(frame);
            if (fullscreenZoom!=null) fullscreenZoom.refreshFrame();
            if (screen.equals("control")) updateMotionCameraCrop();
            if (notice!=null) notice.setVisibility(View.GONE);
        }, error -> {
            if (camera!=active) return;
            diagnostics.error("Kamera: strøm avbrutt",error);
            stopCamera();
            if (notice!=null) {
                notice.setText(error instanceof OutOfMemoryError?getString(R.string.kameraet_trenger_mer_ledig_minne):message(error));
                notice.setVisibility(View.VISIBLE);
            }
            if (error instanceof OutOfMemoryError) {
                lastCameraFrame=null;
                if (image!=null) image.setImageDrawable(null);
                return;
            }
            timer.postDelayed(() -> {
                if (!visible||camera!=null||page!=token) return;
                if (preview) updatePreview();
                else if (screen.equals("camera")) startCamera(false);
                else if (screen.equals("wall-viewer")) startWallViewer();
            },1500);
        });
    }

    private void streamFrames(ExecutorService executor,Camera active,int maxSize,
                              Consumer<Bitmap> onFrame,Consumer<Throwable> onError) {
        AtomicBoolean submitted=new AtomicBoolean();
        executor.submit(() -> {
            try {
                while (!Thread.currentThread().isInterrupted()) {
                    byte[] bytes=active.next();
                    if (!submitted.compareAndSet(false,true)) continue;
                    Bitmap frame=decodeCamera(bytes,maxSize);
                    runOnUiThread(() -> {
                        try { onFrame.accept(frame); }
                        finally { submitted.set(false); }
                    });
                }
            } catch (Exception | OutOfMemoryError e) {
                runOnUiThread(() -> onError.accept(e));
            } finally { active.close(); }
        });
    }
    private Bitmap decodeCamera(byte[] bytes,int maxSize) {
        BitmapFactory.Options opts=new BitmapFactory.Options();
        opts.inJustDecodeBounds=true;
        BitmapFactory.decodeByteArray(bytes,0,bytes.length,opts);
        if (opts.outWidth<1||opts.outHeight<1||opts.outWidth>8192||opts.outHeight>8192)
            throw new IllegalArgumentException(getString(R.string.ugyldig_kamerabilde));
        int scale=(Math.max(opts.outWidth,opts.outHeight)+maxSize-1)/maxSize;
        opts.inSampleSize=scale>1 ? Integer.highestOneBit(scale-1)<<1 : 1;
        opts.inPreferredConfig=Bitmap.Config.RGB_565;
        opts.inJustDecodeBounds=false;
        return BitmapFactory.decodeByteArray(bytes,0,bytes.length,opts);
    }

    private boolean cc1() { return printer.optString("kind").equals("cc1"); }

    private void renderControl() {
        int position=scroll.getScrollY();
        body.removeAllViews();
        controlRefresh.clear();
        image=null;
        notice=null;
        addSerialConnectionCard();
        if (cap("motion")) motionControls();
        scroll.setOnScrollChangeListener((view,x,y,oldX,oldY) -> updatePreview());
        if (cap("speed")) {
            LinearLayout speeds=card(body);
            boolean allowed=!cc1()||status.optJSONObject("caps").optBoolean("speed_enabled",true);
            int[] presets=cc1()?new int[]{50,100,130,160}:null;
            if (!allowed) paragraph(speeds,getString(R.string.utskriftshastighet_kan_endres_under_utskrift));
            new ValueControl(speeds,getString(R.string.utskriftshastighet),"%",cc1()?50:25,cc1()?160:200,presets,
                    () -> status.optInt("speed",100),allowed,0,value -> action(json("command","speed","value",value)));
        }
        if (cap("fan")) {
            LinearLayout c=card(body);
            label(c,getString(R.string.heading_vifter));
            JSONObject reading=status.optJSONObject("fans");
            if (cc1() && reading!=null) {
                for (String fan:new String[]{"ModelFan","AuxiliaryFan","BoxFan"}) {
                    if (!reading.has(fan)) continue;
                    new ValueControl(c,fanName(fan),"%",0,100,null,() -> fanValue(fan),true,
                            fan.equals("AuxiliaryFan")?70:100,value -> action(json("command","fan","fan",fan,"value",value)));
                }
            } else {
                new ValueControl(c,getString(R.string.delvifte),"%",0,100,null,() -> fanValue("fan"),true,100,
                        value -> action(json("command","fan","value",value)));
            }
        }
        if (cap("light")) {
            LinearLayout c=card(body);
            lightControl(c);
        }
        JSONObject heaters=status.optJSONObject("heaters");
        if (keys(heaters)>0) {
            LinearLayout c=card(body);
            label(c,getString(R.string.heading_varme));
            for (Iterator<String> it=heaters.keys();it.hasNext();) {
                String key=it.next();
                String name=heaters.optString(key);
                int limit=cc1()?(key.equals("heater_bed")?110:320):key.contains("bed")?120:key.contains("chamber")?80:300;
                new ValueControl(c,temperatureLabel(name),"°C",0,limit,null,() -> temperatureTarget(name),true,0,
                        value -> action(json("command","temperature","heater",key,"value",value)));
            }
        }
        if (cap("emergency")) full(body,getString(R.string.nodstopp),false,() -> confirm(getString(R.string.nodstopp), getString(R.string.skriveren_stopper_umiddelbart_og_ma_gjenopprettes_lokalt),
                () -> action(json("command","emergency"))));
        scroll.post(() -> {
            if (!screen.equals("control")) return;
            scroll.scrollTo(0,position);
            updatePreview();
        });
    }

    private int fanValue(String name) {
        JSONObject fans=status.optJSONObject("fans");
        return fans==null?0:(int)Math.round(fans.optDouble(name,0));
    }
    private int temperatureTarget(String name) {
        JSONObject temps=status.optJSONObject("temps");
        JSONObject sensor=temps==null?null:temps.optJSONObject(name);
        return sensor==null?0:(int)Math.round(sensor.optDouble("target",0));
    }
    private boolean lightOn() {
        JSONObject light=status.optJSONObject("light");
        return light!=null&&(light.optInt("SecondLight")==1||light.optBoolean("SecondLight"));
    }
    private void lightControl(LinearLayout c) {
        Switch lamp=new Switch(this);
        lamp.setText(getString(R.string.belysning));
        lamp.setTextColor(TEXT);
        lamp.setMinHeight(dp(46));
        lamp.setChecked(lightOn());
        lamp.setThumbTintList(toggleColors());
        c.addView(lamp,new LinearLayout.LayoutParams(-1,-2));
        lamp.setOnClickListener(v -> {
            boolean requested=lamp.isChecked();
            lamp.setChecked(lightOn());
            action(json("command","light","on",requested));
        });
        controlRefresh.add(() -> lamp.setChecked(lightOn()));
    }
    private ColorStateList toggleColors() {
        return new ColorStateList(new int[][]{new int[]{android.R.attr.state_checked},new int[]{}},new int[]{GREEN,MUTED});
    }

    private void motionControls() {
        LinearLayout c=card(body);
        label(c,getString(R.string.heading_bevegelse));
        LinearLayout coordinates=row();
        TextView[] position=new TextView[3];
        for (int i=0;i<position.length;i++) {
            position[i]=text("",13,TEXT,true);
            position[i].setGravity(Gravity.CENTER);
            coordinates.addView(position[i],new LinearLayout.LayoutParams(0,dp(34),1));
        }
        c.addView(coordinates);
        Runnable update=() -> {
            JSONArray array=status.optJSONArray("position");
            String[] csv=display(status,"position").split(",");
            for (int i=0;i<position.length;i++) {
                double value=array!=null?array.optDouble(i):Double.NaN;
                if (array==null&&i<csv.length) {
                    try { value=Double.parseDouble(csv[i].trim()); } catch (NumberFormatException ignored) {}
                }
                String measurement=Double.isFinite(value)?String.format(getResources().getConfiguration().getLocales().get(0),"%.2f",value):"—";
                position[i].setText("XYZ".charAt(i)+"  "+measurement);
            }
        };
        update.run();
        controlRefresh.add(update);
        if (!idle()) paragraph(c,getString(R.string.bevegelse_og_home_er_tilgjengelig_nar_skriveren));
        space(c,6);
        MotionPad pad=new MotionPad(this,BG,GREEN);
        c.addView(pad,new LinearLayout.LayoutParams(-1,-2));
        bindMotion(pad.sector(0),"Y+","y",1);
        bindMotion(pad.sector(1),"X+","x",1);
        bindMotion(pad.sector(2),"Y−","y",-1);
        bindMotion(pad.sector(3),"X−","x",-1);
        bindMotion(pad.side(0),cc1()?"Z ↑":"Z+","z",cc1()?-1:1);
        bindMotion(pad.side(1),"⌂ Z","z",0);
        bindMotion(pad.side(2),cc1()?"Z ↓":"Z−","z",cc1()?1:-1);
        bindMotion(pad.side(3),"⌂ Y","y",0);
        bindMotion(pad.side(5),"⌂ X","x",0);
        showMotionCamera(pad);
        space(c,10);
        LinearLayout steps=row();
        String[] stepsText={String.format(getResources().getConfiguration().getLocales().get(0),"%.1f mm",0.5),"1 mm","10 mm","100 mm"};
        Button[] buttons=new Button[stepsText.length];
        for (int i=0;i<stepsText.length;i++) {
            final int index=i;
            tile(steps,stepsText[i],i==movementStep,() -> {
                movementStep=index;
                for (int k=0;k<buttons.length;k++) {
                    boolean selected=k==index;
                    buttons[k].setTextColor(selected?BG:TEXT);
                    buttons[k].setBackground(shape(selected?GREEN:PANEL,selected?0:EDGE,12));
                    buttons[k].setSelected(selected);
                }
            });
            buttons[i]=(Button)steps.getChildAt(i);
            buttons[i].setSelected(i==movementStep);
            buttons[i].setTextSize(12);
            buttons[i].setPadding(dp(3),dp(7),dp(3),dp(7));
        }
        c.addView(steps);
        space(c,7);
        Button home=full(c,getString(R.string.home_alle),false,() -> {});
        bindMotion(home,getString(R.string.home_alle),"xyz",0);
    }

    private void showMotionCamera(MotionPad pad) {
        FrameLayout preview=pad.preview();
        boolean available=cap("camera");
        if (available) {
            image=new ImageView(this);
            image.setScaleType(ImageView.ScaleType.FIT_CENTER);
            image.setContentDescription(getString(R.string.skriverens_kamera));
            if (lastCameraFrame!=null) image.setImageBitmap(lastCameraFrame);
            preview.addView(image,new FrameLayout.LayoutParams(-1,-1));
            image.addOnLayoutChangeListener((view,l,t,r,b,ol,ot,or,ob) -> {
                if (view==image) updatePreview();
            });
        }
        notice=text(getString(available?R.string.henter_kamerabilde:R.string.motion_no_camera),12,MUTED,false);
        notice.setGravity(Gravity.CENTER);
        preview.addView(notice,new FrameLayout.LayoutParams(-1,-1));
        if (available && lastCameraFrame!=null) notice.setVisibility(View.GONE);
        LinearLayout zoom=pad.zoomControls();
        Button in=button("⊕",false,() -> {});
        Button out=button("⊖",false,() -> {});
        in.setContentDescription(getString(R.string.motion_zoom_in));
        out.setContentDescription(getString(R.string.motion_zoom_out));
        for (Button button:new Button[]{in,out}) {
            button.setMinHeight(0);
            button.setMinimumHeight(0);
            button.setTextColor(GREEN);
            button.setTextSize(17);
            button.setPadding(0,0,0,0);
            button.setBackground(shape(BG,GREEN,4));
            zoom.addView(button,new LinearLayout.LayoutParams(-1,0,1));
        }
        Runnable updateZoom=() -> {
            updateMotionCameraCrop();
            in.setEnabled(available && motionCameraZoom<4);
            out.setEnabled(available && motionCameraZoom>-2);
            in.setAlpha(in.isEnabled()?1f:.45f);
            out.setAlpha(out.isEnabled()?1f:.45f);
        };
        in.setOnClickListener(view -> { motionCameraZoom=Math.min(4,motionCameraZoom+1); updateZoom.run(); });
        out.setOnClickListener(view -> { motionCameraZoom=Math.max(-2,motionCameraZoom-1); updateZoom.run(); });
        updateZoom.run();
    }

    private void updateMotionCameraCrop() {
        if (image==null || lastCameraFrame==null) return;
        int width=lastCameraFrame.getWidth(), height=lastCameraFrame.getHeight();
        float longer=Math.max(width,height);
        float cover=longer/Math.min(width,height);
        // Fit the frame's full diagonal inside the circular camera window.
        float fit=(float)(longer/Math.hypot(width,height));
        float scale=motionCameraZoom>=0?cover*(1+motionCameraZoom*.5f)
                : cover+(fit-cover)*(-motionCameraZoom*.5f);
        image.setScaleX(scale);
        image.setScaleY(scale);
    }

    private void bindMotion(Button button,String caption,String axis,int direction) {
        button.setText(caption);
        String home=axis.equals("x")?getString(R.string.home_x):axis.equals("y")?getString(R.string.home_y):
                axis.equals("z")?getString(R.string.home_z):getString(R.string.home_alle);
        if (direction==0) button.setContentDescription(home);
        button.setOnClickListener(view -> {
            if (direction==0) {
                confirm(home,getString(R.string.kontroller_at_byggeplaten_er_fri),() -> action(json("command","home","axis",axis)));
            } else {
                double[] steps={0.5,1,10,100};
                double distance=direction*steps[movementStep];
                Runnable move=() -> action(json("command","move","axis",axis,"value",distance));
                if (movementStep==3) confirm(getString(R.string.flytt_100_mm),getString(R.string.kontroller_at_aksen_har_fri_bane),move);
                else move.run();
            }
        });
        Runnable update=() -> {
            JSONObject axes=status.optJSONObject("motion_axes");
            boolean supported=axes==null || (axis.equals("xyz")?axes.optBoolean("x")&&axes.optBoolean("y")&&axes.optBoolean("z"):axes.optBoolean(axis));
            button.setEnabled(supported && idle());
            button.setAlpha(button.isEnabled()?1f:.55f);
        };
        update.run();
        controlRefresh.add(update);
    }

    private final class ValueControl {
        final EditText entry;
        final SeekBar slider;
        final Button apply;
        final TextView note;
        final Switch toggle;
        final int min,max;
        final int[] presets;
        final IntSupplier reading;
        final boolean enabled;
        boolean writing;
        boolean dirty;
        int previousOn;

        ValueControl(LinearLayout parent,String title,String unit,int min,int max,int[] presets,
                     IntSupplier reading,boolean enabled,int defaultOn,Result<Integer> set) {
            this.min=min;
            this.max=max;
            this.presets=presets;
            this.reading=reading;
            this.enabled=enabled;
            previousOn=defaultOn;
            LinearLayout titleRow=row();
            titleRow.addView(text(title,15,TEXT,true),new LinearLayout.LayoutParams(0,-2,1));
            toggle=defaultOn>0?new Switch(MainActivity.this):null;
            if (toggle!=null) {
                toggle.setContentDescription(title+(" "+getString(R.string.pa_eller_av)));
                toggle.setThumbTintList(toggleColors());
                toggle.setEnabled(enabled);
                titleRow.addView(toggle,dp(56),dp(42));
                toggle.setOnClickListener(v -> {
                    int current=entered();
                    if (current>0) previousOn=current;
                    draft(toggle.isChecked()?previousOn:0);
                });
            }
            parent.addView(titleRow);
            LinearLayout controls=row();
            slider=new SeekBar(MainActivity.this);
            slider.setContentDescription(title+" skyveknapp");
            slider.setMax(presets==null?max-min:presets.length-1);
            slider.setProgressTintList(ColorStateList.valueOf(GREEN));
            slider.setThumbTintList(ColorStateList.valueOf(GREEN));
            slider.setEnabled(enabled);
            controls.addView(slider,new LinearLayout.LayoutParams(0,dp(48),1));
            entry=new EditText(MainActivity.this);
            entry.setContentDescription(getString(R.string.setting_measure,title,getString(unit.equals("%")?R.string.prosent:R.string.grader)));
            entry.setSingleLine();
            entry.setInputType(InputType.TYPE_CLASS_NUMBER);
            entry.setImeOptions(EditorInfo.IME_ACTION_DONE);
            entry.setTextColor(TEXT);
            entry.setTextSize(16);
            entry.setGravity(Gravity.CENTER);
            entry.setPadding(dp(3),0,dp(3),0);
            entry.setSelectAllOnFocus(true);
            entry.setEnabled(enabled);
            entry.setBackground(shape(BG,EDGE,9));
            controls.addView(entry,dp(55),dp(44));
            TextView suffix=text(unit,13,MUTED,true);
            suffix.setPadding(dp(5),0,dp(6),0);
            controls.addView(suffix);
            apply=button(getString(R.string.bruk),true,() -> {
                int value=entered();
                if (!valid(value)) return;
                if (busy) return;
                dirty=false;
                sync(value);
                try { set.accept(value); } catch (Exception e) { showError(message(e)); }
            });
            apply.setContentDescription((getString(R.string.bruk)+" ")+title.toLowerCase(getResources().getConfiguration().getLocales().get(0)));
            controls.addView(apply);
            parent.addView(controls);
            note=text("",12,MUTED,false);
            parent.addView(note);
            space(parent,9);
            entry.addTextChangedListener(new TextWatcher() {
                @Override public void beforeTextChanged(CharSequence s,int start,int count,int after) {}
                @Override public void onTextChanged(CharSequence s,int start,int before,int count) {
                    if (!writing) {
                        dirty=true;
                        sync(entered());
                    }
                }
                @Override public void afterTextChanged(Editable s) {}
            });
            entry.setOnEditorActionListener((v,actionId,event) -> {
                if (actionId!=EditorInfo.IME_ACTION_DONE) return false;
                InputMethodManager input=getSystemService(InputMethodManager.class);
                if (input!=null) input.hideSoftInputFromWindow(entry.getWindowToken(),0);
                entry.clearFocus();
                return true;
            });
            slider.setOnSeekBarChangeListener(new SeekBar.OnSeekBarChangeListener() {
                @Override public void onStartTrackingTouch(SeekBar bar) { dirty=true; }
                @Override public void onStopTrackingTouch(SeekBar bar) {}
                @Override public void onProgressChanged(SeekBar bar,int position,boolean user) {
                    if (user) draft(presets==null?min+position:presets[position]);
                }
            });
            read();
            controlRefresh.add(this::read);
        }
        void draft(int value) {
            dirty=true;
            write(value);
        }
        boolean valid(int value) {
            if (presets==null) return value>=min&&value<=max;
            for (int preset:presets) if (value==preset) return true;
            return false;
        }
        int entered() {
            try { return Integer.parseInt(value(entry)); } catch (NumberFormatException e) { return -1; }
        }
        void read() {
            if (!dirty && (!entry.hasFocus()||entered()!=reading.getAsInt())) {
                int value=reading.getAsInt();
                if (toggle!=null&&value>0) previousOn=value;
                write(value);
            }
        }
        void write(int value) {
            writing=true;
            entry.setText(String.valueOf(value));
            entry.setSelection(entry.length());
            writing=false;
            sync(value);
        }
        void sync(int value) {
            boolean valid=valid(value);
            if (valid) {
                if (presets==null) slider.setProgress(value-min);
                else for (int i=0;i<presets.length;i++) if (value==presets[i]) slider.setProgress(i);
                if (toggle!=null) toggle.setChecked(value>0);
            }
            String hint="";
            if (!valid) hint=presets==null?(getString(R.string.velg)+" ")+min+"–"+max:getString(R.string.velg_50_100_130_eller_160);
            else if (presets!=null) {
                switch (value) {
                    case 50: hint=getString(R.string.silent);break;
                    case 100: hint=getString(R.string.balanced);break;
                    case 130: hint=getString(R.string.sport);break;
                    case 160: hint=getString(R.string.ludicrous);break;
                    default:break;
                }
            }
            note.setText(hint);
            note.setTextColor(valid?MUTED:RED);
            note.setVisibility(hint.isEmpty()?View.GONE:View.VISIBLE);
            apply.setEnabled(enabled&&valid&&dirty);
            apply.setAlpha(apply.isEnabled()?1f:.45f);
        }
    }

    private void action(JSONObject data) {
        boolean mode=useRemote;
        String id=printerId, current=screen;
        operation(getString(R.string.sender_til_skriveren),() -> call(mode,"action",id,data),reply -> {
            if (current.equals("files") && !data.optString("command").equals("start")) dashboard("files");
            else if (current.equals("control")) refreshAfterAction(page,0);
            else { dashboard("overview"); refresh(false); }
        });
    }
    private void refreshAfterAction(long token,int attempt) {
        if (token!=page||!screen.equals("control")) return;
        if (refreshing && attempt<15) timer.postDelayed(() -> refreshAfterAction(token,attempt+1),200);
        else refresh(false);
    }
    private void detail(String op,Result<String> success) {
        boolean mode=useRemote;
        String id=printerId;
        long token=page;
        async(() -> call(mode,op,id,null), data -> { if (token==page) success.accept(data); },
                e -> { if (token==page) { showOperation(message(e)); Toast.makeText(this,message(e),Toast.LENGTH_LONG).show(); } });
    }
    private String call(boolean mode,String op,String id,JSONObject data) throws Exception {
        String value=data==null?"{}":data.toString();
        return mode ? remote.call(op,id,value) : local.call(op,id,value);
    }
    private void confirm(String title,String message,Runnable done) {
        if (busy) return;
        new AlertDialog.Builder(this).setTitle(title).setMessage(message).setNegativeButton(getString(R.string.tilbake),null)
                .setPositiveButton(getString(R.string.bekreft),(d,w) -> done.run()).show();
    }
    private void showError(String error) {
        if (!error.isEmpty()) new AlertDialog.Builder(this).setTitle("Centauri3D").setMessage(error).setPositiveButton("OK",null).show();
    }
    private String message(Throwable error) {
        String value=error.getMessage();
        return value==null||value.isEmpty()?getString(R.string.operasjonen_kunne_ikke_fullfores):BackendMessages.render(this,value);
    }
    private interface Result<T> { void accept(T value) throws Exception; }
    private <T> void operation(String label, Callable<T> job, Result<T> success) {
        if (busy) return;
        busy=true;
        long token=page;
        showOperation(label);
        async(job,result -> {
            busy=false;
            showOperation("");
            if (token==page) success.accept(result);
        },e -> {
            busy=false;
            showOperation("");
            if (token==page) showError(message(e));
        });
    }
    private <T> void async(Callable<T> job,Result<T> success,Result<Throwable> failure) {
        worker.submit(() -> {
            try {
                T result=job.call();
                runOnUiThread(() -> {
                    if (isDestroyed()||isFinishing()) return;
                    try { success.accept(result); }
                    catch (Exception e) { showError(message(e)); }
                });
            } catch (Exception e) {
                runOnUiThread(() -> {
                    if (isDestroyed()||isFinishing()) return;
                    try { failure.accept(e); }
                    catch (Exception nested) { showError(message(nested)); }
                });
            }
        });
    }
    private static JSONObject json(Object... pairs) {
        JSONObject result=new JSONObject();
        for (int i=0;i<pairs.length;i+=2) {
            try { result.put((String)pairs[i],pairs[i+1]); }
            catch (org.json.JSONException e) { throw new IllegalArgumentException(e); }
        }
        return result;
    }
}
