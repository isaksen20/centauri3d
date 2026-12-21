package no.centauri3d.app;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Color;
import android.graphics.Paint;
import android.graphics.Path;
import android.graphics.Typeface;
import android.view.MotionEvent;
import android.view.View;

import java.util.function.IntConsumer;

final class CanvasFeederView extends View {
    private static final int GREEN=0xff36f34f, SHELL=0xff101a14, TEXT=0xffedf5ed;
    private static final int EDGE=0xff3b4e40, MUTED=0xffa5b5a5, EMPTY=0xff223129;
    private static final float[] X={72,72,238,238}, Y={100,182,182,100};
    private final Paint paint=new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Path tube=new Path();
    private final int[] colors;
    private final boolean[] filled;
    private final int active;
    private final IntConsumer onSelect;
    private int selected;
    private float scale=1, offsetX, offsetY;

    CanvasFeederView(Context context,int[] colors,boolean[] filled,int active,int selected,IntConsumer onSelect) {
        super(context);
        this.colors=colors;
        this.filled=filled;
        this.active=active;
        this.selected=selected;
        this.onSelect=onSelect;
        setContentDescription(context.getString(R.string.filamentbaner_fra_de_fire_canvas_sporene_til));
        setClickable(true);
    }
    void select(int value) { selected=value;invalidate(); }
    @Override protected void onDraw(Canvas canvas) {
        super.onDraw(canvas);
        scale=Math.min(getWidth()/310f,getHeight()/223f);
        if (scale<=0) return;
        offsetX=(getWidth()-310*scale)/2;
        offsetY=(getHeight()-223*scale)/2;
        canvas.save();
        canvas.translate(offsetX,offsetY);
        canvas.scale(scale,scale);

        color(SHELL);
        canvas.drawRoundRect(30,60,280,221,19,19,paint);
        outline(EDGE,1.3f);
        canvas.drawRoundRect(30,60,280,221,19,19,paint);
        color(0xff1f2f24);
        canvas.drawRoundRect(105,32,205,60,9,9,paint);
        outline(EDGE,1.2f);
        canvas.drawRoundRect(105,32,205,60,9,9,paint);

        tube.reset();
        tube.moveTo(155,35);
        tube.lineTo(155,18);
        tube.quadTo(155,11,163,11);
        tube.lineTo(259,11);
        tube.quadTo(269,11,269,21);
        tube.lineTo(269,31);
        outline(active>=0?GREEN:MUTED,2.6f);
        canvas.drawPath(tube,paint);
        color(0xff344638);
        canvas.drawRoundRect(257,29,281,48,5,5,paint);
        color(active>=0?GREEN:MUTED);
        canvas.drawCircle(269,38,3,paint);
        canvas.drawRoundRect(265,48,273,54,1,1,paint);

        for (int index=0;index<4;index++) {
            float x=X[index], y=Y[index], port=120+index*23;
            tube.reset();
            tube.moveTo(port,49);
            tube.cubicTo(port,73,index<2?111:199,y,x,y);
            outline(index==active?GREEN:index==selected?MUTED:EDGE,index==active?3.1f:2);
            canvas.drawPath(tube,paint);
            color(index==active?GREEN:filled[index]?MUTED:EMPTY);
            canvas.drawCircle(port,46,4.4f,paint);
        }

        for (int index=0;index<4;index++) drawSpool(canvas,index);
        canvas.restore();
    }

    private void drawSpool(Canvas canvas,int index) {
        float x=X[index],y=Y[index];
        color(EMPTY);
        canvas.drawCircle(x,y,30,paint);
        if (filled[index]) {
            color(colors[index]);
            canvas.drawCircle(x,y,23,paint);
            outline(colors[index]==Color.BLACK?0xff5c6a60:0xffc2cbc3,1.15f);
            canvas.drawCircle(x,y,23,paint);
            for (int radius=15;radius<=20;radius+=5) {
                outline(Color.argb(52,140,158,143),.9f);
                canvas.drawCircle(x,y,radius,paint);
            }
        }
        outline(index==selected||index==active?GREEN:EDGE,index==selected?3.5f:1.4f);
        canvas.drawCircle(x,y,29,paint);
        color(SHELL);
        canvas.drawCircle(x,y,9,paint);
        color(TEXT);
        paint.setTextSize(11);
        paint.setTypeface(Typeface.create("sans-serif-medium",Typeface.NORMAL));
        paint.setTextAlign(Paint.Align.CENTER);
        canvas.drawText(Integer.toString(index+1),x,y+4,paint);
    }

    private void color(int value) { paint.setStyle(Paint.Style.FILL);paint.setColor(value); }
    private void outline(int value,float width) {
        paint.setStyle(Paint.Style.STROKE);
        paint.setColor(value);
        paint.setStrokeWidth(width);
        paint.setStrokeCap(Paint.Cap.ROUND);
    }

    @Override public boolean onTouchEvent(MotionEvent event) {
        if (event.getActionMasked()==MotionEvent.ACTION_UP && scale>0) {
            float x=(event.getX()-offsetX)/scale,y=(event.getY()-offsetY)/scale;
            for (int index=0;index<4;index++) {
                float dx=x-X[index],dy=y-Y[index];
                if (dx*dx+dy*dy<=37*37) {
                    performClick();
                    onSelect.accept(index);
                    break;
                }
            }
        }
        return true;
    }
    @Override public boolean performClick() {super.performClick();return true;}
}
