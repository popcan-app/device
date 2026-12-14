package main

import (
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	popid "github.com/popcan-app/device/proto/identity"
)

const (
	productProp = "/system/product/etc/build.prop"
	identityDir = "/dev/.popcan-identity"
)

var partitions = []string{"system", "system_ext", "product", "vendor", "odm", "vendor_dlkm", "odm_dlkm", "system_dlkm"}

func identity(env []string, args []string) (map[string]string, []string, error) {
	return popid.Parse(env, args)
}

func identityProps(vals map[string]string, release, buildID string) []string {
	if vals["build_id"] == "" {
		vals["build_id"] = buildID
	}
	if vals["device_name"] == "" {
		vals["device_name"] = vals["model"]
	}
	if vals["board"] == "" {
		vals["board"] = vals["device"]
	}
	fp := vals["fingerprint"]
	if fp == "" {
		fp = fmt.Sprintf("%s/%s/%s:%s/%s/%s:%s/%s", vals["brand"], vals["product"], vals["device"], release,
			vals["build_id"], vals["incremental"], vals["build_type"], vals["build_tags"])
	}
	flavor := vals["product"] + "-" + vals["build_type"]
	desc := fmt.Sprintf("%s %s %s %s %s", flavor, release, vals["build_id"], vals["incremental"], vals["build_tags"])
	var p []string
	add := func(k, v string) { p = append(p, k+"="+v) }
	for _, f := range []struct{ prop, key string }{
		{"brand", "brand"}, {"device", "device"}, {"manufacturer", "manufacturer"}, {"model", "model"}, {"name", "product"},
	} {
		add("ro.product."+f.prop, vals[f.key])
		for _, part := range partitions {
			add("ro.product."+part+"."+f.prop, vals[f.key])
		}
	}
	add("ro.product.board", vals["board"])
	add("ro.build.product", vals["device"])
	add("ro.build.id", vals["build_id"])
	add("ro.build.display.id", vals["build_id"]+" "+vals["build_tags"])
	add("ro.build.flavor", flavor)
	add("ro.build.description", desc)
	add("ro.build.user", vals["build_user"])
	add("ro.build.host", vals["build_host"])
	add("ro.build.fingerprint", fp)
	add("ro.build.version.incremental", vals["incremental"])
	add("ro.build.type", vals["build_type"])
	add("ro.build.tags", vals["build_tags"])
	for _, part := range append(slices.Clone(partitions), "bootimage") {
		add("ro."+part+".build.fingerprint", fp)
		add("ro."+part+".build.id", vals["build_id"])
		add("ro."+part+".build.version.incremental", vals["incremental"])
		add("ro."+part+".build.type", vals["build_type"])
		add("ro."+part+".build.tags", vals["build_tags"])
	}
	add("ro.popcan.device_name", vals["device_name"])
	add("bluetooth.device.default_name", vals["device_name"])
	add("ro.popcan.wifi_ssid", vals["wifi_ssid"])
	if vals["max_clones"] != "" {
		add("ro.popcan.max_clones", vals["max_clones"])
	}
	if vals["wifi_mac"] != "" {
		add("ro.popcan.wifi_mac", vals["wifi_mac"])
	}
	if vals["bt_mac"] != "" {
		add("ro.popcan.bt_mac", vals["bt_mac"])
		add("persist.service.bdroid.bdaddr", vals["bt_mac"])
	}
	return p
}

func readProp(file, key string) string {
	b, err := os.ReadFile(file)
	if err != nil {
		return ""
	}
	for line := range strings.SplitSeq(string(b), "\n") {
		if v, ok := strings.CutPrefix(line, key+"="); ok {
			return v
		}
	}
	return ""
}

// serialArg passes the serial number as androidboot.serialno; without one
// the device keeps a random serial in /data across boots.
func serialArg(vals map[string]string, dataDir string) string {
	s := vals["serial"]
	if s == "" {
		file := filepath.Join(dataDir, ".popcan-serial")
		if b, err := os.ReadFile(file); err == nil && popid.ValidCodename(string(b)) {
			s = string(b)
		} else {
			b := make([]byte, 6)
			_, _ = rand.Read(b)
			s = fmt.Sprintf("%X", b)
			_ = os.WriteFile(file, []byte(s), 0o600)
		}
	}
	return "androidboot.serialno=" + s
}
