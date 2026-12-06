package helper

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"net"
	"testing"
	"time"
)

func TestClientDumpAndTap(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		reader := bufio.NewReader(conn)
		writer := bufio.NewWriter(conn)
		for i := 0; i < 2; i++ {
			line, err := reader.ReadBytes('\n')
			if err != nil {
				return
			}
			var request map[string]any
			_ = json.Unmarshal(line, &request)
			response := map[string]any{"ok": true}
			if request["action"] == "dump" {
				response["xml"] = `<?xml version="1.0"?><hierarchy><node class="android.widget.TextView" text="ok" bounds="[0,0][10,10]"/></hierarchy>`
			}
			data, _ := json.Marshal(response)
			_, _ = writer.Write(append(data, '\n'))
			_ = writer.Flush()
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	client, err := Dial(ctx, listener.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	xml, err := client.Dump(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(xml) == 0 {
		t.Fatal("expected XML")
	}
	if err := client.Tap(ctx, 10, 20); err != nil {
		t.Fatal(err)
	}
	<-done
}

func TestOperationErrorKeepsConnection(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		reader := bufio.NewReader(conn)
		writer := bufio.NewWriter(conn)
		for i := 0; i < 2; i++ {
			line, err := reader.ReadBytes('\n')
			if err != nil {
				return
			}
			var request map[string]any
			_ = json.Unmarshal(line, &request)
			response := map[string]any{"ok": true}
			if i == 0 {
				response = map[string]any{"ok": false, "error": "password field does not support append"}
			}
			data, _ := json.Marshal(response)
			_, _ = writer.Write(append(data, '\n'))
			_ = writer.Flush()
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	client, err := Dial(ctx, listener.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if err := client.Tap(ctx, 10, 20); err == nil || !IsOperationError(err) {
		t.Fatalf("expected OperationError, got %v", err)
	}
	if err := client.Ping(ctx); err != nil {
		t.Fatalf("connection should remain usable after a business error: %v", err)
	}
	<-done
}

func TestClientScreenshot(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	want := []byte("png-data")
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		reader := bufio.NewReader(conn)
		writer := bufio.NewWriter(conn)
		if _, err := reader.ReadBytes('\n'); err != nil {
			return
		}
		response, _ := json.Marshal(map[string]any{"ok": true, "image": base64.StdEncoding.EncodeToString(want)})
		_, _ = writer.Write(append(response, '\n'))
		_ = writer.Flush()
	}()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	client, err := Dial(ctx, listener.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	got, err := client.Screenshot(ctx, 760)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatalf("screenshot bytes = %q, want %q", got, want)
	}
	<-done
}

func TestClientForegroundAndGlobalAction(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	actions := make(chan string, 2)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		reader := bufio.NewReader(conn)
		writer := bufio.NewWriter(conn)
		for i := 0; i < 2; i++ {
			line, err := reader.ReadBytes('\n')
			if err != nil {
				return
			}
			var request map[string]any
			_ = json.Unmarshal(line, &request)
			action, _ := request["action"].(string)
			actions <- action
			response := map[string]any{"ok": true}
			if action == "foreground" {
				response["package"] = "com.example"
			}
			data, _ := json.Marshal(response)
			_, _ = writer.Write(append(data, '\n'))
			_ = writer.Flush()
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	client, err := Dial(ctx, listener.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	pkg, err := client.Foreground(ctx)
	if err != nil || pkg != "com.example" {
		t.Fatalf("foreground = %q, %v", pkg, err)
	}
	if err := client.GlobalAction(ctx, "home"); err != nil {
		t.Fatal(err)
	}
	if <-actions != "foreground" || <-actions != "global_action" {
		t.Fatal("unexpected helper actions")
	}
}
