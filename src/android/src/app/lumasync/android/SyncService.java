package app.lumasync.android;

import android.app.*;
import android.content.Intent;
import android.content.pm.ServiceInfo;
import android.net.ConnectivityManager;
import android.net.wifi.WifiManager;
import android.os.*;
import java.io.*;
import java.lang.Process;
import java.nio.charset.StandardCharsets;
import java.util.concurrent.TimeUnit;
import java.util.regex.Pattern;
import org.json.JSONException;
import org.json.JSONObject;

/** A single foreground session owns the bridge process and its stdin lifetime. */
public final class SyncService extends Service {
    static final String STOP = "app.lumasync.android.STOP";
    static final String SHOW_INVITES = "app.lumasync.android.SHOW_INVITES";
    static final int NOTICE = 37;
    static final String CHANNEL = "lumasync.session";
    private static final int INVITE_NOTICE = 39;
    private static final String INVITE_CHANNEL = "lumasync.invites";
    enum Phase { IDLE, STARTING, RUNNING, STOPPING, STOPPED, FAILED }
    interface Listener { void refresh(); }
    // Only read and written on the app's main thread.
    static Listener listener;
    static Phase phase = Phase.IDLE;
    static String url;
    static String message = "";
    private final Handler main = new Handler(Looper.getMainLooper());
    private static final Pattern ALLOWED_URL = Pattern.compile(
        "http://127[.]0[.]0[.]1:[1-9][0-9]{0,4}/[A-Za-z0-9_-]{16,}/");
    private WifiManager.MulticastLock multicast;
    private volatile WifiFeed wifiFeed;
    private volatile Process child;
    private boolean started;
    private volatile boolean stopping;
    private boolean destroyed;
    private String failure;
    private String stoppedReason = "文件仍保存在手机中。重新开始后，将继续同步你选过的文件夹。";
    private final Runnable deadline = () -> stop("启动时间过长，请检查存储空间后重试。");

    static void update(Phase next, String detail) {
        phase = next;
        message = detail;
        if (next != Phase.RUNNING) url = null;
        if (listener != null) listener.refresh();
    }

    @Override public IBinder onBind(Intent intent) { return null; }

    @Override public int onStartCommand(Intent intent, int flags, int id) {
        if (intent == null || STOP.equals(intent.getAction())) {
            if (started) stop(null); else stopSelf();
            return START_NOT_STICKY;
        }
        if (started || stopping) return START_NOT_STICKY;
        try {
            NotificationManager nm = getSystemService(NotificationManager.class);
            nm.createNotificationChannel(new NotificationChannel(CHANNEL,
                "同步状态", NotificationManager.IMPORTANCE_LOW));
            nm.createNotificationChannel(new NotificationChannel(INVITE_CHANNEL,
                "设备和文件夹邀请", NotificationManager.IMPORTANCE_DEFAULT));
            nm.cancel(NOTICE + 1);
            nm.cancel(INVITE_NOTICE);
            startForeground(NOTICE, notification(true), ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC);
        } catch (RuntimeException e) {
            update(Phase.FAILED, "系统限制了后台服务。请在前台重新打开轻同步后重试。");
            stopSelf();
            return START_NOT_STICKY;
        }
        started = true;
        update(Phase.STARTING, "");
        try {
            WifiManager wifi = getApplicationContext().getSystemService(WifiManager.class);
            if (wifi != null) {
                multicast = wifi.createMulticastLock("LumaSync:discovery");
                multicast.acquire();
            }
        } catch (RuntimeException ignored) { /* Direct connections remain possible. */ }
        main.postDelayed(deadline, 60000);
        new Thread(this::runBridge, "LumaSync process").start();
        return START_NOT_STICKY;
    }

    private Notification notification(boolean active) {
        int flags = PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE;
        PendingIntent show = PendingIntent.getActivity(this, 1, new Intent(this, MainActivity.class), flags);
        Notification.Builder b = new Notification.Builder(this, CHANNEL)
            .setSmallIcon(R.drawable.notification).setContentIntent(show)
            .setContentTitle(active ? "轻同步正在运行" : "轻同步已暂停")
            .setContentText(active ? "点按查看设备和文件夹" : "已达到系统后台时限，点按打开后继续。")
            .setCategory(Notification.CATEGORY_SERVICE).setOngoing(active).setAutoCancel(!active);
        if (active) {
            PendingIntent halt = PendingIntent.getService(this, 2,
                new Intent(this, SyncService.class).setAction(STOP), flags);
            b.addAction(new Notification.Action.Builder((android.graphics.drawable.Icon) null,
                "停止同步", halt).build());
        }
        return b.build();
    }

    private void bridgeEvent(String line) {
        if (stopping || line.length() > 512) return;
        try {
            JSONObject event = new JSONObject(line);
            if (!"invites".equals(event.optString("type"))) return;
            Object raw = event.opt("count");
            if (!(raw instanceof Integer)) return;
            int count = (Integer) raw;
            if (count >= 0) main.post(() -> {
                if (!destroyed && !stopping && phase == Phase.RUNNING) showInviteCount(count);
            });
        } catch (JSONException ignored) { /* Never log session data or unrecognized frames. */ }
    }

