package no.centauri3d.app;

import android.app.Activity;
import android.app.AlertDialog;
import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.Intent;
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
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

import mobile.Camera;
import mobile.Local;
import mobile.Mobile;
import mobile.Pairing;
import mobile.Remote;
import org.json.JSONArray;
import org.json.JSONObject;

public final class MainActivity extends Activity {
    private static final int BG = 0xff0c100d, PANEL = 0xff161d17, EDGE = 0xff29372b;
    private static final int TEXT = 0xfff1f6ed, MUTED = 0xffa5b5a5, GREEN = 0xff36f34f, RED = 0xffffa79c;
    private static final int PICK_FILE = 40, SCAN_PAIR = 41, SAVE_VIDEO = 42, PRINT_PERMISSION = 43, INSTALL_PERMISSION = 44;
    private final Handler timer = new Handler(Looper.getMainLooper());
    private final ExecutorService worker = Executors.newFixedThreadPool(3);
    private final ExecutorService cameraWorker = Executors.newSingleThreadExecutor();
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
    private boolean editingTiles;
    private boolean draggingTile;
    private int movementStep=1;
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
    private boolean notificationMode;
    private LinearLayout updateSummary;
    private JSONObject appUpdate, serverUpdate;
    private String appUpdateError="", serverUpdateError="";
    private long nextUpdateCheck;
    private boolean checkingUpdates;
    private Remote checkedServer;
    private final Runnable clock = new Runnable() {
        @Override public void run() {
            if (!visible) return;
            if (screen.equals("printers")) refreshPrinterSummaries();
            else if (screen.equals("overview") || screen.equals("control")) refresh(false);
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
                connectionNote = "Serveren må pares på nytt.";
                welcome();
            }
        } else {
            welcome();
        }
        if (getIntent().getBooleanExtra("showUpdates",false)) updatesPage();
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
        if (!printerId.isEmpty() && monitorEnabled()) startPrintMonitor();
        checkUpdates(false);
        if (screen.equals("camera")) startCamera(false);
        else if (screen.equals("overview")) updatePreview();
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
        stopCamera();
        super.onPause();
    }
    @Override protected void onDestroy() {
        stopCamera();
        cameraWorker.shutdownNow();
        worker.shutdownNow();
        super.onDestroy();
    }
    @Override public void onConfigurationChanged(Configuration configuration) {
        super.onConfigurationChanged(configuration);
        if (screen.equals("overview")) renderOverview();
    }
    @Override public void onBackPressed() {
        switch (screen) {
            case "welcome": super.onBackPressed(); break;
            case "overview": case "add": case "discover": showPrinters(); break;
            case "updates": closeUpdates(); break;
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
    private void full(LinearLayout target, String caption, boolean accent, Runnable work) {
        LinearLayout.LayoutParams params = new LinearLayout.LayoutParams(-1,-2);
        params.bottomMargin = dp(8);
        target.addView(button(caption,accent,work),params);
    }
    private void tile(LinearLayout line, String caption, boolean accent, Runnable work) {
        LinearLayout.LayoutParams params = new LinearLayout.LayoutParams(0,-2,1);
        if (line.getChildCount() > 0) params.leftMargin = dp(6);
        line.addView(button(caption,accent,work),params);
    }

    private void scaffold(String name, String eyebrow, String title, Runnable back) {
        stopCamera();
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
                if (bottomNav!=null) bottomNav.setVisibility(insets.isVisible(WindowInsets.Type.ime())?View.GONE:View.VISIBLE);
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
            nav.setContentDescription("Tilbake");
            nav.setOnClickListener(v -> back.run());
            bar.addView(nav, dp(48), dp(46));
            View gap = new View(this);
            bar.addView(gap, dp(11), 1);
        } else {
            ImageView mark = new ImageView(this);
            mark.setImageResource(R.drawable.ic_launcher);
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
        if (busy) showOperation("Arbeider …");
    }
    private void showOperation(String message) {
        if (operationNotice == null) return;
        operationNotice.setText(message);
        operationNotice.setVisibility(message.isEmpty() ? View.GONE : View.VISIBLE);
    }

    private void welcome() {
        scaffold("welcome","3D-UTSKRIFT","Centauri3D",null);
        space(body, 8);
        LinearLayout card = card(body);
        card.addView(text("Velg tilkobling", 21, TEXT, true));
        space(card,7);
        paragraph(card,"Styr skriveren på hjemmenettet, eller koble til en paret server når du er ute.");
        space(card,14);
        full(card,"Lokalt nettverk",true,() -> {
            if (local == null) { showError(connectionNote); return; }
            prefs.edit().putString("mode","local").apply();
            enter(false);
        });
        full(card,prefs.contains("secret") ? "Bruk paret server" : "Par med server",false,() -> {
            if (prefs.contains("secret")) {
                try {
                    remote = Mobile.connect(prefs.getString("address",""),prefs.getString("pin",""),
                            Vault.open(prefs.getString("secret","")));
                    prefs.edit().putString("mode","remote").apply();
                    enter(true);
                    return;
                } catch (Exception ignored) { connectionNote = "Par serveren på nytt."; }
            }
            localPair("");
        });
        full(body,"Diagnostikk",false,() -> diagnosticsPage(this::welcome));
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
        scaffold("pair","FJERNTILGANG","Manuell paring",() -> localPair(selectedAddress));
        LinearLayout c = card(body);
        EditText address = input(c,"Adresse","skriver.mittdomene.no:8553",selectedAddress.isEmpty()?prefs.getString("address",""):selectedAddress,false);
        EditText user = input(c,"Brukernavn","admin","",false);
        EditText password = input(c,"Passord","","",true);
        EditText pin = input(c,"Serverens fingeravtrykk","64 tegn fra serveren",prefs.getString("pin",""),false);
        full(c,"Par server",true,() -> {
            String endpoint = value(address), fingerprint = value(pin), name = value(user), pw = password.getText().toString();
            operation("Parer med server …",() -> {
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
        paragraph(body,"Bruk fingeravtrykket som vises på din Debian-server.");
    }
    private void localPair(String address) {
        scaffold("local-pair","SERVER","Par med server",this::welcome);
        LinearLayout c=card(body);
        if (!address.isEmpty()) {
            c.addView(text(address,17,TEXT,true));
            space(c,6);
        }
        full(c,"Finn server på lokalnettet",false,this::findServers);
        full(c,"Skann QR-kode",true,() -> {
            scannedServer=address;
            startActivityForResult(new Intent(this,QrScanActivity.class),SCAN_PAIR);
        });
        paragraph(c,"Lag en engangskode på serveren med centauri3d pair-code.");
        space(c,10);
        EditText code=input(c,"Engangskode","Lim inn koden fra serveren","",true);
        full(c,"Bruk engangskode",false,() -> useInvitation(value(code),address));
        full(body,"Par manuelt",false,() -> manualPair(address));
    }

    private void findServers() {
        scaffold("find-server","LOKALT NETTVERK","Finn server",() -> localPair(""));
        paragraph(body,"Leter etter Centauri3D-servere …");
        long token=page;
        async(() -> new JSONArray(Mobile.discoverServers(lanAddresses())), list -> {
            if (page!=token) return;
            body.removeAllViews();
            if (list.length()==0) paragraph(body,"Fant ingen server på samme lokalnett.");
            for (int i=0;i<list.length();i++) {
                JSONObject offer=list.optJSONObject(i);
                if (offer==null) continue;
                String address=offer.optString("address");
                String name=offer.optString("name");
                LinearLayout c=card(body);
                full(c,name.isEmpty()?"Centauri3D-server":name,true,() -> localPair(address));
                paragraph(c,address);
            }
            space(body,8);
            full(body,"Skann eller lim inn kode",false,() -> localPair(""));
            full(body,"Par manuelt",false,() -> manualPair(""));
        }, error -> {
            if (page!=token) return;
            body.removeAllViews();
            paragraph(body,message(error));
            full(body,"Skann eller lim inn kode",true,() -> localPair(""));
            full(body,"Par manuelt",false,() -> manualPair(""));
        });
    }

    private void useInvitation(String code,String address) {
        operation("Parer lokalt …",() -> {
            Pairing result=Mobile.pairLocal(code,address);
            String endpoint=result.getAddress(), pin=result.getFingerprint();
            Remote connection=Mobile.connect(endpoint,pin,result.getToken());
            String sealed;
            try {
                sealed=Vault.seal(result.getToken());
                if (!prefs.edit().putString("address",endpoint).putString("pin",pin).putString("secret",sealed)
                        .putString("mode","remote").commit()) throw new IllegalStateException("Kunne ikke lagre paringen");
            } catch (Exception e) {
                try { connection.logout(); } catch (Exception ignored) {}
                throw e;
            }
            return connection;
        },connection -> { remote=connection;enter(true); });
    }

    private void diagnosticsPage(Runnable back) {
        scaffold("diagnostics","APP","Diagnostikk",back);
        LinearLayout c=card(body);
        Switch detailed=new Switch(this);
        detailed.setText("Detaljert logging");
        detailed.setTextColor(TEXT);
        detailed.setChecked(diagnostics.enabled());
        detailed.setThumbTintList(toggleColors());
        detailed.setMinHeight(dp(46));
        c.addView(detailed);
        Switch preview=new Switch(this);
        preview.setText("Kameraforhåndsvisning");
        preview.setTextColor(TEXT);
        preview.setChecked(prefs.getBoolean("cameraPreview",true));
        preview.setThumbTintList(toggleColors());
        preview.setMinHeight(dp(46));
        c.addView(preview);
        preview.setOnCheckedChangeListener((button,checked) -> prefs.edit().putBoolean("cameraPreview",checked).apply());
        paragraph(c,"Loggen lagres på telefonen. Bruk Del rapport når du vil sende den videre.");
        space(c,8);
        TextView report=text(diagnostics.report(),13,MUTED,false);
        report.setTextIsSelectable(true);
        detailed.setOnCheckedChangeListener((button,checked) -> {
            diagnostics.setEnabled(checked);
            report.setText(diagnostics.report());
        });
        full(c,"Del rapport",true,() -> {
            Intent intent=new Intent(Intent.ACTION_SEND).setType("text/plain")
                    .putExtra(Intent.EXTRA_SUBJECT,"Centauri3D diagnostikk")
                    .putExtra(Intent.EXTRA_TEXT,diagnostics.report());
            startActivity(Intent.createChooser(intent,"Del rapport"));
        });
        full(c,"Oppdater rapport",false,() -> report.setText(diagnostics.report()));
        full(c,"Tøm rapport",false,() -> confirm("Tøm rapport","Diagnostikkloggen på denne telefonen fjernes.",() -> {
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
        scaffold("printers",modeName(),"Skrivere",this::welcome);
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
        label(body, "DINE SKRIVERE");
        if (printers.length() == 0) {
            LinearLayout c = card(body);
            c.addView(text("Ingen skrivere lagt til",17,TEXT,true));
            space(c,5);
            paragraph(c,useRemote ? "Søket kjøres på nettverket der serveren står." : "Søk på Wi-Fi eller skriv inn skriverens IP-adresse.");
        }
        for (int i=0;i<printers.length();i++) {
            JSONObject item = printers.optJSONObject(i);
            if (item == null) continue;
            LinearLayout c = card(body);
            LinearLayout actions=row();
            tile(actions,item.optString("name"),false,() -> select(item));
            Button menu=button("⋯",false,() -> removePrinter(item));
            menu.setContentDescription("Fjern "+item.optString("name"));
            LinearLayout.LayoutParams menuSize=new LinearLayout.LayoutParams(dp(48),-2);
            menuSize.leftMargin=dp(8);
            actions.addView(menu,menuSize);
            c.addView(actions);
            space(c,5);
            paragraph(c,model(item.optString("kind")) + "  ·  " + item.optString("address"));
            space(c,6);
            printerSummaries.put(item.optString("id"),new PrinterSummary(c));
        }
        LinearLayout tools = row();
        tile(tools,"Søk på nettverket",true,this::discover);
        tile(tools,"Oppgi IP",false,() -> add(new JSONObject()));
        body.addView(tools);
        space(body,12);
        refreshPrinterSummaries();
        full(body,"Diagnostikk",false,() -> diagnosticsPage(this::showPrinters));
        addUpdateSummary();
        if (useRemote) {
            full(body,"Par på nytt",false,() -> localPair(""));
            full(body,"Fjern serverparing",false,() -> confirm("Fjern serverparing",
                    "Denne telefonen mister tilgangen til serveren.",() -> operation("Fjerner paring …",() -> {
                        remote.logout();
                        return true;
                    }, done -> forget())));
            full(body,"Glem server på telefonen",false,() -> confirm("Glem server på telefonen",
                    "Paringen på serveren utløper etter 90 dager. Du kan trekke den tilbake på serveren.",this::forget));
        }
    }
    private final class PrinterSummary {
        final TextView description;
        final TextView remaining;
        final ProgressBar progress;
        PrinterSummary(LinearLayout card) {
            description=text("Henter status …",14,MUTED,true);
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
            remaining.setText(Double.isFinite(eta) ? (current.optBoolean("remaining_estimated")?"Ca. ":"")+duration(eta)+" igjen" : "Gjenstående tid ukjent");
        }
        void offline() {
            description.setText("Frakoblet");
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
                if (page==token && shown!=null) shown.display(result);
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
        if (!appLatest.isEmpty()) paragraph(updateSummary,"Appversjon "+appLatest+" er tilgjengelig.");
        if (!serverLatest.isEmpty()) paragraph(updateSummary,"Serveroppdatering "+serverLatest+" er tilgjengelig.");
        full(updateSummary,"Oppdateringer",!appLatest.isEmpty()||!serverLatest.isEmpty(),this::updatesPage);
    }

    private static String availableVersion(JSONObject status) {
        JSONObject latest=status==null?null:status.optJSONObject("latest");
        return latest!=null && status.optBoolean("available")?latest.optString("version"):"";
    }

    private void updatesPage() {
        scaffold("updates","CENTAURI3D","Oppdateringer",this::closeUpdates);
        showUpdateDetails();
        checkUpdates(false);
    }

    private void closeUpdates() {
        if (prefs.contains("mode")) showPrinters();
        else welcome();
    }

    private void showUpdateDetails() {
        body.removeAllViews();
        LinearLayout app=card(body);
        label(app,"ANDROID");
        paragraph(app,"Installert versjon "+installedVersion());
        String latest=availableVersion(appUpdate);
        if (!latest.isEmpty()) {
            paragraph(app,"Versjon "+latest+" er tilgjengelig.");
            full(app,"Last ned og installer",true,this::downloadAppUpdate);
        } else paragraph(app,!appUpdateError.isEmpty()?appUpdateError:appUpdate==null?"Henter oppdateringsstatus …":"Appen er oppdatert.");
        if (useRemote && remote!=null) {
            LinearLayout server=card(body);
            label(server,"PARET SERVER");
            if (serverUpdate!=null) paragraph(server,"Installert versjon "+serverUpdate.optString("installed"));
            String serverLatest=availableVersion(serverUpdate);
            if (!serverLatest.isEmpty()) {
                paragraph(server,"Versjon "+serverLatest+" er tilgjengelig. Velg Oppdateringer → Last ned oppdatering i serverens kontrollpanel.");
            } else paragraph(server,!serverUpdateError.isEmpty()?serverUpdateError:serverUpdate==null?"Henter serverstatus …":"Serveren er oppdatert.");
        }
        full(body,checkingUpdates?"Sjekker …":"Sjekk etter oppdateringer",false,() -> checkUpdates(true));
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
                    report.put("serverError",error.equals("Serveren svarte HTTP 404")
                            ?"Denne serverversjonen støtter ikke oppdateringssjekk ennå. Installer versjon 0.3.5 eller nyere fra GitHub.":error);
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
        String version=availableVersion(serverUpdate);
        if (version.isEmpty() || !hasNotificationPermission()) return;
        String marker=prefs.getString("address","")+"|"+version;
        if (marker.equals(prefs.getString("notifiedServerUpdate",""))) return;
        NotificationManager manager=getSystemService(NotificationManager.class);
        if (!manager.areNotificationsEnabled()) return;
        String channel="server_updates";
        if (Build.VERSION.SDK_INT>=26)
            manager.createNotificationChannel(new NotificationChannel(channel,"Serveroppdateringer",NotificationManager.IMPORTANCE_DEFAULT));
        Notification.Builder notification=Build.VERSION.SDK_INT>=26?new Notification.Builder(this,channel):new Notification.Builder(this);
        Intent open=new Intent(this,MainActivity.class).addFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP|Intent.FLAG_ACTIVITY_SINGLE_TOP)
                .putExtra("showUpdates",true);
        manager.notify(1286,notification.setSmallIcon(R.drawable.ic_print_notification).setContentTitle("Centauri3D-serveroppdatering")
                .setContentText("Versjon "+version+" er tilgjengelig.").setAutoCancel(true)
                .setContentIntent(PendingIntent.getActivity(this,1286,open,PendingIntent.FLAG_IMMUTABLE|PendingIntent.FLAG_UPDATE_CURRENT)).build());
        prefs.edit().putString("notifiedServerUpdate",marker).apply();
    }

    private void downloadAppUpdate() {
        File apk=UpdatePackageProvider.file(this);
        operation("Laster ned og kontrollerer APK …",() -> {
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
            throw new IllegalStateException("Den nedlastede APK-en har feil pakkenavn.");
        Signature[] expected=Build.VERSION.SDK_INT>=28 && installed.signingInfo!=null?installed.signingInfo.getApkContentsSigners():installed.signatures;
        Signature[] received=Build.VERSION.SDK_INT>=28 && archive.signingInfo!=null?archive.signingInfo.getApkContentsSigners():archive.signatures;
        if (expected==null || expected.length==0 || !Arrays.equals(expected,received))
            throw new IllegalStateException("Oppdateringen er signert med en annen nøkkel.");
        long current=Build.VERSION.SDK_INT>=28?installed.getLongVersionCode():installed.versionCode;
        long next=Build.VERSION.SDK_INT>=28?archive.getLongVersionCode():archive.versionCode;
        if (next<=current) throw new IllegalStateException("Den nedlastede APK-en har ikke et nyere versjonsnummer.");
    }

    private void launchPackageInstaller() {
        if (!UpdatePackageProvider.file(this).isFile()) return;
        Intent install=new Intent(Intent.ACTION_VIEW).setDataAndType(UpdatePackageProvider.uri(this),UpdatePackageProvider.MIME)
                .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION);
        try { startActivity(install); }
        catch (android.content.ActivityNotFoundException e) { showError("Android fant ingen pakkeinstallatør."); }
    }
    private String modeName() { return useRemote ? "PARET SERVER" : "LOKALT NETTVERK"; }
    private String model(String kind) {
        switch (kind) {
            case "cc1": return "ELEGOO SDCP";
            case "moonraker": return "Klipper";
            case "octoprint": return "OctoPrint";
            default: return kind;
        }
    }
    private void select(JSONObject item) {
        lastCameraFrame=null;
        if (!printerId.equals(item.optString("id"))) canvasSelections.clear();
        printer = item;
        printerId = item.optString("id");
        status = new JSONObject();
        dashboard("overview");
        refresh(true);
        if (monitorEnabled()) startPrintMonitor();
        else if (Build.VERSION.SDK_INT>=33 && prefs.getBoolean(PrintMonitorService.ENABLED,true)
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

    private void startPrintMonitor() {
        if (printerId.isEmpty() || !monitorEnabled()) return;
        Intent request=new Intent(this,PrintMonitorService.class)
                .putExtra(PrintMonitorService.PRINTER,printerId).putExtra("printerName",printer.optString("name","Skriver"))
                .putExtra("printerKind",printer.optString("kind")).putExtra("remoteMode",useRemote);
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
        if (hasNotificationPermission()) startPrintMonitor();
        if (monitorSwitch!=null && screen.equals("overview")) monitorSwitch.setChecked(monitorEnabled());
    }
    private void removePrinter(JSONObject item) {
        boolean mode = useRemote;
        confirm("Fjern " + item.optString("name"), "Skriveren fjernes fra listen.",() ->
                operation("Fjerner skriver …",() -> call(mode,"remove",item.optString("id"),null),
                        result -> {
                            if (printerId.equals(item.optString("id"))) {
                                printerId="";
                                stopService(new Intent(this,PrintMonitorService.class));
                            }
                            showPrinters();
                        }));
    }
    private void discover() {
        scaffold("discover",modeName(),"Søk etter skrivere",this::showPrinters);
        paragraph(body,"Leter etter CC1, Klipper og OctoPrint …");
        boolean mode = useRemote;
        long token = page;
        async(() -> new JSONArray(mode ? call(true,"discover","",null) : local.discover(lanAddresses())), list -> {
            if (page != token) return;
            body.removeAllViews();
            if (list.length()==0) {
                paragraph(body,"Fant ingen skrivere. Kontroller at skriveren er på samme nett, eller oppgi IP-adressen.");
                space(body,10);
            }
            for (int i=0;i<list.length();i++) {
                JSONObject item = list.optJSONObject(i);
                if (item != null) full(body,item.optString("name")+"  ·  "+item.optString("address"),
                        false,() -> add(item));
            }
            full(body,"Oppgi IP manuelt",true,() -> add(new JSONObject()));
        }, e -> { if (page == token) { body.removeAllViews(); paragraph(body,message(e));
            full(body,"Oppgi IP manuelt",true,() -> add(new JSONObject())); } });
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

    private void add(JSONObject found) {
        scaffold("add",modeName(),"Legg til skriver",this::showPrinters);
        LinearLayout c = card(body);
        EditText address = input(c,"IP-adresse","192.168.1.110",found.optString("address"),false);
        EditText name = input(c,"Visningsnavn","Valgfritt",found.optString("name"),false);
        String[] labels = {"Oppdag automatisk","Centauri Carbon 1","Klipper / Moonraker","OctoPrint"};
        String[] values = {"auto","cc1","moonraker","octoprint"};
        c.addView(text("Skrivertype",13,MUTED,true));
        Spinner kind = new Spinner(this);
        ArrayAdapter<String> choices = new ArrayAdapter<>(this,android.R.layout.simple_spinner_item,labels);
        choices.setDropDownViewResource(android.R.layout.simple_spinner_dropdown_item);
        kind.setAdapter(choices);
        for (int i=1;i<values.length;i++) if (values[i].equals(found.optString("kind"))) kind.setSelection(i);
        c.addView(kind,new LinearLayout.LayoutParams(-1,dp(46)));
        EditText key = input(c,"API-nøkkel","Hvis skriveren krever det","",true);
        EditText camera = input(c,"Kamerasti","Valgfritt, f.eks. /webcam/?action=snapshot","",false);

        full(c,"Koble til",true,() -> {
            JSONObject data = json("kind",values[kind.getSelectedItemPosition()],"address",value(address),
                    "name",value(name),"key",value(key),"camera",value(camera));
            boolean mode = useRemote;
            operation("Kobler til skriver …",() -> new JSONObject(call(mode,"add","",data)),this::select);
        });
    }

    private void dashboard(String section) {
        scaffold(section,modeName(),printer.optString("name","Skriver"),
                section.equals("overview")?this::showPrinters:() -> dashboard("overview"));
        linkStatus = text("",12,MUTED,true);
        linkStatus.setPadding(dp(16),0,dp(16),dp(6));
        LinearLayout details=row();
        details.addView(linkStatus,new LinearLayout.LayoutParams(0,-2,1));
        if (section.equals("overview")) {
            Button arrange=button(editingTiles?"Ferdig":"Flytt fliser",false,() -> {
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
        tile(nav,"Oversikt",section.equals("overview"),() -> dashboard("overview"));
        if (cap("files")) tile(nav,"Filer",section.equals("files"),() -> dashboard("files"));
        if (cap("motion") || cap("fan") || cap("speed") || cap("light") || cap("emergency") || keys(status.optJSONObject("heaters"))>0)
            tile(nav,"Styring",section.equals("control"),() -> dashboard("control"));
        bottomNav=nav;
        root.addView(nav);
        updateLink();
        switch (section) {
            case "overview": renderOverview(); break;
            case "control": renderControl(); break;
            case "files": loadFiles(); break;
            case "canvas": loadCanvas(); break;
            case "history": loadHistory(); break;
            case "timelapses": loadTimelapses(); break;
            case "camera": openCamera(); break;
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
            String previous = status.optString("state");
            JSONObject before = status.optJSONObject("caps");
            status = next;
            boolean recovered=!connectionNote.isEmpty();
            connectionNote = "";
            if (first || recovered) diagnostics.event("Skriverstatus mottatt");
            JSONObject after = status.optJSONObject("caps");
            if (first || before==null || (after!=null && !before.toString().equals(after.toString()))) {
                dashboard(screen);
            } else {
                updateLink();
                if (screen.equals("overview")) {
                    if (!editingTiles && !draggingTile) {
                        if (!overviewLayout.equals(overviewStructure())) renderOverview();
                        else for (Runnable update:overviewUpdates) update.run();
                    }
                } else if (!previous.equals(status.optString("state"))) renderControl();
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
            case "idle":return "Klar";
            case "printing":return "Skriver ut";
            case "paused":return "På pause";
            case "busy":return "Arbeider";
            case "offline":return "Frakoblet";
            case "complete":case "completed":return "Fullført";
            case "cancelled":return "Avbrutt";
            case "error":return "Skriverfeil";
            default:return "Venter på status";
        }
    }
    private String duration(double seconds) {
        if (!Double.isFinite(seconds) || seconds < 0) return "—";
        int minutes = (int)(seconds/60);
        return minutes>=60 ? (minutes/60)+" t "+(minutes%60)+" min" : minutes+" min";
    }
    private String display(JSONObject obj,String key) {
        return obj==null || obj.isNull(key) ? "" : obj.optString(key,"");
    }
    private String overviewStructure() {
        JSONObject temps=status.optJSONObject("temps");
        String sensors=keys(temps)>0?String.join(",",orderedTemperatures(temps)):"";
        return status.optString("state")+"|"+sensors+"|"+hasTelemetry();
    }
    private boolean hasTelemetry() {
        return keys(status.optJSONObject("fans"))>0 || keys(status.optJSONObject("sensors"))>0
                || !display(status,"position").isEmpty() || !display(status,"speed").isEmpty()
                || status.optJSONObject("light")!=null;
    }
    private void showText(TextView view,String value) {
        if (!android.text.TextUtils.equals(view.getText(),value)) view.setText(value);
        view.setVisibility(value.isEmpty()?View.GONE:View.VISIBLE);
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
            full(body,"Prøv igjen",true,() -> refresh(true));
            return;
        }
        boolean compact = getResources().getConfiguration().screenWidthDp>=340 &&
                getResources().getConfiguration().screenHeightDp < 1.45*getResources().getConfiguration().screenWidthDp;
        if (editingTiles) {
            paragraph(body,"Hold inne og dra en flis, eller bruk pilene.");
            space(body,10);
        }
        LinearLayout left=body, right=body;
        if (compact && status.length()>0) {
            LinearLayout split=row();
            split.setGravity(Gravity.TOP);
            left=column(); right=column();
            split.addView(left,new LinearLayout.LayoutParams(0,-2,6));
            LinearLayout.LayoutParams p=new LinearLayout.LayoutParams(0,-2,5);
            p.leftMargin=dp(8);
            split.addView(right,p);
            body.addView(split);
        }
        HashMap<String,LinearLayout> tiles=new HashMap<>();
        LinearLayout job=overviewTile(tiles,"job","Utskrift");
        monitorSwitch=new Switch(this);
        monitorSwitch.setText("Utskriftsvarsler");
        monitorSwitch.setTextColor(TEXT);
        monitorSwitch.setThumbTintList(toggleColors());
        monitorSwitch.setMinHeight(dp(44));
        monitorSwitch.setChecked(monitorEnabled());
        monitorSwitch.setOnClickListener(view -> {
            boolean enabled=monitorSwitch.isChecked();
            prefs.edit().putBoolean(PrintMonitorService.ENABLED,enabled).apply();
            if (!enabled) stopService(new Intent(this,PrintMonitorService.class));
            else if (hasNotificationPermission()) startPrintMonitor();
            else {
                monitorSwitch.setChecked(false);
                requestPrintNotifications();
            }
        });
        job.addView(monitorSwitch);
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
            showText(file,idle()?"Ingen aktiv utskrift":display(status,"filename"));
            double progress=status.optDouble("progress");
            boolean active=!idle()&&Double.isFinite(progress);
            stats.setVisibility(active?View.VISIBLE:View.GONE);
            if (active) {
                showText(percent,String.format(Locale.forLanguageTag("nb"),"%.0f %%",progress));
                bar.setProgress((int)Math.round(Math.max(0,Math.min(100,progress))));
                String remain=duration(status.optDouble("remaining"));
                showText(remaining,remain.equals("—")?"":(status.optBoolean("remaining_estimated")?"Ca. ":"")+remain+" igjen");
                String layer=display(status,"layer"), total=display(status,"layers");
                showText(layers,layer.isEmpty()||total.isEmpty()?"":"Lag "+layer+" / "+total);
            }
            showText(warning,display(status,"warning"));
        });
        if (cap("printControl") && (state.equals("printing")||state.equals("paused")||state.equals("busy"))) {
            space(job,8);
            LinearLayout controls=row();
            if (state.equals("printing")) tile(controls,"Pause",true,() -> action(json("command","pause")));
            if (state.equals("paused")) tile(controls,"Fortsett",true,() -> confirm("Fortsett utskrift","Skriveren begynner å bevege seg igjen.",() -> action(json("command","resume"))));
            tile(controls,"Avbryt",false,this::cancelPrint);
            job.addView(controls);
        }
        JSONObject temps=status.optJSONObject("temps");
        if (keys(temps)>0) {
            LinearLayout c=overviewTile(tiles,"temps","Temperatur");
            label(c,"TEMPERATUR");
            for (String name : orderedTemperatures(temps)) {
                LinearLayout r=row();
                TextView temperatureLabel=text(name,compact?12:14,MUTED,false);
                temperatureLabel.setGravity(Gravity.CENTER_VERTICAL);
                r.addView(temperatureLabel,new LinearLayout.LayoutParams(0,dp(32),1));
                TextView degrees=text("",compact?14:17,TEXT,true);
                r.addView(degrees);
                overviewUpdates.add(() -> {
                    JSONObject current=status.optJSONObject("temps");
                    JSONObject v=current==null?null:current.optJSONObject(name);
                    if (v==null) return;
                    double target=v.optDouble("target");
                    String line=String.format(Locale.forLanguageTag("nb"),"%.0f °C",v.optDouble("actual"));
                    if (Double.isFinite(target)&&target>0&&!compact)
                        line+=String.format(Locale.forLanguageTag("nb"),"  →  %.0f °C",target);
                    showText(degrees,line);
                });
                c.addView(r);
            }
        }
        if (cap("camera")) {
            LinearLayout c=overviewTile(tiles,"camera","Kamera");
            if (editingTiles) {
                paragraph(c,"Kameraforhåndsvisning");
            } else {
                LinearLayout heading=row();
                heading.addView(text("Kamera",15,TEXT,true),new LinearLayout.LayoutParams(0,-2,1));
                Button open=button("Åpne",false,() -> dashboard("camera"));
                heading.addView(open);
                c.addView(heading);
                if (prefs.getBoolean("cameraPreview",true)) {
                    space(c,6);
                    cameraImage(c,true);
                }
            }
        }
        if (cap("canvas") || cap("history") || cap("timelapse")) {
            LinearLayout c=overviewTile(tiles,"tools","Snarveier");
            LinearLayout actions=row();
            if (cap("canvas")) tile(actions,"CANVAS",false,() -> dashboard("canvas"));
            if (cap("history")) tile(actions,"Historikk",false,() -> dashboard("history"));
            c.addView(actions);
            if (cap("timelapse")) full(c,"Tidsforløp",false,() -> dashboard("timelapses"));
        }
        if (hasTelemetry()) {
            LinearLayout telemetry=overviewTile(tiles,"telemetry","Skriverdata");
            label(telemetry,"SKRIVERDATA");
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
        if (!speed.isEmpty()) lines.add("Hastighet  "+speed+" %");
        String position=display(status,"position");
        if (!position.isEmpty()) lines.add("Posisjon  "+position);
        JSONObject light=status.optJSONObject("light");
        if (light!=null && light.has("SecondLight")) lines.add("Lys  "+(lightOn()?"På":"Av"));
        JSONObject fans=status.optJSONObject("fans");
        if (fans!=null) for (Iterator<String> it=fans.keys();it.hasNext();) {
            String key=it.next();
            lines.add(fanName(key)+"  "+Math.round(fans.optDouble(key))+" %");
        }
        JSONObject sensors=status.optJSONObject("sensors");
        if (sensors!=null) for (Iterator<String> it=sensors.keys();it.hasNext();) {
            String key=it.next();
            lines.add(key+"  "+(sensors.optBoolean(key)?"Filament registrert":"Ingen filament"));
        }
        return String.join("\n",lines);
    }

    private LinearLayout overviewTile(HashMap<String,LinearLayout> tiles,String key,String name) {
        LinearLayout content=column();
        content.setTag(name);
        tiles.put(key,content);
        return content;
    }

    private static final String DEFAULT_TILES="job,camera,temps,tools,telemetry";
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
        name.setContentDescription("Hold inne og dra "+name.getText());
        name.setGravity(Gravity.CENTER_VERTICAL);
        contentTitle.addView(name,new LinearLayout.LayoutParams(-1,-1));
        handle.addView(contentTitle,new LinearLayout.LayoutParams(0,dp(46),1));
        for (int delta:new int[]{-1,1}) {
            int destination=index+delta;
            Button arrow=button(delta<0?"↑":"↓",false,() -> moveOverviewTile(key,order.get(destination)));
            arrow.setContentDescription(delta<0?"Flytt én plass tidligere":"Flytt én plass senere");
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
    private String fanName(String name) {
        switch(name) {
            case "fan":case "ModelFan":return "Delvifte";
            case "AuxiliaryFan":return "Sidevifte";
            case "BoxFan":return "Kammervifte";
            default:return name;
        }
    }
    private void cancelPrint() {
        confirm("Avbryt utskrift","Utskriften avsluttes og kan ikke fortsettes fra denne jobben.",() -> action(json("command","cancel")));
    }

    private void loadFiles() {
        if (cap("upload")) full(body,"Last opp G-kode",true,() -> {
            if (busy) return;
            pendingPrinter=printerId;
            Intent intent=new Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("*/*");
            startActivityForResult(intent,PICK_FILE);
        });
        space(body,8);
        label(body,"SKRIVERENS FILER");
        LinearLayout list=column();
        body.addView(list);
        paragraph(list,"Henter filer …");
        detail("files", data -> {
            JSONArray files = new JSONArray(data);
            list.removeAllViews();
            if (files.length()==0) paragraph(list,"Ingen G-kodefiler funnet.");
            for (int i=0;i<files.length();i++) {
                JSONObject item=files.optJSONObject(i);
                if (item==null) continue;
                String name=item.optString("name");
                LinearLayout c=card(list);
                TextView title=text(name,15,TEXT,true);
                title.setMaxLines(3);
                c.addView(title);
                if (item.optLong("size",0)>0)
                    paragraph(c,String.format(Locale.forLanguageTag("nb"),"%.1f MB",item.optLong("size")/1048576.0));
                LinearLayout line=row();
                if (cap("printControl")) tile(line,"Skriv ut",true,() -> printFile(name));
                tile(line,"Slett",false,() -> confirm("Slett fil",name,() -> action(json("command","delete","file",name))));
                space(c,7);
                c.addView(line);
            }
        });
    }
    @Override protected void onActivityResult(int request,int result,Intent data) {
        super.onActivityResult(request,result,data);
        if (request==INSTALL_PERMISSION) {
            if (Build.VERSION.SDK_INT>=26 && getPackageManager().canRequestPackageInstalls()) launchPackageInstaller();
            else showError("Tillat installasjon fra Centauri3D for å åpne den nedlastede oppdateringen.");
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
        operation("Overfører "+name+" …",() -> {
            File staged=File.createTempFile("gcode-",".tmp",getCacheDir());
            try {
                try (InputStream input=getContentResolver().openInputStream(uri); FileOutputStream output=new FileOutputStream(staged)) {
                    if (input==null) throw new IllegalStateException("Kunne ikke åpne filen");
                    byte[] buffer=new byte[65536];
                    long bytes=0;
                    for (int n;(n=input.read(buffer))!=-1;) {
                        bytes+=n;
                        if (bytes>268435456L) throw new IllegalArgumentException("Filen kan være opptil 256 MB");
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
            confirm("Start utskrift",name,() -> action(json("command","start","file",name)));
            return;
        }
        if (cap("canvas")) {
            final boolean mode=useRemote;
            final String id=printerId;
            operation("Henter farger fra G-kodefilen …",() -> new JSONObject(call(mode,"print_options",id,json("file",name))),
                    options -> printOptions(name,options));
        }
        else printOptions(name,new JSONObject());
    }
    private void printOptions(String name,JSONObject options) {
        LinearLayout content=column();
        content.setPadding(dp(18),dp(8),dp(18),dp(10));
        paragraph(content,name);
        space(content,8);
        CheckBox calibrate=new CheckBox(this); calibrate.setText("Kjør kalibrering"); content.addView(calibrate);
        CheckBox timelapse=new CheckBox(this); timelapse.setText("Ta opp tidsforløp");
        if (cap("timelapse") || cap("camera")) content.addView(timelapse);
        ArrayList<JSONObject> slots=slots(options.optJSONObject("canvas"));
        JSONArray colors=options.optJSONArray("colors");
        ArrayList<Spinner> selections=new ArrayList<>();
        if (colors!=null && colors.length()>0) {
            label(content,"MATCH FILFARGENE MED CANVAS");
            if (slots.isEmpty()) paragraph(content,"Sett inn filament i CANVAS for å starte denne filen.");
            else for (int i=0;i<colors.length();i++) selections.add(addMapping(content,colors.optJSONObject(i),slots));
        }
        ScrollView wrapper=new ScrollView(this); wrapper.addView(content);
        AlertDialog dialog=new AlertDialog.Builder(this).setTitle("Start utskrift").setView(wrapper).setNegativeButton("Tilbake",null)
                .setPositiveButton("Start",null).show();
        Button start=dialog.getButton(AlertDialog.BUTTON_POSITIVE);
        start.setEnabled(colors==null || colors.length()==0 || !slots.isEmpty());
        start.setOnClickListener(view -> {
            JSONArray values=new JSONArray();
            for (Spinner selection:selections) {
                int position=selection.getSelectedItemPosition();
                if (position<1) {
                    Toast.makeText(this,"Velg et CANVAS-spor for hver filfarge.",Toast.LENGTH_SHORT).show();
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
        String title="T"+planned.optInt("tool")+"  ·  "+(color.isEmpty()?"Farge ukjent":color);
        if (tray>=0) title+="  ·  Planlagt spor "+(tray+1);
        mapping.addView(swatchLabel(title,color));
        ArrayList<String> labels=new ArrayList<>();
        labels.add("Velg montert spole");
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
        choice.setContentDescription("Montert spole for "+title);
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

    private void loadCanvas() {
        paragraph(body,"Henter filament …");
        detail("canvas", value -> {
            JSONObject data=new JSONObject(value);
            body.removeAllViews();
            JSONArray units=data.optJSONArray("canvas_list");
            boolean found=false;
            if (units!=null) for (int i=0;i<units.length();i++) {
                JSONObject unit=units.optJSONObject(i);
                if (unit==null||!(unit.optInt("connected")==1||unit.optBoolean("connected"))) continue;
                renderFeeder(i,unit,data);
                found=true;
            }
            if (!found) paragraph(body,"Ingen CANVAS-enheter tilkoblet.");
            else paragraph(body,"Automatisk påfyll  "+((data.optInt("auto_refill")==1||data.optBoolean("auto_refill"))?"På":"Av"));
            space(body,8);
            full(body,"Oppdater",false,() -> dashboard("canvas"));
        });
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
        for (int i=0;i<slots.length;i++) {
            JSONObject tray=list==null?null:list.optJSONObject(i);
            slots[i]=tray==null?new JSONObject():tray;
            filled[i]=slots[i].optInt("status")>0;
            colors[i]=MUTED;
            try { colors[i]=Color.parseColor(slots[i].optString("filament_color")); }
            catch (IllegalArgumentException ignored) {}
            if (filled[i] && data.optInt("active_canvas_id",-1)==id && activeTray>=0 &&
                    slots[i].optInt("tray_id",-1)==activeTray) active=i;
        }
        final int loaded=active;
        final Button[] buttons=new Button[4];
        CanvasFeederView[] diagram=new CanvasFeederView[1];
        TextView heading=text("",18,TEXT,true);
        TextView details=text("",14,MUTED,false);
        int selected=canvasSelections.containsKey(id)?canvasSelections.get(id):Math.max(active,0);
        java.util.function.IntConsumer select=slot -> {
            canvasSelections.put(id,slot);
            diagram[0].select(slot);
            JSONObject tray=slots[slot];
            String material=display(tray,"filament_type");
            heading.setText("Spor "+(slot+1)+"  ·  "+(!filled[slot]?"Tomt":material.isEmpty()?"Filament":material));
            ArrayList<String> tags=new ArrayList<>();
            if (filled[slot]) {
                tags.add(slot==loaded||tray.optInt("status")==2?"Lastet":"Filament registrert");
                String brand=display(tray,"brand");
                if (!brand.isEmpty()) tags.add(brand);
                int min=tray.optInt("min_nozzle_temp"),max=tray.optInt("max_nozzle_temp");
                if (min>0&&max>=min) tags.add(min+"–"+max+" °C");
            }
            showText(details,String.join("  ·  ",tags));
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
            buttons[i].setContentDescription("Filamentspor "+(i+1));
        }
        display.addView(controls);
        space(display,10);
        display.addView(heading);
        display.addView(details);
        select.accept(selected);
    }
    private void loadHistory() {
        paragraph(body,"Henter historikk …");
        detail("history", value -> {
            JSONArray entries=new JSONArray(value);
            body.removeAllViews();
            label(body,"UTSKRIFTSHISTORIKK");
            if (entries.length()==0) paragraph(body,"Ingen historikk tilgjengelig.");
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
        label(body,"TIDSFORLØP");
        paragraph(body,"Nedlasting er tilgjengelig når skriveren er ledig.");
        LinearLayout list=column();
        body.addView(list);
        paragraph(list,"Henter opptak …");
        detail("timelapses",value -> {
            JSONArray videos=new JSONArray(value);
            list.removeAllViews();
            if (videos.length()==0) paragraph(list,"Ingen tidsforløp funnet.");
            for (int i=0;i<videos.length();i++) {
                JSONObject item=videos.optJSONObject(i);
                if (item==null) continue;
                String name=display(item,"name");
                if (name.isEmpty()) continue;
                LinearLayout card=card(list);
                card.addView(text(name,15,TEXT,true));
                long time=item.optLong("time")*1000;
                if (time>0) paragraph(card,android.text.format.DateFormat.getDateFormat(this).format(new Date(time)));
                full(card,"Last ned MP4",true,() -> chooseVideoDestination(name));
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
        state.putString("video",pendingVideo);
        state.putString("videoPrinter",pendingVideoPrinter);
        state.putBoolean("videoRemote",pendingVideoRemote);
    }
    private void saveVideo(Uri uri,String id,String name,boolean mode) {
        operation("Laster ned tidsforløp …",() -> {
            File staged=null;
            try {
                staged=File.createTempFile("timelapse-",".mp4",getCacheDir());
                if (mode) remote.downloadTimelapse(id,name,staged.getAbsolutePath());
                else local.downloadTimelapse(id,name,staged.getAbsolutePath());
                try (InputStream input=new FileInputStream(staged); OutputStream output=getContentResolver().openOutputStream(uri,"wt")) {
                    if (output==null) throw new IllegalStateException("Kunne ikke åpne valgt lagringssted");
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
        },done -> Toast.makeText(this,"Videoen er lagret.",Toast.LENGTH_LONG).show());
    }
    private void openCamera() {
        label(body,"KAMERA");
        cameraImage(body,false);
        startCamera(false);
    }
    private void cameraImage(LinearLayout container, boolean preview) {
        image=new ImageView(this);
        image.setAdjustViewBounds(!preview);
        image.setScaleType(preview?ImageView.ScaleType.CENTER_CROP:ImageView.ScaleType.FIT_CENTER);
        image.setBackground(shape(BG,EDGE,12));
        image.setContentDescription(preview?"Åpne skriverens kamera":"Skriverens kamera");
        if (lastCameraFrame!=null) image.setImageBitmap(lastCameraFrame);
        if (preview) {
            image.setOnClickListener(v -> dashboard("camera"));
            image.addOnLayoutChangeListener((view,l,t,r,b,ol,ot,or,ob) -> {
                if (view==image) updatePreview();
            });
        }
        container.addView(image,new LinearLayout.LayoutParams(-1,preview?dp(120):-2));
        notice=text("Henter kamerabilde …",13,MUTED,false);
        notice.setVisibility(lastCameraFrame==null?View.VISIBLE:View.GONE);
        container.addView(notice);
    }
    private void updatePreview() {
        if (!visible||!screen.equals("overview")||image==null) return;
        Rect measured=new Rect();
        if (!editingTiles && image.getGlobalVisibleRect(measured) && measured.height()>=dp(24)) {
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
        camera=active;
        cameraPreview=preview;
        diagnostics.event(preview?"Kamera: åpner forhåndsvisning":"Kamera: åpner full visning");
        long token=page;
        AtomicBoolean submitted=new AtomicBoolean();
        cameraWorker.submit(() -> {
            try {
                while (!Thread.currentThread().isInterrupted()) {
                    byte[] bytes=active.next();
                    if (!submitted.compareAndSet(false,true)) continue;
                    Bitmap frame=decodeCamera(bytes,preview?560:1400);
                    runOnUiThread(() -> {
                        submitted.set(false);
                        if (camera!=active||image==null) return;
                        if (frame!=null) {
                            lastCameraFrame=frame;
                            image.setImageBitmap(frame);
                            if (notice!=null) notice.setVisibility(View.GONE);
                        }
                    });
                }
            } catch (Exception | OutOfMemoryError e) {
                runOnUiThread(() -> {
                    if (camera!=active) return;
                    diagnostics.error("Kamera: strøm avbrutt",e);
                    stopCamera();
                    if (notice!=null) {
                        notice.setText(e instanceof OutOfMemoryError?"Kameraet trenger mer ledig minne":message(e));
                        notice.setVisibility(View.VISIBLE);
                    }
                    if (e instanceof OutOfMemoryError) {
                        lastCameraFrame=null;
                        if (image!=null) image.setImageDrawable(null);
                        return;
                    }
                    timer.postDelayed(() -> {
                        if (!visible||camera!=null||page!=token) return;
                        if (preview && screen.equals("overview")) updatePreview();
                        else if (!preview && screen.equals("camera")) startCamera(false);
                    },1500);
                });
            } finally { active.close(); }
        });
    }
    private Bitmap decodeCamera(byte[] bytes,int maxSize) {
        BitmapFactory.Options opts=new BitmapFactory.Options();
        opts.inJustDecodeBounds=true;
        BitmapFactory.decodeByteArray(bytes,0,bytes.length,opts);
        if (opts.outWidth<1||opts.outHeight<1||opts.outWidth>8192||opts.outHeight>8192)
            throw new IllegalArgumentException("Ugyldig kamerabilde");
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
        if (cap("motion") && idle()) motionControls();
        if (cap("speed")) {
            LinearLayout speeds=card(body);
            boolean allowed=!cc1()||status.optJSONObject("caps").optBoolean("speed_enabled",true);
            int[] presets=cc1()?new int[]{50,100,130,160}:null;
            if (!allowed) paragraph(speeds,"Utskriftshastighet kan endres under utskrift.");
            new ValueControl(speeds,"Utskriftshastighet","%",cc1()?50:25,cc1()?160:200,presets,
                    () -> status.optInt("speed",100),allowed,0,value -> action(json("command","speed","value",value)));
        }
        if (cap("fan")) {
            LinearLayout c=card(body);
            label(c,"VIFTER");
            JSONObject reading=status.optJSONObject("fans");
            if (cc1() && reading!=null) {
                for (String fan:new String[]{"ModelFan","AuxiliaryFan","BoxFan"}) {
                    if (!reading.has(fan)) continue;
                    new ValueControl(c,fanName(fan),"%",0,100,null,() -> fanValue(fan),true,
                            fan.equals("AuxiliaryFan")?70:100,value -> action(json("command","fan","fan",fan,"value",value)));
                }
            } else {
                new ValueControl(c,"Delvifte","%",0,100,null,() -> fanValue("fan"),true,100,
                        value -> action(json("command","fan","value",value)));
            }
        }
        if (cap("light")) {
            LinearLayout c=card(body);
            lightControl(c);
        }
        if (cap("motion") && !idle()) motionControls();
        JSONObject heaters=status.optJSONObject("heaters");
        if (keys(heaters)>0) {
            LinearLayout c=card(body);
            label(c,"VARME");
            for (Iterator<String> it=heaters.keys();it.hasNext();) {
                String key=it.next();
                String name=heaters.optString(key);
                int limit=cc1()?(key.equals("heater_bed")?110:320):key.contains("bed")?120:key.contains("chamber")?80:300;
                new ValueControl(c,name,"°C",0,limit,null,() -> temperatureTarget(name),true,0,
                        value -> action(json("command","temperature","heater",key,"value",value)));
            }
        }
        if (cap("emergency")) full(body,"Nødstopp",false,() -> confirm("Nødstopp", "Skriveren stopper umiddelbart og må gjenopprettes lokalt.",
                () -> action(json("command","emergency"))));
        scroll.post(() -> { if (screen.equals("control")) scroll.scrollTo(0,position); });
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
        lamp.setText("Belysning");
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
        label(c,"BEVEGELSE");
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
                String measurement=Double.isFinite(value)?String.format(Locale.forLanguageTag("nb"),"%.2f",value):"—";
                position[i].setText("XYZ".charAt(i)+"  "+measurement);
            }
        };
        update.run();
        controlRefresh.add(update);
        if (!idle()) paragraph(c,"Bevegelse og Home er tilgjengelig når skriveren er ledig.");
        space(c,6);
        LinearLayout steps=row();
        String[] stepsText={"0,1 mm","1 mm","10 mm","100 mm"};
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
        JSONObject axes=status.optJSONObject("motion_axes");
        LinearLayout top=row(),middle=row(),bottom=row();
        motionButton(top,"Home X","x",0,axes);
        motionButton(top,"Y +","y",1,axes);
        motionButton(top,cc1()?"Z ↑":"Z +","z",cc1()?-1:1,axes);
        motionButton(middle,"X −","x",-1,axes);
        motionButton(middle,"Home alle","xyz",0,axes);
        motionButton(middle,"X +","x",1,axes);
        motionButton(bottom,"Home Y","y",0,axes);
        motionButton(bottom,"Y −","y",-1,axes);
        motionButton(bottom,cc1()?"Z ↓":"Z −","z",cc1()?1:-1,axes);
        for (LinearLayout r:new LinearLayout[]{top,middle,bottom}) {
            c.addView(r);
            space(c,5);
        }
        LinearLayout homeZ=row();
        motionButton(homeZ,"Home Z","z",0,axes);
        if (homeZ.getChildCount()>0) c.addView(homeZ);
    }
    private void motionButton(LinearLayout row,String caption,String axis,int direction,JSONObject axes) {
        if (axes!=null && !(axis.equals("xyz")?axes.optBoolean("x")&&axes.optBoolean("y")&&axes.optBoolean("z"):axes.optBoolean(axis))) return;
        tile(row,caption,axis.equals("xyz"),() -> {
            if (direction==0) {
                confirm(caption,"Kontroller at byggeplaten er fri.",() -> action(json("command","home","axis",axis)));
            } else {
                double steps[]={0.1,1,10,100};
                double distance=direction*steps[movementStep];
                Runnable move=() -> action(json("command","move","axis",axis,"value",distance));
                if (movementStep==3) confirm("Flytt 100 mm","Kontroller at aksen har fri bane.",move);
                else move.run();
            }
        });
        View view=row.getChildAt(row.getChildCount()-1);
        view.setEnabled(idle());
        view.setAlpha(idle()?1f:.45f);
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
                toggle.setContentDescription(title+" på eller av");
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
            entry.setContentDescription(title+" i "+(unit.equals("%")?"prosent":"grader"));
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
            apply=button("Bruk",true,() -> {
                int value=entered();
                if (!valid(value)) return;
                if (busy) return;
                dirty=false;
                sync(value);
                try { set.accept(value); } catch (Exception e) { showError(message(e)); }
            });
            apply.setContentDescription("Bruk "+title.toLowerCase(Locale.forLanguageTag("nb")));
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
            if (!valid) hint=presets==null?"Velg "+min+"–"+max:"Velg 50, 100, 130 eller 160 %";
            else if (presets!=null) {
                switch (value) {
                    case 50: hint="Silent";break;
                    case 100: hint="Balanced";break;
                    case 130: hint="Sport";break;
                    case 160: hint="Ludicrous";break;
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
        operation("Sender til skriveren …",() -> call(mode,"action",id,data),reply -> {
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
        new AlertDialog.Builder(this).setTitle(title).setMessage(message).setNegativeButton("Tilbake",null)
                .setPositiveButton("Bekreft",(d,w) -> done.run()).show();
    }
    private void showError(String error) {
        if (!error.isEmpty()) new AlertDialog.Builder(this).setTitle("Centauri3D").setMessage(error).setPositiveButton("OK",null).show();
    }
    private static String message(Throwable error) {
        String value=error.getMessage();
        return value==null||value.isEmpty()?"Operasjonen kunne ikke fullføres.":value;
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
