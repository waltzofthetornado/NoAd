package com.noad.app;

import android.app.Activity;
import android.content.Intent;
import android.os.Bundle;
import android.view.Gravity;
import android.view.View;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;
import org.json.JSONObject;
import java.io.OutputStream;
import java.nio.charset.StandardCharsets;
import java.text.SimpleDateFormat;
import java.util.Date;
import java.util.Locale;

/** Local, consent-based NoAd diagnostic report. It never includes API keys or rule logs. */
public final class DiagnosticsActivity extends Activity {
    private TextView output;
    private JSONObject last;
    @Override public void onCreate(Bundle state) {
        super.onCreate(state); Ui.applySystemBars(this);
        LinearLayout root=new LinearLayout(this); root.setOrientation(LinearLayout.VERTICAL);
        root.setPadding(Ui.dp(this,16),Ui.dp(this,16),Ui.dp(this,16),Ui.dp(this,16));
        TextView title=Ui.text(this,"运行状态与诊断",22,R.color.label,Ui.semibold(this)); root.addView(title);
        output=Ui.text(this,"正在读取状态…",14,R.color.label,Ui.regular(this)); output.setTextIsSelectable(true);
        ScrollView scroll=new ScrollView(this); scroll.addView(output); root.addView(scroll,new LinearLayout.LayoutParams(-1,0,1));
        LinearLayout actions=new LinearLayout(this); actions.setGravity(Gravity.END|Gravity.CENTER_VERTICAL);
        TextView refresh=Ui.textButton(this,"重新检查",v->load()); TextView export=Ui.textButton(this,"导出脱敏报告",v->exportReport());
        actions.addView(refresh);actions.addView(export);root.addView(actions);setContentView(root);load();
    }
    private void load(){ NoadModule.fetchStatus((json,error)->{ if(isFinishing())return; if(json==null){output.setText("读取失败：\n"+error);return;} last=json; output.setText(format(json)); }); }
    private String format(JSONObject o){
        JSONObject r=o.optJSONObject("runtime"),h=o.optJSONObject("hosts"),s=o.optJSONObject("stats");
        StringBuilder b=new StringBuilder(); b.append("模块版本：").append(o.optString("module_version","未知"));
        b.append("\n模块：").append(o.optBoolean("module_found",false)?"已找到":"未找到");
        b.append("\n后台服务：").append(o.optBoolean("daemon_running",false)?"运行中":"未运行");
        b.append("\nHosts 挂载：").append(value(r,"hosts_error").isEmpty()?"未报告异常":value(r,"hosts_error"));
        b.append("\nDNS：").append(bool(r,"dns_active")).append("\n防火墙重定向：").append(bool(r,"firewall_ok"));
        b.append("\nHosts 规则：").append(h==null?0:h.optInt("count",0));
        if(s!=null){JSONObject t=s.optJSONObject("today");if(t!=null)b.append("\n今日查询/拦截：").append(t.optLong("dns_queries",0)).append(" / ").append(t.optLong("dns_blocked",0));}
        b.append("\n\n原始错误（不含日志）："); String[] keys={"hosts_error","dns_error","firewall_error","app_exclude_error"};for(String k:keys){String x=value(r,k);if(!x.isEmpty())b.append("\n• ").append(x);}return b.toString();
    }
    private static String value(JSONObject o,String k){return o==null?"":o.optString(k,"");} private static boolean bool(JSONObject o,String k){return o!=null&&o.optBoolean(k,false);}
    private void exportReport(){if(last==null)return;Intent i=new Intent(Intent.ACTION_CREATE_DOCUMENT);i.setType("text/plain");i.putExtra(Intent.EXTRA_TITLE,"NoAd-diagnostic-"+new SimpleDateFormat("yyyyMMdd-HHmmss",Locale.US).format(new Date())+".txt");startActivityForResult(i,7);}
    @Override protected void onActivityResult(int r,int c,Intent d){super.onActivityResult(r,c,d);if(r==7&&c==RESULT_OK&&d!=null)try(OutputStream out=getContentResolver().openOutputStream(d.getData())){out.write(format(last).getBytes(StandardCharsets.UTF_8));}catch(Exception e){output.append("\n导出失败："+e);}}
}