    // The service receives events even with the screen off or no Activity attached.
    private void showInviteCount(int count) {
        NotificationManager nm = getSystemService(NotificationManager.class);
        try {
            if (count == 0 || !nm.areNotificationsEnabled()) {
                nm.cancel(INVITE_NOTICE);
                return;
            }
            Intent open = new Intent(this, MainActivity.class).setAction(SHOW_INVITES)
                .addFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP | Intent.FLAG_ACTIVITY_SINGLE_TOP);
            PendingIntent tap = PendingIntent.getActivity(this, 3, open,
                PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
            // No peer IDs, secrets, paths or approval actions are exposed on the lock screen.
            Notification n = new Notification.Builder(this, INVITE_CHANNEL)
                .setSmallIcon(R.drawable.notification)
                .setContentTitle("有 " + count + " 条同步邀请待确认")
                .setContentText("点按查看邀请，核对设备后再决定是否接受。")
                .setVisibility(Notification.VISIBILITY_PRIVATE)
                .setContentIntent(tap).setAutoCancel(true).setOnlyAlertOnce(true)
                .setTimeoutAfter(TimeUnit.HOURS.toMillis(6)).build();
            nm.notify(INVITE_NOTICE, n);
        } catch (SecurityException ignored) { /* Notification access may have been revoked. */ }
    }

    private void endUpdates() {
        WifiFeed feed = wifiFeed;
        if (feed != null) feed.close();
        showInviteCount(0);
    }

    private void runBridge() {
        String error = null;
        try {
            if (stopping) return;
            if (!Environment.isExternalStorageManager())
                throw new IOException("请先在系统设置中授权访问文件。");
            File home = new File(getFilesDir(), "data");
            if (!home.isDirectory() && !home.mkdirs()) throw new IOException("无法创建应用数据目录。");
            File docs = Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_DOCUMENTS);
            File root = new File(docs, "LumaSync");
            File libs = new File(getApplicationInfo().nativeLibraryDir);
            File bridge = new File(libs, "libbridge.so"), engine = new File(libs, "libsyncthing.so");
            if (!bridge.canExecute() || !engine.canExecute())
                throw new IOException("没有找到同步引擎，请重新安装 ARM64 安装包。");
            ProcessBuilder pb = new ProcessBuilder(bridge.getAbsolutePath(),
                "-home", home.getAbsolutePath(), "-engine", engine.getAbsolutePath(),
                "-root", root.getAbsolutePath(), "-platform", "android").directory(home);
            pb.environment().put("HOME", home.getAbsolutePath());
            pb.environment().put("TMPDIR", getCacheDir().getAbsolutePath());
            pb.environment().put("STMONITORED", "1");
            pb.environment().put("STNOUPGRADE", "1");
            pb.redirectError(new File("/dev/null"));
            Process p = pb.start();
            child = p;
            wifiFeed = new WifiFeed(getSystemService(ConnectivityManager.class), p.getOutputStream());
            if (stopping) { closePipe(p); return; }
            try (BufferedReader r = new BufferedReader(new InputStreamReader(p.getInputStream(),
                    StandardCharsets.UTF_8))) {
                String first = r.readLine();
                if (first == null) throw new IOException("同步服务没有响应，请重试。");
                if (first.startsWith("ERROR")) throw new IOException(first.substring(5).trim());
                if (!ALLOWED_URL.matcher(first).matches())
                    throw new IOException("本地同步界面地址无效。");
                main.post(() -> {
                    if (!stopping && !destroyed) {
                        main.removeCallbacks(deadline);
                        url = first;
                        update(Phase.RUNNING, "");
                    }
                });
                String line;
                while ((line = r.readLine()) != null) bridgeEvent(line);
                if (!stopping) error = "同步服务意外停止，请重新开始。";
            }
        } catch (IOException | RuntimeException e) {
            if (!stopping) error = e.getMessage() == null ? "无法启动同步服务。" : e.getMessage();
        } finally {
            WifiFeed feed = wifiFeed;
            if (feed != null) feed.close();
            Process p = child;
            if (p != null) {
                closePipe(p);
                try {
                    if (!p.waitFor(10, TimeUnit.SECONDS)) p.destroy();
                } catch (InterruptedException e) { Thread.currentThread().interrupt(); }
            }
            child = null;
            final String result = error;
            main.post(() -> finishSession(result));
        }
    }

    private void closePipe(Process p) {
        try { p.getOutputStream().close(); } catch (IOException ignored) {}
    }

    private void stop(String reason) {
        if (stopping) return;
        stopping = true;
        failure = reason;
        main.removeCallbacks(deadline);
        endUpdates();
        update(Phase.STOPPING, "");
        Process p = child;
        if (p != null) new Thread(() -> {
            closePipe(p);
            try {
                if (!p.waitFor(12, TimeUnit.SECONDS)) {
                    p.destroy();
                    if (!p.waitFor(3, TimeUnit.SECONDS)) p.destroyForcibly();
                }
            } catch (InterruptedException e) { Thread.currentThread().interrupt(); }
        }, "LumaSync stop").start();
    }

    private void finishSession(String error) {
        main.removeCallbacks(deadline);
        if (destroyed) return;
        if (!stopping && error != null) failure = error;
        stopping = true;
        endUpdates();
        stopForeground(STOP_FOREGROUND_REMOVE);
        stopSelf();
        update(failure == null ? Phase.STOPPED : Phase.FAILED, failure == null ? stoppedReason : failure);
    }

    @Override public void onTimeout(int startId, int fgsType) {
        stoppedReason = "已达到 Android 后台运行时限。请在前台继续同步。";
        stop(null);
        stopForeground(STOP_FOREGROUND_REMOVE);
        stopSelf();
        try {
            getSystemService(NotificationManager.class).notify(NOTICE + 1, notification(false));
        } catch (RuntimeException ignored) {}
    }

    @Override public void onDestroy() {
        destroyed = true;
        main.removeCallbacks(deadline);
        if (started && !stopping) stop(null);
        if (phase == Phase.STOPPING) update(Phase.STOPPED, stoppedReason);
        if (multicast != null && multicast.isHeld()) {
            try { multicast.release(); } catch (RuntimeException ignored) {}
        }
        super.onDestroy();
    }
}
