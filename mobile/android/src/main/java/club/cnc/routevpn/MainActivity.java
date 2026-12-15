package club.cnc.routevpn;

import android.app.*;
import android.content.Intent;
import android.graphics.*;
import android.graphics.drawable.GradientDrawable;
import android.net.VpnService;
import android.os.*;
import android.text.InputFilter;
import android.text.InputType;
import android.text.method.PasswordTransformationMethod;
import android.view.*;
import android.widget.*;
import org.json.JSONObject;

public final class MainActivity extends Activity {
    private static final int NAVY=0xff142e51, GREEN=0xff86edcc, BLUE=0xff345bba, GRAY=0xff52637c;
    private final Handler timer=new Handler(Looper.getMainLooper());
    private JSONObject settings;
    private TextView status, profile, note;
    private Button connect,edit,save;
    private EditText rules;
    private Switch ipv4;
    private boolean saving,loaded;
    private int dp(int n){return Math.round(n*getResources().getDisplayMetrics().density);}
    private GradientDrawable bg(int color,int radius){
        GradientDrawable b=new GradientDrawable();b.setColor(color);b.setCornerRadius(dp(radius));return b;
    }
    private LinearLayout box(LinearLayout parent,int color) {
        LinearLayout v=new LinearLayout(this);
        v.setOrientation(LinearLayout.VERTICAL);
        v.setPadding(dp(18),dp(16),dp(18),dp(16));
        v.setBackground(bg(color,20));
        LinearLayout.LayoutParams lp=new LinearLayout.LayoutParams(-1,-2);lp.topMargin=dp(14);
        parent.addView(v,lp);
        return v;
    }
    private TextView text(LinearLayout box,String label,int size,int color) {
        TextView t=new TextView(this);
        t.setText(label);t.setTextSize(size);t.setTextColor(color);
        if(size>=17)t.setTypeface(Typeface.DEFAULT_BOLD);
        t.setPadding(0,dp(2),0,dp(5));box.addView(t);return t;
    }
    private Button button(LinearLayout box,String label,int color,int ink,View.OnClickListener click){
        Button b=new Button(this);b.setAllCaps(false);b.setText(label);b.setTextSize(15);b.setTextColor(ink);
        b.setBackground(bg(color,13));b.setOnClickListener(click);
        LinearLayout.LayoutParams lp=new LinearLayout.LayoutParams(-1,dp(48));lp.topMargin=dp(10);
        box.addView(b,lp);return b;
    }
    private EditText input(LinearLayout box,String hint,int lines,int max) {
        EditText v=new EditText(this);
        v.setHint(hint);v.setTextSize(15);v.setHintTextColor(GRAY);v.setTextColor(NAVY);
        v.setGravity(Gravity.TOP);v.setBackground(bg(0xfff1f5fb,12));v.setPadding(dp(12),dp(12),dp(12),dp(12));
        v.setInputType(InputType.TYPE_CLASS_TEXT|InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS|(lines>1?InputType.TYPE_TEXT_FLAG_MULTI_LINE:0));
        v.setMinLines(lines);v.setMaxLines(lines+3);v.setSaveEnabled(false);
        v.setImportantForAutofill(View.IMPORTANT_FOR_AUTOFILL_NO_EXCLUDE_DESCENDANTS);
        v.setFilters(new InputFilter[]{new InputFilter.LengthFilter(max)});
        LinearLayout.LayoutParams lp=new LinearLayout.LayoutParams(-1,-2);lp.topMargin=dp(8);box.addView(v,lp);
        return v;
    }

