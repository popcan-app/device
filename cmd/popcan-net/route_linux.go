//go:build linux

package main

import (
	"errors"
	"net"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"
)

func families(ipv6 bool) []int {
	if ipv6 {
		return []int{unix.AF_INET, unix.AF_INET6}
	}
	return []int{unix.AF_INET}
}

func markRule(family int) *netlink.Rule {
	r := netlink.NewRule()
	mask := uint32(markBit)
	r.Family, r.Priority, r.Table, r.Mark, r.Mask = family, rulePref, routeTable, markBit, &mask
	return r
}

func localRoute(family int) (*netlink.Route, error) {
	lo, err := netlink.LinkByName("lo")
	if err != nil {
		return nil, err
	}
	dst := &net.IPNet{IP: net.IPv4zero.To4(), Mask: net.CIDRMask(0, 32)}
	if family == unix.AF_INET6 {
		dst = &net.IPNet{IP: net.IPv6zero, Mask: net.CIDRMask(0, 128)}
	}
	return &netlink.Route{Family: family, LinkIndex: lo.Attrs().Index, Dst: dst, Table: routeTable,
		Type: unix.RTN_LOCAL, Scope: netlink.SCOPE_HOST}, nil
}

func ourRules(family int) ([]netlink.Rule, error) {
	f := netlink.NewRule()
	f.Priority = rulePref
	return netlink.RuleListFiltered(family, f, netlink.RT_FILTER_PRIORITY)
}

func ensurePolicy(want bool, ipv6 bool) (bool, error) {
	changed := false
	var errs []error
	for _, fam := range []int{unix.AF_INET, unix.AF_INET6} {
		on := want && (fam == unix.AF_INET || ipv6)
		rules, err := ourRules(fam)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if on && len(rules) == 0 {
			if err := netlink.RuleAdd(markRule(fam)); err != nil {
				errs = append(errs, err)
			}
			changed = true
		}
		if !on {
			for i := range rules {
				if err := netlink.RuleDel(&rules[i]); err != nil {
					errs = append(errs, err)
				}
				changed = true
			}
		}
		rt, err := localRoute(fam)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		have, err := netlink.RouteListFiltered(fam, &netlink.Route{Table: routeTable}, netlink.RT_FILTER_TABLE)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if on && len(have) == 0 {
			if err := netlink.RouteReplace(rt); err != nil {
				errs = append(errs, err)
			}
			changed = true
		}
		if !on {
			for i := range have {
				if err := netlink.RouteDel(&have[i]); err != nil {
					errs = append(errs, err)
				}
				changed = true
			}
		}
	}
	return changed, errors.Join(errs...)
}
