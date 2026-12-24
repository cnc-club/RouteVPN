package club.cnc.routevpn;

import android.app.Activity;
import android.app.Dialog;
import android.graphics.*;
import android.hardware.camera2.*;
import android.hardware.camera2.params.StreamConfigurationMap;
import android.media.Image;
import android.media.ImageReader;
import android.os.*;
import android.util.Size;
import android.view.*;
import android.widget.*;
import com.google.zxing.*;
import com.google.zxing.common.HybridBinarizer;
import com.google.zxing.qrcode.QRCodeReader;
import java.nio.ByteBuffer;
import java.util.*;
import java.util.function.Consumer;

// Only a live, in-app camera session. No external intents, image files or network calls.
final class QRScanner extends Dialog implements TextureView.SurfaceTextureListener {
    private final Activity activity;
    private final Consumer<String> result;
    private final Handler main = new Handler(Looper.getMainLooper());
    private final HandlerThread analysis = new HandlerThread("RouteVPN QR");
    private TextureView view;
    private TextView hint;
    private CameraDevice camera;
    private CameraCaptureSession session;
    private ImageReader images;
    private Surface preview;
    private volatile boolean stopped;
    private long lastFrame;

    QRScanner(Activity activity,Consumer<String> result) {
        super(activity,android.R.style.Theme_Material_Light_NoActionBar);
        this.activity = activity;
        this.result = result;
    }

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        LinearLayout root = new LinearLayout(activity);
        root.setOrientation(LinearLayout.VERTICAL);
        root.setBackgroundColor(0xff142e51);
        root.setOnApplyWindowInsetsListener((v,insets) -> {
            v.setPadding(insets.getSystemWindowInsetLeft(),insets.getSystemWindowInsetTop(),
                         insets.getSystemWindowInsetRight(),insets.getSystemWindowInsetBottom());
            return insets.consumeSystemWindowInsets();
        });
        hint = new TextView(activity);
        hint.setText(RouteText.t("Наведите камеру на QR-код VLESS или WireGuard"));
        hint.setTextColor(Color.WHITE);
        hint.setTextSize(18);
        hint.setGravity(Gravity.CENTER);
        int pad = (int)(20*getContext().getResources().getDisplayMetrics().density);
        hint.setPadding(pad,pad,pad,pad);
        root.addView(hint,new LinearLayout.LayoutParams(-1,-2));
        view = new TextureView(activity);
        view.setSurfaceTextureListener(this);
        root.addView(view,new LinearLayout.LayoutParams(-1,0,1));
        Button cancel = new Button(activity);
        cancel.setText(RouteText.t("Отмена"));
        cancel.setTextColor(0xff86edcc);
        cancel.setTextSize(17);
        cancel.setAllCaps(false);
        cancel.setBackgroundColor(Color.TRANSPARENT);
        cancel.setPadding(pad,pad,pad,pad);
        cancel.setOnClickListener(v -> dismiss());
        root.addView(cancel,new LinearLayout.LayoutParams(-1,-2));
        analysis.start();
        setContentView(root);
    }

    private static Size resolution(StreamConfigurationMap map) {
        List<Size> sizes = Arrays.asList(map.getOutputSizes(SurfaceTexture.class));
        Size best = null;
        for (Size s : map.getOutputSizes(ImageFormat.YUV_420_888)) {
            if (!sizes.contains(s) || s.getWidth()>1280 || s.getHeight()>960) continue;
            if (best==null || s.getWidth()*s.getHeight()>best.getWidth()*best.getHeight()) best = s;
        }
        return best;
    }

    @Override public void onSurfaceTextureAvailable(SurfaceTexture texture,int width,int height) {
        if (stopped) return;
        try {
            CameraManager manager = activity.getSystemService(CameraManager.class);
            String id = null;
            Size size = null;
            int sensor = 90;
            for (String candidate : manager.getCameraIdList()) {
                CameraCharacteristics c = manager.getCameraCharacteristics(candidate);
                StreamConfigurationMap map = c.get(CameraCharacteristics.SCALER_STREAM_CONFIGURATION_MAP);
                Size s = map==null ? null : resolution(map);
                if (s==null) continue;
                id = candidate;
                size = s;
                sensor = c.get(CameraCharacteristics.SENSOR_ORIENTATION);
                if (Integer.valueOf(CameraCharacteristics.LENS_FACING_BACK).equals(c.get(CameraCharacteristics.LENS_FACING))) break;
            }
            if (id==null) { unavailable(); return; }
            texture.setDefaultBufferSize(size.getWidth(),size.getHeight());
            int rotation = view.getDisplay().getRotation()*90;
            boolean swap = (sensor-rotation)%180!=0;
            float w = swap ? size.getHeight() : size.getWidth();
            float h = swap ? size.getWidth() : size.getHeight();
            float scale = Math.max(width/w,height/h);
            Matrix matrix = new Matrix();
            boolean turn = rotation%180!=0;
            matrix.setScale((turn?h:w)*scale/width,(turn?w:h)*scale/height,width/2f,height/2f);
            matrix.postRotate(-rotation,width/2f,height/2f);
            view.setTransform(matrix);
            preview = new Surface(texture);
            images = ImageReader.newInstance(size.getWidth(),size.getHeight(),ImageFormat.YUV_420_888,2);
            images.setOnImageAvailableListener(this::analyze,new Handler(analysis.getLooper()));
            manager.openCamera(id,new CameraDevice.StateCallback(){
                @Override public void onOpened(CameraDevice device) {
                    if (stopped) { device.close(); return; }
                    camera = device;
                    startPreview();
                }
                @Override public void onDisconnected(CameraDevice device) { device.close(); unavailable(); }
                @Override public void onError(CameraDevice device,int code) { device.close(); unavailable(); }
            },main);
        } catch (Exception e) { unavailable(); }
    }

    private void startPreview() {
        try {
            CaptureRequest.Builder request = camera.createCaptureRequest(CameraDevice.TEMPLATE_PREVIEW);
            request.addTarget(preview);
            request.addTarget(images.getSurface());
            camera.createCaptureSession(Arrays.asList(preview,images.getSurface()),new CameraCaptureSession.StateCallback(){
                @Override public void onConfigured(CameraCaptureSession ready) {
                    if (stopped) { ready.close(); return; }
                    session = ready;
                    try { session.setRepeatingRequest(request.build(),null,main); }
                    catch (Exception e) { unavailable(); }
                }
                @Override public void onConfigureFailed(CameraCaptureSession failed) { unavailable(); }
            },main);
        } catch (Exception e) { unavailable(); }
    }

    private void analyze(ImageReader reader) {
        try (Image image = reader.acquireLatestImage()) {
            long now = SystemClock.elapsedRealtime();
            if (image==null || stopped || now-lastFrame<160) return;
            lastFrame = now;
            Image.Plane plane = image.getPlanes()[0];
            String text = decode(plane.getBuffer(),image.getWidth(),image.getHeight(),plane.getRowStride());
            if (text==null) return;
            main.post(() -> {
                if (stopped) return;
                if (!supported(text)) {
                    hint.setText(RouteText.t("Нужен QR-код со ссылкой VLESS или конфигурацией WireGuard"));
                    return;
                }
                dismiss();
                result.accept(text);
            });
        } catch (IllegalStateException ignored) { /* reader was closed on pause */ }
    }

    static String decode(ByteBuffer y,int width,int height,int stride) {
        if (stride<width || y.remaining()<(height-1)*stride+width) return null;
        byte[] frame = new byte[width*height];
        int start = y.position();
        for (int row=0;row<height;row++) {
            y.position(start + row*stride);
            y.get(frame,row*width,width);
        }
        LuminanceSource source = new PlanarYUVLuminanceSource(frame,width,height,0,0,width,height,false);
        Map<DecodeHintType,Object> hints = new EnumMap<>(DecodeHintType.class);
        hints.put(DecodeHintType.TRY_HARDER,Boolean.TRUE);
        hints.put(DecodeHintType.CHARACTER_SET,"UTF-8");
        for (LuminanceSource candidate : new LuminanceSource[]{source,source.invert()}) {
            try {
                return new QRCodeReader().decode(new BinaryBitmap(new HybridBinarizer(candidate)),hints).getText()
                        .replaceFirst("^\uFEFF","").trim();
            } catch (ReaderException ignored) { /* Also accept a white QR on a dark screen. */ }
        }
        return null;
    }

    static boolean supported(String raw) {
        String value = raw.toLowerCase(Locale.ROOT);
        return raw.indexOf('\0')<0 && (value.startsWith("vless://") ||
                ((value.startsWith("[interface]") || value.contains("\n[interface]")) && value.contains("\n[peer]")));
    }
    private void unavailable() {
        if (stopped) return;
        dismiss();
        Toast.makeText(activity,RouteText.t("Не удалось открыть камеру. Добавьте профиль вручную."),Toast.LENGTH_LONG).show();
    }
    @Override public void onSurfaceTextureSizeChanged(SurfaceTexture t,int width,int height) {}
    @Override public void onSurfaceTextureUpdated(SurfaceTexture t) {}
    @Override public boolean onSurfaceTextureDestroyed(SurfaceTexture t) {
        release();
        return true;
    }
    @Override protected void onStop() { release(); super.onStop(); }
    private void release() {
        if (stopped) return;
        stopped = true;
        if (session!=null) session.close();
        if (camera!=null) camera.close();
        if (preview!=null) preview.release();
        if (images!=null) {
            images.setOnImageAvailableListener(null,null);
            // Wait for the current Y plane to be copied before freeing its buffer.
            new Handler(analysis.getLooper()).post(images::close);
        }
        analysis.quitSafely();
    }
}
