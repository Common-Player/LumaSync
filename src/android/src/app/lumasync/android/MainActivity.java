package app.lumasync.android;

import android.Manifest;
import android.app.*;
import android.content.*;
import android.content.pm.PackageManager;
import android.graphics.Insets;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.net.Uri;
import android.os.*;
import android.provider.DocumentsContract;
import android.provider.Settings;
import android.view.*;
import android.webkit.*;
import android.widget.*;
import org.json.JSONObject;
import java.io.ByteArrayInputStream;
import java.io.File;
import java.io.IOException;
import java.util.Collections;

public final class MainActivity extends Activity implements SyncService.Listener {
    private static final int CAMERA = 20, SCAN = 21, PICK = 22, NOTIFY = 23;
    private static final String DOCUMENTS = "com.android.externalstorage.documents";
    private static final int BG = 0xfff7faf9, INK = 0xff152f31, GREEN = 0xff097d71;
    private static final int MATCH = ViewGroup.LayoutParams.MATCH_PARENT, WRAP = -2;
    private FrameLayout shell;
    private SharedPreferences prefs;
    private WebView web;
    private String loaded;
    private boolean resumed;
    private boolean requesting;
    private boolean invitePending;
    private boolean pageReady;
    private boolean dispatchingInvite;
    private int inviteAttempts;
    private final Runnable retryInvite = this::showPendingInvites;
    private View noticeBanner;
    private int dp(int n) { return Math.round(n * getResources().getDisplayMetrics().density); }

    @Override protected void onCreate(Bundle savedState) {
        super.onCreate(savedState);
        invitePending = savedState != null ? savedState.getBoolean(SyncService.SHOW_INVITES)
            : SyncService.SHOW_INVITES.equals(getIntent().getAction());
        prefs = getSharedPreferences("ui", MODE_PRIVATE);
        getWindow().setDecorFitsSystemWindows(false);
        shell = new FrameLayout(this);
        shell.setBackgroundColor(BG);
        shell.setOnApplyWindowInsetsListener((v, wi) -> {
            Insets i = wi.getInsets(WindowInsets.Type.systemBars() | WindowInsets.Type.displayCutout()
                | WindowInsets.Type.ime());
            v.setPadding(i.left, i.top, i.right, i.bottom);
            return WindowInsets.CONSUMED;
        });
        setContentView(shell);
    }

    @Override protected void onSaveInstanceState(Bundle out) {
        out.putBoolean(SyncService.SHOW_INVITES, invitePending);
        super.onSaveInstanceState(out);
    }

    @Override protected void onNewIntent(Intent intent) {
        super.onNewIntent(intent);
        setIntent(intent);
        if (SyncService.SHOW_INVITES.equals(intent.getAction())) {
            invitePending = true;
            inviteAttempts = 0;
            showPendingInvites();
        }
    }

    // This exported Activity accepts only a navigation hint. The page reloads the
    // actual invitations and always requires confirmation before trusting a peer.
    private void showPendingInvites() {
        if (!resumed || !pageReady || !invitePending || dispatchingInvite || web == null
                || loaded == null || !loaded.equals(SyncService.url) || web.getUrl() == null
                || !web.getUrl().startsWith(loaded)) return;
        WebView target = web;
        target.removeCallbacks(retryInvite);
        dispatchingInvite = true;
        target.evaluateJavascript("(function(){if(typeof window.showInvites!=='function')return false;"
            + "window.showInvites();return true;})()", result -> {
            if (target != web) return;
            dispatchingInvite = false;
            if ("true".equals(result)) invitePending = false;
            else if (resumed && ++inviteAttempts < 12) target.postDelayed(retryInvite, 200);
        });
    }

    @Override protected void onStart() {
        super.onStart();
        SyncService.listener = this;
    }

    @Override protected void onResume() {
        super.onResume();
        resumed = true;
        inviteAttempts = 0;
        refresh();
        showPendingInvites();
    }

    @Override protected void onPause() {
        resumed = false;
        if (web != null) web.removeCallbacks(retryInvite);
        super.onPause();
    }

    @Override protected void onStop() {
        if (SyncService.listener == this) SyncService.listener = null;
        super.onStop();
    }

    @Override protected void onDestroy() {
        clearPanel();
        super.onDestroy();
    }

    private void clearPanel() {
        loaded = null;
        pageReady = false;
        dispatchingInvite = false;
        noticeBanner = null;
        shell.removeAllViews();
        if (web != null) {
            web.removeCallbacks(retryInvite);
            if (web.getParent() instanceof ViewGroup) ((ViewGroup) web.getParent()).removeView(web);
            try {
                web.removeJavascriptInterface("Android");
                web.stopLoading();
            } catch (RuntimeException ignored) { /* The renderer may already be gone. */ }
            web.destroy();
            web = null;
        }
    }

