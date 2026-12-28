package no.centauri3d.app;

import android.content.Context;
import android.opengl.GLES20;
import android.opengl.GLSurfaceView;
import android.opengl.Matrix;
import android.view.MotionEvent;
import android.view.ScaleGestureDetector;
import java.nio.ByteBuffer;
import java.nio.ByteOrder;
import java.nio.FloatBuffer;
import java.util.ArrayList;
import java.util.Collections;
import javax.microedition.khronos.egl.EGLConfig;
import javax.microedition.khronos.opengles.GL10;
import org.json.JSONArray;

final class BuildPlateView extends GLSurfaceView {
    static final int VIEW=0, MOVE=1, ROTATE=2;
    static final class Pose {
        float x,y;
        final float[] angle=new float[3];
        boolean positioned;
        void center(Bed bed) {
            x=bed.x;
            y=bed.y;
            positioned=true;
        }
        void reset(Bed bed) {
            center(bed);
            java.util.Arrays.fill(angle,0);
        }
    }

    static final class Mesh {
        final float[] center=new float[3];
        final float radius;
        final FloatBuffer vertices;
        Mesh(byte[] data) {
            ByteBuffer bytes=ByteBuffer.wrap(data).order(ByteOrder.LITTLE_ENDIAN);
            float[] low=new float[3];
            for (int i=0;i<3;i++) low[i]=bytes.getFloat();
            float diagonal=0;
            for (int i=0;i<3;i++) {
                float high=bytes.getFloat(), size=high-low[i];
                center[i]=(high+low[i])/2;
                diagonal+=size*size;
            }
            radius=(float)Math.sqrt(diagonal)/2;
            vertices=allocate(bytes.remaining()/4);
            vertices.put(bytes.asFloatBuffer()).rewind();
        }
    }

    static final class Bed {
        final float x,y,span;
        final boolean actual;
        final Mesh mesh;
        final FloatBuffer surface,lines,outline;

        Bed(JSONArray coordinates,Mesh mesh) throws Exception {
            actual=coordinates!=null && coordinates.length()>=3 && coordinates.length()<=2000;
            float[][] polygon={{-50,-50},{50,-50},{50,50},{-50,50}};
            if (actual) {
                polygon=new float[coordinates.length()][2];
                for (int i=0;i<polygon.length;i++) {
                    JSONArray point=coordinates.getJSONArray(i);
                    for (int j=0;j<2;j++) polygon[i][j]=(float)point.getDouble(j);
                }
            }
            this.mesh=mesh;
            if (polygon.length>3 && java.util.Arrays.equals(polygon[0],polygon[polygon.length-1]))
                polygon=java.util.Arrays.copyOf(polygon,polygon.length-1);
            surface=filledPlate(polygon);
            outline=allocate(polygon.length*3);
            float minX=Float.POSITIVE_INFINITY,maxX=Float.NEGATIVE_INFINITY,minY=minX,maxY=maxX;
            ArrayList<Float> vertices=new ArrayList<>();
            for (int i=0;i<polygon.length;i++) {
                float[] from=polygon[i];
                minX=Math.min(minX,from[0]); maxX=Math.max(maxX,from[0]);
                minY=Math.min(minY,from[1]); maxY=Math.max(maxY,from[1]);
                outline.put(from[0]).put(from[1]).put(0.05f);
            }
            outline.rewind();
            x=(maxX+minX)/2;
            y=(maxY+minY)/2;
            span=Math.max(10,Math.max(maxX-minX,maxY-minY));
            grid(vertices,polygon,0,minX,maxX,span);
            grid(vertices,polygon,1,minY,maxY,span);
            lines=allocate(vertices.size());
            for (float value:vertices) lines.put(value);
            lines.rewind();
        }

