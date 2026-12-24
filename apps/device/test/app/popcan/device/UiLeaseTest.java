package app.popcan.device;

import java.util.List;

public final class UiLeaseTest {
    private static int failures;

    private static void check(String what, Object got, Object want) {
        if (got == null ? want != null : !got.equals(want)) {
            failures++;
            System.out.println("FAIL " + what + ": got " + got + ", want " + want);
        }
    }

    public static void main(String[] args) {
        UiLease l = new UiLease();
        check("empty has no deadline", l.next(), -1L);
        check("empty expires nothing", l.expire(1000), List.of());
        l.renew(0, 1000);
        l.renew(2, 5000);
        check("next is the earliest", l.next(), 1000 + UiLease.LEASE_MS);
        check("nothing before the lease ends", l.expire(1000 + UiLease.LEASE_MS - 1), List.of());
        l.renew(0, 20000);
        check("a renewal moves the deadline", l.next(), 5000 + UiLease.LEASE_MS);
        check("the stale display goes", l.expire(5000 + UiLease.LEASE_MS), List.of(2));
        check("the renewed display stays", l.next(), 20000 + UiLease.LEASE_MS);
        check("it goes once its lease ends", l.expire(20000 + UiLease.LEASE_MS), List.of(0));
        check("expired twice is nothing", l.expire(Long.MAX_VALUE), List.of());
        l.renew(1, 0);
        l.renew(3, 0);
        l.drop(1);
        check("dropped displays never expire", l.expire(UiLease.LEASE_MS), List.of(3));
        check("all gone", l.next(), -1L);
        l.renew(-1, 0);
        l.renew(4, 1000);
        check("the held displays", l.displays(), List.of(-1, 4));
        check("held", l.has(-1), true);
        l.expire(UiLease.LEASE_MS);
        check("held no more", l.has(-1), false);
        l.clear();
        check("cleared", l.next(), -1L);
        if (failures > 0) {
            System.out.println(failures + " failures");
            System.exit(1);
        }
        System.out.println("UiLeaseTest ok");
    }
}
