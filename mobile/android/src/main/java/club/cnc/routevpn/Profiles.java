package club.cnc.routevpn;

import android.net.Uri;
import java.util.*;
import org.json.*;

// Stored together in the sealed settings. Never send the catalogue to the worker.
final class Profiles {
    static JSONObject open(JSONObject saved) throws JSONException {
        JSONObject data = new JSONObject(saved.toString());
        if (!data.has("Profiles")) {
            data.put("Profiles",new JSONArray());
            String raw = data.optString("Profile");
            if (!raw.isEmpty()) {
                put(data,null,data.optString("Name"),raw,true);
            }
            data.remove("Profile");
            data.remove("Name");
        }
        JSONArray entries = data.getJSONArray("Profiles");
        Set<String> ids = new HashSet<>();
        for (int i=0;i<entries.length();i++) {
            JSONObject item = entries.getJSONObject(i);
            String id = item.getString("ID");
            if (id.isEmpty() || !ids.add(id) || item.getString("Profile").isEmpty())
                throw new JSONException("Invalid profile");
        }
        if (entries.length()>0 && selected(data)==null)
            throw new JSONException("Invalid selection");
        return data;
    }

    static JSONObject find(JSONObject data,String id) {
        JSONArray entries = data.optJSONArray("Profiles");
        if (entries != null) for (int i=0;i<entries.length();i++) {
            JSONObject item = entries.optJSONObject(i);
            if (item != null && item.optString("ID").equals(id)) return item;
        }
        return null;
    }

    static JSONObject selected(JSONObject data) {
        return find(data,data.optString("Selected"));
    }

    static void select(JSONObject data,String id) throws JSONException {
        if (find(data,id)==null) throw new JSONException("Unknown profile");
        data.put("Selected",id);
    }

    // Start at the selected position, wrapping once. Old entries default to active.
    static List<String> active(JSONObject data) {
        JSONArray items = data.optJSONArray("Profiles");
        List<String> ids = new ArrayList<>();
        if (items==null) return ids;
        int start = 0;
        for (int i=0;i<items.length();i++) {
            if (items.optJSONObject(i).optString("ID").equals(data.optString("Selected"))) start = i;
        }
        for (int i=0;i<items.length();i++) {
            JSONObject item = items.optJSONObject((start+i)%items.length());
            if (!item.optBoolean("Disabled")) ids.add(item.optString("ID"));
        }
        return ids;
    }

    static String kind(String raw) {
        return raw.regionMatches(true,0,"vless://",0,8) ? "VLESS" : "WireGuard";
    }

    static String suggestion(String raw) {
        if (!kind(raw).equals("VLESS")) return "";
        String fragment = Uri.parse(raw).getFragment();
        if (fragment==null) return "";
        String name = fragment.replaceAll("[\\p{Cc}\\p{Cf}]"," ").trim();
        return name.length() <= 60 && !name.contains("://") ? name : "";
    }

    static String put(JSONObject data,String id,String name,String raw,boolean choose) throws JSONException {
        JSONArray entries = data.getJSONArray("Profiles");
        JSONObject item;
        if (id==null) {
            id = UUID.randomUUID().toString();
            item = new JSONObject().put("ID",id);
            entries.put(item);
        } else {
            item = find(data,id);
            if (item==null) throw new JSONException("Unknown profile");
        }
        if (name.isEmpty()) name = suggestion(raw);
        if (name.isEmpty()) {
            int i=1;
            Set<String> names = new HashSet<>();
            for (int j=0;j<entries.length();j++) names.add(entries.getJSONObject(j).optString("Name"));
            do { name=kind(raw)+" "+i++; } while (names.contains(name));
        }
        item.put("Name",name).put("Profile",raw);
        if (choose || entries.length()==1) select(data,id);
        return id;
    }

    static void remove(JSONObject data,String id) throws JSONException {
        JSONArray entries = data.getJSONArray("Profiles");
        for (int i=0;i<entries.length();i++) if (id.equals(entries.getJSONObject(i).getString("ID"))) {
            entries.remove(i);
            if (entries.length()==0) data.remove("Selected");
            else if (id.equals(data.optString("Selected"))) select(data,entries.getJSONObject(0).getString("ID"));
            return;
        }
        throw new JSONException("Unknown profile");
    }

    static JSONObject connection(JSONObject data,String id) throws JSONException {
        JSONObject item = find(data,id);
        if (item==null) throw new JSONException("Unknown profile");
        return new JSONObject().put("Profile",item.getString("Profile"))
                .put("Rules",data.optString("Rules")).put("AllowIPv6",data.optBoolean("AllowIPv6"));
    }
}
