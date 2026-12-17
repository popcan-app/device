package app.popcan.device;

final class ServicesWord {
    static final ServicesWord OFF = new ServicesWord(false, false);

    final boolean microg, store;

    ServicesWord(boolean microg, boolean store) {
        this.microg = microg;
        this.store = store;
    }

    static ServicesWord parse(String text) {
        boolean microg = false, store = false;
        for (String line : text.split("\n")) {
            if (line.equals("microg=1")) microg = true;
            if (line.equals("store=1")) store = true;
        }
        return new ServicesWord(microg, store);
    }

    String text() {
        return "microg=" + (microg ? 1 : 0) + "\nstore=" + (store ? 1 : 0) + "\n";
    }

    ServicesWord with(Boolean microg, Boolean store) {
        return new ServicesWord(microg == null ? this.microg : microg, store == null ? this.store : store);
    }

    ServicesWord and(ServicesWord other) {
        return new ServicesWord(microg && other.microg, store && other.store);
    }

    @Override
    public boolean equals(Object o) {
        return o instanceof ServicesWord && ((ServicesWord) o).microg == microg && ((ServicesWord) o).store == store;
    }

    @Override
    public int hashCode() {
        return (microg ? 2 : 0) + (store ? 1 : 0);
    }
}
