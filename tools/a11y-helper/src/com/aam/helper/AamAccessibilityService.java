package com.aam.helper;

import android.accessibilityservice.AccessibilityService;
import android.accessibilityservice.GestureDescription;
import android.graphics.Bitmap;
import android.graphics.ColorSpace;
import android.graphics.Path;
import android.hardware.HardwareBuffer;
import android.graphics.Rect;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.view.Display;
import android.os.Looper;
import android.util.Base64;
import android.util.Log;
import android.view.accessibility.AccessibilityEvent;
import android.view.accessibility.AccessibilityNodeInfo;
import android.view.accessibility.AccessibilityWindowInfo;

import org.json.JSONObject;

import java.io.BufferedReader;
import java.io.BufferedWriter;
import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStreamReader;
import java.io.OutputStreamWriter;
import java.net.InetSocketAddress;
import java.net.ServerSocket;
import java.net.Socket;
import java.nio.charset.StandardCharsets;
import java.util.List;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.atomic.AtomicReference;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.TimeUnit;

public class AamAccessibilityService extends AccessibilityService {
    private static final String TAG = "AamHelper";
    private static final int PORT = 27183;
    private static final int MAX_DEPTH = 64;

    private volatile boolean running;
    private volatile ServerSocket server;
    private ExecutorService executor;
    private final Object gestureLock = new Object();
    private final AtomicReference<PendingGesture> pendingGesture = new AtomicReference<>();
    private final Handler mainHandler = new Handler(Looper.getMainLooper());

    private static final class PendingGesture {
        final CountDownLatch latch = new CountDownLatch(1);
        final int duration;

        PendingGesture(int duration) {
            this.duration = duration;
        }
    }

    @Override
    public void onServiceConnected() {
        super.onServiceConnected();
        if (running) {
            return;
        }
        running = true;
        executor = Executors.newFixedThreadPool(4);
        Thread thread = new Thread(this::serve, "aam-a11y-server");
        thread.setDaemon(true);
        thread.start();
    }

    @Override
    public void onDestroy() {
        running = false;
        ServerSocket current = server;
        if (current != null) {
            try {
                current.close();
            } catch (IOException ignored) {
            }
        }
        ExecutorService currentExecutor = executor;
        if (currentExecutor != null) {
            currentExecutor.shutdownNow();
        }
        super.onDestroy();
    }

    private void serve() {
        try (ServerSocket created = new ServerSocket()) {
            created.setReuseAddress(true);
            created.bind(new InetSocketAddress("127.0.0.1", PORT));
            server = created;
            while (running) {
                try {
                    Socket socket = created.accept();
                    socket.setSoTimeout(30_000);
                    ExecutorService currentExecutor = executor;
                    if (currentExecutor != null) {
                        currentExecutor.execute(() -> handle(socket));
                    } else {
                        socket.close();
                    }
                } catch (IOException acceptError) {
                    if (running) {
                        Log.w(TAG, "accept failed", acceptError);
                    }
                }
            }
        } catch (Throwable bindError) {
            Log.e(TAG, "accessibility helper server failed to bind on 127.0.0.1:" + PORT, bindError);
        } finally {
            server = null;
        }
    }