    private TextView text(String s, float size, int color, boolean bold) {
        TextView t = new TextView(this);
        t.setText(s);
        t.setTextColor(color);
        t.setTextSize(size);
        t.setLineSpacing(0, 1.22f);
        if (bold) t.setTypeface(Typeface.create("sans-serif-medium", Typeface.NORMAL));
        return t;
    }

    private void panel(String title, String copy, String action, Runnable run) {
        clearPanel();
        ScrollView scroller = new ScrollView(this);
        scroller.setFillViewport(true);
        shell.addView(scroller);
        FrameLayout frame = new FrameLayout(this);
        scroller.addView(frame, new ScrollView.LayoutParams(MATCH, WRAP));
        LinearLayout stack = new LinearLayout(this);
        stack.setOrientation(LinearLayout.VERTICAL);
        int width = Math.min(dp(476), getResources().getDisplayMetrics().widthPixels);
        frame.addView(stack, new FrameLayout.LayoutParams(width, WRAP, Gravity.CENTER));
        stack.setPadding(dp(28), dp(32), dp(28), dp(32));
        ImageView logo = new ImageView(this);
        logo.setImageResource(R.drawable.luma);
        stack.addView(logo, dp(58), dp(58));
        TextView heading = text(title, 25, INK, true);
        heading.setPadding(0, dp(24), 0, dp(10));
        stack.addView(heading);
        stack.addView(text(copy, 16, 0xff506867, false));
        if (run != null) {
            Button b = new Button(this);
            b.setText(action);
            b.setTextColor(0xffffffff);
            b.setTextSize(16);
            b.setOnClickListener(v -> run.run());
            GradientDrawable rounded = new GradientDrawable();
            rounded.setCornerRadius(dp(14));
            rounded.setColor(GREEN);
            b.setBackground(rounded);
            LinearLayout.LayoutParams p = new LinearLayout.LayoutParams(MATCH, dp(52));
            p.topMargin = dp(26);
            stack.addView(b, p);
        } else {
            ProgressBar p = new ProgressBar(this, null, android.R.attr.progressBarStyleHorizontal);
            p.setIndeterminate(true);
            stack.addView(p, MATCH, dp(40));
        }
    }

    private void toast(String msg) { Toast.makeText(this, msg, Toast.LENGTH_LONG).show(); }
    private void stopSync() {
        startService(new Intent(this, SyncService.class).setAction(SyncService.STOP));
    }
    private void startSync() {
        if (!resumed || requesting) return;
        if (Build.VERSION.SDK_INT >= 33 && !getSystemService(NotificationManager.class)
                .areNotificationsEnabled() && !prefs.getBoolean("askedForNotification", false)) {
            requesting = true;
            panel("接收同步通知", "开启后，可以在通知栏查看运行状态或停止同步。", null, null);
            prefs.edit().putBoolean("askedForNotification", true).apply();
            requestPermissions(new String[]{Manifest.permission.POST_NOTIFICATIONS}, NOTIFY);
            return;
        }
        SyncService.update(SyncService.Phase.STARTING, "");
        try {
            startForegroundService(new Intent(this, SyncService.class));
        } catch (RuntimeException e) {
            SyncService.update(SyncService.Phase.FAILED, "系统暂时无法启动后台服务，请回到前台后重试。");
        }
    }

    @Override public void refresh() {
        if (!resumed) return;
        if (!Environment.isExternalStorageManager()) {
            if (SyncService.phase == SyncService.Phase.RUNNING) stopSync();
            panel("先允许轻同步访问文件",
                "轻同步需要“所有文件访问权限”来持续读写手机中的文件。只有你主动选择并共享的文件夹会参与同步。\n\n请在系统设置中打开开关，然后返回轻同步。",
                "去系统设置授权", () -> {
                    try {
                        startActivity(new Intent(Settings.ACTION_MANAGE_APP_ALL_FILES_ACCESS_PERMISSION,
                            Uri.parse("package:" + getPackageName())));
                    } catch (ActivityNotFoundException | SecurityException e) {
                        try { startActivity(new Intent(Settings.ACTION_MANAGE_ALL_FILES_ACCESS_PERMISSION)); }
                        catch (RuntimeException ignored) { toast("请在系统设置的“特殊应用权限”中开启所有文件访问权限。"); }
                    }
                });
            return;
        }
        switch (SyncService.phase) {
            case IDLE: startSync(); break;
            case STARTING: panel("正在启动轻同步", "正在准备本机的同步服务…", null, null); break;
            case STOPPING: panel("正在停止同步", "正在安全关闭同步服务…", null, null); break;
            case STOPPED: panel("同步已停止", SyncService.message, "继续同步", this::startSync); break;
            case FAILED: panel("暂时无法同步", SyncService.message, "重试", this::startSync); break;
            case RUNNING: showWeb(SyncService.url); break;
        }
    }

