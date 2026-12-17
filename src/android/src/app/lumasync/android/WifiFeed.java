package app.lumasync.android;

import android.net.ConnectivityManager;
import android.net.LinkAddress;
import android.net.LinkProperties;
import android.net.Network;
import android.net.NetworkCapabilities;
import android.net.NetworkRequest;
import android.os.Handler;
import android.os.HandlerThread;
import java.io.IOException;
import java.io.OutputStream;
import java.net.Inet4Address;
import java.net.InetAddress;
import java.nio.charset.StandardCharsets;
import java.util.HashMap;
import java.util.Map;
import java.util.Set;
import java.util.TreeSet;
import org.json.JSONArray;

/** One writer per bridge. The service owns the pipe and closes it to stop the process. */
final class WifiFeed extends ConnectivityManager.NetworkCallback implements AutoCloseable {
    private final ConnectivityManager manager;
    private final OutputStream pipe;
    private final HandlerThread thread = new HandlerThread("LumaSync Wi-Fi");
    private final Handler worker;
    private volatile boolean closed;
    // All other mutable state, including subscription changes, stays on the worker.
    private final Map<Network, Set<String>> addresses = new HashMap<>();
    private String last;
    private boolean listening;

    WifiFeed(ConnectivityManager manager, OutputStream pipe) {
        this.manager = manager;
        this.pipe = pipe;
        thread.start();
        worker = new Handler(thread.getLooper());
        worker.post(this::start);
    }

    private void start() {
        if (closed) return;
        try {
            // Also observe local-only Wi-Fi when Android uses cellular for internet traffic.
            NetworkRequest request = new NetworkRequest.Builder()
                .addTransportType(NetworkCapabilities.TRANSPORT_WIFI)
                .addCapability(NetworkCapabilities.NET_CAPABILITY_NOT_VPN).build();
            manager.registerNetworkCallback(request, this, worker);
            listening = true;
            // Seed the first frame while the initial callbacks are being delivered.
            Network active = manager.getActiveNetwork();
            NetworkCapabilities caps = active == null ? null : manager.getNetworkCapabilities(active);
            if (caps != null && caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI)
                    && caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_VPN)
                    && caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_RESTRICTED)
                    && caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_TRUSTED)) {
                LinkProperties link = manager.getLinkProperties(active);
                if (link != null) remember(active, link);
            }
        } catch (RuntimeException ignored) {
            // A device without network state access can still use ordinary Syncthing discovery.
        }
        publish();
    }

    @Override public void onLinkPropertiesChanged(Network network, LinkProperties link) {
        if (closed) return;
        remember(network, link);
        publish();
    }

    private void remember(Network network, LinkProperties link) {
        Set<String> cidrs = new TreeSet<>();
        for (LinkAddress entry : link.getLinkAddresses()) {
            InetAddress ip = entry.getAddress();
            int bits = entry.getPrefixLength();
            if (!(ip instanceof Inet4Address) || bits < 1 || bits > 32 || ip.isAnyLocalAddress()
                    || ip.isLoopbackAddress() || ip.isMulticastAddress() || ip.isLinkLocalAddress()) continue;
            cidrs.add(ip.getHostAddress() + "/" + bits);
        }
        addresses.put(network, cidrs);
    }

    @Override public void onLost(Network network) {
        if (closed) return;
        addresses.remove(network);
        publish();
    }

    private void publish() {
        if (closed) return;
        Set<String> cidrs = new TreeSet<>();
        for (Set<String> set : addresses.values()) cidrs.addAll(set);
        String frame = "{\"type\":\"wifi\",\"cidrs\":" + new JSONArray(cidrs) + "}\n";
        if (frame.equals(last)) return;
        try {
            pipe.write(frame.getBytes(StandardCharsets.UTF_8));
            pipe.flush();
            last = frame;
        } catch (IOException ignored) {
            close(); // The bridge has stopped reading. Do not reopen a finished session.
        }
    }

    @Override public synchronized void close() {
        if (closed) return;
        closed = true;
        worker.post(() -> {
            if (listening) {
                try { manager.unregisterNetworkCallback(this); } catch (RuntimeException ignored) {}
            }
            thread.quitSafely();
        });
    }
}
