package club.cnc.routevpn;

import android.app.Application;
import android.app.AlertDialog;
import android.content.*;
import android.graphics.*;
import android.os.*;
import android.text.*;
import android.text.style.*;
import android.view.View;
import android.view.ViewGroup;
import android.view.WindowManager;
import java.nio.ByteBuffer;
import java.util.*;
import com.google.zxing.BarcodeFormat;
import com.google.zxing.common.BitMatrix;
import com.google.zxing.qrcode.QRCodeWriter;
import android.widget.*;
import java.io.*;
import java.util.concurrent.*;
import org.json.JSONObject;
import org.junit.*;
import org.junit.runner.RunWith;
import org.robolectric.*;
import org.robolectric.annotation.*;
import org.robolectric.util.ReflectionHelpers;
import org.robolectric.shadows.ShadowAlertDialog;
import static org.junit.Assert.*;
import static org.robolectric.Shadows.shadowOf;

@RunWith(RobolectricTestRunner.class)
@Config(sdk=35, manifest=Config.NONE, qualifiers="ru-rRU-w412dp-h868dp-xhdpi",
        shadows=RouteVPNTest.FakeStore.class, instrumentedPackages="club.cnc.routevpn.Store")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
public class RouteVPNTest {
    private static final String PROFILE = "vless://00112233-4455-4677-8899-aabbccddeeff@127.0.0.1:443?security=tls&sni=example.com";
    @Implements(value=Store.class, isInAndroidSdk=false)
    public static class FakeStore {
        static JSONObject settings;
        @Implementation protected static JSONObject read(Context ctx) { return settings; }
        @Implementation protected static void save(Context ctx, JSONObject next) { settings = next; }
    }
    @Implements(android.net.VpnService.Builder.class)
    public static class FakeBuilder {
        static ParcelFileDescriptor tun;
        @RealObject android.net.VpnService.Builder builder;
        // Android's numeric InetAddress extensions are absent on the host JDK.
        @Implementation protected android.net.VpnService.Builder addAddress(String address,int prefix) { return builder; }
        @Implementation protected android.net.VpnService.Builder addRoute(String address,int prefix) { return builder; }
        @Implementation protected android.net.VpnService.Builder addDnsServer(String address) { return builder; }
        @Implementation protected android.net.VpnService.Builder addDisallowedApplication(String name) { return builder; }
        @Implementation protected ParcelFileDescriptor establish() { return tun; }
    }

    private Application app;
    @Before public void setup() throws Exception {
        app = RuntimeEnvironment.getApplication();
        app.setTheme(android.R.style.Theme_Material_Light_NoActionBar);
        app.getApplicationInfo().nativeLibraryDir = System.getProperty("routevpn.tools");
        RouteService.active = RouteService.ready = false;
        RouteService.status = "VPN выключен";
        FakeStore.settings = new JSONObject().put("Name","Стокгольм")
                .put("Profile",PROFILE).put("Rules","example.org\nwiki.example.org\n*.example.net\n192.0.2.14\n198.51.100.0/24");
    }

    @Test public void twoRoundsOrStopAtFirstSuccess() throws Exception {
        JSONObject data = Profiles.open(FakeStore.settings);
        String a = data.getString("Selected");
        String b = Profiles.put(data,null,"B",PROFILE+"#b",true);
        String c = Profiles.put(data,null,"C",PROFILE+"#c",false);
        assertEquals(Arrays.asList(b,c,a),Profiles.active(data));
        Profiles.find(data,b).put("Disabled",true);
        Profiles.put(data,b,"B2",PROFILE+"#edited",false);
        List<String> ids = Profiles.active(Profiles.open(data));
        assertEquals(Arrays.asList(c,a),ids);
        List<String> calls = new ArrayList<>();
        RouteService.Session s = new RouteService.Session();
        assertNull(s.connect(ids,(id,r,i,n) -> { calls.add(r+id); return false; }));
        assertEquals(Arrays.asList("1"+c,"1"+a,"2"+c,"2"+a),calls);
        calls.clear();
        assertEquals(c,s.connect(ids,(id,r,i,n) -> { calls.add(id); return r==2; }));
        assertEquals(Arrays.asList(c,a,c),calls);
        calls.clear();
        assertNull(s.connect(ids,(id,r,i,n) -> { calls.add(id); s.close(); return true; }));
        assertEquals(Collections.singletonList(c),calls);
    }