    private void handle(Socket socket) {
        try (Socket current = socket;
             BufferedReader in = new BufferedReader(new InputStreamReader(current.getInputStream(), StandardCharsets.UTF_8));
             BufferedWriter out = new BufferedWriter(new OutputStreamWriter(current.getOutputStream(), StandardCharsets.UTF_8))) {
            String line;
            while (running && (line = in.readLine()) != null) {
                JSONObject response = new JSONObject();
                try {
                    JSONObject request = new JSONObject(line);
                    String action = request.optString("action", "");
                    if ("dump".equals(action)) {
                        response.put("ok", true);
                        response.put("xml", buildXml());
                    } else if ("tap".equals(action)) {
                        boolean wait = request.optBoolean("wait", false);
                        response.put("ok", tap((float) request.optDouble("x"), (float) request.optDouble("y"), wait));
                    } else if ("swipe".equals(action)) {
                        boolean wait = request.has("wait") ? request.optBoolean("wait") : true;
                        response.put("ok", swipe(
                                (float) request.optDouble("x1"), (float) request.optDouble("y1"),
                                (float) request.optDouble("x2"), (float) request.optDouble("y2"),
                                request.optInt("duration_ms", 300), wait));
                    } else if ("foreground".equals(action)) {
                        String packageName = foregroundPackage();
                        if (packageName == null) {
                            response.put("ok", false);
                            response.put("error", "foreground package is unavailable");
                        } else {
                            response.put("ok", true);
                            response.put("package", packageName);
                        }
                    } else if ("global_action".equals(action)) {
                        response.put("ok", globalAction(request.optString("name", "")));
                    } else if ("screenshot".equals(action)) {
                        String image = screenshot(request.optInt("max_width", 0));
                        if (image == null) {
                            response.put("ok", false);
                            response.put("error", "screenshot is unavailable on this Android version");
                        } else {
                            response.put("ok", true);
                            response.put("image", image);
                        }
                    } else if ("text".equals(action)) {
                        response.put("ok", setText(request.optString("text", "")));
                    } else if ("append".equals(action)) {
                        response.put("ok", appendText(request.optString("text", "")));
                    } else if ("ping".equals(action)) {
                        response.put("ok", true);
                    } else {
                        response.put("ok", false);
                        response.put("error", "unknown action");
                    }
                } catch (Throwable t) {
                    response = new JSONObject();
                    response.put("ok", false);
                    response.put("error", t.toString());
                }
                out.write(response.toString());
                out.newLine();
                out.flush();
            }
        } catch (Throwable connectionError) {
            if (running) {
                Log.w(TAG, "helper client connection ended", connectionError);
            }
        }
    }

    private String buildXml() {
        StringBuilder xml = new StringBuilder(64 * 1024);
        xml.append("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<hierarchy rotation=\"0\">\n");
        int roots = 0;
        AccessibilityNodeInfo active = getRootInActiveWindow();
        if (active != null) {
            dumpNode(active, xml, 0);
            roots++;
        }
        List<AccessibilityWindowInfo> windows = getWindows();
        if (windows != null) {
            for (AccessibilityWindowInfo window : windows) {
                try {
                    if (window.isActive()) {
                        continue;
                    }
                    AccessibilityNodeInfo root = window.getRoot();
                    if (root != null) {
                        dumpNode(root, xml, 0);
                        roots++;
                    }
                } finally {
                    window.recycle();
                }
            }
        }
        if (roots == 0) {
            AccessibilityNodeInfo root = getRootInActiveWindow();
            if (root != null) {
                dumpNode(root, xml, 0);
                roots++;
            }
        }
        if (roots == 0) {
            return "";
        }
        xml.append("</hierarchy>\n");
        return xml.toString();
    }

    private boolean tap(float x, float y, boolean wait) {
        Path path = new Path();
        path.moveTo(x, y);
        return dispatch(path, 40, wait);
    }

    private boolean swipe(float x1, float y1, float x2, float y2, int duration, boolean wait) {
        Path path = new Path();
        path.moveTo(x1, y1);
        path.lineTo(x2, y2);
        return dispatch(path, Math.max(1, duration), wait);
    }

