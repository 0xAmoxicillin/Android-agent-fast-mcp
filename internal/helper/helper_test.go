package helper

import (
	"bufio"
	"context"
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
