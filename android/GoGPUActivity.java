package org.gogpu;

import android.app.NativeActivity;
import android.os.Bundle;
import android.text.Editable;
import android.text.InputType;
import android.text.TextWatcher;
import android.view.KeyEvent;
import android.view.View;
import android.view.inputmethod.EditorInfo;
import android.view.inputmethod.InputMethodManager;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.TextView;
import java.nio.charset.StandardCharsets;

/**
 * The NativeActivity of a gogpu program that takes typed text: it holds a
 * hidden text field the on-screen keyboard types into, and tells gogpu of
 * every change to it. Name it, or a subclass of it, in the manifest in place
 * of android.app.NativeActivity. gogpu's bootstrap registers its natives.
 */
public class GoGPUActivity extends NativeActivity {
    /** Tells gogpu that the field went from was to now, both UTF-8. */
    private static native void textChanged(byte[] was, byte[] now);

    /** Tells gogpu of a key the field does not edit itself: del or enter. */
    private static native void keyPressed(int keyCode);

    /**
     * The hidden field: it never draws, since the program owns the window's
     * surface, and is enabled and focusable only while the keyboard is shown.
     * Disabled, it gives the keyboard no connection, so a physical key does
     * not bring the keyboard back to type into it.
     */
    private EditText field;

    /** What gogpu was last told the field holds. */
    private String text = "";

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        field = new EditText(this);
        // No suggestions, so the keyboard retypes less; no extract UI, which in
        // landscape would cover the window with a field of its own.
        field.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS);
        field.setImeOptions(EditorInfo.IME_ACTION_DONE | EditorInfo.IME_FLAG_NO_EXTRACT_UI
                | EditorInfo.IME_FLAG_NO_FULLSCREEN);
        field.setEnabled(false);
        field.setFocusable(false);
        field.addTextChangedListener(new TextWatcher() {
            @Override
            public void beforeTextChanged(CharSequence s, int start, int count, int after) {}

            @Override
            public void onTextChanged(CharSequence s, int start, int before, int count) {}

            @Override
            public void afterTextChanged(Editable editable) {
                String now = editable.toString();
                if (!now.equals(text)) {
                    String was = text;
                    text = now;
                    textChanged(was.getBytes(StandardCharsets.UTF_8), now.getBytes(StandardCharsets.UTF_8));
                }
            }
        });
        // Del in the empty field deletes nothing of it: it is a backspace of
        // what the program's own field held before the keyboard was shown.
        field.setOnKeyListener(new View.OnKeyListener() {
            @Override
            public boolean onKey(View view, int keyCode, KeyEvent event) {
                if (keyCode != KeyEvent.KEYCODE_DEL || field.length() != 0) {
                    return false;
                }
                if (event.getAction() == KeyEvent.ACTION_DOWN) {
                    keyPressed(keyCode);
                }
                return true;
            }
        });
        // The keyboard's action key is enter, and leaves the keyboard shown.
        field.setOnEditorActionListener(new TextView.OnEditorActionListener() {
            @Override
            public boolean onEditorAction(TextView view, int actionId, KeyEvent event) {
                if (event == null || event.getAction() == KeyEvent.ACTION_DOWN) {
                    keyPressed(KeyEvent.KEYCODE_ENTER);
                }
                return true;
            }
        });
        addContentView(field, new FrameLayout.LayoutParams(1, 1));
    }

    /** Empties and focuses the hidden field and shows the keyboard. Any thread may call it. */
    public void showKeyboard() {
        runOnUiThread(new Runnable() {
            @Override
            public void run() {
                text = "";
                field.setText("");
                field.setEnabled(true);
                field.setFocusableInTouchMode(true);
                field.requestFocus();
                getSystemService(InputMethodManager.class).showSoftInput(field, 0);
            }
        });
    }

    /** Hides the keyboard and unfocuses the hidden field. Any thread may call it. */
    public void hideKeyboard() {
        runOnUiThread(new Runnable() {
            @Override
            public void run() {
                InputMethodManager keyboard = getSystemService(InputMethodManager.class);
                keyboard.hideSoftInputFromWindow(field.getWindowToken(), 0);
                field.setFocusable(false);
                field.setEnabled(false);
                keyboard.restartInput(field);
            }
        });
    }
}
