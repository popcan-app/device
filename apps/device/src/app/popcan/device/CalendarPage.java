package app.popcan.device;

/** The limits of what one answer of calendar.accounts and calendar.events holds, whatever apps have written into their calendars. */
final class CalendarPage {
    static final int CALENDARS = 200;
    static final int NAME = 256;
    static final int TITLE = 1000;
    static final int NOTE = 4000;
    static final int CHARS = 512 * 1024;

    private final int limit;
    private int items, chars;

    CalendarPage(int limit) {
        this.limit = limit;
    }

    /** Whether one more item fits. The first one always does, so that a reader gets on. */
    boolean take(int length) {
        if (items == limit || items > 0 && chars + length > CHARS) return false;
        items++;
        chars += length;
        return true;
    }

    static String cut(String s, int max) {
        if (s == null || s.length() <= max) return s;
        return s.substring(0, Character.isHighSurrogate(s.charAt(max - 1)) ? max - 1 : max);
    }
}
