package net.vpnx.client;

import android.app.*;
import android.content.*;
import android.content.pm.PackageManager;
import android.net.ConnectivityManager;
import android.net.VpnService;
import android.os.ParcelFileDescriptor;
import android.system.OsConstants;
import go.Seq;
import libv2ray.*;
import org.json.*;
import java.io.IOException;
import java.net.*;
import java.util.*;
import java.util.concurrent.*;

public final class Tunnel extends VpnService {
    static volatile boolean active;
    static volatile String status="Отключено";
    private final ExecutorService worker=Executors.newSingleThreadExecutor();
    private ParcelFileDescriptor tun;
    private CoreController core;
    private boolean failed;

    public int onStartCommand(Intent intent,int flags,int startId){
        if(active)return START_NOT_STICKY;
        active=true;status="Запуск туннеля…";
        String channel="tunnel";
        getSystemService(NotificationManager.class).createNotificationChannel(
            new NotificationChannel(channel,"VPN",NotificationManager.IMPORTANCE_LOW));
        PendingIntent open=PendingIntent.getActivity(this,0,new Intent(this,MainActivity.class),PendingIntent.FLAG_IMMUTABLE);
        startForeground(1,new Notification.Builder(this,channel).setSmallIcon(android.R.drawable.ic_lock_lock)
              .setContentTitle("VPNX").setContentText("Служба VPN").setContentIntent(open).setOngoing(true).build());
        worker.execute(()->{
            try{startTunnel();status="Туннель запущен";}
            catch(Exception | LinkageError e){failed=true;status="Ошибка туннеля: "+e.getMessage();stopSelf();}
        });
        return START_NOT_STICKY;
    }
    private void startTunnel()throws Exception{
        SharedPreferences prefs=getSharedPreferences("vpn",MODE_PRIVATE);
        String profile=prefs.getString("profile","");
        Set<String> apps=prefs.getStringSet("apps",Collections.emptySet());
        JSONArray domains=RoutesActivity.domains(prefs.getString("sites","")),uids=new JSONArray();
        Builder builder=new Builder().setSession("VPNX").setMtu(1500)
            .addAddress("10.77.0.1",32).addAddress("fd87:77::1",128)
            .addRoute("0.0.0.0",0).addRoute("::",0).addDnsServer("1.1.1.1");
        boolean appsOnly=!apps.isEmpty() && domains.length()==0;
        if(!appsOnly)builder.addDisallowedApplication(getPackageName());
        for(String pkg:apps){
            try{
                if(appsOnly)builder.addAllowedApplication(pkg);
                else uids.put(Integer.toString(getPackageManager().getApplicationInfo(pkg,0).uid));
            }catch(PackageManager.NameNotFoundException e){throw new IOException("Удалите отсутствующее приложение из списка: "+pkg);}
        }
        JSONObject rules=new JSONObject().put("apps",uids).put("sites",domains);
        String config;
        try(Helper helper=new Helper(this)){
            config=helper.request(new JSONObject().put("mode","config").put("profile",profile).put("rules",rules),null);
        }
        Seq.setContext(getApplicationContext());
        Libv2ray.initCoreEnv(getFilesDir().toString(),"");
        core=Libv2ray.newCoreController(new CoreCallbackHandler(){
            public long startup(){return 0;}
            public long shutdown(){return 0;}
            public long onEmitStatus(long code,String text){return 0;}
        });
        if(uids.length()>0){
            ConnectivityManager cm=getSystemService(ConnectivityManager.class);
            core.registerProcessFinder((net,src,sp,dst,dp)->{
                try{
                    int proto=net.equals("tcp")?OsConstants.IPPROTO_TCP:OsConstants.IPPROTO_UDP;
                    InetSocketAddress local=new InetSocketAddress(InetAddress.getByName(src),(int)sp);
                    InetSocketAddress remote=new InetSocketAddress(InetAddress.getByName(dst),(int)dp);
                    return cm.getConnectionOwnerUid(proto,local,remote);
                }catch(Exception ignored){return -1;}
            });
        }
        tun=builder.establish();
        if(tun==null)throw new IOException("Требуется разрешение Android VPN");
        core.startLoop(config,tun.getFd());
    }
    public void onRevoke(){stopSelf();}
    public void onDestroy(){
        worker.execute(()->{
            try{if(core!=null)core.stopLoop();}catch(Exception ignored){}
            finally{
                if(core!=null)core.registerProcessFinder(null);
                if(tun!=null)try{tun.close();}catch(IOException ignored){}
                if(!failed)status="Отключено";
                active=false;
            }
        });
        worker.shutdown();stopForeground(STOP_FOREGROUND_REMOVE);super.onDestroy();
    }
}
