package app.lumasync.android;

import android.app.Activity;
import android.content.Intent;
import android.graphics.*;
import android.graphics.drawable.GradientDrawable;
import android.hardware.Camera;
import android.os.*;
import android.view.*;
import android.widget.*;
import com.google.zxing.ReaderException;
import java.io.IOException;

/** One-shot frames are decoded locally and discarded. Only the QR text returns to the page. */
@SuppressWarnings("deprecation")
public final class ScannerActivity extends Activity implements SurfaceHolder.Callback {
    private final HandlerThread worker = new HandlerThread("LumaSync scanner");
    private Handler io;
    private SurfaceView preview;
    private Camera camera; // Only owned by worker.
    private boolean active;
    private boolean done;
    private int dp(int n) { return Math.round(n * getResources().getDisplayMetrics().density); }

    @Override protected void onCreate(Bundle state) {
        super.onCreate(state);
        worker.start();
        io = new Handler(worker.getLooper());
        FrameLayout panel = new FrameLayout(this);
        panel.setBackgroundColor(0xff0c171a);
        panel.setOnApplyWindowInsetsListener((v, wi) -> {
            Insets in = wi.getInsets(WindowInsets.Type.systemBars() | WindowInsets.Type.displayCutout());
            v.setPadding(in.left, in.top, in.right, in.bottom);
            return WindowInsets.CONSUMED;
        });
        setContentView(panel);
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        getWindow().getInsetsController().setSystemBarsAppearance(0,
            WindowInsetsController.APPEARANCE_LIGHT_STATUS_BARS | WindowInsetsController.APPEARANCE_LIGHT_NAVIGATION_BARS);
        preview = new SurfaceView(this);
        panel.addView(preview, new FrameLayout.LayoutParams(-1, -1, Gravity.CENTER));
        View border = new View(this);
        GradientDrawable outline = new GradientDrawable();
        outline.setCornerRadius(dp(20));
        outline.setStroke(dp(2), 0xff9ef4d8);
        border.setBackground(outline);
        int side = (int) (Math.min(getResources().getDisplayMetrics().widthPixels,
            getResources().getDisplayMetrics().heightPixels) * .73);
        panel.addView(border, new FrameLayout.LayoutParams(side, side, Gravity.CENTER));
        TextView label = new TextView(this);
        label.setText("对准另一台设备的配对二维码，尽量填满框内");
        label.setTextColor(Color.WHITE);
        label.setTextSize(17);
        label.setPadding(dp(12), dp(24), dp(12), dp(24));
        label.setGravity(Gravity.CENTER);
        label.setBackgroundColor(0x98000000);
        panel.addView(label, new FrameLayout.LayoutParams(-1, -2, Gravity.TOP));
        Button cancel = new Button(this);
        cancel.setText("取消扫码");
        cancel.setOnClickListener(v -> finish());
        FrameLayout.LayoutParams p = new FrameLayout.LayoutParams(dp(160), dp(56),
            Gravity.BOTTOM | Gravity.CENTER_HORIZONTAL);
        p.bottomMargin = dp(14);
        panel.addView(cancel, p);
        preview.getHolder().addCallback(this);
    }

    @Override protected void onResume() { super.onResume(); active = true; tryStart(); }
    @Override protected void onPause() { active = false; io.post(this::release); super.onPause(); }
    @Override protected void onDestroy() { worker.quitSafely(); super.onDestroy(); }
    @Override public void surfaceCreated(SurfaceHolder holder) { tryStart(); }
    @Override public void surfaceDestroyed(SurfaceHolder holder) { io.post(this::release); }
    @Override public void surfaceChanged(SurfaceHolder holder, int f, int w, int h) {}

    private void tryStart() {
        SurfaceHolder holder = preview.getHolder();
        if (!active || !holder.getSurface().isValid()) return;
        int rotation = getDisplay().getRotation() * 90;
        io.post(() -> openCamera(holder, rotation));
    }

    private void openCamera(SurfaceHolder holder, int rotation) {
        if (camera != null || !holder.getSurface().isValid()) return;
        try {
            Camera.CameraInfo info = new Camera.CameraInfo();
            int back = -1;
            for (int n = 0; n < Camera.getNumberOfCameras(); n++) {
                Camera.getCameraInfo(n, info);
                if (info.facing == Camera.CameraInfo.CAMERA_FACING_BACK) { back = n; break; }
            }
            if (back < 0) throw new IOException();
            camera = Camera.open(back);
            Camera.Parameters params = camera.getParameters();
            Camera.Size size = params.getPreviewSize();
            // A long pairing ID creates a denser QR code. Prefer a 1080p preview
            // to keep small modules readable after the portrait crop.
            for (Camera.Size option : params.getSupportedPreviewSizes())
                if (previewScore(option) < previewScore(size)) size = option;
            params.setPreviewSize(size.width, size.height);
            params.setPreviewFormat(ImageFormat.NV21);
            if (params.getSupportedFocusModes().contains(Camera.Parameters.FOCUS_MODE_CONTINUOUS_PICTURE))
                params.setFocusMode(Camera.Parameters.FOCUS_MODE_CONTINUOUS_PICTURE);
            camera.setParameters(params);
            int degrees = (info.orientation + 360 - rotation) % 360;
            camera.setDisplayOrientation(degrees);
            int w = degrees % 180 == 0 ? size.width : size.height;
            int h = degrees % 180 == 0 ? size.height : size.width;
            runOnUiThread(() -> {
                float scale = Math.max((float) preview.getWidth() / w, (float) preview.getHeight() / h);
                preview.setLayoutParams(new FrameLayout.LayoutParams(Math.round(w * scale),
                    Math.round(h * scale), Gravity.CENTER));
            });
            camera.setPreviewDisplay(holder);
            camera.startPreview();
            requestFrame();
        } catch (IOException | RuntimeException e) {
            release();
            fail();
        }
    }

    private static int previewScore(Camera.Size size) {
        return Math.abs(size.height - 1080) + Math.abs(size.width - 1920);
    }

    private void requestFrame() {
        if (camera == null) return;
        try { camera.setOneShotPreviewCallback(this::decode); }
        catch (RuntimeException e) { fail(); }
    }

    private void decode(byte[] data, Camera source) {
        if (source != camera) return;
        try {
            Camera.Size s = source.getParameters().getPreviewSize();
            String value = PairQr.decode(data, s.width, s.height);
            if (value != null) {
                runOnUiThread(() -> {
                    if (active && !done) {
                        done = true;
                        setResult(RESULT_OK, new Intent().putExtra("code", value));
                        finish();
                    }
                });
                return;
            }
        } catch (ReaderException | RuntimeException ignored) { /* Acquire a fresh frame. */ }
        io.postDelayed(this::requestFrame, 110);
    }

    private void fail() {
        runOnUiThread(() -> {
            if (active && !done) {
                done = true;
                Toast.makeText(this, "暂时无法打开相机。请检查相机权限，或粘贴对方的配对 ID。",
                    Toast.LENGTH_LONG).show();
                finish();
            }
        });
    }

    private void release() {
        if (camera != null) {
            try { camera.stopPreview(); } catch (RuntimeException ignored) {}
            camera.release();
            camera = null;
        }
    }
}
