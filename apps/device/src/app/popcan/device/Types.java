package app.popcan.device;

enum Types {
    PHONE("home", "mobile", "work", "fax_work", "fax_home", "pager", "other", "callback", "car", "company_main", "isdn",
            "main", "other_fax", "radio", "telex", "tty_tdd", "work_mobile", "work_pager", "assistant", "mms"),
    EMAIL("home", "work", "other", "mobile"),
    POSTAL("home", "work", "other");

    private final String[] names;

    Types(String... names) {
        this.names = names;
    }

    int code(String name) throws Server.Failure {
        for (int i = 0; i < names.length; i++) {
            if (names[i].equals(name)) return i + 1;
        }
        throw new Server.Failure("bad_params", "unknown type " + name);
    }

    String label(int code) {
        return code >= 1 && code <= names.length ? names[code - 1] : "other";
    }
}
