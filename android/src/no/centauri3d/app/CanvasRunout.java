package no.centauri3d.app;

import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import org.json.JSONArray;
import org.json.JSONObject;

final class CanvasRunout {
    private static final long MATCH_WINDOW=15_000;

    static final class Slot {
        final int unit,tray;
        Slot(int unit,int tray) { this.unit=unit; this.tray=tray; }
        int key() { return unit*256+tray; }
    }

    private final Map<Integer,Boolean> occupied=new LinkedHashMap<>();
    private final Map<Integer,Long> emptied=new LinkedHashMap<>();
    private int lastActive=-1;
    private long lastSample=-1;

    List<Slot> sample(JSONObject canvas,long now) {
        List<Slot> changes=new ArrayList<>();
        if (canvas==null) return changes;
        JSONArray units=canvas.optJSONArray("canvas_list");
        if (units==null) return changes;
        Map<Integer,Boolean> next=new LinkedHashMap<>();
        if (lastSample>=0 && now-lastSample>MATCH_WINDOW) {
            lastActive=-1;
            occupied.clear();
            emptied.clear();
        }
        for (int i=0;i<units.length();i++) {
            JSONObject unit=units.optJSONObject(i);
            if (unit==null || !(unit.optBoolean("connected") || unit.optInt("connected")==1)) continue;
            int unitId=unit.optInt("canvas_id",-1);
            JSONArray trays=unit.optJSONArray("tray_list");
            if (!valid(unitId) || trays==null) continue;
            for (int j=0;j<trays.length();j++) {
                JSONObject tray=trays.optJSONObject(j);
                if (tray==null) continue;
                int trayId=tray.optInt("tray_id",-1), state=tray.optInt("status",-1);
                if (!valid(trayId) || state<0) continue;
                Slot slot=new Slot(unitId,trayId);
                int key=slot.key();
                next.put(key,state>0);
                if (state>0) emptied.remove(key);
                else if (Boolean.TRUE.equals(occupied.get(key))) {
                    emptied.put(key,now);
                    changes.add(slot);
                }
            }
        }
        occupied.clear();
        occupied.putAll(next);
        emptied.entrySet().removeIf(entry -> now-entry.getValue()>MATCH_WINDOW || !occupied.containsKey(entry.getKey()));
        int unit=canvas.optInt("active_canvas_id",-1),tray=canvas.optInt("active_tray_id",-1);
        if (valid(unit) && valid(tray)) lastActive=new Slot(unit,tray).key();
        if (!occupied.containsKey(lastActive)) lastActive=-1;
        lastSample=now;
        return changes;
    }

    Slot pauseCause(boolean confirmedRunout,long now) {
        if (lastSample<0 || now-lastSample>MATCH_WINDOW) return null;
        if (lastActive>=0) {
            Long change=emptied.get(lastActive);
            if (Boolean.FALSE.equals(occupied.get(lastActive)) &&
                    (confirmedRunout || (change!=null && now-change<=MATCH_WINDOW))) return fromKey(lastActive);
            if (!confirmedRunout) return null;
        }
        Slot only=null;
        for (Map.Entry<Integer,Long> entry:emptied.entrySet()) {
            if (now-entry.getValue()>MATCH_WINDOW) continue;
            if (only!=null) return null;
            only=fromKey(entry.getKey());
        }
        return only;
    }

    private static Slot fromKey(int key) { return new Slot(key/256,key%256); }
    private static boolean valid(int id) { return id>=0 && id<256; }
}
