package org.gogpu;

import android.app.NativeActivity;
import android.graphics.Insets;
import android.os.Build;
import android.os.Bundle;
import android.text.Editable;
import android.text.InputType;
import android.text.TextWatcher;
import android.view.DisplayCutout;
import android.view.KeyEvent;
import android.view.View;
import android.view.WindowInsets;
import android.view.inputmethod.EditorInfo;
import android.view.inputmethod.InputMethodManager;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.TextView;
import java.nio.charset.StandardCharsets;

/**
 * The NativeActivity of a gogpu program that takes typed text and knows what
 * covers its window: it holds a hidden text field the on-screen keyboard
 * types into, and tells gogpu of every change to it and to the window's
 * insets. Name it, or a subclass of it, in the manifest in place of
 * android.app.NativeActivity. gogpu's bootstrap registers its natives.
 */
public class GoGPUActivity extends NativeActivity {
    /** Tells gogpu that the field went from was to now, both UTF-8. */
    private static native void textChanged(byte[] was, byte[] now);

    /** Tells gogpu of a key the field does not edit itself: del or enter. */
    private static native void keyPressed(int keyCode);

    /**
     * Tells gogpu what covers the window's edges, in pixels: the display
     * cutout's left, top, right and bottom insets, then the visible system
     * bars', then the keyboard's.
     */
    private static native void insetsChanged(int[] insets);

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
        getWindow().getDecorView().setOnApplyWindowInsetsListener(new View.OnApplyWindowInsetsListener() {
            @Override
            public WindowInsets onApplyWindowInsets(View view, WindowInsets insets) {
                insetsChanged(readInsets(insets));
                return view.onApplyWindowInsets(insets);
            }
        });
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

    /**
     * Answers the display cutout's, the visible system bars' and the
     * keyboard's insets, four each, as insetsChanged takes them. Before API
     * 30, which tells the bars and the keyboard together, the keyboard is what
     * reaches above the stable bottom inset, the navigation bar's.
     */
    @SuppressWarnings("deprecation")
    private static int[] readInsets(WindowInsets insets) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
            Insets cutout = insets.getInsets(WindowInsets.Type.displayCutout());
            Insets bars = insets.getInsets(WindowInsets.Type.systemBars());
            Insets keyboard = insets.getInsets(WindowInsets.Type.ime());
            return new int[] {
                cutout.left, cutout.top, cutout.right, cutout.bottom,
                bars.left, bars.top, bars.right, bars.bottom,
                keyboard.left, keyboard.top, keyboard.right, keyboard.bottom,
            };
        }
        int[] values = new int[12];
        DisplayCutout cutout = insets.getDisplayCutout();
        if (cutout != null) {
            values[0] = cutout.getSafeInsetLeft();
            values[1] = cutout.getSafeInsetTop();
            values[2] = cutout.getSafeInsetRight();
            values[3] = cutout.getSafeInsetBottom();
        }
        Insets barsAndKeyboard = insets.getSystemWindowInsets();
        int barsBottom = Math.min(barsAndKeyboard.bottom, insets.getStableInsetBottom());
        values[4] = barsAndKeyboard.left;
        values[5] = barsAndKeyboard.top;
        values[6] = barsAndKeyboard.right;
        values[7] = barsBottom;
        if (barsAndKeyboard.bottom > barsBottom) {
            values[11] = barsAndKeyboard.bottom;
        }
        return values;
    }
}