    private boolean dispatch(Path path, int duration, boolean wait) {
        // AccessibilityService accepts only one active gesture. The TCP
        // executor is concurrent for independent clients, but gestures must be
        // serialized. Even an async tap (wait=false) keeps a pending token so
        // the next gesture waits for it instead of cancelling it.
        synchronized (gestureLock) {
            PendingGesture previous = pendingGesture.get();
            if (previous != null) {
                try {
                    // Wait for the previous gesture's own duration plus margin;
                    // a fixed 2s cap would cut off long swipes.
                    previous.latch.await(Math.max(1000, previous.duration + 1000L), TimeUnit.MILLISECONDS);
                } catch (InterruptedException e) {
                    Thread.currentThread().interrupt();
                    return false;
                }
            }
            PendingGesture current = new PendingGesture(duration);
            pendingGesture.set(current);
            boolean[] success = new boolean[]{false};
            GestureDescription.StrokeDescription stroke = new GestureDescription.StrokeDescription(path, 0, duration);
            GestureDescription gesture = new GestureDescription.Builder().addStroke(stroke).build();
            boolean accepted = dispatchGesture(gesture, new GestureResultCallback() {
                @Override
                public void onCompleted(GestureDescription description) {
                    success[0] = true;
                    current.latch.countDown();
                    pendingGesture.compareAndSet(current, null);
                }

                @Override
                public void onCancelled(GestureDescription description) {
                    current.latch.countDown();
                    pendingGesture.compareAndSet(current, null);
                }
            }, mainHandler);
            if (!accepted) {
                pendingGesture.compareAndSet(current, null);
                return false;
            }
            if (!wait) {
                return true;
            }
            try {
                return current.latch.await(Math.max(1000, duration + 750L), TimeUnit.MILLISECONDS) && success[0];
            } catch (InterruptedException e) {
                Thread.currentThread().interrupt();
                return false;
            }
        }
    }

    private String screenshot(int maxWidth) {
        if (Build.VERSION.SDK_INT < 30) return null;
        CountDownLatch latch = new CountDownLatch(1);
        final Bitmap[] result = new Bitmap[1];
        takeScreenshot(Display.DEFAULT_DISPLAY, getMainExecutor(), new TakeScreenshotCallback() {
            @Override
            public void onSuccess(ScreenshotResult screenshot) {
                HardwareBuffer buffer = screenshot.getHardwareBuffer();
                try {
                    if (buffer != null) {
                        Bitmap wrapped = Bitmap.wrapHardwareBuffer(buffer, screenshot.getColorSpace());
                        if (wrapped != null) {
                            result[0] = wrapped.copy(Bitmap.Config.ARGB_8888, false);
                        }
                    }
                } finally {
                    if (buffer != null) {
                        buffer.close();
                    }
                    latch.countDown();
                }
            }

            @Override
            public void onFailure(int errorCode) {
                latch.countDown();
            }
        });
        try {
            if (!latch.await(2, TimeUnit.SECONDS) || result[0] == null) {
                return null;
            }
            Bitmap bitmap = result[0];
            if (maxWidth > 0 && bitmap.getWidth() > maxWidth) {
                int height = Math.max(1, bitmap.getHeight() * maxWidth / bitmap.getWidth());
                Bitmap scaled = Bitmap.createScaledBitmap(bitmap, maxWidth, height, true);
                if (scaled != bitmap) {
                    bitmap.recycle();
                    bitmap = scaled;
                }
            }
            ByteArrayOutputStream output = new ByteArrayOutputStream();
            bitmap.compress(Bitmap.CompressFormat.PNG, 100, output);
            bitmap.recycle();
            return Base64.encodeToString(output.toByteArray(), Base64.NO_WRAP);
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
            return null;
        }
    }

    private boolean setText(String text) {
        AccessibilityNodeInfo focused = focusedInput();
        if (focused == null) return false;
        try {
            Bundle arguments = new Bundle();
            arguments.putCharSequence(AccessibilityNodeInfo.ACTION_ARGUMENT_SET_TEXT_CHARSEQUENCE, text);
            return focused.performAction(AccessibilityNodeInfo.ACTION_SET_TEXT, arguments);
        } finally {
            focused.recycle();
        }
    }

    private boolean appendText(String text) {
        AccessibilityNodeInfo focused = focusedInput();
        if (focused == null) return false;
        try {
            if (focused.isPassword()) {
                return false;
            }
            CharSequence current = (Build.VERSION.SDK_INT >= 26 && focused.isShowingHintText()) ? "" : focused.getText();
            String combined = (current == null ? "" : current.toString()) + text;
            Bundle arguments = new Bundle();
            arguments.putCharSequence(AccessibilityNodeInfo.ACTION_ARGUMENT_SET_TEXT_CHARSEQUENCE, combined);
            return focused.performAction(AccessibilityNodeInfo.ACTION_SET_TEXT, arguments);
        } finally {
            focused.recycle();
        }
    }

