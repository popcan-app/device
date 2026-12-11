package app.popcan.device;

import java.util.function.BiPredicate;

final class FrameSize {
    private static final int STEP = 8;
    private static final double SEARCH = 0.95;

    private FrameSize() {}

    static int[] fit(int w, int h, BiPredicate<Integer, Integer> supported) {
        int longest = Math.max(w, h), shortest = Math.min(w, h);
        int[] best = null;
        double bestError = 0;
        int stop = 2 * STEP;
        for (int a = Math.max(stop, longest / STEP * STEP); a >= stop; a -= STEP) {
            double ideal = (double) a * shortest / longest;
            int b = Math.max(2 * STEP, (int) Math.round(ideal / STEP) * STEP);
            int cw = w >= h ? a : b, ch = w >= h ? b : a;
            if (!supported.test(cw, ch)) continue;
            double error = Math.abs(b / ideal - 1);
            if (best == null) stop = Math.max(stop, (int) (a * SEARCH));
            if (best == null || error < bestError) {
                best = new int[] {cw, ch};
                bestError = error;
            }
            if (error == 0) break;
        }
        return best;
    }
}
