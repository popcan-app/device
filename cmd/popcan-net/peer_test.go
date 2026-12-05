package main

import "testing"

const packagesList = `com.android.shell 2000 0 /data/user_de/0/com.android.shell platform:privapp:targetSdkVersion=36 3002,3003,3001
app.popcan.device 10071 0 /data/user/0/app.popcan.device platform:privapp:targetSdkVersion=36 3003
com.example.evil 10150 1 /data/user/0/com.example.evil default:targetSdkVersion=34 3003
`

func TestAllowedPeer(t *testing.T) {
	tests := []struct {
		name string
		uid  uint32
		list string
		want bool
	}{
		{"root", 0, "", true},
		{"system app", 10071, packagesList, true},
		{"other app", 10150, packagesList, false},
		{"shell", 2000, packagesList, false},
		{"system", 1000, packagesList, false},
		{"system app without list", 10071, "", false},
		{"prefix of the package name", 10072, "app.popcan.device.x 10072 0 /x default 3003\n", false},
		{"uid not a number", 10071, "app.popcan.device 1007l 0 /x default\n", false},
		{"uid below apps", 1000, "app.popcan.device 1000 0 /x default\n", false},
		{"first line wins", 10071, "app.popcan.device 10071 0 /x\napp.popcan.device 10150 0 /x\n", true},
		{"shadow line later is ignored", 10150, "app.popcan.device 10071 0 /x\napp.popcan.device 10150 0 /x\n", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := allowedPeer(tt.uid, []byte(tt.list)); got != tt.want {
				t.Fatalf("allowedPeer(%d) = %t, want %t", tt.uid, got, tt.want)
			}
		})
	}
}

func FuzzPackageUID(f *testing.F) {
	f.Add(packagesList)
	f.Add("app.popcan.device 99999999999 0\n")
	f.Fuzz(func(t *testing.T, list string) {
		if u, ok := packageUID([]byte(list), devicePackage); ok && u < firstAppUID {
			t.Fatalf("uid %d accepted", u)
		}
		if allowedPeer(10150, []byte(list)) {
			if u, _ := packageUID([]byte(list), devicePackage); u != 10150 {
				t.Fatal("peer allowed without its own line")
			}
		}
	})
}
