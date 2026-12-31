package no.centauri3d.app;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Outline;
import android.graphics.Paint;
import android.graphics.Path;
import android.graphics.RectF;
import android.graphics.Region;
import android.view.MotionEvent;
import android.view.View;
import android.view.ViewGroup;
import android.view.ViewOutlineProvider;
import android.widget.Button;
import android.widget.FrameLayout;
import android.widget.LinearLayout;

final class MotionPad extends ViewGroup {
    private static final float CAMERA_FRACTION = .68f;
    private final int background, accent;
    private final FrameLayout preview;
    private final PadButton[] sectors = new PadButton[4];
    private final View[] sides = new View[6];
    private final Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private int diameter, side, gap, offset, previewSize;

    MotionPad(Context context, int background, int accent) {
        super(context);
        this.background = background;
        this.accent = accent;
        for (int i = 0; i < sectors.length; i++) {
            sectors[i] = new PadButton(225 + 90 * i, false, false);
            addView(sectors[i]);
        }
        preview = new FrameLayout(context);
        preview.setBackgroundColor(background);
        preview.setOutlineProvider(new ViewOutlineProvider() {
            @Override public void getOutline(View view, Outline outline) {
                outline.setOval(0, 0, view.getWidth(), view.getHeight());
            }
        });
        preview.setClipToOutline(true);
        addView(preview);
        for (int i = 0; i < sides.length; i++) {
            sides[i] = i == 4 ? new LinearLayout(context) : new PadButton(-1, i >= 3, i % 3 == 2);
            if (i == 4) ((LinearLayout) sides[i]).setOrientation(LinearLayout.VERTICAL);
            addView(sides[i]);
        }
    }

    FrameLayout preview() { return preview; }
    Button sector(int index) { return sectors[index]; }
    Button side(int index) { return (Button) sides[index]; }
    LinearLayout zoomControls() { return (LinearLayout) sides[4]; }

    private int dp(float value) {
        return Math.round(value * getResources().getDisplayMetrics().density);
    }

    @Override protected void onMeasure(int widthSpec, int heightSpec) {
        int measuredWidth = MeasureSpec.getSize(widthSpec);
        int width = Math.min(measuredWidth, dp(530));
        offset = (measuredWidth - width) / 2;
        gap = Math.min(dp(7), width / 28);
        side = Math.min(Math.max(dp(42), width / 7), width / 4);
        diameter = width - 2 * (side + gap);
        previewSize = Math.round(diameter * CAMERA_FRACTION);
        for (View button : sectors) measureExact(button, diameter, diameter);
        measureExact(preview, previewSize, previewSize);
        int sideHeight = Math.max(0, (diameter - 2 * gap) / 3);
        for (View button : sides) measureExact(button, side, sideHeight);
        setMeasuredDimension(measuredWidth, diameter);
    }

    private void measureExact(View view, int width, int height) {
        view.measure(MeasureSpec.makeMeasureSpec(width, MeasureSpec.EXACTLY),
                MeasureSpec.makeMeasureSpec(height, MeasureSpec.EXACTLY));
    }

    @Override protected void onLayout(boolean changed, int left, int top, int right, int bottom) {
        int ringLeft = offset + side + gap;
        for (View button : sectors) button.layout(ringLeft, 0, ringLeft + diameter, diameter);
        int inset = (diameter - previewSize) / 2;
        preview.layout(ringLeft + inset, inset, ringLeft + inset + previewSize, inset + previewSize);
        for (int i = 0; i < sides.length; i++) {
            View button = sides[i];
            int x = i < 3 ? offset : ringLeft + diameter + gap;
            int y = i % 3 * (button.getMeasuredHeight() + gap);
            button.layout(x, y, x + side, y + button.getMeasuredHeight());
        }
    }

