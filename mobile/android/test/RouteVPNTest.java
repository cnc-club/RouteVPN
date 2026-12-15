package club.cnc.routevpn;

import android.app.Application;
import android.content.*;
import android.graphics.*;
import android.os.*;
import android.text.*;
import android.text.style.*;
import android.view.View;
import android.widget.*;
import java.io.*;
import java.util.concurrent.*;
import org.json.JSONObject;
import org.junit.*;
import org.junit.runner.RunWith;
import org.robolectric.*;
import org.robolectric.annotation.*;
import org.robolectric.util.ReflectionHelpers;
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
    private Application app;
    @Before public void setup() throws Exception {
        app = RuntimeEnvironment.getApplication();
        app.setTheme(android.R.style.Theme_Material_Light_NoActionBar);
        app.getApplicationInfo().nativeLibraryDir = System.getProperty("routevpn.tools");
        RouteService.active = RouteService.ready = false;
        RouteService.status = "VPN выключен";
        FakeStore.settings = new JSONObject().put("Name","Стокгольм · VLESS")
                .put("Profile",PROFILE).put("Rules","example.org\nwiki.example.org\n*.example.net\n192.0.2.14\n198.51.100.0/24");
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
        assertEquals("Отключить",button.getText().toString());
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
