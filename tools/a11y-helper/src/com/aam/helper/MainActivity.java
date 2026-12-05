package com.aam.helper;

import android.app.Activity;
import android.os.Bundle;

// A tiny launcher activity. Accessibility services are bound by the system, but
// a force-stopped package cannot be rebound until an activity starts it once.
// aam-helper uses this to recover after Android kills the helper process.
public class MainActivity extends Activity {
    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        finish();
    }
}