    @Override protected void onCreate(Bundle saved) {
        super.onCreate(saved);
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_SECURE);
        ScrollView scroller=new ScrollView(this);
        scroller.setFillViewport(true);scroller.setBackgroundColor(0xfff2f6fc);
        LinearLayout page=new LinearLayout(this);page.setOrientation(LinearLayout.VERTICAL);
        scroller.addView(page,new ScrollView.LayoutParams(-1,-2));
        scroller.setOnApplyWindowInsetsListener((v,insets)->{
            page.setPadding(dp(18),dp(16)+insets.getSystemWindowInsetTop(),dp(18),dp(22)+insets.getSystemWindowInsetBottom());
            return insets.consumeSystemWindowInsets();
        });
        text(page,"RouteVPN",23,NAVY);
        LinearLayout hero=box(page,NAVY);
        status=text(hero,"VPN выключен",23,Color.WHITE);
        profile=text(hero,"Добавьте профиль",15,0xffc9dcf5);
        connect=button(hero,"Подключить",GREEN,NAVY,v->toggle());
        note=text(page,"",14,0xff9b4a27);
        LinearLayout card=box(page,Color.WHITE);
        text(card,"Профиль VPN",18,NAVY);
        ipv4=new Switch(this);
        ipv4.setText("Только IPv4");ipv4.setTextSize(15);ipv4.setTextColor(NAVY);
        ipv4.setPadding(0,dp(10),0,dp(10));card.addView(ipv4);
        edit=button(card,"Добавить профиль",0xffe8efff,BLUE,v->editProfile());
        LinearLayout bypass=box(page,Color.WHITE);
        text(bypass,"Без VPN",19,NAVY);
        text(bypass,"По одному домену, IP или подсети на строку. Для новых соединений правила меняются сразу.",14,GRAY);
        rules=input(bypass,"example.org\n192.0.2.0/24",4,512*1024);
        save=button(bypass,"Сохранить изменения",BLUE,Color.WHITE,v->commit("",null,false,null));
        setContentView(scroller);
        try {
            settings=Store.read(this);
            rules.setText(settings.optString("Rules"));ipv4.setChecked(!settings.optBoolean("AllowIPv6"));
            loaded=true;
        }catch(Exception e){error("Не удалось открыть защищённые настройки.");}
    }
    private void error(String message){note.setText(message);note.setVisibility(message.isEmpty()?View.GONE:View.VISIBLE);}
    private void render(){
        boolean on=RouteService.active, exists=loaded&&!settings.optString("Profile").isEmpty();
        status.setText(RouteService.status);
        profile.setText(exists?settings.optString("Name","Мой профиль"):"VLESS или WireGuard");
        connect.setText(on?"Отключить":exists?"Подключить":"Добавить профиль");
        connect.setEnabled(on || loaded&&!saving);
        edit.setText(exists?"Редактировать профиль":"Добавить профиль");
        edit.setEnabled(!on&&loaded&&!saving);ipv4.setEnabled(!on&&loaded&&!saving);
        save.setEnabled(loaded&&!saving&&exists&&(!on||RouteService.ready));
        for(View v:new View[]{edit,save,connect,ipv4})v.setAlpha(v.isEnabled()?1f:0.5f);
    }
    private final Runnable refresh=new Runnable(){
        public void run(){render();timer.postDelayed(this,500);}
    };
    @Override protected void onResume(){super.onResume();refresh.run();}
    @Override protected void onPause(){timer.removeCallbacks(refresh);super.onPause();}

    private void editProfile(){
        LinearLayout content=new LinearLayout(this);content.setOrientation(LinearLayout.VERTICAL);
        content.setPadding(dp(20),dp(8),dp(20),dp(8));
        EditText name=input(content,"Название",1,60);
        name.setText(settings.optString("Name"));
        text(content,"Вставьте ссылку VLESS или текст файла WireGuard .conf",14,GRAY);
        EditText secret=input(content,"vless://…",4,65536);
        secret.setTransformationMethod(PasswordTransformationMethod.getInstance());
        secret.setText(settings.optString("Profile"));
        CheckBox visible=new CheckBox(this);visible.setText("Показать данные профиля");content.addView(visible);
        visible.setOnCheckedChangeListener((v,show)->secret.setTransformationMethod(show?null:PasswordTransformationMethod.getInstance()));
        AlertDialog dialog=new AlertDialog.Builder(this).setTitle("Профиль VPN").setView(content)
                .setPositiveButton("Сохранить",null).setNegativeButton("Отмена",null).create();
        dialog.setOnDismissListener(d->secret.setText(""));
        dialog.show();
        dialog.getWindow().addFlags(WindowManager.LayoutParams.FLAG_SECURE);
        dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener(v->commit(name.getText().toString().trim(),secret.getText().toString().trim(),false,dialog));
    }
    private void toggle(){
        error("");
        if(RouteService.active){startService(new Intent(this,RouteService.class).setAction(RouteService.STOP));return;}
        if(settings.optString("Profile").isEmpty()){editProfile();return;}
        commit("",null,true,null);
    }
    private void commit(String name,String raw,boolean start,AlertDialog dialog){
        if(saving)return;
        if(raw!=null&&raw.isEmpty()){Toast.makeText(this,"Введите профиль",Toast.LENGTH_SHORT).show();return;}
        saving=true;render();
        String bypass=rules.getText().toString();
        boolean dual=!ipv4.isChecked();
        new Thread(()->{
            try{
                JSONObject next=new JSONObject(settings.toString());
                if(raw!=null){next.put("Name",name.isEmpty()?"Мой профиль":name);next.put("Profile",raw);}
                next.put("Rules",bypass);next.put("AllowIPv6",dual);
                if(!Core.validate(this,next)){
                    runOnUiThread(()->failure("Проверьте профиль, режим IPv4 и список исключений."));return;
                }
                Store.save(this,next);
                runOnUiThread(()->{
                    saving=false;settings=next;
                    if(isFinishing()||isDestroyed())return;
                    if(dialog!=null)dialog.dismiss();
                    error("");render();
                    if(start) {
                        Intent ask=VpnService.prepare(this);
                        if(ask==null)startVPN();else startActivityForResult(ask,1);
                    }else{
                        if(RouteService.ready)startService(new Intent(this,RouteService.class).setAction(RouteService.UPDATE));
                        Toast.makeText(this,"Сохранено",Toast.LENGTH_SHORT).show();
                    }
                });
            }catch(Exception e){runOnUiThread(()->failure("Не удалось проверить или сохранить данные. Проверьте установку RouteVPN."));}
        },"Validate profile").start();
    }
    private void failure(String message){saving=false;render();error(message);Toast.makeText(this,message,Toast.LENGTH_LONG).show();}
    @Override protected void onActivityResult(int code,int result,Intent data){
        super.onActivityResult(code,result,data);
        if(code==1 && result==RESULT_OK)startVPN();
        else if(code==1)error("Подключение отменено.");
    }
    private void startVPN(){
        try{startForegroundService(new Intent(this,RouteService.class));}
        catch(Exception e){error("Система не разрешила запуск VPN.");}
    }
}
