package no.centauri3d.app;

final class PrintMonitorState {
    String jobId="", filename="", lastAlert="";
    boolean tracking, sawCompletion;
    int progress=-1;
    int idleSamples;

    int update(String state, String outcome, String id, String file, double percentage, String warning,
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
                return notifyOnce(R.string.utskrift_fullfort,"");
            }
            return 0;
        }
        if (outcome.equals("cancelled")) {
            boolean stopped=tracking && sameJob;
            tracking=false;
            progress=-1;
            return stopped?notifyOnce(R.string.utskrift_avbrutt,warning):0;
        }
        if (state.equals("paused")) {
            return notifyOnce(runout?R.string.tomt_for_filament_utskrift_pa_pause:R.string.utskrift_pa_pause,warning);
        }
        if (state.equals("error") || outcome.equals("error") || !warning.isEmpty()) {
            return notifyOnce(R.string.skriverfeil,warning);
        }
        if (state.equals("idle") && tracking && ++idleSamples>=4) {
            tracking=false;
            progress=-1;
            return notifyOnce(R.string.print_ended,warning);
        }
        if (!tracking && state.equals("idle")) progress=-1;
        lastAlert="";
        return 0;
    }

    private int notifyOnce(int title, String details) {
        String key=title+"\n"+details;
        if (key.equals(lastAlert)) return 0;
        lastAlert=key;
        return title;
    }
}
