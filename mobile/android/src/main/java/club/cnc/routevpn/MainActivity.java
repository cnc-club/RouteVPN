package club.cnc.routevpn;

import android.app.*;
import android.content.*;
import android.content.res.ColorStateList;
import android.content.pm.PackageManager;
import android.graphics.*;
import android.graphics.drawable.*;
import android.net.VpnService;
import android.os.*;
import android.text.InputFilter;
import android.text.InputType;
import android.text.TextUtils;
import android.text.method.PasswordTransformationMethod;
import android.view.*;
import android.view.inputmethod.*;
import android.widget.*;
import java.util.*;
import java.util.function.Consumer;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

public final class MainActivity extends Activity {
    private static final int NAVY=0xff142e51, GREEN=0xff86edcc, BLUE=0xff3058b5, GRAY=0xff536783;
    private static final int PALE=0xffedf2ff, BASE=0xfff1f5fb, WHITE=Color.WHITE;
    private static final int FILL=-1, AUTO=-2, PAGE_SIZE=30;
    private final Handler timer = new Handler(Looper.getMainLooper());
    private JSONObject settings;
    private static final int REQUEST_CAMERA=2;
    private ScrollView home, profiles;
    private LinearLayout profileRows;
    private TextView profileHint;
    private Button manual, scan;
    private CheckBox reveal;
    private AlertDialog profileEditor;
    private QRScanner scanner;
    private LinearLayout editor, list;
    private TextView status, profile, note, count;
    private Button connect, edit, add, asText, save, copy, cancel;
    private Button refreshRoutes;
    private TextView refreshInfo;
    private AddressInput address, rules;
    private Switch ipv4;
    private boolean busy, loaded;
    private long selectionVersion = RouteService.selectionVersion;
    private int shown = PAGE_SIZE;

    private int dp(int n) { return Math.round(n * getResources().getDisplayMetrics().density); }
    private GradientDrawable bg(int color, int radius) {
        GradientDrawable b = new GradientDrawable();
        b.setColor(color);
        b.setCornerRadius(dp(radius));
        return b;
    }
    private LinearLayout.LayoutParams size(int width, int height, int top) {
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(
                width > 0 ? dp(width) : width, height > 0 ? dp(height) : height);
        lp.topMargin = dp(top);
        return lp;
    }
    private void expand(View view) {
        LinearLayout.LayoutParams lp = (LinearLayout.LayoutParams)view.getLayoutParams();
        lp.width = 0;
        lp.weight = 1;
    }
    private LinearLayout row(LinearLayout box) {
        LinearLayout v = new LinearLayout(this);
        v.setGravity(Gravity.CENTER_VERTICAL);
        box.addView(v, size(FILL,AUTO,0));
        return v;
    }
    private LinearLayout card(LinearLayout parent, int color) {
        LinearLayout v = new LinearLayout(this);
        v.setOrientation(LinearLayout.VERTICAL);
        v.setPadding(dp(16),dp(14),dp(16),dp(16));
        v.setBackground(bg(color,20));
        parent.addView(v,size(FILL,AUTO,14));
        return v;
    }
    private TextView text(LinearLayout box, String label, int size, int color) {
        TextView t = new TextView(this);
        t.setText(label);
        t.setTextSize(size);
        t.setTextColor(color);
        if (size >= 18) t.setTypeface(Typeface.DEFAULT_BOLD);
        box.addView(t,size(AUTO,AUTO,0));
        return t;
    }
    private Button button(LinearLayout box, String label, int color, int ink, View.OnClickListener click) {
        Button b = new Button(this);
        b.setAllCaps(false);
        b.setMinWidth(0);
        b.setMinimumWidth(0);
        b.setStateListAnimator(null);
        b.setText(label);
        b.setTextSize(15);
        b.setTextColor(ink);
        b.setPadding(dp(12),0,dp(12),0);
        b.setBackground(new RippleDrawable(ColorStateList.valueOf(0x220c2755),bg(color,12),bg(WHITE,12)));
        b.setOnClickListener(click);
        boolean full = box.getOrientation() == LinearLayout.VERTICAL;
        box.addView(b,size(full ? FILL : AUTO,48,full ? 14 : 0));
        return b;
    }
    private void styleInput(EditText input, String hint) {
        input.setHint(hint);
        input.setTextSize(16);
        input.setHintTextColor(GRAY);
        input.setTextColor(NAVY);
        input.setBackground(bg(BASE,12));
        input.setPadding(dp(12),dp(12),dp(12),dp(12));
    }