    @Override protected void dispatchDraw(Canvas canvas) {
        for (PadButton button : sectors) button.drawSurface(canvas);
        for (View view : sides) {
            if (view instanceof PadButton) ((PadButton) view).drawSurface(canvas);
        }
        super.dispatchDraw(canvas);
        paint.setStyle(Paint.Style.STROKE);
        paint.setStrokeWidth(dp(2));
        paint.setColor(accent);
        canvas.drawCircle(offset + side + gap + diameter / 2f, diameter / 2f, previewSize / 2f, paint);
    }

    private final class PadButton extends Button {
        private final int angle;
        private final boolean rightSide, lower;
        private final Path shape = new Path();
        private final Region hit = new Region();
        private float captionX, captionY;

        PadButton(int angle, boolean rightSide, boolean lower) {
            super(MotionPad.this.getContext());
            this.angle = angle;
            this.rightSide = rightSide;
            this.lower = lower;
            setBackground(null);
            setAllCaps(false);
            setGravity(android.view.Gravity.CENTER);
            setPadding(0, 0, 0, 0);
            setTextSize(14);
            setMaxLines(1);
            setTextColor(accent);
            setStateListAnimator(null);
        }

        @Override protected void onSizeChanged(int w, int h, int oldW, int oldH) {
            super.onSizeChanged(w, h, oldW, oldH);
            float inset = dp(1);
            shape.reset();
            captionX = w / 2f;
            captionY = h / 2f;
            if (angle >= 0) {
                float inner = w * (1 - CAMERA_FRACTION) / 2;
                shape.arcTo(new RectF(inset, inset, w - inset, h - inset), angle, 90, true);
                shape.arcTo(new RectF(inner, inner, w - inner, h - inner), angle + 90, -90, false);
                double middle = Math.toRadians(angle + 45);
                captionX += w * .416f * Math.cos(middle);
                captionY += h * .416f * Math.sin(middle);
            } else {
                boolean middle = this == sides[1];
                float taper = middle ? 0 : w * .25f;
                float leftTop = rightSide && lower ? taper : 0;
                float leftBottom = rightSide && !lower ? taper : 0;
                float rightTop = !rightSide && lower ? taper : 0;
                float rightBottom = !rightSide && !lower ? taper : 0;
                shape.moveTo(inset + leftTop, inset);
                shape.lineTo(w - inset - rightTop, inset);
                shape.lineTo(w - inset - rightBottom, h - inset);
                shape.lineTo(inset + leftBottom, h - inset);
                captionX += (rightSide ? 1 : -1) * taper / 4;
            }
            shape.close();
            hit.setPath(shape, new Region(0, 0, w, h));
        }

        @Override public boolean onTouchEvent(MotionEvent event) {
            int step = event.getActionMasked();
            boolean inside = hit.contains((int) event.getX(), (int) event.getY());
            if (step == MotionEvent.ACTION_DOWN) {
                if (!inside || !isEnabled()) return false;
                setPressed(true);
                return true;
            }
            if (step == MotionEvent.ACTION_UP) {
                boolean activate = isPressed() && inside && isEnabled();
                setPressed(false);
                if (activate) performClick();
            } else if (step == MotionEvent.ACTION_CANCEL || !inside) {
                setPressed(false);
            }
            return true;
        }

        void drawSurface(Canvas canvas) {
            canvas.save();
            canvas.translate(getLeft(), getTop());
            paint.setStyle(Paint.Style.FILL);
            paint.setColor(isPressed() || isFocused() ? 0xff263825 : background);
            canvas.drawPath(shape, paint);
            paint.setStyle(Paint.Style.STROKE);
            paint.setColor(isEnabled() ? accent : 0xff52784b);
            paint.setStrokeWidth(dp(1.5f));
            canvas.drawPath(shape, paint);
            canvas.restore();
        }

        @Override protected void drawableStateChanged() {
            super.drawableStateChanged();
            MotionPad.this.invalidate();
        }

        @Override protected void onDraw(Canvas canvas) {
            canvas.save();
            canvas.translate(captionX - getWidth() / 2f, captionY - getHeight() / 2f);
            super.onDraw(canvas);
            canvas.restore();
        }
    }
}
