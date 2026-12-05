package ui

import "testing"

func TestParseSnapshot(t *testing.T) {
	data := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<hierarchy rotation="0">
  <node class="android.widget.FrameLayout" bounds="[0,0][1080,2400]" visible-to-user="true">
    <node class="android.widget.TextView" text="Welcome" bounds="[20,100][500,160]" visible-to-user="true" enabled="true"/>
    <node class="android.widget.Button" text="Login" resource-id="com.example:id/login" bounds="[100,900][980,1020]" clickable="true" enabled="true" visible-to-user="true"/>
    <node class="android.widget.Button" text="Hidden" bounds="[100,1100][980,1200]" clickable="true" visible-to-user="false"/>
  </node>
</hierarchy>`)
	snapshot, err := Parse(data, 7, 100, false)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Generation != 7 || len(snapshot.Elements) != 2 {
		t.Fatalf("unexpected snapshot: %+v", snapshot)
	}
	login := snapshot.Elements[1]
	if login.Ref != "e2" || login.Text != "Login" || !login.Clickable {
		t.Fatalf("unexpected login element: %+v", login)
	}
	x, y := login.Center()
	if x != 540 || y != 960 {
		t.Fatalf("unexpected center: %d,%d", x, y)
	}
	if snapshot.Truncated {
		t.Fatal("did not expect truncation")
	}
}

func TestParseTruncates(t *testing.T) {
	data := []byte(`<hierarchy>
  <node class="android.widget.TextView" text="one" bounds="[0,0][10,10]" visible-to-user="true"/>
  <node class="android.widget.TextView" text="two" bounds="[0,20][10,30]" visible-to-user="true"/>
</hierarchy>`)
	snapshot, err := Parse(data, 1, 1, false)
	if err != nil {
		t.Fatal(err)
	}
	if !snapshot.Truncated || len(snapshot.Elements) != 1 {
		t.Fatalf("expected one truncated element, got %+v", snapshot)
	}
}

func TestParseCheckedSelectedAndPriority(t *testing.T) {
	data := []byte(`<hierarchy>
  <node class="android.widget.FrameLayout" resource-id="com.example:id/container" bounds="[0,0][1080,2400]" visible-to-user="true"/>
  <node class="android.widget.CheckBox" text="Remember me" checkable="true" checked="true" bounds="[20,100][500,160]" visible-to-user="true"/>
  <node class="android.widget.Button" text="Bottom action" bounds="[100,2200][980,2380]" clickable="true" visible-to-user="true"/>
</hierarchy>`)
	snapshot, err := Parse(data, 1, 1, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Elements) != 1 {
		t.Fatalf("expected one prioritized element: %+v", snapshot)
	}
	if snapshot.Elements[0].Text != "Remember me" || !snapshot.Elements[0].Checkable || !snapshot.Elements[0].Checked {
		t.Fatalf("checked control should be prioritized and decoded: %+v", snapshot.Elements[0])
	}
	if !snapshot.Truncated {
		t.Fatal("expected truncation flag")
	}
}