    @Override protected void onCreate(Bundle saved) {
        super.onCreate(saved);
        getWindow().setStatusBarColor(BASE);
        getWindow().getDecorView().setSystemUiVisibility(View.SYSTEM_UI_FLAG_LIGHT_STATUS_BAR);
        FrameLayout root = new FrameLayout(this);
        root.setBackgroundColor(BASE);
        root.setOnApplyWindowInsetsListener((v,insets) -> {
            v.setPadding(insets.getSystemWindowInsetLeft(), insets.getSystemWindowInsetTop(),
                    insets.getSystemWindowInsetRight(), insets.getSystemWindowInsetBottom());
            return insets.consumeSystemWindowInsets();
        });
        dashboard(root);
        textEditor(root);
        profilePanel(root);
        setContentView(root);
        try {
            settings = Profiles.open(Store.read(this));
            loaded = true;
            showList();
        } catch (Exception e) { error(RouteText.t("Не удалось открыть защищённые настройки.")); }
    }

    private void dashboard(FrameLayout root) {
        home = new ScrollView(this);
        home.setFillViewport(true);
        root.addView(home);
        LinearLayout page = new LinearLayout(this);
        page.setOrientation(LinearLayout.VERTICAL);
        page.setFocusableInTouchMode(true);
        page.setPadding(dp(16),dp(14),dp(16),dp(24));
        home.addView(page,new ScrollView.LayoutParams(FILL,AUTO));
        LinearLayout title = row(page);
        expand(text(title,"RouteVPN",25,NAVY));
        ipv4 = new Switch(this);
        ipv4.setText(RouteText.t("Только IPv4"));
        ipv4.setTextSize(14);
        ipv4.setSwitchPadding(dp(8));
        ipv4.setTextColor(GRAY);
        title.addView(ipv4,size(AUTO,48,0));
        ipv4.setOnClickListener(v -> {
            boolean allow = !ipv4.isChecked();
            store(next -> next.put("AllowIPv6",allow),null,false);
        });

        LinearLayout hero = card(page,NAVY);
        LinearLayout top = row(hero);
        LinearLayout info = new LinearLayout(this);
        info.setOrientation(LinearLayout.VERTICAL);
        top.addView(info,size(AUTO,AUTO,0));
        expand(info);
        status = text(info,"",20,WHITE);
        profile = text(info,"",15,0xffc9dcf5);
        profile.setPadding(0,dp(4),0,0);
        profile.setSingleLine(true);
        profile.setEllipsize(TextUtils.TruncateAt.END);
        profile.setLayoutParams(size(FILL,AUTO,0));
        edit = button(top,RouteText.t("Профили"),0xff28466b,WHITE,v -> {
            if (Profiles.selected(settings)==null) scanQR();
            else openProfiles();
        });
        info.setOnClickListener(v -> openProfiles());
        connect = button(hero,RouteText.t("Подключить"),GREEN,NAVY,v -> toggle());
        connect.setTextSize(17);
        note = text(page,"",14,0xff9b4a27);
        note.setPadding(dp(4),dp(10),dp(4),0);
        error("");

        LinearLayout bypass = card(page,WHITE);
        LinearLayout head = row(bypass);
        text(head,RouteText.t("Без VPN"),20,NAVY);
        count = text(head,"",14,BLUE);
        count.setPadding(dp(10),0,0,0);
        expand(count);
        asText = button(head,RouteText.t("Как текст"),PALE,BLUE,v -> openEditor());
        asText.setContentDescription(RouteText.t("Редактировать как текст"));
        LinearLayout entry = row(bypass);
        entry.setPadding(0,dp(14),0,dp(12));
        address = new AddressInput(this,false,value -> paste(address,value));
        styleInput(address,RouteText.t("Домен, ссылка или IP"));
        address.setImeOptions(EditorInfo.IME_ACTION_DONE);
        address.setOnEditorActionListener((v,action,event) -> {
            if (action != EditorInfo.IME_ACTION_DONE) return false;
            addAddress();
            return true;
        });
        LinearLayout.LayoutParams field = size(0,48,0);
        field.weight = 1;
        field.rightMargin = dp(8);
        entry.addView(address,field);
        add = button(entry,RouteText.t("Добавить"),BLUE,WHITE,v -> addAddress());
        refreshRoutes = button(bypass,RouteText.t("Обновить маршруты"),PALE,BLUE,v -> {
            if (!RouteService.ready || RouteService.refreshing) return;
            try { startService(new Intent(this,RouteService.class).setAction(RouteService.REFRESH)); }
            catch (Exception e) { error(RouteText.t("Не удалось обновить маршруты")); }
        });
        refreshInfo = text(bypass,"",13,GRAY);
        refreshInfo.setPadding(0,dp(5),0,dp(5));
        list = new LinearLayout(this);
        list.setOrientation(LinearLayout.VERTICAL);
        bypass.addView(list,size(FILL,AUTO,0));
        TextView help = text(page,RouteText.t("Изменения применяются к новым соединениям без перезапуска VPN."),14,GRAY);
        help.setPadding(dp(6),dp(14),dp(6),0);
    }

