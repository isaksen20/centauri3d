package no.centauri3d.app;

import android.app.AlertDialog;
import android.content.Context;
import android.text.InputType;
import android.widget.ArrayAdapter;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.Spinner;
import android.widget.TextView;
import java.util.function.Consumer;
import org.json.JSONObject;

final class SlicePrintSettings {
    private static final String[] PATTERNS={"","rectilinear","grid","triangles","cubic","gyroid","honeycomb","lightning","adaptivecubic","crosshatch"};
    private static final int[] PATTERN_LABELS={R.string.slicer_use_profile,R.string.slicer_pattern_lines,R.string.slicer_pattern_grid,
            R.string.slicer_pattern_triangles,R.string.slicer_pattern_cubic,R.string.slicer_pattern_gyroid,R.string.slicer_pattern_honeycomb,
            R.string.slicer_pattern_lightning,R.string.slicer_pattern_adaptive,R.string.slicer_pattern_crosshatch};
    private static final String[] NUMBER_KEYS={"walls","top","bottom","infill"};
    private static final int[] NUMBER_LABELS={R.string.slicer_walls,R.string.slicer_top_layers,R.string.slicer_bottom_layers,R.string.slicer_infill};

    private final Context context;
    private final LinearLayout fields;

    private SlicePrintSettings(Context context) {
        this.context=context;
        fields=new LinearLayout(context);
        fields.setOrientation(LinearLayout.VERTICAL);
        int pad=(int)(20*context.getResources().getDisplayMetrics().density);
        fields.setPadding(pad,pad/2,pad,pad);
    }

    static void open(Context context,String saved,Consumer<String> save) {
        JSONObject config;
        try { config=new JSONObject(saved); } catch (Exception error) { config=new JSONObject(); }
        new SlicePrintSettings(context).show(config,save);
    }

    private void show(JSONObject saved,Consumer<String> save) {
        int[] choices={R.string.slicer_use_profile,R.string.slicer_setting_off,R.string.slicer_setting_on};
        Spinner support=spinner(R.string.slicer_support,choices,toggleSelection(saved,"support"));
        Spinner brim=spinner(R.string.slicer_brim,choices,toggleSelection(saved,"brim"));
        EditText[] numbers=new EditText[NUMBER_KEYS.length];
        for (int i=0;i<numbers.length;i++) {
            label(NUMBER_LABELS[i]);
            EditText input=new EditText(context);
            input.setSingleLine(true);
            input.setInputType(InputType.TYPE_CLASS_NUMBER);
            input.setHint(R.string.slicer_use_profile);
            if (saved.has(NUMBER_KEYS[i])) input.setText(saved.optString(NUMBER_KEYS[i]));
            fields.addView(input);
            numbers[i]=input;
        }
        int selected=0;
        for (int i=1;i<PATTERNS.length;i++) if (PATTERNS[i].equals(saved.optString("pattern"))) selected=i;
        Spinner pattern=spinner(R.string.slicer_pattern,PATTERN_LABELS,selected);

        ScrollView scroll=new ScrollView(context);
        scroll.addView(fields);
        AlertDialog dialog=new AlertDialog.Builder(context).setTitle(R.string.slicer_print_settings).setView(scroll)
                .setNegativeButton(android.R.string.cancel,null)
                .setNeutralButton(R.string.slicer_use_profile,(d,w) -> save.accept("{}"))
                .setPositiveButton(R.string.slicer_save_settings,null).create();
        dialog.show();
        dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener(v -> {
            JSONObject config=new JSONObject();
            try {
                if (support.getSelectedItemPosition()>0) config.put("support",support.getSelectedItemPosition()==2);
                if (brim.getSelectedItemPosition()>0) config.put("brim",brim.getSelectedItemPosition()==2);
                for (int i=0;i<numbers.length;i++) {
                    String value=numbers[i].getText().toString().trim();
                    if (value.isEmpty()) continue;
                    int max=i==3?100:50;
                    int number;
                    try { number=Integer.parseInt(value); } catch (NumberFormatException invalid) { number=-1; }
                    if (number<0 || number>max) {
                        numbers[i].setError(context.getString(R.string.slicer_allowed_range,max));
                        return;
                    }
                    config.put(NUMBER_KEYS[i],number);
                }
                if (pattern.getSelectedItemPosition()>0) config.put("pattern",PATTERNS[pattern.getSelectedItemPosition()]);
            } catch (org.json.JSONException invalid) { return; }
            save.accept(config.toString());
            dialog.dismiss();
        });
    }

    private int toggleSelection(JSONObject saved,String key) {
        if (!saved.has(key)) return 0;
        return saved.optBoolean(key)?2:1;
    }

    private void label(int title) {
        TextView label=new TextView(context);
        label.setText(title);
        fields.addView(label);
    }

    private Spinner spinner(int title,int[] options,int selection) {
        label(title);
        Spinner spinner=new Spinner(context);
        String[] names=new String[options.length];
        for (int i=0;i<options.length;i++) names[i]=context.getString(options[i]);
        ArrayAdapter<String> adapter=new ArrayAdapter<>(context,android.R.layout.simple_spinner_item,names);
        adapter.setDropDownViewResource(android.R.layout.simple_spinner_dropdown_item);
        spinner.setAdapter(adapter);
        spinner.setContentDescription(context.getString(title));
        spinner.setSelection(selection);
        fields.addView(spinner,new LinearLayout.LayoutParams(-1,(int)(48*context.getResources().getDisplayMetrics().density)));
        return spinner;
    }
}