        private static FloatBuffer filledPlate(float[][] polygon) {
            ArrayList<float[]> boundary=new ArrayList<>();
            double area=0;
            for (int i=0;i<polygon.length;i++) {
                float[] a=polygon[i],b=polygon[(i+1)%polygon.length];
                area+=(double)a[0]*b[1]-(double)b[0]*a[1];
                if (!java.util.Arrays.equals(a,b)) boundary.add(a);
            }
            if (area<0) Collections.reverse(boundary);
            FloatBuffer triangles=allocate(Math.max(0,boundary.size()-2)*9);
            while (boundary.size()>=3) {
                boolean found=false;
                for (int i=0;i<boundary.size();i++) {
                    float[] a=boundary.get((i+boundary.size()-1)%boundary.size());
                    float[] b=boundary.get(i),c=boundary.get((i+1)%boundary.size());
                    float turn=cross(a,b,c);
                    if (turn<0) continue;
                    boolean contains=false;
                    for (float[] p:boundary) {
                        if (p==a || p==b || p==c) continue;
                        if (cross(a,b,p)>=0 && cross(b,c,p)>=0 && cross(c,a,p)>=0) {
                            contains=true;
                            break;
                        }
                    }
                    if (contains && turn>0) continue;
                    if (turn>0) {
                        for (float[] p:new float[][]{a,b,c}) triangles.put(p[0]).put(p[1]).put(-0.08f);
                    }
                    boundary.remove(i);
                    found=true;
                    break;
                }
                if (!found) break;
            }
            triangles.flip();
            return triangles;
        }

        private static float cross(float[] a,float[] b,float[] c) {
            return (b[0]-a[0])*(c[1]-a[1])-(b[1]-a[1])*(c[0]-a[0]);
        }

        private static void grid(ArrayList<Float> vertices,float[][] polygon,int axis,float min,float max,float span) {
            float spacing=Math.max(10,(float)Math.ceil(span/400)*10);
            for (float v=(float)Math.ceil(min/spacing)*spacing;v<max;v+=spacing) {
                ArrayList<Float> crossings=new ArrayList<>();
                for (int i=0;i<polygon.length;i++) {
                    float[] a=polygon[i],b=polygon[(i+1)%polygon.length];
                    if ((a[axis]>v)==(b[axis]>v)) continue;
                    int other=1-axis;
                    crossings.add(a[other]+(b[other]-a[other])*(v-a[axis])/(b[axis]-a[axis]));
                }
                Collections.sort(crossings);
                for (int i=0;i+1<crossings.size();i+=2) {
                    float first=crossings.get(i), last=crossings.get(i+1);
                    if (axis==0) { append(vertices,v,first); append(vertices,v,last); }
                    else { append(vertices,first,v); append(vertices,last,v); }
                }
            }
        }

        private static void append(ArrayList<Float> vertices,float x,float y) {
            vertices.add(x); vertices.add(y); vertices.add(0.04f);
        }
    }

    private final Pose pose;
    private final PlateRenderer renderer;
    private final ScaleGestureDetector zoomGesture;
    private final Runnable changed;
    private final Bed bed;
    private int mode=VIEW,axis=2;
    private float yaw=22,pitch=43,zoom=1,lastX,lastY;

    BuildPlateView(Context context,Mesh mesh,Bed bed,Pose pose,Runnable changed) {
        super(context);
        this.pose=pose;
        this.bed=bed;
        this.changed=changed;
        renderer=new PlateRenderer(mesh);
        setEGLContextClientVersion(2);
        setRenderer(renderer);
        setRenderMode(RENDERMODE_WHEN_DIRTY);
        zoomGesture=new ScaleGestureDetector(context,new ScaleGestureDetector.SimpleOnScaleGestureListener() {
            @Override public boolean onScale(ScaleGestureDetector detector) {
                zoom=Math.max(0.35f,Math.min(8,zoom*detector.getScaleFactor()));
                return true;
            }
        });
        zoomGesture.setQuickScaleEnabled(false);
        showPose();
    }

    void mode(int next,int nextAxis) {
        mode=next; axis=nextAxis;
        if (mode==MOVE) { yaw=0; pitch=89.9f; }
        showPose();
    }

    void turn(int selectedAxis,float degrees) {
        pose.angle[selectedAxis]=(pose.angle[selectedAxis]+degrees)%360f;
        showPose();
    }

    void reset() {
        pose.reset(bed);
        yaw=22; pitch=43; zoom=1;
        showPose();
    }

    private void showPose() {
        Bed plate=bed;
        float x=pose.positioned?pose.x:plate.x,y=pose.positioned?pose.y:plate.y;
        float[] angles=pose.angle.clone();
        float heading=yaw,elevation=pitch,scale=zoom;
        queueEvent(() -> renderer.scene(plate,x,y,angles,heading,elevation,scale));
        requestRender();
        changed.run();
    }