    private void showWeb(String prefix) {
        if (prefix == null) return;
        if (prefix.equals(loaded) && web != null) { updateBanner(); return; }
        clearPanel();
        loaded = prefix;
        LinearLayout column = new LinearLayout(this);
        column.setOrientation(LinearLayout.VERTICAL);
        shell.addView(column);
        LinearLayout banner = new LinearLayout(this);
        banner.setGravity(Gravity.CENTER_VERTICAL);
        banner.setPadding(dp(16), 0, dp(12), 0);
        banner.setBackgroundColor(0xfffff4db);
        TextView settings = text("通知已关闭，点此开启", 13, 0xff7d5317, true);
        settings.setOnClickListener(v -> {
            try {
                startActivity(new Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS)
                    .putExtra(Settings.EXTRA_APP_PACKAGE, getPackageName()));
            } catch (RuntimeException e) { toast("请在系统设置中开启轻同步的通知权限。"); }
        });
        TextView stop = text("停止同步", 13, 0xff7d5317, true);
        stop.setPadding(dp(12), dp(12), dp(8), dp(12));
        stop.setOnClickListener(v -> stopSync());
        banner.addView(settings, new LinearLayout.LayoutParams(0, WRAP, 1));
        banner.addView(stop);
        noticeBanner = banner;
        updateBanner();
        column.addView(banner, MATCH, WRAP);