    @Test public void profileSwitchPersistsAndPreventsEmptyStart() throws Exception {
        MainActivity a = Robolectric.buildActivity(MainActivity.class).setup().get();
        ((Button)ReflectionHelpers.getField(a,"edit")).performClick();
        LinearLayout rows = ReflectionHelpers.getField(a,"profileRows");
        LinearLayout row = (LinearLayout)rows.getChildAt(0);
        Switch toggle = (Switch)row.getChildAt(2);
        assertTrue(toggle.isChecked());
        toggle.performClick();
        idle(a);
        assertTrue(Profiles.active(Profiles.open(FakeStore.settings)).isEmpty());
        MainActivity b = Robolectric.buildActivity(MainActivity.class).setup().get();
        ((Button)ReflectionHelpers.getField(b,"connect")).performClick();
        idle(b);
        assertEquals(RouteService.NO_ACTIVE,((TextView)ReflectionHelpers.getField(b,"note")).getText().toString());
        assertNull(shadowOf(app).getNextStartedService());
    }

    @Test public void realWorkerRejectsUnreachableVPN() throws Exception {
        Core core = new Core(app,"connect");
        try {
            // example.org is explicitly bypassed in these settings.
            assertFalse(core.connect(FakeStore.settings));
        } finally { core.stop(); }
    }

    @Test public void realWorkerAndLargeResponse() throws Exception {
        assertEquals("work.example\n*.example.org", Core.rules(app,
                "Ссылка [сайт](https://Work.example:8080/foo#top), *.example.org"));
        assertThrows(IllegalArgumentException.class, () -> Core.rules(app, "нет адреса"));
        StringBuilder many = new StringBuilder();
        for (int i=0; i<2000; i++) many.append(i).append(".a-very-long-host-name-for-pipe-tests.example\n");
        assertEquals(many.toString().trim(), Core.rules(app, many.toString()));
        Core worker = new Core(app, "run");
        java.lang.Process child = ReflectionHelpers.getField(worker, "child");
        worker.stop();
        worker.stop();
        assertTrue(child.waitFor(5, java.util.concurrent.TimeUnit.SECONDS));
    }

    private Core runningWorker() throws Exception {
        Core core = new Core(app,"run");
        core.config(FakeStore.settings);
        assertArrayEquals(new byte[]{1},core.receive());
        return core;
    }

    @Test public void refreshPreservesWorkerAndRuleUpdates() throws Exception {
        Core core = runningWorker();
        try {
            core.update("192.0.2.1");
            assertArrayEquals(new byte[]{2},core.receive());
            core.send(new byte[]{7},1);
            assertArrayEquals(new byte[]{7,5},core.receive());
            core.update("*.example.org");
            assertArrayEquals(new byte[]{2},core.receive());
            core.send(new byte[]{7},1);
            assertArrayEquals(new byte[]{7,4},core.receive());
            core.update("next.example");
            assertArrayEquals(new byte[]{2},core.receive());
        } finally { core.stop(); }
    }

