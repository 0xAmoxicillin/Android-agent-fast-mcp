package com.aam.helper;

import android.accessibilityservice.AccessibilityService;
import android.accessibilityservice.GestureDescription;
import android.graphics.Path;
import android.graphics.Rect;
import android.os.Bundle;
import android.view.accessibility.AccessibilityEvent;
import android.view.accessibility.AccessibilityNodeInfo;
import android.view.accessibility.AccessibilityWindowInfo;

import org.json.JSONObject;

import java.io.BufferedReader;
import java.io.BufferedWriter;
import java.io.InputStreamReader;
import java.io.OutputStreamWriter;
import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.net.ServerSocket;
import java.net.Socket;
import java.nio.charset.StandardCharsets;
import java.util.List;

public class AamAccessibilityService extends AccessibilityService {
    private static final int PORT = 27183;

    @Override
    public void onServiceConnected() {
        super.onServiceConnected();
        Thread thread = new Thread(this::serve, "aam-a11y-server");
        thread.setDaemon(true);
        thread.start();
    }

    private void serve() {
        try (ServerSocket server = new ServerSocket()) {
            server.setReuseAddress(true);
            server.bind(new InetSocketAddress("127.0.0.1", PORT));
            while (true) {
                try (Socket socket = server.accept();
                     BufferedReader in = new BufferedReader(new InputStreamReader(socket.getInputStream(), StandardCharsets.UTF_8));
                     BufferedWriter out = new BufferedWriter(new OutputStreamWriter(socket.getOutputStream(), StandardCharsets.UTF_8))) {
                    String line;
                    while ((line = in.readLine()) != null) {
                        JSONObject response = new JSONObject();
                        try {
                            JSONObject request = new JSONObject(line);
                            String action = request.optString("action", "");
                            if ("dump".equals(action)) {
                                response.put("ok", true);
                                response.put("xml", buildXml());
                            } else if ("tap".equals(action)) {
                                response.put("ok", tap((float) request.optDouble("x"), (float) request.optDouble("y")));
                            } else if ("swipe".equals(action)) {
                                response.put("ok", swipe(
                                        (float) request.optDouble("x1"), (float) request.optDouble("y1"),
                                        (float) request.optDouble("x2"), (float) request.optDouble("y2"),
                                        request.optInt("duration_ms", 300)));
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
                } catch (Throwable ignored) {
                }
            }
        } catch (Throwable ignored) {
        }
    }

    private String buildXml() {
        StringBuilder xml = new StringBuilder(64 * 1024);
        xml.append("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<hierarchy rotation=\"0\">\n");
        int roots = 0;
        // Put the active app window first so refs e1.. are the app's nodes,
        // not SystemUI overlays (status bar, accessibility button, etc.).
        AccessibilityNodeInfo active = getRootInActiveWindow();
        if (active != null) {
            dumpNode(active, xml);
            roots++;
        }
        List<AccessibilityWindowInfo> windows = getWindows();
        if (windows != null) {
            for (AccessibilityWindowInfo window : windows) {
                if (window.isActive()) continue;
                AccessibilityNodeInfo root = window.getRoot();
                if (root != null) {
                    dumpNode(root, xml);
                    roots++;
                }
            }
        }
        xml.append("</hierarchy>\n");
        return xml.toString();
    }

    private boolean tap(float x, float y) {
        Path path = new Path();
        path.moveTo(x, y);
        GestureDescription.StrokeDescription stroke = new GestureDescription.StrokeDescription(path, 0, 40);
        return dispatchGesture(new GestureDescription.Builder().addStroke(stroke).build(), null, null);
    }

    private boolean swipe(float x1, float y1, float x2, float y2, int duration) {
        Path path = new Path();
        path.moveTo(x1, y1);
        path.lineTo(x2, y2);
        GestureDescription.StrokeDescription stroke = new GestureDescription.StrokeDescription(path, 0, Math.max(1, duration));
        return dispatchGesture(new GestureDescription.Builder().addStroke(stroke).build(), null, null);
    }

    private boolean setText(String text) {
        AccessibilityNodeInfo focused = focusedInput();
        if (focused == null) return false;
        Bundle arguments = new Bundle();
        arguments.putCharSequence(AccessibilityNodeInfo.ACTION_ARGUMENT_SET_TEXT_CHARSEQUENCE, text);
        return focused.performAction(AccessibilityNodeInfo.ACTION_SET_TEXT, arguments);
    }

    private boolean appendText(String text) {
        AccessibilityNodeInfo focused = focusedInput();
        if (focused == null) return false;
        CharSequence current = focused.getText();
        String combined = (current == null ? "" : current.toString()) + text;
        Bundle arguments = new Bundle();
        arguments.putCharSequence(AccessibilityNodeInfo.ACTION_ARGUMENT_SET_TEXT_CHARSEQUENCE, combined);
        return focused.performAction(AccessibilityNodeInfo.ACTION_SET_TEXT, arguments);
    }

    private AccessibilityNodeInfo focusedInput() {
        AccessibilityNodeInfo root = getRootInActiveWindow();
        if (root == null) return null;
        return root.findFocus(AccessibilityNodeInfo.FOCUS_INPUT);
    }

    private static void dumpNode(AccessibilityNodeInfo node, StringBuilder xml) {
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
        for (int i = 0; i < node.getChildCount(); i++) {
            AccessibilityNodeInfo child = node.getChild(i);
            if (child != null) dumpNode(child, xml);
        }
        xml.append("</node>\n");
    }

    private static String escape(CharSequence value) {
        if (value == null) return "";
        return value.toString().replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;")
                .replace("\"", "&quot;").replace("\n", "&#10;");
    }

    @Override public void onAccessibilityEvent(AccessibilityEvent event) {}
    @Override public void onInterrupt() {}
}
