package club.cnc.routevpn;

import android.app.*;
import android.content.Intent;
import android.net.VpnService;
import android.os.*;
import android.system.*;
import java.io.*;
import java.util.concurrent.*;
import org.json.JSONObject;

public final class RouteService extends VpnService {
    static final String STOP = "club.cnc.routevpn.STOP", UPDATE = "club.cnc.routevpn.UPDATE";
    static volatile String status = "VPN выключен";
    static volatile boolean active, ready;

    private final Handler main = new Handler(Looper.getMainLooper());
    private final ExecutorService tasks = Executors.newSingleThreadExecutor();
    private volatile Session current;

    // A late result from establish() or a callback from the previous core
    // must never keep an old TUN open or tear down a new one.
    static final class Session {
        volatile boolean closed;
        private ParcelFileDescriptor device;
        private Core core;

        synchronized boolean attach(Core worker) {
            if (closed) worker.stop();
            else core = worker;
            return !closed;
        }

        synchronized boolean attach(ParcelFileDescriptor tun) throws IOException {
            if (closed) tun.close();
            else device = tun;
            return !closed;
        }

        void update(String rules) throws IOException {
            Core worker;
            synchronized (this) { worker = core; }
            if (!closed && worker != null) worker.update(rules);
        }

        synchronized void close() {
            if (closed) return;
            closed = true;
            try { if (device != null) device.close(); } catch (IOException ignored) {}
            if (core != null) core.stop();
            device = null;
            core = null;
        }
    }

    private void foreground(String label) {
        NotificationManager manager = getSystemService(NotificationManager.class);
        manager.createNotificationChannel(new NotificationChannel("vpn","VPN",NotificationManager.IMPORTANCE_LOW));
        PendingIntent open = PendingIntent.getActivity(this,0,new Intent(this,MainActivity.class),PendingIntent.FLAG_IMMUTABLE);
        PendingIntent stop = PendingIntent.getService(this,1,new Intent(this,RouteService.class).setAction(STOP),PendingIntent.FLAG_IMMUTABLE);
        Notification note = new Notification.Builder(this,"vpn").setSmallIcon(android.R.drawable.ic_lock_lock)
                .setContentTitle("RouteVPN").setContentText(label).setContentIntent(open).setOngoing(true)
                .addAction(new Notification.Action.Builder(null,"Отключить",stop).build()).build();
        startForeground(2,note);
    }

    @Override public int onStartCommand(Intent intent, int flags, int id) {
        String action = intent == null ? null : intent.getAction();
        if (STOP.equals(action)) {
            disconnect("VPN выключен");
            return START_NOT_STICKY;
        }
        if (UPDATE.equals(action)) {
            Session s = current;
            if (s == null) stopSelf();
            else if (ready) tasks.execute(() -> {
                try { s.update(Store.read(this).optString("Rules")); }
                catch (Exception e) { fail(s, "Не удалось передать маршруты"); }
            });
            return START_NOT_STICKY;
        }
        if (current != null) return START_NOT_STICKY;
        Session s = new Session();
        current = s;
        status = "Подключение…";
        ready = false;
        active = true;
        try { foreground(status); }
        catch (Exception e) { disconnect("Нет разрешения на запуск VPN"); return START_NOT_STICKY; }
        tasks.execute(() -> startTunnel(s));
        return START_NOT_STICKY;
    }

    private void startTunnel(Session s) {
        try {
            JSONObject settings = Profiles.open(Store.read(this));
            if (s.closed) return;
            Core c = new Core(this, "run");
            if (!s.attach(c)) return;
            c.config(Profiles.connection(settings,settings.optString("Selected")));
            if (c.receive()[0] != 1) { fail(s,"Проверьте профиль и список исключений"); return; }
            if (s.closed) return;
            // The core owns the outer sockets. Capture both families even
            // in IPv4-only mode, where IPv6 is rejected inside the tunnel.
            Builder builder = new Builder().setSession("RouteVPN").setMtu(1400).setBlocking(true)
                    .addAddress("172.29.231.1",30).addAddress("fd87:24da:973b::1",126)
                    .addRoute("0.0.0.0",0).addRoute("::",0).addDnsServer("172.29.231.2")
                    .addDisallowedApplication(getPackageName());
            if (Build.VERSION.SDK_INT >= 29) builder.setMetered(false);
            ParcelFileDescriptor tun = builder.establish();
            if (tun == null) throw new IOException();
            if (!s.attach(tun)) return;
            new Thread(() -> upload(s,tun,c),"VPN input").start();
            new Thread(() -> download(s,tun,c),"VPN output").start();
            main.post(() -> {
                if (s != current) return;
                ready = true;
                status = "Туннель включён";
                foreground(status);
            });
        } catch (Exception e) { fail(s,"Не удалось запустить VPN"); }
    }

    private void upload(Session s, ParcelFileDescriptor tun, Core c) {
        try {
            FileInputStream in = new FileInputStream(tun.getFileDescriptor());
            StructPollfd poll = new StructPollfd();
            poll.fd = tun.getFileDescriptor();
            poll.events = (short)OsConstants.POLLIN;
            StructPollfd[] descriptors = {poll};
            byte[] data = new byte[65535];
            while (!s.closed) {
                if (Os.poll(descriptors,400) == 0 || s.closed) continue;
                int n = in.read(data);
                if (n < 0) throw new EOFException();
                if (n > 0 && !s.closed) c.send(data,n);
            }
        } catch (Exception e) { fail(s,"Ввод пакетов VPN остановлен"); }
    }

    private void download(Session s, ParcelFileDescriptor tun, Core c) {
        try {
            FileOutputStream out = new FileOutputStream(tun.getFileDescriptor());
            while (!s.closed) {
                byte[] packet = c.receive();
                if (s.closed) return;
                if (packet.length == 1) {
                    main.post(() -> {
                        if (s == current) status = packet[0] == 2 ? "Туннель включён" : "Маршруты не обновлены";
                    });
                } else out.write(packet);
            }
        } catch (Exception e) { fail(s,"Сетевой модуль остановлен"); }
    }

    private void fail(Session s,String message) {
        main.post(() -> { if (current == s) disconnect(message); });
    }

    private void release(String message) {
        Session old = current;
        current = null;
        // Android may keep the VPN service bound after stopSelf(). Closing
        // the descriptor here restores routing without waiting for onDestroy.
        if (old != null) old.close();
        ready = false;
        status = message;
        active = false;
        stopForeground(STOP_FOREGROUND_REMOVE);
    }

    private void disconnect(String message) {
        release(message);
        stopSelf();
    }

    @Override public void onRevoke() {
        Session s = current;
        main.post(() -> { if (current == s) disconnect("Разрешение VPN отозвано"); });
    }

    @Override public void onDestroy() {
        if (current != null) release("VPN выключен");
        tasks.shutdownNow();
        super.onDestroy();
    }
}
