package no.centauri3d.app;

import android.content.Context;
import android.content.SharedPreferences;
import android.content.res.Configuration;
import android.content.res.Resources;
import android.os.LocaleList;

import java.io.File;
import java.util.LinkedHashMap;
import java.util.Locale;
import java.util.Map;

final class AppLanguage {
    static final String SYSTEM="system";
    static final Map<String,String> choices=new LinkedHashMap<>();
    static {
        choices.put("nb","Norsk bokmål");
        choices.put("en","English");
        choices.put("de","Deutsch");
        choices.put("es","Español");
        choices.put("sv","Svenska");
        choices.put("da","Dansk");
        choices.put("fi","Suomi");
        choices.put("is","Íslenska");
        choices.put("pt","Português");
        choices.put("zh-Hans","中文（简体）");
        choices.put("ja","日本語");
        choices.put("fr","Français");
    }

    private AppLanguage() {}

    private static SharedPreferences preferences(Context context) {
        return context.getSharedPreferences("language",Context.MODE_PRIVATE);
    }

    static String systemTag() {
        LocaleList locales=Resources.getSystem().getConfiguration().getLocales();
        return locales.isEmpty()?"en":locales.get(0).toLanguageTag();
    }

    static String resolve(String tag) {
        String language=Locale.forLanguageTag(tag).getLanguage();
        if ("no".equals(language)||"nn".equals(language)) return "nb";
        if ("zh".equals(language)) return "zh-Hans";
        return choices.containsKey(language)?language:"en";
    }

    static String choice(Context context) { return preferences(context).getString("choice",SYSTEM); }

    static String current(Context context) {
        String choice=choice(context);
        return resolve(SYSTEM.equals(choice)?systemTag():choice);
    }

    static Context wrap(Context base) { return wrap(base,current(base)); }

    static Context wrap(Context base,String tag) {
        Locale locale=Locale.forLanguageTag(tag);
        Configuration config=new Configuration(base.getResources().getConfiguration());
        config.setLocales(new LocaleList(locale));
        config.setLayoutDirection(locale);
        return base.createConfigurationContext(config);
    }

    static boolean firstRun(Context context) {
        SharedPreferences prefs=preferences(context);
        if (prefs.getBoolean("completed",false)) return false;
        boolean existing=!context.getSharedPreferences("centauri3d",Context.MODE_PRIVATE).getAll().isEmpty()
                || new File(context.getFilesDir(),"printers.json").isFile();
        if (existing) prefs.edit().putBoolean("completed",true).apply();
        return !existing;
    }

    static boolean save(Context context,String tag) {
        if (!SYSTEM.equals(tag) && !choices.containsKey(tag)) return false;
        return preferences(context).edit().putString("choice",tag).putBoolean("completed",true).commit();
    }
}
