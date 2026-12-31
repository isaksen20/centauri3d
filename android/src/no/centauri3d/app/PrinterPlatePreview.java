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
    private double width, depth, zeroX, zeroY;
    private boolean round;

    PrinterPlatePreview(Context context, int accent) {
        super(context);
        this.accent = accent;
        setImportantForAccessibility(IMPORTANT_FOR_ACCESSIBILITY_NO);
    }

    void setPlate(double width, double depth, boolean round, boolean centered, double offsetX, double offsetY) {
        this.width = width;
        this.depth = depth;
        this.round = round;
        zeroX = (centered ? width / 2 : 0) + offsetX;
        zeroY = (centered ? depth / 2 : 0) + offsetY;
        invalidate();
    }

    @Override protected void onDraw(Canvas canvas) {
        super.onDraw(canvas);
        if (!(width > 0 && depth > 0)) return;
        float density = getResources().getDisplayMetrics().density;
        float side = Math.max(0, Math.min(getWidth(), getHeight()) - 12 * density);
        double minX = Math.min(0, zeroX), minY = Math.min(0, zeroY);
        double spanX = Math.max(width, zeroX) - minX, spanY = Math.max(depth, zeroY) - minY;
        double scale = side / Math.max(spanX, spanY);
        double left = (getWidth() - spanX * scale) / 2 - minX * scale;
        double bottom = (getHeight() + spanY * scale) / 2 + minY * scale;
        outline.set((float)left, (float)(bottom - depth * scale), (float)(left + width * scale), (float)bottom);
        paint.setColor(accent);
        paint.setStrokeWidth(2 * density);
        paint.setStyle(Paint.Style.STROKE);
        if (round) canvas.drawOval(outline, paint);
        else canvas.drawRect(outline, paint);
        paint.setStyle(Paint.Style.FILL);
        canvas.drawCircle((float)(left + zeroX * scale), (float)(bottom - zeroY * scale), 4 * density, paint);
    }
}