    private void textEditor(FrameLayout root) {
        editor = new LinearLayout(this);
        editor.setOrientation(LinearLayout.VERTICAL);
        editor.setVisibility(View.GONE);
        editor.setPadding(dp(16),dp(14),dp(16),dp(16));
        root.addView(editor);
        LinearLayout top = row(editor);
        cancel = button(top,RouteText.t("Отмена"),Color.TRANSPARENT,BLUE,v -> closeEditor());
        TextView title = text(top,RouteText.t("Без VPN"),18,NAVY);
        title.setGravity(Gravity.CENTER);
        expand(title);
        save = button(top,RouteText.t("Сохранить"),BLUE,WHITE,v -> saveText());
        TextView hint = text(editor,RouteText.t("По одному адресу на строку. Из ссылок останутся только домены."),14,GRAY);
        hint.setPadding(dp(4),dp(16),dp(4),dp(14));
        rules = new AddressInput(this,true,value -> paste(rules,value));
        styleInput(rules,"example.org\n*.example.net\n192.0.2.0/24");
        rules.setGravity(Gravity.TOP | Gravity.START);
        rules.setTypeface(Typeface.MONOSPACE);
        rules.setContentDescription(RouteText.t("Список исключений"));
        rules.setLineSpacing(dp(5),1f);
        rules.setBackground(bg(WHITE,14));
        rules.setVerticalScrollBarEnabled(true);
        LinearLayout.LayoutParams field = size(FILL,0,0);
        field.weight = 1;
        editor.addView(rules,field);
        copy = button(editor,RouteText.t("Скопировать всё"),WHITE,BLUE,v -> {
            String value = rules.getText().toString();
            if (!value.isEmpty()) {
                getSystemService(ClipboardManager.class).setPrimaryClip(ClipData.newPlainText(RouteText.t("Без VPN"),value));
                if (Build.VERSION.SDK_INT < 33) toast(RouteText.t("Скопировано"));
            }
        });
    }
    private List<String> addresses() {
        String value = settings.optString("Rules").trim();
        if (value.isEmpty()) return new ArrayList<>();
        // Alpha 1 stored the original user input, possibly comma separated.
        return new ArrayList<>(new LinkedHashSet<>(Arrays.asList(value.split("[,;\\s]+"))));
    }

    private void showList() {
        List<String> values = addresses();
        count.setText(String.valueOf(values.size()));
        list.removeAllViews();
        if (values.isEmpty()) {
            text(list,RouteText.t("Здесь появятся адреса для прямого подключения."),14,GRAY);
            return;
        }
        for (int i = 0; i < Math.min(values.size(),shown); i++) {
            String item = values.get(i);
            View line = new View(this);
            line.setBackgroundColor(BASE);
            list.addView(line,size(FILL,1,0));
            LinearLayout row = row(list);
            TextView label = text(row,item,16,NAVY);
            label.setTextDirection(View.TEXT_DIRECTION_LTR);
            label.setTextIsSelectable(true);
            label.setPadding(0,dp(10),0,dp(10));
            expand(label);
            Button remove = button(row,"×",Color.TRANSPARENT,GRAY,v -> {
                if (!canChange()) return;
                List<String> remaining = addresses();
                remaining.remove(item);
                saveRules(String.join("\n",remaining),false);
            });
            remove.setTextSize(23);
            remove.setLayoutParams(size(48,48,0));
            remove.setContentDescription(RouteText.t("Удалить") + " " + item);
        }
        if (values.size() > shown) button(list,RouteText.t("Показать ещё"),PALE,BLUE,v -> {
            shown += PAGE_SIZE;
            showList();
        });
    }

