package no.centauri3d.app;

final class PrintMonitorState {
    String jobId="", filename="", lastAlert="";
    boolean tracking, sawCompletion;
    int progress=-1;
    int idleSamples;

    String update(String state, String outcome, String id, String file, double percentage, String warning,
                  boolean runout, boolean inferCompletion) {
        boolean running=state.equals("printing") || state.equals("paused");
        boolean sameJob=(id.isEmpty() || jobId.isEmpty() || id.equals(jobId))
                && (file.isEmpty() || filename.isEmpty() || file.equals(filename));
        if (running && !outcome.equals("cancelled") && !outcome.equals("complete")) {
            if (!tracking || !sameJob) {
                jobId=id;
                filename=file;
                progress=-1;
                sawCompletion=false;
                lastAlert="";
            }
            if (!id.isEmpty()) jobId=id;
            if (!file.isEmpty()) filename=file;
            tracking=true;
            sameJob=true;
            idleSamples=0;
        }
        if (tracking && sameJob && Double.isFinite(percentage) && (running || percentage>0)) {
            progress=(int)Math.round(Math.max(0,Math.min(100,percentage)));
            sawCompletion|=percentage>=100;
        }
        if (outcome.equals("complete") || (inferCompletion && tracking && sameJob && state.equals("idle") && outcome.isEmpty() && sawCompletion)) {
            boolean finished=tracking && sameJob;
            tracking=false;
            if (finished) {
                progress=100;
                return notifyOnce("Utskrift fullført","");
            }
            return "";
        }
        if (outcome.equals("cancelled")) {
            tracking=false;
            progress=-1;
            return "";
        }
        if (state.equals("paused")) {
            return notifyOnce(runout?"Tomt for filament – utskrift på pause":"Utskrift på pause",warning);
        }
        if (state.equals("error") || outcome.equals("error") || !warning.isEmpty()) {
            return notifyOnce("Skriverfeil",warning);
        }
        if (state.equals("idle") && tracking && ++idleSamples>=4) {
            tracking=false;
            progress=-1;
        }
        if (!tracking && state.equals("idle")) progress=-1;
        lastAlert="";
        return "";
    }

    private String notifyOnce(String title, String details) {
        String key=title+"\n"+details;
        if (key.equals(lastAlert)) return "";
        lastAlert=key;
        return title;
    }
}
