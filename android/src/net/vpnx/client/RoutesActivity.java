package net.vpnx.client;

import android.app.*;
import android.content.*;
import android.content.pm.*;
import android.os.Bundle;
import android.widget.*;
import java.util.*;
import org.json.*;

public final class RoutesActivity extends Activity {
    private final TreeMap<String,String> labels=new TreeMap<>();
    private Set<String> selected;
    private Button applications;
    private EditText sites;
    private TextView error;
    private SharedPreferences prefs;
    public void onCreate(Bundle state){
        super.onCreate(state);prefs=getSharedPreferences("vpn",MODE_PRIVATE);
        selected=new HashSet<>(prefs.getStringSet("apps",Collections.emptySet()));
        LinearLayout body=new LinearLayout(this);body.setOrientation(LinearLayout.VERTICAL);
        int p=(int)(20*getResources().getDisplayMetrics().density);body.setPadding(p,p,p,p);
        ScrollView scroll=new ScrollView(this);scroll.addView(body);setContentView(scroll);
        TextView title=new TextView(this);title.setTextSize(24);title.setText("Раздельный туннель");body.addView(title);
        TextView info=new TextView(this);info.setText("Через VPN идут выбранные приложения и указанные сайты во всех остальных. Оба списка пусты — весь трафик через VPN.");body.addView(info);
        applications=new Button(this);body.addView(applications);count();
        PackageManager pm=getPackageManager();
        for(ResolveInfo r:pm.queryIntentActivities(new Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_LAUNCHER),0)){
            String name=r.activityInfo.packageName;
            if(!name.equals(getPackageName()))labels.put(name,r.loadLabel(pm)+"\n"+name);
        }
        // Keep removed packages visible so users can clear stale rules.
        for(String name:selected)if(!labels.containsKey(name))labels.put(name,name);
        applications.setOnClickListener(v->pickApps());
        TextView label=new TextView(this);label.setText("Домены с поддоменами, по одному на строку");body.addView(label);
        sites=new EditText(this);sites.setMinLines(3);sites.setHint("example.org");sites.setText(prefs.getString("sites",""));body.addView(sites);
        Button save=new Button(this);save.setText("Сохранить");body.addView(save);save.setOnClickListener(v->save());
        error=new TextView(this);body.addView(error);
    }
    private void count(){applications.setText("Выбрать приложения ("+selected.size()+")");}
    private void pickApps(){
        String[] names=labels.keySet().toArray(new String[0]);String[] items=new String[names.length];
        boolean[] checked=new boolean[names.length];
        for(int i=0;i<names.length;i++){items[i]=labels.get(names[i]);checked[i]=selected.contains(names[i]);}
        new AlertDialog.Builder(this).setTitle("Приложения через VPN").setMultiChoiceItems(items,checked,(d,i,on)->checked[i]=on)
            .setPositiveButton("Готово",(d,w)->{selected.clear();for(int i=0;i<names.length;i++)if(checked[i])selected.add(names[i]);count();})
            .setNegativeButton("Отмена",null).show();
    }
    static JSONArray domains(String raw){
        JSONArray a=new JSONArray();
        for(String s:raw.split("[,;\\s]+"))if(!s.isEmpty())a.put(s);
        return a;
    }
    private void save(){
        String raw=sites.getText().toString().trim();
        try(Helper helper=new Helper(this)){
            helper.request(new JSONObject().put("mode","validate").put("rules",new JSONObject().put("sites",domains(raw))),null);
            prefs.edit().putStringSet("apps",new HashSet<>(selected)).putString("sites",raw).apply();
            setResult(RESULT_OK);finish();
        }catch(Exception e){error.setText(e.getMessage());}
    }
}