    private void hideKeyboard() {
        getSystemService(InputMethodManager.class).hideSoftInputFromWindow(home.getWindowToken(),0);
    }
    private void openEditor() {
        hideKeyboard();
        rules.setText(String.join("\n",addresses()));
        rules.setSelection(0);
        home.setVisibility(View.GONE);
        editor.setVisibility(View.VISIBLE);
    }
    private void closeEditor() {
        if (busy) return;
        hideKeyboard();
        editor.setVisibility(View.GONE);
        home.setVisibility(View.VISIBLE);
        rules.setText("");
    }
    @Override public void onBackPressed() {
        if (editor.getVisibility() == View.VISIBLE) closeEditor();
        else if (profiles.getVisibility()==View.VISIBLE) closeProfiles();
        else super.onBackPressed();
    }

    private void paste(AddressInput input, String raw) {
        if (!canChange()) return;
        String before = input.getText().toString();
        int from = Math.max(0,Math.min(input.getSelectionStart(),input.getSelectionEnd()));
        int to = Math.max(from,Math.max(input.getSelectionStart(),input.getSelectionEnd()));
        extract(raw,value -> {
            if (!before.contentEquals(input.getText())) return;
            String delimiter = input == rules ? "\n" : ", ";
            String insert = value.replace("\n",delimiter);
            if (from > 0 && !Character.isWhitespace(before.charAt(from-1))) insert = delimiter + insert;
            if (to < before.length() && !Character.isWhitespace(before.charAt(to))) insert += delimiter;
            input.getText().replace(from,to,insert);
            input.setSelection(from + insert.length());
        });
    }
    private void extract(String raw, Consumer<String> action) {
        if (!canChange()) return;
        if (raw.trim().isEmpty()) { toast(RouteText.t("Введите домен, IP или подсеть.")); return; }
        busy = true;
        render();
        new Thread(() -> {
            try {
                String value = Core.rules(this,raw);
                runOnUiThread(() -> {
                    busy = false;
                    if (isFinishing() || isDestroyed()) return;
                    render();
                    action.accept(value);
                });
            } catch (IllegalArgumentException e) { runOnUiThread(() -> failure(e.getMessage())); }
            catch (Exception e) { runOnUiThread(() -> failure(RouteText.t("Не удалось разобрать адреса."))); }
        },"Extract addresses").start();
    }

    private void addAddress() {
        String raw = address.getText().toString().trim();
        if (raw.isEmpty()) { toast(RouteText.t("Введите домен, IP или подсеть.")); return; }
        saveRules(raw,true);
    }
    private void saveText() {
        String raw = rules.getText().toString();
        if (raw.trim().isEmpty() && !addresses().isEmpty()) {
            new AlertDialog.Builder(this).setMessage(RouteText.t("Очистить весь список «Без VPN»?"))
                    .setNegativeButton(RouteText.t("Отмена"),null)
                    .setPositiveButton(RouteText.t("Очистить"),(dialog,which) -> saveRules("",false)).show();
        } else saveRules(raw,false);
    }
    private void saveRules(String raw, boolean added) {
        if (!canChange()) return;
        store(next -> {
            String value = Core.rules(this,raw);
            if (added) {
                // Only new input is free-form. Keep previous addresses even if
                // the pasted text contains no usable hosts.
                Set<String> combined = new LinkedHashSet<>(Arrays.asList(value.split("\n")));
                combined.addAll(addresses());
                value = String.join("\n",combined);
                if (combined.size() > 2000 || value.getBytes(java.nio.charset.StandardCharsets.UTF_8).length > 512*1024)
                    throw new IllegalArgumentException(RouteText.t("В списке допускается до 2 000 адресов и до 512 КБ."));
            }
            next.put("Rules",value);
        },() -> {
            if (added) {
                address.setText("");
                hideKeyboard();
            }
            if (editor.getVisibility() == View.VISIBLE) closeEditor();
            showList();
            if (RouteService.ready) {
                try { startService(new Intent(this,RouteService.class).setAction(RouteService.UPDATE)); }
                catch (Exception e) { error(RouteText.t("Список сохранён. Переподключите VPN для обновления маршрутов.")); }
            }
        },false);
    }