    @Test @Config(shadows={FakeBuilder.class,FakeStore.class})
    public void failureAfterAllCandidatesClosesDevice() throws Exception {
        RouteService service = Robolectric.buildService(RouteService.class).create().get();
        JSONObject settings = Profiles.open(FakeStore.settings);
        Profiles.put(settings,null,"Второй",PROFILE+"#second",true);
        FakeStore.settings = settings;
        String selected = settings.getString("Selected");
        ParcelFileDescriptor[] pipe = ParcelFileDescriptor.createPipe();
        FakeBuilder.tun = pipe[0];
        FileDescriptor fd = pipe[0].getFileDescriptor();
        try {
            service.onStartCommand(new Intent(app,RouteService.class),0,1);
            for (int i=0;i<800 && RouteService.active;i++) {
                shadowOf(Looper.getMainLooper()).idle();
                Thread.sleep(10);
            }
            assertEquals(RouteService.EXHAUSTED,RouteService.status);
            assertFalse(fd.valid());
            assertFalse(RouteService.ready);
            assertFalse(RouteService.active);
            assertEquals(selected,FakeStore.settings.getString("Selected"));
        } finally {
            service.onDestroy();
            pipe[1].close();
        }
    }

    @Test public void immediateStopEvenWhileBound() throws Exception {
        RouteService service = Robolectric.buildService(RouteService.class).create().get();
        RouteService.Session session = new RouteService.Session();
        ReflectionHelpers.setField(service, "current", session);
        RouteService.active = RouteService.ready = true;
        RouteService.status = "Туннель включён";
        Core core = runningWorker();
        assertTrue(session.attach(core));
        session.update("new.example");
        assertArrayEquals(new byte[]{2},core.receive());
        CompletableFuture<Boolean> read = CompletableFuture.supplyAsync(() -> {
            try { core.receive(); return false; }
            catch (IOException stopped) { return true; }
        });
        ParcelFileDescriptor[] pair = ParcelFileDescriptor.createPipe();
        assertTrue(session.attach(pair[0]));
        java.io.FileDescriptor fd = pair[0].getFileDescriptor();
        assertTrue(fd.valid());
        MainActivity activity = Robolectric.buildActivity(MainActivity.class).setup().get();
        draw(activity,"android-connected");
        Button button = ReflectionHelpers.getField(activity,"connect");
        assertEquals(RouteText.t("Отключить"),button.getText().toString());
        button.performClick();
        Intent stop = shadowOf(app).getNextStartedService();
        assertEquals(RouteService.STOP,stop.getAction());
        service.onStartCommand(stop,0,1);
        assertTrue(session.closed);
        assertFalse(fd.valid());
        assertFalse(RouteService.active);
        assertFalse(RouteService.ready);
        assertTrue(read.get(5,TimeUnit.SECONDS));
        assertTrue(((java.lang.Process)ReflectionHelpers.getField(core,"child")).waitFor(5,TimeUnit.SECONDS));
        service.onStartCommand(stop,0,2);
        java.io.FileDescriptor late = pair[1].getFileDescriptor();
        assertFalse(session.attach(pair[1]));
        assertFalse(late.valid());
        RouteService.Session next = new RouteService.Session();
        assertTrue(next.attach(runningWorker()));
        ReflectionHelpers.setField(service, "current", next);
        RouteService.active = true;
        service.onRevoke();
        shadowOf(Looper.getMainLooper()).idle();
        assertTrue(next.closed);
        assertFalse(RouteService.active);
        service.onDestroy();
    }

    @Test public void stopDuringStartupAndLateRevoke() throws Exception {
        RouteService service = Robolectric.buildService(RouteService.class).create().get();
        RouteService.Session old = new RouteService.Session();
        ReflectionHelpers.setField(service,"current",old);
        RouteService.active = true;
        service.onRevoke();
        service.onStartCommand(new Intent(app,RouteService.class).setAction(RouteService.STOP),0,1);
        Core late = new Core(app,"run");
        assertFalse(old.attach(late));
        assertTrue(((java.lang.Process)ReflectionHelpers.getField(late,"child")).waitFor(5,TimeUnit.SECONDS));
        RouteService.Session next = new RouteService.Session();
        ReflectionHelpers.setField(service,"current",next);
        RouteService.active = true;
        shadowOf(Looper.getMainLooper()).idle();
        assertTrue(RouteService.active);
        assertFalse(next.closed);
        service.onDestroy();
        assertTrue(next.closed);
    }