        try { web = new WebView(this); }
        catch (RuntimeException e) {
            panel("无法加载本机界面", "请启用或更新 Android System WebView 后重试。", "重试", this::refresh);
            return;
        }
        column.addView(web, new LinearLayout.LayoutParams(MATCH, 0, 1));
        web.setBackgroundColor(BG);
        WebSettings s = web.getSettings();
        s.setJavaScriptEnabled(true);
        s.setDomStorageEnabled(true);
        s.setAllowContentAccess(false);
        s.setAllowFileAccess(false);
        s.setCacheMode(WebSettings.LOAD_NO_CACHE);
        s.setMixedContentMode(WebSettings.MIXED_CONTENT_NEVER_ALLOW);
        web.setWebChromeClient(new WebChromeClient());
        web.setWebViewClient(new WebViewClient() {
            private boolean inside(Uri u) { return u != null && u.toString().startsWith(prefix); }
            @Override public void onPageFinished(WebView view, String url) {
                if (view == web && url != null && url.startsWith(prefix)) {
                    pageReady = true;
                    showPendingInvites();
                }
            }
            @Override public boolean shouldOverrideUrlLoading(WebView view, WebResourceRequest req) {
                return !inside(req.getUrl());
            }
            @Override public WebResourceResponse shouldInterceptRequest(WebView view, WebResourceRequest req) {
                if (inside(req.getUrl())) return null;
                return new WebResourceResponse("text/plain", "UTF-8", 403, "Blocked",
                    Collections.emptyMap(), new ByteArrayInputStream(new byte[0]));
            }
            @Override public void onReceivedError(WebView view, WebResourceRequest req, WebResourceError err) {
                if (view == web && req.isForMainFrame()) view.post(() -> {
                    if (view == web) panel("暂时无法打开同步界面", "请确认本机服务正在运行。", "重新加载", MainActivity.this::refresh);
                });
            }
            @Override public boolean onRenderProcessGone(WebView view, RenderProcessGoneDetail detail) {
                if (view == web) panel("界面已关闭", "可以重新加载本机同步界面。", "重新加载", MainActivity.this::refresh);
                return true;
            }
        });
        web.addJavascriptInterface(new NativeActions(prefix), "Android");
        web.loadUrl(prefix);
    }

    private void updateBanner() {
        if (noticeBanner != null) noticeBanner.setVisibility(
            getSystemService(NotificationManager.class).areNotificationsEnabled() ? View.GONE : View.VISIBLE);
    }

    private void callback(String function, String value) {
        if (web != null && loaded != null && loaded.equals(SyncService.url))
            web.evaluateJavascript("if (typeof window." + function + " === 'function') window." +
                function + "(" + JSONObject.quote(value) + ")", null);
    }

    public final class NativeActions {
        private final String prefix;
        NativeActions(String url) { prefix = url; }
        private void onScreen(Runnable action) {
            runOnUiThread(() -> {
                if (resumed && prefix.equals(loaded) && prefix.equals(SyncService.url) &&
                        web != null && web.getUrl() != null && web.getUrl().startsWith(prefix))
                    action.run();
            });
        }
        @JavascriptInterface public void pick() { onScreen(() -> pickFolder()); }
        @JavascriptInterface public void scan() { onScreen(() -> requestScan()); }
        @JavascriptInterface public void open(String path) { onScreen(() -> openFolder(path)); }
        @JavascriptInterface public void copy(String value) {
            if (value != null && value.length() < 16384) onScreen(() -> {
                ClipData clip = ClipData.newPlainText("轻同步", value);
                // Pairing IDs may contain LAN and public addresses. Ask Android
                // to hide their contents in its clipboard preview.
                if (value.startsWith("lumasync://pair?")) {
                    PersistableBundle extras = new PersistableBundle();
                    extras.putBoolean(ClipDescription.EXTRA_IS_SENSITIVE, true);
                    clip.getDescription().setExtras(extras);
                }
                getSystemService(ClipboardManager.class).setPrimaryClip(clip);
                if (Build.VERSION.SDK_INT < 33) toast("已复制");
            });
        }
    }

    private void pickFolder() {
        if (!Environment.isExternalStorageManager()) {
            refresh();
            callback("onPicked", "");
            return;
        }
        Intent i = new Intent(Intent.ACTION_OPEN_DOCUMENT_TREE);
        i.putExtra(Intent.EXTRA_LOCAL_ONLY, true);
        i.putExtra(DocumentsContract.EXTRA_INITIAL_URI, DocumentsContract.buildDocumentUri(DOCUMENTS, "primary:Documents"));
        try { startActivityForResult(i, PICK); }
        catch (RuntimeException e) {
            toast("请启用 Android 系统的文件选择器后再试。");
            callback("onPicked", "");
        }
    }

    private File primaryFolder(String path) throws IOException {
        File primary = Environment.getExternalStorageDirectory().getCanonicalFile();
        File folder = new File(path).getCanonicalFile();
        String base = primary.getPath() + File.separator;
        if (!folder.getPath().startsWith(base) || folder.getPath().startsWith(base + "Android/")
                || folder.equals(new File(primary, "Android")) || !folder.isDirectory()
                || !folder.canRead() || !folder.canWrite()) throw new IOException();
        return folder;
    }

    private String selected(Intent result) {
        Uri uri = result.getData();
        try {
            if (uri == null || !"content".equals(uri.getScheme()) ||
                    !DOCUMENTS.equals(uri.getAuthority()) || !DocumentsContract.isTreeUri(uri))
                throw new IOException();
            String id = DocumentsContract.getTreeDocumentId(uri);
            if (!id.startsWith("primary:")) throw new IOException();
            File folder = primaryFolder(new File(Environment.getExternalStorageDirectory(), id.substring(8)).getPath());
            try {
                getContentResolver().takePersistableUriPermission(uri, Intent.FLAG_GRANT_READ_URI_PERMISSION);
            } catch (SecurityException ignored) { /* MANAGE_EXTERNAL_STORAGE covers the engine's own I/O. */ }
            prefs.edit().putString("folder:" + folder.getPath(), uri.toString()).apply();
            return folder.getPath();
        } catch (IOException | RuntimeException e) {
            toast("请在手机内部存储中选择可读写的子文件夹，例如“文档”下的新建文件夹。暂不支持 SD 卡或云盘。");
            return "";
        }
    }

    private void openFolder(String path) {
        if (path == null || path.length() > 4096) return;
        try {
            File folder = primaryFolder(path);
            String saved = prefs.getString("folder:" + folder.getPath(), null);
            if (saved == null) throw new IOException();
            Uri tree = Uri.parse(saved);
            Uri uri = DocumentsContract.buildDocumentUriUsingTree(tree, DocumentsContract.getTreeDocumentId(tree));
            startActivity(new Intent(Intent.ACTION_VIEW).setDataAndType(uri, DocumentsContract.Document.MIME_TYPE_DIR)
                .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION));
        } catch (IOException | RuntimeException e) { toast("请使用系统文件管理器打开 " + path); }
    }

    private void requestScan() {
        if (checkSelfPermission(Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED)
            startActivityForResult(new Intent(this, ScannerActivity.class), SCAN);
        else requestPermissions(new String[]{Manifest.permission.CAMERA}, CAMERA);
    }
    @Override public void onRequestPermissionsResult(int code, String[] names, int[] grants) {
        super.onRequestPermissionsResult(code, names, grants);
        if (code == NOTIFY) { requesting = false; refresh(); }
        if (code == CAMERA) {
            if (grants.length > 0 && grants[0] == PackageManager.PERMISSION_GRANTED)
                startActivityForResult(new Intent(this, ScannerActivity.class), SCAN);
            else {
                toast("扫码需要相机权限。也可以粘贴对方的配对 ID。");
                callback("onScanResult", "");
            }
        }
    }
    @Override protected void onActivityResult(int code, int result, Intent intent) {
        super.onActivityResult(code, result, intent);
        boolean success = result == RESULT_OK && intent != null;
        if (code == PICK) callback("onPicked", success ? selected(intent) : "");
        else if (code == SCAN) callback("onScanResult", success ? intent.getStringExtra("code") : "");
    }
}
