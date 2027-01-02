package com.noad.app;

import android.app.Activity;
import android.app.AlertDialog;
import android.text.InputType;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.TextView;

final class RuleTrace {
    static void open(Activity a, String prefill) {
        LinearLayout panel = new LinearLayout(a);
        panel.setOrientation(LinearLayout.VERTICAL);
        int p = Ui.dp(a, 20);
        panel.setPadding(p, p/2, p, 0);
        EditText input = new EditText(a);
        input.setSingleLine(true);
        input.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_URI);
        input.setHint("例如 ads.example.org");
        input.setText(prefill);
        panel.addView(input);
        TextView info = new TextView(a);
        info.setText("只查本地规则，不访问网络。可从日志点击域名后查源。");
        panel.addView(info);
        AlertDialog dialog = new AlertDialog.Builder(a).setTitle("规则来源追踪").setView(panel)
                .setPositiveButton("查询", null).setNegativeButton("关闭", null).show();
        android.widget.Button button = dialog.getButton(AlertDialog.BUTTON_POSITIVE);
        button.setOnClickListener(v -> {
            String host = input.getText().toString().trim();
            if (!host.matches("[a-zA-Z0-9._-]{1,254}")) { input.setError("请输入域名，不含协议或路径"); return; }
            button.setEnabled(false); input.setEnabled(false); info.setText("正在比对本地规则…");
            NoadModule.trace(host, (result, error) -> {
                if (!dialog.isShowing() || a.isFinishing() || a.isDestroyed()) return;
                button.setEnabled(true); input.setEnabled(true);
                if (result == null || !result.optBoolean("ok")) {
                    info.setText(result != null ? result.optString("error") : "查询失败，请确认已重启并使用 1.6.2 模块。");
                    return;
                }
                dialog.dismiss();
                MaterialDialog.showAlert(a, "规则来源", result.optString("report"), "完成", null);
            });
        });
    }
}
