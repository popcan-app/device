package app.popcan.probe;

import android.media.AudioAttributes;
import android.media.AudioFormat;
import android.media.AudioTrack;
import android.util.Log;

final class Tone {
    private Tone() {}

    static void play(String id, double freq, int seconds, String usage, String capture) {
        new Thread(() -> {
            int rate = 48000;
            AudioAttributes.Builder a = new AudioAttributes.Builder().setUsage(usage(usage));
            if ("none".equals(capture)) a.setAllowedCapturePolicy(AudioAttributes.ALLOW_CAPTURE_BY_NONE);
            else if ("system".equals(capture)) a.setAllowedCapturePolicy(AudioAttributes.ALLOW_CAPTURE_BY_SYSTEM);
            AudioTrack t = new AudioTrack.Builder().setAudioAttributes(a.build())
                    .setAudioFormat(new AudioFormat.Builder().setSampleRate(rate).setChannelMask(AudioFormat.CHANNEL_OUT_MONO)
                            .setEncoding(AudioFormat.ENCODING_PCM_16BIT).build())
                    .setTransferMode(AudioTrack.MODE_STREAM).build();
            short[] buf = new short[rate / 50];
            long n = 0;
            t.play();
            Log.i("PopcanProbe", "PROBE tone " + id + " started");
            for (long end = (long) rate * seconds; n < end;) {
                for (int i = 0; i < buf.length; i++, n++) buf[i] = (short) (0.5 * Short.MAX_VALUE * Math.sin(2 * Math.PI * freq * n / rate));
                t.write(buf, 0, buf.length);
            }
            t.stop();
            t.release();
            Log.i("PopcanProbe", "PROBE tone " + id + " done");
        }, "probe-tone").start();
    }

    private static int usage(String u) {
        if (u == null) return AudioAttributes.USAGE_MEDIA;
        switch (u) {
            case "game":
                return AudioAttributes.USAGE_GAME;
            case "alarm":
                return AudioAttributes.USAGE_ALARM;
            case "notification":
                return AudioAttributes.USAGE_NOTIFICATION;
            case "call":
                return AudioAttributes.USAGE_VOICE_COMMUNICATION;
            default:
                return AudioAttributes.USAGE_MEDIA;
        }
    }
}