    @Override public boolean onTouchEvent(MotionEvent event) {
        if (getWidth()==0 || getHeight()==0) return true;
        zoomGesture.onTouchEvent(event);
        int action=event.getActionMasked();
        float x=0,y=0;
        int fingers=0;
        for (int i=0;i<event.getPointerCount();i++) {
            if (action==MotionEvent.ACTION_POINTER_UP && i==event.getActionIndex()) continue;
            x+=event.getX(i); y+=event.getY(i); fingers++;
        }
        if (fingers>0) { x/=fingers; y/=fingers; }
        if (action==MotionEvent.ACTION_DOWN) getParent().requestDisallowInterceptTouchEvent(true);
        if (action==MotionEvent.ACTION_MOVE) {
            float dx=x-lastX,dy=y-lastY;
            if (fingers>=2 || mode==VIEW || (!bed.actual && mode==MOVE)) {
                yaw=(yaw+dx*0.45f)%360f;
                pitch=Math.max(18,Math.min(89.9f,pitch-dy*0.4f));
            } else if (mode==MOVE) {
                float scale=sceneSpan(bed,renderer.mesh)/zoom/Math.min(getWidth(),getHeight());
                double heading=Math.toRadians(yaw);
                double along=-dy/Math.sin(Math.toRadians(pitch));
                if (!pose.positioned) pose.center(bed);
                pose.x+=scale*(dx*Math.cos(heading)-along*Math.sin(heading));
                pose.y+=scale*(dx*Math.sin(heading)+along*Math.cos(heading));
            } else {
                pose.angle[axis]=(pose.angle[axis]+(axis==0?-dy:dx)*0.75f)%360f;
            }
            showPose();
        }
        if (action==MotionEvent.ACTION_CANCEL || action==MotionEvent.ACTION_UP)
            getParent().requestDisallowInterceptTouchEvent(false);
        lastX=x; lastY=y;
        return true;
    }

    private static FloatBuffer allocate(int size) {
        return ByteBuffer.allocateDirect(size*4).order(ByteOrder.nativeOrder()).asFloatBuffer();
    }

    private static float sceneSpan(Bed b,Mesh m) {
        return Math.max(b.span*1.42f,m.radius*2.6f);
    }

    private static final class PlateRenderer implements Renderer {
        final Mesh mesh;
        private Bed bed;
        private final float[] model=new float[16],view=new float[16],projection=new float[16],rotation=new float[16];
        private final float[] vp=new float[16],mvp=new float[16];
        private float x,y,heading,elevation,zoom,lift;
        private final float[] previousAngles={Float.NaN,0,0};
        private int width,height,program,position,normal,transform,orientation,color,lit;
        PlateRenderer(Mesh mesh) { this.mesh=mesh; }

        void scene(Bed next,float x,float y,float[] angles,float heading,float elevation,float zoom) {
            bed=next; this.x=x; this.y=y; this.heading=heading; this.elevation=elevation; this.zoom=zoom;
            if (java.util.Arrays.equals(previousAngles,angles)) return;
            System.arraycopy(angles,0,previousAngles,0,3);
            Matrix.setIdentityM(rotation,0);
            Matrix.rotateM(rotation,0,angles[2],0,0,1);
            Matrix.rotateM(rotation,0,angles[1],0,1,0);
            Matrix.rotateM(rotation,0,angles[0],1,0,0);
            float minZ=Float.POSITIVE_INFINITY;
            for (int i=0;i<mesh.vertices.limit();i+=6) {
                float z=rotation[2]*(mesh.vertices.get(i)-mesh.center[0])
                        +rotation[6]*(mesh.vertices.get(i+1)-mesh.center[1])
                        +rotation[10]*(mesh.vertices.get(i+2)-mesh.center[2]);
                minZ=Math.min(minZ,z);
            }
            lift=-minZ;
        }

        @Override public void onSurfaceCreated(GL10 gl,EGLConfig config) {
            GLES20.glClearColor(0.092f,0.115f,0.103f,1);
            GLES20.glEnable(GLES20.GL_DEPTH_TEST);
            GLES20.glDepthFunc(GLES20.GL_LEQUAL);
            program=GLES20.glCreateProgram();
            GLES20.glAttachShader(program,shader(GLES20.GL_VERTEX_SHADER,
                    "attribute vec3 position,normal; uniform mat4 transform,orientation; uniform float lit;"
                    +"varying float shade; void main(){vec3 n=(orientation*vec4(normal,0.0)).xyz;"
                    +"float front=max(0.0,dot(n,normalize(vec3(-0.5,-0.65,1.0))));"
                    +"float rim=max(0.0,dot(n,normalize(vec3(0.65,0.4,0.2))));"
                    +"shade=mix(1.0,0.36+0.52*front+0.14*rim,lit);"
                    +"gl_Position=transform*vec4(position,1.0);}"));
            GLES20.glAttachShader(program,shader(GLES20.GL_FRAGMENT_SHADER,
                    "precision mediump float; uniform vec3 color; varying float shade;"
                    +"void main(){gl_FragColor=vec4(color*shade,1.0);}"));
            GLES20.glLinkProgram(program);
            position=GLES20.glGetAttribLocation(program,"position");
            normal=GLES20.glGetAttribLocation(program,"normal");
            transform=GLES20.glGetUniformLocation(program,"transform");
            orientation=GLES20.glGetUniformLocation(program,"orientation");
            color=GLES20.glGetUniformLocation(program,"color");
            lit=GLES20.glGetUniformLocation(program,"lit");
        }

