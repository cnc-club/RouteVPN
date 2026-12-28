package club.cnc.routevpn;

import android.app.*;
import android.content.Intent;
import android.net.VpnService;
import android.os.*;
import android.system.*;
import java.io.*;
import java.util.List;
import java.util.concurrent.*;
import org.json.JSONObject;

public final class RouteService extends VpnService {
    static final String STOP = "club.cnc.routevpn.STOP", UPDATE = "club.cnc.routevpn.UPDATE";
    static volatile String status = RouteText.t("VPN выключен");
    static volatile boolean active, ready;
    static final String REFRESH = "club.cnc.routevpn.REFRESH";
    static volatile boolean refreshing;
    static volatile String refreshMessage = "";
    static volatile String checkingID;
    // Written and consumed on the main thread, including after a quick disconnect.
    static String winner;
    static long selectionVersion;
    static final String NO_ACTIVE = RouteText.t("Включите хотя бы один профиль.");
    static final String EXHAUSTED = RouteText.t("За два круга подключиться не удалось. VPN выключен.");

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

        interface TryProfile { boolean check(String id, int round, int position, int total) throws Exception; }

        String connect(List<String> ids, TryProfile attempt) throws Exception {
            for (int round=1;round<=2;round++) {
                for (int i=0;i<ids.size() && !closed;i++) {
                    String id = ids.get(i);
                    if (attempt.check(id,round,i+1,ids.size()) && !closed) return id;
                }
            }
            return null;
        }

        void update(String rules) throws IOException {
            Core worker;
            synchronized (this) { worker = core; }
            if (!closed && worker != null) worker.update(rules);
        }

        void refresh() throws IOException {
            Core worker;
            synchronized (this) { worker = core; }
            if (!closed && worker != null) worker.send(new byte[]{7},1);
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
                .addAction(new Notification.Action.Builder(null,RouteText.t("Отключить"),stop).build()).build();
        startForeground(2,note);
    }

    @Override public int onStartCommand(Intent intent, int flags, int id) {
        String action = intent == null ? null : intent.getAction();
        if (STOP.equals(action)) {
            disconnect(RouteText.t("VPN выключен"));
            return START_NOT_STICKY;
        }
        if (REFRESH.equals(action)) {
            Session s = current;
            if (s == null) stopSelf();
            else if (ready && !refreshing) {
                refreshing = true;
                tasks.execute(() -> {
                    try { s.refresh(); }
                    catch (IOException ignored) { main.post(() -> refreshed(s,3)); }
                });
            }
            return START_NOT_STICKY;
        }
        if (UPDATE.equals(action)) {
            refreshMessage = "";
            Session s = current;
            if (s == null) stopSelf();
            else if (ready) tasks.execute(() -> {
                try { s.update(Store.read(this).optString("Rules")); }
                catch (Exception e) { fail(s, RouteText.t("Не удалось передать маршруты")); }
            });
            return START_NOT_STICKY;
        }
        if (current != null) return START_NOT_STICKY;
        Session s = new Session();
        current = s;
        status = RouteText.t("Подключение…");
        ready = false;
        active = true;
        try { foreground(status); }
        catch (Exception e) { disconnect(RouteText.t("Нет разрешения на запуск VPN")); return START_NOT_STICKY; }
        tasks.execute(() -> startTunnel(s));
        return START_NOT_STICKY;
    }

    private void startTunnel(Session s) {
        try {
            JSONObject settings = Profiles.open(Store.read(this));
            if (s.closed) return;
            List<String> ids = Profiles.active(settings);
            if (ids.isEmpty()) { fail(s,NO_ACTIVE); return; }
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
            // Keep the device attached during retries. No application packets
            // enter a worker until its own VPN-only HTTPS check succeeds.
            String selected = s.connect(ids,(id,round,position,total) -> {
                main.post(() -> {
                    if (s != current) return;
                    checkingID = id;
                    status = String.format(RouteText.t("Круг %d/2 · %d из %d"),round,position,total);
                    foreground(status);
                });
                Core worker = new Core(this,"connect");
                if (!s.attach(worker)) return false;
                try {
                    if (worker.connect(Profiles.connection(settings,id))) return true;
                } catch (IOException failed) {
                    // A timed out or terminated worker is a failed candidate.
                }
                worker.stop();
                return false;
            });
            if (s.closed) return;
            if (selected==null) { fail(s,EXHAUSTED); return; }
            Core c;
            synchronized (s) { c = s.core; }
            if (c==null) return;
            if (!selected.equals(settings.optString("Selected"))) {
                Profiles.select(settings,selected);
                Store.save(this,settings);
            }
            if (s.closed) return;
            new Thread(() -> upload(s,tun,c),"VPN input").start();
            new Thread(() -> download(s,tun,c),"VPN output").start();
            main.post(() -> {
                if (s != current) return;
                winner = selected;
                selectionVersion++;
                checkingID = null;
                ready = true;
                status = RouteText.t("Туннель включён");
                foreground(status);
            });
        } catch (Exception e) { fail(s,RouteText.t("Не удалось запустить VPN")); }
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
        } catch (Exception e) { fail(s,RouteText.t("Ввод пакетов VPN остановлен")); }
    }

    private void download(Session s, ParcelFileDescriptor tun, Core c) {
        try {
            FileOutputStream out = new FileOutputStream(tun.getFileDescriptor());
            while (!s.closed) {
                byte[] packet = c.receive();
                if (s.closed) return;
                if (packet.length == 2 && packet[0] == 7) {
                    main.post(() -> refreshed(s,packet[1]));
                } else if (packet.length == 1) {
                    main.post(() -> {
                        if (s == current) status = packet[0] == 2 ? RouteText.t("Туннель включён") : RouteText.t("Маршруты не обновлены");
                    });
                } else out.write(packet);
            }
        } catch (Exception e) { fail(s,RouteText.t("Сетевой модуль остановлен")); }
    }

    private void refreshed(Session s, int code) {
        if (s != current) return;
        refreshing = false;
        switch (code) {
            case 1: refreshMessage = RouteText.t("Маршруты обновлены"); break;
            case 2: refreshMessage = RouteText.t("Часть доменов не ответила"); break;
            case 4: refreshMessage = RouteText.t("Поддомены обновятся при обращении"); break;
            case 5: refreshMessage = RouteText.t("В списке нет доменов"); break;
            case 6: refreshMessage = RouteText.t("Обновление отменено"); break;
            default: refreshMessage = RouteText.t("Не удалось обновить маршруты");
        }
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
        refreshing = false;
        refreshMessage = "";
        checkingID = null;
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
        main.post(() -> { if (current == s) disconnect(RouteText.t("Разрешение VPN отозвано")); });
    }

    @Override public void onDestroy() {
        if (current != null) release(RouteText.t("VPN выключен"));
        tasks.shutdownNow();
        super.onDestroy();
    }
}
