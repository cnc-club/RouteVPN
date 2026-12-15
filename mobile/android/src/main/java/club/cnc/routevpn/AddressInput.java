package club.cnc.routevpn;

import android.content.ClipData;
import android.content.ClipboardManager;
import android.content.Context;
import android.text.*;
import android.text.style.CharacterStyle;
import android.text.style.ParagraphStyle;
import android.view.textclassifier.TextClassifier;
import android.widget.EditText;
import java.util.function.Consumer;

// Android can supply rich spans even when a clipboard item looks like plain text.
final class AddressInput extends EditText {
    private final Consumer<String> paste;

    AddressInput(Context context, boolean multiline, Consumer<String> paste) {
        super(context);
        this.paste = paste;
        setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS |
                (multiline ? InputType.TYPE_TEXT_FLAG_MULTI_LINE : InputType.TYPE_TEXT_VARIATION_URI));
        setSingleLine(!multiline);
        setAutoLinkMask(0);
        setTextClassifier(TextClassifier.NO_OP);
        setImportantForAutofill(IMPORTANT_FOR_AUTOFILL_NO_EXCLUDE_DESCENDANTS);
        setSaveEnabled(false);
        setFilters(new InputFilter[]{(source, start, end, dest, dstart, dend) -> {
            if (source instanceof Spanned) {
                Spanned s = (Spanned) source;
                if (s.getSpans(start, end, CharacterStyle.class).length > 0 ||
                        s.getSpans(start, end, ParagraphStyle.class).length > 0)
                    return source.subSequence(start, end).toString();
            }
            return null;
        }});
    }

    @Override public boolean onTextContextMenuItem(int id) {
        if (id != android.R.id.paste && id != android.R.id.pasteAsPlainText)
            return super.onTextContextMenuItem(id);
        ClipData clip = getContext().getSystemService(ClipboardManager.class).getPrimaryClip();
        if (clip == null) return false;
        StringBuilder text = new StringBuilder();
        for (int i = 0; i < clip.getItemCount(); i++) {
            ClipData.Item item = clip.getItemAt(i);
            CharSequence value = item.getText();
            if (value == null && item.getUri() != null) value = item.getUri().toString();
            if (!TextUtils.isEmpty(value)) {
                if (text.length() > 0) text.append('\n');
                text.append(value);
            }
        }
        if (text.length() > 0) paste.accept(text.toString());
        return true;
    }
}