    private static void idle(MainActivity activity) throws Exception {
        for (int i=0; i<500; i++) {
            shadowOf(Looper.getMainLooper()).idle();
            if (!(boolean)ReflectionHelpers.getField(activity,"busy")) return;
            Thread.sleep(10);
        }
        fail("Android UI task did not complete");
    }

    @Test public void addressesAndPlainText() throws Exception {
        MainActivity a = Robolectric.buildActivity(MainActivity.class).setup().get();
        AddressInput address = ReflectionHelpers.getField(a,"address");
        Button add = ReflectionHelpers.getField(a,"add");
        Button edit = ReflectionHelpers.getField(a,"asText");
        LinearLayout list = ReflectionHelpers.getField(a,"list");
        assertEquals("5",((TextView)ReflectionHelpers.getField(a,"count")).getText().toString());
        draw(a,"android-list");
        address.setText("Карта https://MAP.example.org:8080/path?id=42, map.example.org");
        add.performClick();
        idle(a);
        assertTrue(FakeStore.settings.getString("Rules").startsWith("map.example.org\nexample.org"));
        assertEquals("",address.getText().toString());
        LinearLayout first = (LinearLayout)list.getChildAt(1);
        first.getChildAt(1).performClick();
        idle(a);
        assertFalse(FakeStore.settings.getString("Rules").contains("map.example.org"));
        edit.performClick();
        AddressInput field = ReflectionHelpers.getField(a,"rules");
        draw(a,"android-text");
        SpannableString rich = new SpannableString("[Портал](https://portal.example.com:443/work?q=hello) и test.example");
        rich.setSpan(new StyleSpan(Typeface.BOLD),0,rich.length(),Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
        android.content.ClipboardManager clipboard = app.getSystemService(android.content.ClipboardManager.class);
        clipboard.setPrimaryClip(ClipData.newHtmlText("rich",rich,"<b>test</b>"));
        field.selectAll();
        field.onTextContextMenuItem(android.R.id.paste);
        idle(a);
        String plain = "portal.example.com\ntest.example";
        assertEquals(plain,field.getText().toString());
        assertEquals(0,field.getText().getSpans(0,plain.length(),CharacterStyle.class).length);
        ((Button)ReflectionHelpers.getField(a,"copy")).performClick();
        ClipData.Item copied = clipboard.getPrimaryClip().getItemAt(0);
        assertNull(copied.getHtmlText());
        assertEquals(plain,copied.getText().toString());
        Button save = ReflectionHelpers.getField(a,"save");
        RouteService.active = RouteService.ready = true;
        save.performClick();
        idle(a);
        assertEquals(plain,FakeStore.settings.getString("Rules"));
        assertEquals(RouteService.UPDATE,shadowOf(app).getNextStartedService().getAction());
        edit.performClick();
        field.setText("просто текст");
        save.performClick();
        idle(a);
        assertEquals(plain,FakeStore.settings.getString("Rules"));
        assertTrue(field.isShown());
    }

    private static void edits(View view,List<EditText> inputs) {
        if (view instanceof EditText) inputs.add((EditText)view);
        if (view instanceof ViewGroup) {
            ViewGroup group = (ViewGroup)view;
            for (int i=0;i<group.getChildCount();i++) edits(group.getChildAt(i),inputs);
        }
    }

    @Test public void profileSelectionSurvivesUpgradeAndRestart() throws Exception {
        String rules = FakeStore.settings.getString("Rules");
        MainActivity a = Robolectric.buildActivity(MainActivity.class).setup().get();
        assertEquals(0,a.getWindow().getAttributes().flags & WindowManager.LayoutParams.FLAG_SECURE);
        ((Button)ReflectionHelpers.getField(a,"edit")).performClick();
        LinearLayout rows = ReflectionHelpers.getField(a,"profileRows");
        assertEquals(1,rows.getChildCount());
        ((Button)ReflectionHelpers.getField(a,"manual")).performClick();
        AlertDialog form = ShadowAlertDialog.getLatestAlertDialog();
        List<EditText> inputs = new ArrayList<>();
        edits(form.getWindow().getDecorView(),inputs);
        assertEquals(2,inputs.size());
        String second = PROFILE.replace("127.0.0.1","127.0.0.2")+"#Stockholm";
        inputs.get(0).setText("Амстердам");
        inputs.get(1).setText(second);
        form.getButton(AlertDialog.BUTTON_POSITIVE).performClick();
        idle(a);
        JSONObject data = FakeStore.settings;
        assertFalse(data.has("Profile"));
        assertEquals(2,data.getJSONArray("Profiles").length());
        assertEquals(PROFILE,data.getJSONArray("Profiles").getJSONObject(0).getString("Profile"));
        assertEquals(second,Profiles.selected(data).getString("Profile"));
        assertEquals(rules,data.getString("Rules"));
        JSONObject cfg = Profiles.connection(data,data.getString("Selected"));
        assertEquals(second,cfg.getString("Profile"));
        assertFalse(cfg.has("Profiles"));
        MainActivity b = Robolectric.buildActivity(MainActivity.class).setup().get();
        assertEquals("Амстердам",((TextView)ReflectionHelpers.getField(b,"profile")).getText().toString());
        Button edit = ReflectionHelpers.getField(b,"edit");
        edit.performClick();
        draw(b,"android-profiles");
        rows = ReflectionHelpers.getField(b,"profileRows");
        rows.getChildAt(0).performClick();
        idle(b);
        assertEquals(PROFILE,Profiles.selected(FakeStore.settings).getString("Profile"));
        RouteService.active = RouteService.ready = true;
        edit.performClick();
        rows.getChildAt(2).performClick();
        idle(b);
        assertEquals(PROFILE,Profiles.selected(FakeStore.settings).getString("Profile"));
        assertNull(shadowOf(app).getNextStartedService());
    }

    @Test public void editingAndRemovalUseIDsAndProtectRules() throws Exception {
        JSONObject data = Profiles.open(FakeStore.settings);
        String rules = data.getString("Rules");
        String id = data.getString("Selected");
        String other = Profiles.put(data,null,Profiles.selected(data).getString("Name"),PROFILE+"#other",false);
        assertEquals(id,data.getString("Selected"));
        Profiles.put(data,other,"Новое имя",PROFILE+"#changed",false);
        assertEquals(PROFILE,Profiles.selected(data).getString("Profile"));
        Profiles.remove(data,id);
        assertEquals("Новое имя",Profiles.selected(data).getString("Name"));
        Profiles.remove(data,other);
        assertNull(Profiles.selected(data));
        assertEquals(rules,data.getString("Rules"));
        assertThrows(org.json.JSONException.class,() -> Profiles.select(data,id));
        assertThrows(org.json.JSONException.class,() -> Profiles.open(new JSONObject().put("Profiles","broken")));
    }

    @Test public void QRPreviewMasksKeysAndRequiresConfirmation() throws Exception {
        String value = PROFILE+"#%D0%A2%D0%B5%D1%81%D1%82";
        BitMatrix qr = new QRCodeWriter().encode(value,BarcodeFormat.QR_CODE,420,420);
        int stride=448;
        ByteBuffer frame = ByteBuffer.allocate(420*stride);
        for (int row=0;row<420;row++)
            for (int x=0;x<420;x++) frame.put(row*stride+x,(byte)(qr.get(row,419-x)?0:255));
        String scanned = QRScanner.decode(frame,420,420,stride);
        assertEquals(value,scanned);
        assertTrue(QRScanner.supported(scanned));
        frame.rewind();
        for (int i=0;i<frame.capacity();i++) frame.put(i,(byte)~frame.get(i));
        assertEquals(value,QRScanner.decode(frame,420,420,stride));
        assertTrue(QRScanner.supported("[Interface]\nPrivateKey=test\n[Peer]\nPublicKey=test"));
        assertFalse(QRScanner.supported("https://example.org/subscription"));
        assertNull(QRScanner.decode(ByteBuffer.allocate(12),420,420,stride));
        assertEquals("Тест",Profiles.suggestion(scanned));
        org.robolectric.android.controller.ActivityController<MainActivity> c =
                Robolectric.buildActivity(MainActivity.class).setup();
        MainActivity a = c.get();
        ReflectionHelpers.callInstanceMethod(a,"editProfile",
                ReflectionHelpers.ClassParameter.from(String.class,null),
                ReflectionHelpers.ClassParameter.from(String.class,scanned));
        AlertDialog dialog = ShadowAlertDialog.getLatestAlertDialog();
        List<EditText> fields = new ArrayList<>();
        edits(dialog.getWindow().getDecorView(),fields);
        assertEquals("Тест",fields.get(0).getText().toString());
        assertNotNull(fields.get(1).getTransformationMethod());
        CheckBox reveal = ReflectionHelpers.getField(a,"reveal");
        reveal.setChecked(true);
        assertNull(fields.get(1).getTransformationMethod());
        c.pause();
        assertFalse(reveal.isChecked());
        assertNotNull(fields.get(1).getTransformationMethod());
        c.resume();
        dialog.getButton(AlertDialog.BUTTON_NEGATIVE).performClick();
        idle(a);
        assertEquals(PROFILE,FakeStore.settings.getString("Profile"));
        assertNull(shadowOf(app).getNextStartedService());
    }

    @Test public void addingWireGuardFromQRWhileConnectedKeepsSelectedProfile() throws Exception {
        String key = android.util.Base64.encodeToString(new byte[32],android.util.Base64.NO_WRAP);
        String raw = "[Interface]\nAddress = 10.24.3.1/32\nPrivateKey = "+key+
                "\n[Peer]\nPublicKey = "+key+"\nEndpoint = 198.51.100.1:55555\nAllowedIPs = 0.0.0.0/0";
        assertTrue(QRScanner.supported(raw));
        RouteService.active = RouteService.ready = true;
        MainActivity a = Robolectric.buildActivity(MainActivity.class).setup().get();
        ((Button)ReflectionHelpers.getField(a,"edit")).performClick();
        ReflectionHelpers.callInstanceMethod(a,"editProfile",
                ReflectionHelpers.ClassParameter.from(String.class,null),
                ReflectionHelpers.ClassParameter.from(String.class,raw));
        AlertDialog dialog = ShadowAlertDialog.getLatestAlertDialog();
        dialog.getButton(AlertDialog.BUTTON_POSITIVE).performClick();
        idle(a);
        assertFalse(dialog.isShowing());
        JSONObject library = FakeStore.settings;
        assertEquals(2,library.getJSONArray("Profiles").length());
        assertEquals(raw,library.getJSONArray("Profiles").getJSONObject(1).getString("Profile"));
        assertEquals(PROFILE,Profiles.selected(library).getString("Profile"));
        assertNull(shadowOf(app).getNextStartedService());
    }

    private static void draw(MainActivity activity,String file) throws Exception {
        String dir = System.getProperty("routevpn.screenshots","");
        if (dir.isEmpty()) return;
        new File(dir).mkdirs();
        View root = activity.findViewById(android.R.id.content);
        int w=824, h=1736;
        root.measure(View.MeasureSpec.makeMeasureSpec(w,View.MeasureSpec.EXACTLY),
                View.MeasureSpec.makeMeasureSpec(h,View.MeasureSpec.EXACTLY));
        root.layout(0,0,w,h);
        Bitmap image = Bitmap.createBitmap(w,h,Bitmap.Config.ARGB_8888);
        root.draw(new Canvas(image));
        try (FileOutputStream output = new FileOutputStream(new File(dir,file + ".png"))) {
            assertTrue(image.compress(Bitmap.CompressFormat.PNG,100,output));
        }
    }
}
