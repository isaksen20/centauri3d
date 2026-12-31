package no.centauri3d.app;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.RectF;
import android.view.View;

final class PrinterPlatePreview extends View {
    private final Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final RectF outline = new RectF();
    private final int accent;
    private double width, depth;
    private boolean round, centered;

    PrinterPlatePreview(Context context, int accent) {
        super(context);
        this.accent = accent;
        setImportantForAccessibility(IMPORTANT_FOR_ACCESSIBILITY_NO);
    }

    void setPlate(double width, double depth, boolean round, boolean centered) {
        this.width = width;
        this.depth = depth;
        this.round = round;
        this.centered = centered;
        invalidate();
    }

    @Override protected void onDraw(Canvas canvas) {
        super.onDraw(canvas);
        if (!(width > 0 && depth > 0)) return;
        float density = getResources().getDisplayMetrics().density;
        float side = Math.max(0, Math.min(getWidth(), getHeight()) - 12 * density);
        double longer = Math.max(width, depth);
        float dx = (float)(side * width / longer) / 2;
        float dy = (float)(side * depth / longer) / 2;
        float cx = getWidth() / 2f, cy = getHeight() / 2f;
        outline.set(cx - dx, cy - dy, cx + dx, cy + dy);
        paint.setColor(accent);
        paint.setStrokeWidth(2 * density);
        paint.setStyle(Paint.Style.STROKE);
        if (round) canvas.drawOval(outline, paint);
        else canvas.drawRect(outline, paint);
        paint.setStyle(Paint.Style.FILL);
        canvas.drawCircle(centered ? cx : outline.left, centered ? cy : outline.bottom, 4 * density, paint);
    }
}