    private String foregroundPackage() {
        AccessibilityNodeInfo root = getRootInActiveWindow();
        if (root != null) {
            try {
                CharSequence packageName = root.getPackageName();
                if (packageName != null && packageName.length() > 0) {
                    return packageName.toString();
                }
            } finally {
                root.recycle();
            }
        }
        List<AccessibilityWindowInfo> windows = getWindows();
        if (windows != null) {
            for (AccessibilityWindowInfo window : windows) {
                try {
                    if (!window.isActive()) continue;
                    AccessibilityNodeInfo windowRoot = window.getRoot();
                    if (windowRoot != null) {
                        try {
                            CharSequence packageName = windowRoot.getPackageName();
                            if (packageName != null && packageName.length() > 0) {
                                return packageName.toString();
                            }
                        } finally {
                            windowRoot.recycle();
                        }
                    }
                } finally {
                    window.recycle();
                }
            }
        }
        return null;
    }

    private boolean globalAction(String name) {
        int action;
        switch (name) {
            case "back": action = GLOBAL_ACTION_BACK; break;
            case "home": action = GLOBAL_ACTION_HOME; break;
            case "recents": action = GLOBAL_ACTION_RECENTS; break;
            default: return false;
        }
        return performGlobalAction(action);
    }

    private AccessibilityNodeInfo focusedInput() {
        AccessibilityNodeInfo root = getRootInActiveWindow();
        if (root == null) return null;
        try {
            return root.findFocus(AccessibilityNodeInfo.FOCUS_INPUT);
        } finally {
            root.recycle();
        }
    }

    private static void dumpNode(AccessibilityNodeInfo node, StringBuilder xml, int depth) {
        try {
            Rect bounds = new Rect();
            node.getBoundsInScreen(bounds);
            xml.append("<node class=\"").append(escape(node.getClassName())).append("\"")
               .append(" package=\"").append(escape(node.getPackageName())).append("\"")
               .append(" text=\"").append(escape(node.getText())).append("\"")
               .append(" content-desc=\"").append(escape(node.getContentDescription())).append("\"")
               .append(" resource-id=\"").append(escape(node.getViewIdResourceName())).append("\"")
               .append(" bounds=\"[").append(bounds.left).append(",").append(bounds.top)
               .append("][").append(bounds.right).append(",").append(bounds.bottom).append("]\"")
               .append(" clickable=\"").append(node.isClickable()).append("\"")
               .append(" enabled=\"").append(node.isEnabled()).append("\"")
               .append(" focused=\"").append(node.isFocused()).append("\"")
               .append(" scrollable=\"").append(node.isScrollable()).append("\"")
               .append(" visible-to-user=\"").append(node.isVisibleToUser()).append("\">\n");
            if (depth < MAX_DEPTH) {
                for (int i = 0; i < node.getChildCount(); i++) {
                    AccessibilityNodeInfo child = node.getChild(i);
                    if (child != null) {
                        dumpNode(child, xml, depth + 1);
                    }
                }
            } else {
                xml.append("<node truncated=\"true\"/>\n");
            }
            xml.append("</node>\n");
        } finally {
            node.recycle();
        }
    }

    private static String escape(CharSequence value) {
        if (value == null) return "";
        String text = value.toString();
        StringBuilder escaped = new StringBuilder(text.length());
        for (int i = 0; i < text.length(); i++) {
            char c = text.charAt(i);
            switch (c) {
                case '&': escaped.append("&amp;"); break;
                case '<': escaped.append("&lt;"); break;
                case '>': escaped.append("&gt;"); break;
                case '"': escaped.append("&quot;"); break;
                case '\n': escaped.append("&#10;"); break;
                case '\r': escaped.append("&#13;"); break;
                case '\t': escaped.append("&#9;"); break;
                default:
                    // XML 1.0 does not allow most C0 control characters,
                    // even as character references. Replace them with a space
                    // so one bad app label cannot poison the whole dump.
                    if (c < 0x20 || c == 0x7f) {
                        escaped.append(' ');
                    } else {
                        escaped.append(c);
                    }
            }
        }
        return escaped.toString();
    }

    @Override public void onAccessibilityEvent(AccessibilityEvent event) {}
    @Override public void onInterrupt() {}
}
