package app.popcan.device;

import java.util.List;

public final class StoreSignersTest {
    public static void main(String[] args) {
        StoreSigners a = signers(List.of("a")), b = signers(List.of("b")), none = signers(List.of());
        StoreSigners rotated = new StoreSigners(List.of("b"), List.of("a", "b")), two = signers(List.of("a", "b"));

        check(a.known(List.of("x", "a")), "a certificate Play names");
        check(!a.known(List.of("b")) && !a.known(List.of()), "a stranger, or Play says nothing");
        check(rotated.known(List.of("a")) && rotated.known(List.of("b")) && !rotated.known(List.of("c")), "Play may name the old or the new key");
        check(two.known(List.of("a", "b", "c")) && !two.known(List.of("a")), "every one of several signers");
        check(!none.known(List.of("a")) && !none.known(List.of()), "unsigned");

        check(a.replaces(a) && !b.replaces(a), "the same signer only");
        check(rotated.replaces(a) && rotated.replaces(b) && rotated.replaces(rotated), "a rotated key proves the old one");
        check(!a.replaces(rotated) && b.replaces(rotated), "no way back to the old key");
        check(two.replaces(two) && !two.replaces(a) && !a.replaces(two), "several signers never change");
        check(!none.replaces(a) && !a.replaces(none) && !none.replaces(none), "unknown means no");
    }

    private static StoreSigners signers(List<String> current) {
        return new StoreSigners(current, List.of());
    }

    private static void check(boolean cond, String msg) {
        if (!cond) throw new AssertionError(msg);
    }
}
