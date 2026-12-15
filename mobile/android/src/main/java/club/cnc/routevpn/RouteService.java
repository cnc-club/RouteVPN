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
    static final String STOP="club.cnc.routevpn.STOP", UPDATE="club.cnc.routevpn.UPDATE";
    static volatile String status="VPN выключен";
    static volatile boolean active, ready;
    private final ExecutorService tasks = Executors.newSingleThreadExecutor();
    private volatile ParcelFileDescriptor device;
    private volatile Core core;
    private volatile boolean stopping;
    private final Handler main=new Handler(Looper.getMainLooper());

    private void foreground(String label) {
        NotificationManager manager=getSystemService(NotificationManager.class);
        manager.createNotificationChannel(new NotificationChannel("vpn","VPN",NotificationManager.IMPORTANCE_LOW));
        PendingIntent open = PendingIntent.getActivity(this,0,new Intent(this,MainActivity.class),PendingIntent.FLAG_IMMUTABLE);
        PendingIntent stop = PendingIntent.getService(this,1,new Intent(this,RouteService.class).setAction(STOP),PendingIntent.FLAG_IMMUTABLE);
        Notification note = new Notification.Builder(this,"vpn").setSmallIcon(android.R.drawable.ic_lock_lock)
                .setContentTitle("RouteVPN").setContentText(label).setContentIntent(open).setOngoing(true)
                .addAction(new Notification.Action.Builder(null,"Отключить",stop).build()).build();
        startForeground(2,note);
    }

    @Override public int onStartCommand(Intent intent,int flags,int id) {
        String action=intent==null?null:intent.getAction();
        if(STOP.equals(action)) { finishVPN("VPN выключен");return START_NOT_STICKY; }
        if(UPDATE.equals(action)) {
            if (ready && !stopping) tasks.execute(()->{
                try { core.update(Store.read(this).optString("Rules")); }
                catch(Exception e){fail("Не удалось передать маршруты");}
            });
            else if(!active)stopSelf();
            return START_NOT_STICKY;
        }
        if (active || stopping) return START_NOT_STICKY;
        active=true;
        status="Подключение…";
        try {foreground(status);} catch(Exception e){finishVPN("Нет разрешения на запуск VPN");return START_NOT_STICKY;}
        tasks.execute(this::startTunnel);
        return START_NOT_STICKY;
    }

    private void startTunnel() {
        try {
            JSONObject settings=Store.read(this);
            if(stopping)return;
            Core c = new Core(this,false);
            core=c;
            c.config(settings);
            if(c.receive()[0]!=1){fail("Проверьте профиль и список исключений");return;}
            if(stopping)return;
            // Only this package owns the outer sockets. Keep both families
            // captured. In IPv4-only mode the core rejects IPv6 inside TUN.
            Builder builder = new Builder().setSession("RouteVPN").setMtu(1400).setBlocking(true)
                    .addAddress("172.29.231.1",30).addAddress("fd87:24da:973b::1",126)
                    .addRoute("0.0.0.0",0).addRoute("::",0).addDnsServer("172.29.231.2")
                    .addDisallowedApplication(getPackageName());
            if(Build.VERSION.SDK_INT>=29) builder.setMetered(false);
            ParcelFileDescriptor tun=builder.establish();
            if(tun==null)throw new IOException();
            device=tun;
            if(stopping)return;
            new Thread(()->upload(tun,c),"VPN input").start();
            new Thread(()->download(tun,c),"VPN output").start();
            main.post(()->{
                if(!stopping){ready=true;status="Туннель включён";foreground(status);}
            });
        } catch(Exception e){fail("Не удалось запустить VPN");}
    }

    private void upload(ParcelFileDescriptor tun, Core c) {
        try {
            FileInputStream in=new FileInputStream(tun.getFileDescriptor());
            StructPollfd poll=new StructPollfd();
            poll.fd=tun.getFileDescriptor();poll.events=(short)OsConstants.POLLIN;
            StructPollfd[] descriptors={poll};
            byte[] data=new byte[65535];
            while(!stopping) {
                if(Os.poll(descriptors,400)==0)continue;
                int n=in.read(data);
                if(n<0)throw new EOFException();
                if(n>0)c.send(data,n);
            }
        } catch(Exception e){fail("Ввод пакетов VPN остановлен");}
    }

    private void download(ParcelFileDescriptor tun, Core c) {
        try {
            FileOutputStream out=new FileOutputStream(tun.getFileDescriptor());
            while(!stopping) {
                byte[] packet=c.receive();
                if(packet.length==1){
                    if(!stopping)status=packet[0]==2?"Туннель включён":"Маршруты не обновлены";
                } else out.write(packet);
            }
        } catch(Exception e){fail("Сетевой модуль остановлен");}
    }

    private void fail(String message) {main.post(()->{if(!stopping)finishVPN(message);});}
    private void finishVPN(String message) {
        if(stopping)return;
        stopping=true;
        ready=false;status=message;
        stopSelf();
    }
    @Override public void onRevoke(){ main.post(()->finishVPN("Разрешение VPN отозвано")); }
    @Override public void onDestroy(){
        if (!stopping)status="VPN выключен";
        stopping=true;ready=false;active=false;
        tasks.execute(()->{
            try {if(device!=null)device.close();}catch(IOException ignored){}
            if(core!=null)core.close();
        });
        tasks.shutdown();
        stopForeground(STOP_FOREGROUND_REMOVE);
        super.onDestroy();
    }
}
