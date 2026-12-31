package no.centauri3d.app;

import android.graphics.Matrix;
import android.graphics.drawable.Drawable;
import android.view.MotionEvent;
import android.view.ScaleGestureDetector;
import android.view.View;
import android.widget.Button;
import android.widget.ImageView;

/** Touch and button zoom for an existing full-screen camera ImageView. */
final class CameraZoom implements View.OnTouchListener, View.OnLayoutChangeListener {
    private static final float MAX_ZOOM = 5f;
    private final ImageView image;
    private final Button zoomIn, zoomOut;
    private final Matrix matrix = new Matrix();
    private final ScaleGestureDetector scaleGesture;
    private float zoom = 1f, offsetX, offsetY, baseScale;
    private float lastX, lastY, pinchX, pinchY;
    private int viewWidth = -1, viewHeight, frameWidth, frameHeight;
    private int activePointer = MotionEvent.INVALID_POINTER_ID;

    CameraZoom(ImageView image, Button zoomIn, Button zoomOut) {
        this.image = image;
        this.zoomIn = zoomIn;
        this.zoomOut = zoomOut;
        scaleGesture = new ScaleGestureDetector(image.getContext(), new ScaleGestureDetector.SimpleOnScaleGestureListener() {
            @Override public boolean onScaleBegin(ScaleGestureDetector detector) {
                pinchX = detector.getFocusX();
                pinchY = detector.getFocusY();
                return baseScale > 0;
            }

            @Override public boolean onScale(ScaleGestureDetector detector) {
                float x = detector.getFocusX();
                float y = detector.getFocusY();
                changeZoom(zoom * detector.getScaleFactor(), pinchX, pinchY, x, y);
                pinchX = x;
                pinchY = y;
                return true;
            }
        });
        scaleGesture.setQuickScaleEnabled(false);
        zoomIn.setOnClickListener(view -> zoomAtCenter(zoom * 1.5f));
        zoomOut.setOnClickListener(view -> zoomAtCenter(zoom / 1.5f));
        image.setScaleType(ImageView.ScaleType.MATRIX);
        image.setOnTouchListener(this);
        image.addOnLayoutChangeListener(this);
        refreshFrame();
    }

    void detach() {
        image.setOnTouchListener(null);
        image.removeOnLayoutChangeListener(this);
        image.setScaleType(ImageView.ScaleType.FIT_CENTER);
        image.setImageMatrix(null);
    }

    void refreshFrame() {
        Drawable frame = image.getDrawable();
        int w = frame == null ? 0 : frame.getIntrinsicWidth();
        int h = frame == null ? 0 : frame.getIntrinsicHeight();
        int width = image.getWidth(), height = image.getHeight();
        if (w == frameWidth && h == frameHeight && width == viewWidth && height == viewHeight) return;
        if (width > 0 && height > 0 && w > 0 && h > 0) {
            float ratio = Math.min((float) width / w, (float) height / h);
            if (baseScale > 0) {
                offsetX *= ratio * w / (baseScale * frameWidth);
                offsetY *= ratio * h / (baseScale * frameHeight);
            }
            baseScale = ratio;
        } else {
            baseScale = 0;
            offsetX = offsetY = 0;
        }
        viewWidth = width;
        viewHeight = height;
        frameWidth = w;
        frameHeight = h;
        apply();
    }

    @Override public void onLayoutChange(View view, int l, int t, int r, int b, int oldL, int oldT, int oldR, int oldB) {
        refreshFrame();
    }

    @Override public boolean onTouch(View view, MotionEvent event) {
        scaleGesture.onTouchEvent(event);
        switch (event.getActionMasked()) {
            case MotionEvent.ACTION_DOWN:
                trackPointer(event, 0);
                return true;
            case MotionEvent.ACTION_POINTER_UP:
                if (event.getPointerId(event.getActionIndex()) == activePointer) {
                    trackPointer(event, event.getActionIndex() == 0 ? 1 : 0);
                } else {
                    int index = event.findPointerIndex(activePointer);
                    if (index >= 0) trackPointer(event, index);
                }
                return true;
            case MotionEvent.ACTION_MOVE:
                int index = event.findPointerIndex(activePointer);
                if (index >= 0) {
                    if (baseScale > 0 && zoom > 1f && event.getPointerCount() == 1 && !scaleGesture.isInProgress()) {
                        offsetX += event.getX(index) - lastX;
                        offsetY += event.getY(index) - lastY;
                        apply();
                    }
                    trackPointer(event, index);
                }
                return true;
            case MotionEvent.ACTION_UP:
            case MotionEvent.ACTION_CANCEL:
                activePointer = MotionEvent.INVALID_POINTER_ID;
                return true;
            default:
                return true;
        }
    }

    private void trackPointer(MotionEvent event, int index) {
        activePointer = event.getPointerId(index);
        lastX = event.getX(index);
        lastY = event.getY(index);
    }

    private void zoomAtCenter(float next) {
        float x = viewWidth / 2f;
        float y = viewHeight / 2f;
        changeZoom(next, x, y, x, y);
    }

    private void changeZoom(float next, float fromX, float fromY, float toX, float toY) {
        if (baseScale <= 0) return;
        next = Math.max(1f, Math.min(MAX_ZOOM, next));
        if (next < 1.001f) next = 1f;
        float ratio = next / zoom;
        float x = viewWidth / 2f, y = viewHeight / 2f;
        offsetX = toX - x - (fromX - x - offsetX) * ratio;
        offsetY = toY - y - (fromY - y - offsetY) * ratio;
        zoom = next;
        apply();
    }

    private void apply() {
        zoomIn.setEnabled(baseScale > 0 && zoom < MAX_ZOOM);
        zoomOut.setEnabled(baseScale > 0 && zoom > 1f);
        zoomIn.setAlpha(zoomIn.isEnabled() ? 1f : .45f);
        zoomOut.setAlpha(zoomOut.isEnabled() ? 1f : .45f);
        float scale = baseScale * zoom;
        float width = frameWidth * scale, height = frameHeight * scale;
        float maxX = Math.max(0, (width - viewWidth) / 2f);
        float maxY = Math.max(0, (height - viewHeight) / 2f);
        offsetX = Math.min(maxX, Math.max(-maxX, offsetX));
        offsetY = Math.min(maxY, Math.max(-maxY, offsetY));
        matrix.setScale(scale, scale);
        matrix.postTranslate((viewWidth - width) / 2f + offsetX, (viewHeight - height) / 2f + offsetY);
        image.setImageMatrix(baseScale > 0 ? matrix : null);
    }
}
