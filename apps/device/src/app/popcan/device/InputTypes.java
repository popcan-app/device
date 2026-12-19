package app.popcan.device;

final class InputTypes {
    private static final int CLASS = 0x0f, VARIATION = 0xff0;
    private static final int TEXT = 1, NUMBER = 2, PHONE = 3, DATETIME = 4;
    private static final int MULTI_LINE = 0x20000, NUMBER_DECIMAL = 0x2000;
    private static final String[] TEXT_VARIATIONS = {
        "text", "uri", "email", "emailSubject", "shortMessage", "longMessage", "personName", "postalAddress",
        "password", "visiblePassword", "text", "filter", "phonetic", "email", "password",
    };

    private InputTypes() {}

    static String name(int type) {
        int v = (type & VARIATION) >> 4;
        switch (type & CLASS) {
            case TEXT:
                return v < TEXT_VARIATIONS.length ? TEXT_VARIATIONS[v] : "text";
            case NUMBER:
                if (v == 1) return "numberPassword";
                return (type & NUMBER_DECIMAL) != 0 ? "decimal" : "number";
            case PHONE:
                return "phone";
            case DATETIME:
                return v == 1 ? "date" : v == 2 ? "time" : "datetime";
            default:
                return null;
        }
    }

    static boolean multiLine(int type) {
        return (type & CLASS) == TEXT && (type & MULTI_LINE) != 0;
    }

    static boolean secret(int type) {
        String n = name(type);
        return "password".equals(n) || "numberPassword".equals(n) || "visiblePassword".equals(n);
    }
}