    private void error(String message) {
        note.setText(message);
        note.setVisibility(message.isEmpty() ? View.GONE : View.VISIBLE);
    }
    private void toast(String message) { Toast.makeText(this,message,Toast.LENGTH_SHORT).show(); }
    private boolean canChange() { return loaded && !busy && (!RouteService.active || RouteService.ready); }
    private void enabled(View view,boolean value) {
        view.setEnabled(value);
        view.setAlpha(value ? 1f : 0.5f);
    }
    private void render() {
        boolean on = RouteService.active;
        if (loaded && selectionVersion != RouteService.selectionVersion) {
            selectionVersion = RouteService.selectionVersion;
            if (Profiles.find(settings,RouteService.winner)!=null) {
                try { Profiles.select(settings,RouteService.winner); }
                catch (JSONException ignored) {}
                if (profiles.getVisibility()==View.VISIBLE) refreshProfiles();
            }
        }
        JSONObject selected = loaded ? Profiles.selected(settings) : null;
        JSONObject checking = loaded ? Profiles.find(settings,RouteService.checkingID) : null;
        if (checking != null) selected = checking;
        boolean exists = selected!=null;
        status.setText(RouteService.status);
        String label = exists ? selected.optString("Name",RouteText.t("Мой профиль")) : RouteText.t("VLESS или WireGuard");
        profile.setText(exists && !on && selected.optBoolean("Disabled") ? label+" " + RouteText.t("· выкл.") : label);
        connect.setText(on ? RouteText.t("Отключить") : exists ? RouteText.t("Подключить") : RouteText.t("Добавить профиль"));
        enabled(connect,on || loaded && !busy);
        enabled(refreshRoutes,RouteService.ready && !RouteService.refreshing && !busy && loaded && !settings.optString("Rules").trim().isEmpty());
        refreshInfo.setText(RouteService.refreshing ? RouteText.t("Обновляем маршруты…") :
                RouteService.refreshMessage.isEmpty() ? RouteText.t("Автоматически раз в сутки") : RouteService.refreshMessage);
        edit.setText(exists ? RouteText.t("Профили") : RouteText.t("QR-код"));
        enabled(edit,canChange());
        enabled(scan,canChange());
        enabled(manual,canChange());
        if (loaded && profiles.getVisibility()==View.VISIBLE && profilePanelActive!=on) refreshProfiles();
        if (loaded && !busy) ipv4.setChecked(!settings.optBoolean("AllowIPv6"));
        enabled(ipv4,!on && loaded && !busy);
        enabled(asText,canChange());
        enabled(add,canChange());
        enabled(save,canChange());
        enabled(copy,!busy);
        enabled(cancel,!busy);
    }
    private final Runnable refresh = new Runnable() {
        public void run() { render(); timer.postDelayed(this,400); }
    };
    @Override protected void onResume() { super.onResume(); refresh.run(); }
    @Override protected void onUserLeaveHint() {
        if (reveal!=null) reveal.setChecked(false);
        super.onUserLeaveHint();
    }
    @Override protected void onPause() {
        timer.removeCallbacks(refresh);
        if (reveal!=null) reveal.setChecked(false);
        if (scanner!=null) scanner.dismiss();
        super.onPause();
    }
    @Override protected void onDestroy() {
        if (profileEditor!=null) profileEditor.dismiss();
        super.onDestroy();
    }

