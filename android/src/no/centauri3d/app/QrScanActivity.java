package no.centauri3d.app;

import android.Manifest;
import android.app.Activity;
import android.content.Intent;
import android.content.Context;
import android.content.pm.PackageManager;
import android.hardware.Camera;
import android.os.Bundle;
import android.view.SurfaceHolder;
import android.view.SurfaceView;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.google.zxing.BinaryBitmap;
import com.google.zxing.PlanarYUVLuminanceSource;
import com.google.zxing.ReaderException;
import com.google.zxing.common.HybridBinarizer;
import com.google.zxing.qrcode.QRCodeReader;

import java.io.IOException;

@SuppressWarnings("deprecation")
public final class QrScanActivity extends Activity implements SurfaceHolder.Callback {
    static final String EXTRA_CODE="pairing_code";
    private Camera camera;
    private SurfaceHolder surface;
    private TextView status;
    private boolean resumed;
    private long nextDecode;
    private final QRCodeReader reader=new QRCodeReader();

    @Override protected void attachBaseContext(Context base) {
        super.attachBaseContext(AppLanguage.wrap(base));
    }

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        LinearLayout screen=new LinearLayout(this);
        screen.setOrientation(LinearLayout.VERTICAL);
        screen.setFitsSystemWindows(true);
        status=new TextView(this);
        status.setPadding(24,24,24,24);
        status.setText(getString(R.string.hold_kameraet_over_centauri3d_koden_fra_serveren));
        screen.addView(status);
        SurfaceView preview=new SurfaceView(this);
        screen.addView(preview,new LinearLayout.LayoutParams(-1,0,1));
        preview.getHolder().addCallback(this);
        Button close=new Button(this);
        close.setText(getString(R.string.avbryt));
        close.setOnClickListener(v -> finish());
        screen.addView(close);
        setContentView(screen);
        if (checkSelfPermission(Manifest.permission.CAMERA)!=PackageManager.PERMISSION_GRANTED)
            requestPermissions(new String[]{Manifest.permission.CAMERA},1);
    }
    @Override protected void onResume() { super.onResume();resumed=true;start(); }
    @Override protected void onPause() { resumed=false;stop();super.onPause(); }
    @Override public void surfaceCreated(SurfaceHolder holder) {surface=holder;start();}
    @Override public void surfaceChanged(SurfaceHolder holder,int format,int width,int height) {}
    @Override public void surfaceDestroyed(SurfaceHolder holder) {surface=null;stop();}
    @Override public void onRequestPermissionsResult(int code,String[] permissions,int[] result) {
        super.onRequestPermissionsResult(code,permissions,result);
        if (result.length>0&&result[0]==PackageManager.PERMISSION_GRANTED) start();
        else status.setText(getString(R.string.gi_kameratilgang_eller_lim_inn_paringskoden_fra));
    }

    private void start() {
        if (!resumed||surface==null||camera!=null||checkSelfPermission(Manifest.permission.CAMERA)!=PackageManager.PERMISSION_GRANTED) return;
        try {
            camera=Camera.open();
            Camera.Parameters settings=camera.getParameters();
            java.util.List<String> modes=settings.getSupportedFocusModes();
            if (modes!=null && modes.contains(Camera.Parameters.FOCUS_MODE_CONTINUOUS_PICTURE)) {
                settings.setFocusMode(Camera.Parameters.FOCUS_MODE_CONTINUOUS_PICTURE);
                camera.setParameters(settings);
            }
            Camera.Size size=camera.getParameters().getPreviewSize();
            camera.setDisplayOrientation(90);
            camera.setPreviewDisplay(surface);
            camera.setPreviewCallback((data,source) -> scan(data,size));
            camera.startPreview();
        } catch (RuntimeException|IOException e) {
            stop();
            status.setText(getString(R.string.kunne_ikke_apne_kameraet_du_kan_lime));
        }
    }
    private void stop() {
        Camera old=camera;
        camera=null;
        if (old!=null) {
            old.setPreviewCallback(null);
            old.release();
        }
    }
    private void scan(byte[] data,Camera.Size size) {
        long now=android.os.SystemClock.elapsedRealtime();
        if (now<nextDecode||data==null||data.length<size.width*size.height) return;
        nextDecode=now+250;
        try {
            PlanarYUVLuminanceSource source=new PlanarYUVLuminanceSource(data,size.width,size.height,0,0,size.width,size.height,false);
            String code=reader.decode(new BinaryBitmap(new HybridBinarizer(source))).getText();
            if (!code.startsWith("centauri3d://pair?")) {
                status.setText(getString(R.string.denne_koden_tilhorer_ikke_centauri3d));
                return;
            }
            stop();
            setResult(RESULT_OK,new Intent().putExtra(EXTRA_CODE,code));
            finish();
        } catch (ReaderException ignored) {
            // The next preview frame can contain a readable QR code.
        }
    }
}