        private static int shader(int type,String text) {
            int shader=GLES20.glCreateShader(type);
            GLES20.glShaderSource(shader,text);
            GLES20.glCompileShader(shader);
            return shader;
        }

        @Override public void onSurfaceChanged(GL10 gl,int w,int h) {
            width=w; height=h;
            GLES20.glViewport(0,0,w,h);
        }

        @Override public void onDrawFrame(GL10 gl) {
            GLES20.glClear(GLES20.GL_COLOR_BUFFER_BIT|GLES20.GL_DEPTH_BUFFER_BIT);
            if (bed==null || width==0 || height==0) return;
            GLES20.glUseProgram(program);
            float span=sceneSpan(bed,mesh),size=span/zoom/2;
            float w=size*Math.max(1,(float)width/height),h=size*Math.max(1,(float)height/width);
            Matrix.orthoM(projection,0,-w,w,-h,h,0.1f,span*12);
            double azimuth=Math.toRadians(heading),pitch=Math.toRadians(elevation);
            float distance=span*3,ground=(float)(distance*Math.cos(pitch));
            Matrix.setLookAtM(view,0,bed.x+(float)Math.sin(azimuth)*ground,bed.y-(float)Math.cos(azimuth)*ground,
                    (float)(distance*Math.sin(pitch)),bed.x,bed.y,0,0,0,1);
            Matrix.multiplyMM(vp,0,projection,0,view,0);
            Matrix.setIdentityM(model,0);
            if (bed.mesh!=null) {
                Mesh surface=bed.mesh;
                Matrix.translateM(model,0,bed.x,bed.y,-0.15f);
                draw(surface.vertices,true,GLES20.GL_TRIANGLES,model,0.23f,0.32f,0.29f);
            }
            Matrix.setIdentityM(model,0);
            draw(bed.surface,false,GLES20.GL_TRIANGLES,model,0.21f,0.26f,0.23f);
            draw(bed.lines,false,GLES20.GL_LINES,model,0.32f,0.40f,0.35f);
            draw(bed.outline,false,GLES20.GL_LINE_LOOP,model,0.55f,0.68f,0.59f);
            Matrix.translateM(model,0,x,y,lift+0.09f);
            Matrix.multiplyMM(projection,0,model,0,rotation,0);
            Matrix.translateM(projection,0,-mesh.center[0],-mesh.center[1],-mesh.center[2]);
            draw(mesh.vertices,true,GLES20.GL_TRIANGLES,projection,0.67f,0.93f,0.49f);
        }

        private void draw(FloatBuffer vertices,boolean solid,int primitive,float[] object,float r,float g,float b) {
            if (vertices.limit()==0) return;
            Matrix.multiplyMM(mvp,0,vp,0,object,0);
            GLES20.glUniformMatrix4fv(transform,1,false,mvp,0);
            GLES20.glUniformMatrix4fv(orientation,1,false,object,0);
            GLES20.glUniform3f(color,r,g,b);
            GLES20.glUniform1f(lit,solid?1:0);
            vertices.position(0);
            GLES20.glEnableVertexAttribArray(position);
            GLES20.glVertexAttribPointer(position,3,GLES20.GL_FLOAT,false,solid?24:12,vertices);
            if (solid) {
                vertices.position(3);
                GLES20.glEnableVertexAttribArray(normal);
                GLES20.glVertexAttribPointer(normal,3,GLES20.GL_FLOAT,false,24,vertices);
            } else {
                GLES20.glDisableVertexAttribArray(normal);
                GLES20.glVertexAttrib3f(normal,0,0,1);
            }
            GLES20.glDrawArrays(primitive,0,vertices.limit()/(solid?6:3));
        }
    }
}