    private EditText profileField(LinearLayout box,String hint,int lines,int max) {
        EditText v = new EditText(this);
        styleInput(v,hint);
        v.setGravity(Gravity.TOP);
        v.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS |
                (lines > 1 ? InputType.TYPE_TEXT_FLAG_MULTI_LINE : 0));
        v.setMinLines(lines);
        v.setMaxLines(lines+3);
        v.setSaveEnabled(false);
        v.setImportantForAutofill(View.IMPORTANT_FOR_AUTOFILL_NO_EXCLUDE_DESCENDANTS);
        v.setFilters(new InputFilter[]{new InputFilter.LengthFilter(max)});
        box.addView(v,size(FILL,AUTO,8));
        return v;
    }
    private void profilePanel(FrameLayout root) {
        profiles = new ScrollView(this);
        profiles.setVisibility(View.GONE);
        root.addView(profiles);
        LinearLayout page = new LinearLayout(this);
        page.setOrientation(LinearLayout.VERTICAL);
        page.setPadding(dp(16),dp(14),dp(16),dp(24));
        profiles.addView(page,new ScrollView.LayoutParams(FILL,AUTO));
        LinearLayout header = row(page);
        expand(text(header,RouteText.t("Профили"),25,NAVY));
        button(header,RouteText.t("Назад"),WHITE,BLUE,v -> closeProfiles());
        LinearLayout actions = row(page);
        actions.setPadding(0,dp(16),0,dp(2));
        manual = button(actions,RouteText.t("+ Вручную"),WHITE,BLUE,v -> editProfile(null,""));
        expand(manual);
        View gap = new View(this);
        actions.addView(gap,size(10,1,0));
        scan = button(actions,RouteText.t("Сканировать QR"),BLUE,WHITE,v -> scanQR());
        scan.setContentDescription(RouteText.t("Сканировать QR-код профиля"));
        profileHint = text(page,"",14,GRAY);
        profileHint.setPadding(dp(6),dp(14),dp(6),0);
        profileRows = card(page,WHITE);
    }
    private void openProfiles() {
        if (!loaded || busy) return;
        hideKeyboard();
        home.setVisibility(View.GONE);
        profiles.setVisibility(View.VISIBLE);
        refreshProfiles();
    }
    private void closeProfiles() {
        if (busy) return;
        profiles.setVisibility(View.GONE);
        home.setVisibility(View.VISIBLE);
    }
    private boolean profilePanelActive;
    private void refreshProfiles() {
        profilePanelActive = RouteService.active;
        profileHint.setText(profilePanelActive
                ? RouteText.t("Профиль можно добавить сейчас. Для переключения или изменения отключите VPN.")
                : RouteText.t("Выберите первый профиль. Переключателями отметьте, какие профили пробовать. Если связи нет, повторим круг ещё раз."));
        profileRows.removeAllViews();
        JSONArray items = settings.optJSONArray("Profiles");
        if (items.length()==0) text(profileRows,RouteText.t("Добавьте VLESS или WireGuard"),16,GRAY);
        for (int i=0;i<items.length();i++) {
            JSONObject entry = items.optJSONObject(i);
            String id = entry.optString("ID");
            boolean chosen = id.equals(settings.optString("Selected"));
            if (i>0) {
                View divider = new View(this);
                divider.setBackgroundColor(BASE);
                profileRows.addView(divider,size(FILL,1,0));
            }
            LinearLayout line = row(profileRows);
            line.setPadding(0,dp(8),0,dp(8));
            RadioButton indicator = new RadioButton(this);
            indicator.setChecked(chosen);
            indicator.setClickable(false);
            indicator.setFocusable(false);
            indicator.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO);
            line.addView(indicator,size(40,48,0));
            LinearLayout label = new LinearLayout(this);
            label.setOrientation(LinearLayout.VERTICAL);
            label.setPadding(0,0,dp(6),0);
            line.addView(label,size(AUTO,AUTO,0));
            expand(label);
            String name = entry.optString("Name");
            text(label,name,16,NAVY).setTypeface(Typeface.DEFAULT_BOLD);
            String kind = Profiles.kind(entry.optString("Profile"));
            text(label,kind + (chosen?" " + RouteText.t("· Выбран"):""),14,chosen?BLUE:GRAY);
            line.setContentDescription(name + (chosen?RouteText.t(", выбран"):RouteText.t(", выбрать")));
            line.setOnClickListener(v -> {
                if (busy || RouteService.active) return;
                if (chosen) closeProfiles();
                else store(next -> Profiles.select(next,id),this::closeProfiles,false);
            });
            Switch active = new Switch(this);
            active.setChecked(!entry.optBoolean("Disabled"));
            active.setContentDescription(RouteText.t("Пробовать профиль") + " "+name);
            enabled(active,!profilePanelActive);
            LinearLayout.LayoutParams toggleSize = size(AUTO,48,0);
            toggleSize.setMarginEnd(dp(10));
            line.addView(active,toggleSize);
            active.setOnClickListener(v -> {
                if (busy || RouteService.active) { active.setChecked(!entry.optBoolean("Disabled")); return; }
                boolean disabled = !active.isChecked();
                store(next -> Profiles.find(next,id).put("Disabled",disabled),this::refreshProfiles,false);
            });
            Button change = button(line,RouteText.t("Изменить"),PALE,BLUE,v -> editProfile(id,""));
            change.setContentDescription(RouteText.t("Изменить профиль") + " "+name);
            enabled(change,!profilePanelActive);
        }
    }
    private void scanQR() {
        if (!loaded || busy) return;
        if (checkSelfPermission(android.Manifest.permission.CAMERA)!=PackageManager.PERMISSION_GRANTED) {
            requestPermissions(new String[]{android.Manifest.permission.CAMERA},REQUEST_CAMERA);
        } else openCamera();
    }
    @Override public void onRequestPermissionsResult(int code,String[] permissions,int[] grants) {
        super.onRequestPermissionsResult(code,permissions,grants);
        if (code!=REQUEST_CAMERA) return;
        if (grants.length>0 && grants[0]==PackageManager.PERMISSION_GRANTED) openCamera();
        else toast(RouteText.t("Камера недоступна. Добавьте профиль вручную или разрешите камеру в настройках."));
    }
    private void openCamera() {
        if (isFinishing() || isDestroyed() || scanner!=null) return;
        scanner = new QRScanner(this,raw -> editProfile(null,raw));
        scanner.setOnDismissListener(d -> scanner=null);
        scanner.show();
    }
    private void deleteProfile(String id,AlertDialog editor) {
        new AlertDialog.Builder(this).setTitle(RouteText.t("Удалить профиль?"))
                .setMessage(RouteText.t("Восстановить данные можно будет только повторным добавлением."))
                .setNegativeButton(RouteText.t("Отмена"),null)
                .setPositiveButton(RouteText.t("Удалить"),(d,w) -> {
                    if (busy || RouteService.active) return;
                    store(next -> Profiles.remove(next,id),() -> {
                        editor.dismiss();
                        refreshProfiles();
                    },false);
                }).show();
    }
    private void editProfile(String id,String scanned) {
        if (!canChange() || (id!=null && RouteService.active)) return;
        JSONObject entry = id==null ? null : Profiles.find(settings,id);
        if (id!=null && entry==null) return;
        ScrollView scroll = new ScrollView(this);
        LinearLayout content = new LinearLayout(this);
        content.setOrientation(LinearLayout.VERTICAL);
        content.setPadding(dp(20),dp(8),dp(20),dp(8));
        scroll.addView(content);
        EditText name = profileField(content,RouteText.t("Название"),1,60);
        name.setText(entry==null ? Profiles.suggestion(scanned) : entry.optString("Name"));
        TextView hint = text(content,scanned.isEmpty() ? RouteText.t("Вставьте ссылку VLESS или текст файла WireGuard .conf") :
                RouteText.t("QR-код прочитан. Проверьте профиль перед сохранением."),14,GRAY);
        hint.setPadding(0,dp(10),0,0);
        EditText secret = profileField(content,"vless://…",4,65536);
        secret.setImeOptions(EditorInfo.IME_FLAG_NO_PERSONALIZED_LEARNING);
        secret.setTransformationMethod(PasswordTransformationMethod.getInstance());
        secret.setText(entry==null ? scanned : entry.optString("Profile"));
        CheckBox visible = new CheckBox(this);
        visible.setText(RouteText.t("Показать данные профиля"));
        content.addView(visible);
        visible.setOnCheckedChangeListener((v,show) -> secret.setTransformationMethod(show ? null : PasswordTransformationMethod.getInstance()));
        reveal = visible;
        AlertDialog.Builder builder = new AlertDialog.Builder(this)
                .setTitle(entry==null ? RouteText.t("Новый профиль") : RouteText.t("Изменить профиль")).setView(scroll)
                .setPositiveButton(RouteText.t("Сохранить"),null).setNegativeButton(RouteText.t("Отмена"),null);
        if (entry!=null) builder.setNeutralButton(RouteText.t("Удалить"),null);
        AlertDialog dialog = builder.create();
        profileEditor = dialog;
        dialog.setOnDismissListener(d -> {
            secret.setText("");
            if (profileEditor==dialog) { reveal=null; profileEditor=null; }
        });
        dialog.show();
        if (entry!=null) {
            Button remove = dialog.getButton(AlertDialog.BUTTON_NEUTRAL);
            remove.setTextColor(0xffac3434);
            remove.setOnClickListener(v -> deleteProfile(id,dialog));
        }
        dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener(v -> {
            if (!canChange() || (id!=null && RouteService.active)) return;
            String raw = secret.getText().toString().trim();
            String label = name.getText().toString().trim();
            if (raw.isEmpty()) { toast(RouteText.t("Введите профиль")); return; }
            boolean choose = id==null && !RouteService.active;
            store(next -> {
                String target = Profiles.put(next,id,label,raw,choose);
                validate(next,target);
            },() -> {
                dialog.dismiss();
                if (choose) closeProfiles();
                else if (profiles.getVisibility()==View.VISIBLE) refreshProfiles();
                toast(RouteText.t("Профиль сохранён"));
            },false);
        });
    }

    private void validate(JSONObject data,String id) throws Exception {
        if (!Core.validate(this,Profiles.connection(data,id)))
            throw new IllegalArgumentException(RouteText.t("Проверьте профиль, режим IPv4 и список исключений."));
    }
    private void toggle() {
        error("");
        if (RouteService.active) {
            try { startService(new Intent(this,RouteService.class).setAction(RouteService.STOP)); }
            catch (Exception e) { error(RouteText.t("Система не приняла команду отключения.")); }
            return;
        }
        if (Profiles.selected(settings)==null) { editProfile(null,""); return; }
        if (Profiles.active(settings).isEmpty()) { error(RouteService.NO_ACTIVE); return; }
        // Persist stable IDs when upgrading from single-profile settings.
        // Each candidate is validated by its worker, including the IPv4 mode.
        store(next -> {},null,true);
    }
    private interface Change { void apply(JSONObject next) throws Exception; }
    private void store(Change change, Runnable complete, boolean start) {
        if (busy) return;
        busy = true;
        address.setEnabled(false);
        rules.setEnabled(false);
        render();
        new Thread(() -> {
            try {
                JSONObject next = new JSONObject(settings.toString());
                change.apply(next);
                Store.save(this,next);
                runOnUiThread(() -> {
                    busy = false;
                    settings = next;
                    if (isFinishing() || isDestroyed()) return;
                    error("");
                    address.setEnabled(true);
                    rules.setEnabled(true);
                    render();
                    if (complete != null) complete.run();
                    if (start) {
                        Intent ask = VpnService.prepare(this);
                        if (ask == null) startVPN();
                        else startActivityForResult(ask,1);
                    }
                });
            } catch (IllegalArgumentException e) { runOnUiThread(() -> failure(e.getMessage())); }
            catch (Exception e) { runOnUiThread(() -> failure(RouteText.t("Не удалось проверить или сохранить настройки."))); }
        },"RouteVPN settings").start();
    }
    private void failure(String message) {
        busy = false;
        if (isFinishing() || isDestroyed()) return;
        address.setEnabled(true);
        rules.setEnabled(true);
        render();
        if (profiles.getVisibility()==View.VISIBLE) refreshProfiles();
        if (editor.getVisibility() != View.VISIBLE) error(message);
        toast(message);
    }
    @Override protected void onActivityResult(int code,int result,Intent data) {
        super.onActivityResult(code,result,data);
        if (code == 1 && result == RESULT_OK) startVPN();
        else if (code == 1) error(RouteText.t("Подключение отменено."));
    }
    private void startVPN() {
        try { startForegroundService(new Intent(this,RouteService.class)); }
        catch (Exception e) { error(RouteText.t("Система не разрешила запуск VPN.")); }
    }
}
