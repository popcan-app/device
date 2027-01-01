package prototest

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"net"
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/device/proto"
)

type APK struct {
	Name  string
	Split string
	Data  []byte
}

var permissionLevels = []string{proto.PermissionAllow, proto.PermissionUse, proto.PermissionAsk, proto.PermissionDeny}

func (s *Server) policy() proto.PermissionPolicy {
	if s.st.Policy == nil {
		return proto.PermissionPolicy{Mode: proto.PolicyNone, Special: slices.Clone(proto.PermissionSpecials), Exclude: []string{},
			Apps: map[string]map[string]string{}, Access: map[string]proto.AccessChoice{}}
	}
	p := *s.st.Policy
	p.Special = slices.Clone(p.Special)
	p.Exclude = slices.Clone(p.Exclude)
	p.Apps = map[string]map[string]string{}
	for pkg, m := range s.st.Policy.Apps {
		p.Apps[pkg] = maps.Clone(m)
	}
	p.Access = maps.Clone(s.st.Policy.Access)
	if p.Access == nil {
		p.Access = map[string]proto.AccessChoice{}
	}
	if p.Users != nil {
		p.Users = map[int]proto.UserChoices{}
		for user, c := range s.st.Policy.Users {
			u := proto.UserChoices{Apps: map[string]map[string]string{}, Access: map[string]proto.AccessChoice{}}
			for pkg, m := range c.Apps {
				u.Apps[pkg] = maps.Clone(m)
			}
			maps.Copy(u.Access, c.Access)
			p.Users[user] = u
		}
	}
	return p
}

func (s *Server) choicesOf(p *proto.PermissionPolicy, user int) proto.UserChoices {
	if user == 0 {
		return proto.UserChoices{Apps: p.Apps, Access: p.Access}
	}
	if p.Users == nil {
		p.Users = map[int]proto.UserChoices{}
	}
	if _, ok := p.Users[user]; !ok {
		p.Users[user] = proto.UserChoices{Apps: map[string]map[string]string{}, Access: map[string]proto.AccessChoice{}}
	}
	return p.Users[user]
}

func (s *Server) user(n int) int {
	if !s.st.Hello.Has(proto.FeatureAppUsers) {
		return 0
	}
	return n
}

func (s *Server) forgetUser(user int) {
	s.st.Permissions = slices.DeleteFunc(s.st.Permissions, func(p proto.AppPermissions) bool { return p.User == user })
	s.st.Access = slices.DeleteFunc(s.st.Access, func(a proto.AppAccess) bool { return a.User == user })
	if s.st.Policy != nil {
		delete(s.st.Policy.Users, user)
	}
}

var batteryModes = []string{proto.BatteryUnrestricted, proto.BatteryOptimized, proto.BatteryRestricted}

func validPolicy(p proto.PermissionPolicy) bool {
	for user, c := range p.Users {
		if user < 1 || user > 999 || !validChoices(c.Apps, c.Access) {
			return false
		}
	}
	if p.Mode != proto.PolicyAll && p.Mode != proto.PolicyOff || len(p.Version) > 256 {
		return false
	}
	for _, x := range p.Special {
		if !slices.Contains(proto.PermissionSpecials, x) {
			return false
		}
	}
	for _, g := range p.Exclude {
		if !slices.Contains(proto.PermissionGroups, g) {
			return false
		}
	}
	return validChoices(p.Apps, p.Access)
}

func validChoices(apps map[string]map[string]string, access map[string]proto.AccessChoice) bool {
	for _, m := range apps {
		for g, lv := range m {
			if !slices.Contains(proto.PermissionGroups, g) || !slices.Contains(permissionLevels, lv) {
				return false
			}
		}
	}
	for _, a := range access {
		if a.Battery != "" && !slices.Contains(batteryModes, a.Battery) {
			return false
		}
	}
	return true
}

func (s *Server) chooseAccess(user int, pkg string, set proto.AppAccessSet) {
	if set.ExactAlarm == nil && set.Hibernation == nil && set.FullScreen == nil && set.AllFiles == nil && set.Battery == "" {
		return
	}
	p := s.policy()
	c := s.choicesOf(&p, user)
	a := c.Access[pkg]
	for _, x := range []struct{ dst, v **bool }{{&a.ExactAlarm, &set.ExactAlarm}, {&a.Hibernation, &set.Hibernation}, {&a.FullScreen, &set.FullScreen}, {&a.AllFiles, &set.AllFiles}} {
		if *x.v != nil {
			v := **x.v
			*x.dst = &v
		}
	}
	if set.Battery != "" {
		a.Battery = set.Battery
	}
	c.Access[pkg] = a
	s.st.Policy = &p
}

func (s *Server) choose(user int, pkg, group, level string) {
	p := s.policy()
	c := s.choicesOf(&p, user)
	if level == "" {
		delete(c.Apps[pkg], group)
		if len(c.Apps[pkg]) == 0 {
			delete(c.Apps, pkg)
		}
	} else {
		if c.Apps[pkg] == nil {
			c.Apps[pkg] = map[string]string{}
		}
		c.Apps[pkg][group] = level
	}
	if user != 0 && len(c.Apps) == 0 && len(c.Access) == 0 {
		delete(p.Users, user)
	}
	s.st.Policy = &p
}

func (s *Server) installed(pkg string, user int) (int, bool) {
	i := slices.IndexFunc(s.st.Packages, func(x proto.InstalledPackage) bool {
		return x.Package == pkg && slices.Contains(packageUsers(x), user)
	})
	return i, i >= 0
}

func (s *Server) permissionsOf(pkg string, user int) proto.AppPermissions {
	for _, p := range s.st.Permissions {
		if p.Package == pkg && p.User == user {
			out := p
			out.Permissions = slices.Clone(p.Permissions)
			if out.NotRequested == nil {
				out.NotRequested = []string{}
			}
			return out
		}
	}
	return proto.AppPermissions{Package: pkg, User: user, Permissions: []proto.PermissionLevel{}, NotRequested: slices.Clone(proto.PermissionGroups)}
}

func (s *Server) accessOf(pkg string, user int) proto.AppAccess {
	for _, a := range s.st.Access {
		if a.Package == pkg && a.User == user {
			out := a
			for _, l := range []*[]string{&out.VerifiedDomains, &out.Domains, &out.SelectedDomains, &out.TakenDomains} {
				*l = slices.Clone(*l)
				if *l == nil {
					*l = []string{}
				}
			}
			out.Links = linksAll(out)
			return out
		}
	}
	return proto.AppAccess{Package: pkg, User: user, Battery: proto.BatteryOptimized, BackgroundData: true, OpenLinks: true, VerifiedDomains: []string{}, Domains: []string{}, SelectedDomains: []string{}, TakenDomains: []string{}}
}

func linksAll(a proto.AppAccess) bool {
	return a.OpenLinks && len(a.Domains) > 0 && len(a.VerifiedDomains)+len(a.SelectedDomains)+len(a.TakenDomains) == len(a.Domains)
}

func (s *Server) exportOf(pkg string, user int) (proto.PackageExport, []APK, bool) {
	i, ok := s.installed(pkg, user)
	apks := s.st.APKs[pkg]
	if !ok || len(apks) == 0 {
		return proto.PackageExport{}, nil, false
	}
	p := s.st.Packages[i]
	e := proto.PackageExport{Package: pkg, VersionCode: p.VersionCode, VersionName: p.VersionName, Signers: slices.Clone(p.Signers),
		SignerLineage: slices.Clone(p.SignerLineage), Files: []proto.ExportFile{}}
	if e.Signers == nil {
		e.Signers = []string{}
	}
	for _, a := range apks {
		e.Files = append(e.Files, proto.ExportFile{Name: a.Name, Split: a.Split, Size: int64(len(a.Data))})
		e.Bytes += int64(len(a.Data))
	}
	return e, slices.Clone(apks), true
}

func (s *Server) manage() {
	h := s.handlers
	h["apps.permissions"] = func(c *Call) (any, error) {
		var p proto.PackageRef
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		p.User = s.user(p.User)
		if _, ok := s.installed(p.Package, p.User); !ok {
			return nil, notFound()
		}
		return s.permissionsOf(p.Package, p.User), nil
	}
	h["apps.permissions.set"] = func(c *Call) (any, error) {
		var p proto.AppPermissionSet
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		if !slices.Contains(proto.PermissionGroups, p.Group) || !slices.Contains(permissionLevels, p.Level) && p.Level != proto.PermissionDefault {
			return nil, bad()
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		p.User = s.user(p.User)
		if _, ok := s.installed(p.Package, p.User); !ok {
			return nil, notFound()
		}
		if p.Package == proto.SystemApp {
			return nil, &proto.Error{Code: proto.CodeRejected}
		}
		cur := s.permissionsOf(p.Package, p.User)
		i := slices.IndexFunc(cur.Permissions, func(l proto.PermissionLevel) bool { return l.Group == p.Group })
		if i < 0 {
			return nil, notFound()
		}
		l := &cur.Permissions[i]
		if p.Level == proto.PermissionDefault {
			l.Origin = proto.OriginPopcan
			s.choose(p.User, p.Package, p.Group, "")
		} else if len(l.Levels) > 0 && !slices.Contains(l.Levels, p.Level) {
			return nil, bad()
		}
		if l.Fixed {
			return nil, &proto.Error{Code: proto.CodeRejected}
		}
		if p.Level != proto.PermissionDefault {
			l.Level = p.Level
			l.Origin = proto.OriginOwner
			s.choose(p.User, p.Package, p.Group, p.Level)
		}
		j := slices.IndexFunc(s.st.Permissions, func(x proto.AppPermissions) bool { return x.Package == p.Package && x.User == p.User })
		if j < 0 {
			s.st.Permissions = append(s.st.Permissions, cur)
		} else {
			s.st.Permissions[j] = cur
		}
		return s.permissionsOf(p.Package, p.User), nil
	}
	h["apps.enabled.set"] = func(c *Call) (any, error) {
		var p struct {
			Package string `json:"package"`
			User    int    `json:"user"`
			Enabled *bool  `json:"enabled"`
		}
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		if p.Enabled == nil {
			return nil, bad()
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		p.User = s.user(p.User)
		i, ok := s.installed(p.Package, p.User)
		if !ok {
			return nil, notFound()
		}
		if !*p.Enabled && (p.Package == proto.SystemApp || slices.Contains(s.st.Core, p.Package)) {
			return nil, &proto.Error{Code: proto.CodeRejected}
		}
		x := &s.st.Packages[i]
		if p.User == packageUsers(*x)[0] {
			x.Enabled = *p.Enabled
		}
		x.DisabledUsers = slices.DeleteFunc(slices.Clone(x.DisabledUsers), func(u int) bool { return u == p.User })
		if !*p.Enabled {
			x.DisabledUsers = append(x.DisabledUsers, p.User)
			slices.Sort(x.DisabledUsers)
		}
		return proto.AppEnabled{Package: p.Package, User: p.User, Enabled: *p.Enabled}, nil
	}
	h["apps.sizes"] = func(c *Call) (any, error) {
		var p proto.AppsSizes
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		p.User = s.user(p.User)
		out := []proto.AppSize{}
		for _, z := range s.st.Sizes {
			if _, ok := s.installed(z.Package, p.User); ok && (p.Packages == nil || slices.Contains(p.Packages, z.Package)) {
				out = append(out, z)
			}
		}
		return proto.AppSizes{Sizes: out, User: p.User}, nil
	}
	h["apps.access"] = func(c *Call) (any, error) {
		var p proto.PackageRef
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		p.User = s.user(p.User)
		if _, ok := s.installed(p.Package, p.User); !ok {
			return nil, notFound()
		}
		return s.accessOf(p.Package, p.User), nil
	}
	h["apps.access.set"] = func(c *Call) (any, error) {
		var p proto.AppAccessSet
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		if p.Battery != "" && p.Battery != proto.BatteryUnrestricted && p.Battery != proto.BatteryOptimized && p.Battery != proto.BatteryRestricted {
			return nil, bad()
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		p.User = s.user(p.User)
		if _, ok := s.installed(p.Package, p.User); !ok {
			return nil, notFound()
		}
		a := s.accessOf(p.Package, p.User)
		if p.User != 0 && p.Battery != "" && (p.Battery == proto.BatteryUnrestricted) != (a.Battery == proto.BatteryUnrestricted) {
			return nil, &proto.Error{Code: proto.CodeRejected}
		}
		if p.Package == proto.SystemApp || (p.Overlay != nil && !a.OverlayRequested) || (p.InstallUnknown != nil && !a.InstallUnknownRequested) ||
			(p.ExactAlarm != nil && !a.ExactAlarmRequested) || (p.FullScreen != nil && !a.FullScreenRequested) || (p.AllFiles != nil && !a.AllFilesRequested) ||
			(p.Links != nil && *p.Links && len(a.Domains) == 0) {
			return nil, &proto.Error{Code: proto.CodeRejected}
		}
		if p.Battery != "" {
			a.Battery = p.Battery
		}
		set := func(dst *bool, v *bool) {
			if v != nil {
				*dst = *v
			}
		}
		set(&a.BackgroundData, p.BackgroundData)
		set(&a.Overlay, p.Overlay)
		set(&a.InstallUnknown, p.InstallUnknown)
		set(&a.OpenLinks, p.OpenLinks)
		set(&a.ExactAlarm, p.ExactAlarm)
		set(&a.Hibernation, p.Hibernation)
		set(&a.FullScreen, p.FullScreen)
		set(&a.AllFiles, p.AllFiles)
		if p.Links != nil {
			a.SelectedDomains = []string{}
			if *p.Links {
				a.OpenLinks = true
				for _, d := range a.Domains {
					if !slices.Contains(a.VerifiedDomains, d) && !slices.Contains(a.TakenDomains, d) {
						a.SelectedDomains = append(a.SelectedDomains, d)
					}
				}
			}
		}
		a.Links = linksAll(a)
		s.chooseAccess(p.User, p.Package, p)
		j := slices.IndexFunc(s.st.Access, func(x proto.AppAccess) bool { return x.Package == p.Package && x.User == p.User })
		if j < 0 {
			s.st.Access = append(s.st.Access, a)
		} else {
			s.st.Access[j] = a
		}
		return a, nil
	}
	h["permissions.policy.get"] = func(*Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.policy(), nil
	}
	h["permissions.policy.set"] = func(c *Call) (any, error) {
		var p proto.PermissionPolicy
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		if p.Mode == "" {
			p.Mode = proto.PolicyAll
		}
		if !validPolicy(p) {
			return nil, bad()
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if p.Special == nil {
			p.Special = slices.Clone(proto.PermissionSpecials)
		}
		if p.Exclude == nil {
			p.Exclude = []string{}
		}
		if p.Apps == nil {
			p.Apps = s.policy().Apps
		}
		if p.Access == nil {
			p.Access = s.policy().Access
		}
		if p.Users == nil || !s.st.Hello.Has(proto.FeatureAppUsers) {
			p.Users = s.policy().Users
		}
		for user := range p.Users {
			if !slices.ContainsFunc(s.st.Profiles, func(pr proto.Profile) bool { return pr.User == user }) {
				delete(p.Users, user)
			}
		}
		p.LastPass = nil
		s.st.Policy = &p
		return s.policy(), nil
	}
	h["packages.export"] = func(c *Call) (any, error) {
		var p proto.PackageRef
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		e, _, ok := s.exportOf(p.Package, s.user(p.User))
		if !ok {
			return nil, notFound()
		}
		return e, nil
	}
	h["ime.state"] = func(*Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		return proto.ImeState{Suppressed: s.st.ImeSuppressed, Density: 2.625}, nil
	}
	h["ime.suppress"] = func(c *Call) (any, error) {
		var p struct {
			On *bool `json:"on"`
		}
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		if p.On == nil {
			return nil, bad()
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.st.ImeSuppressed = *p.On
		return proto.ImeSuppressed{Suppressed: *p.On}, nil
	}
	h["device.storage"] = func(*Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.st.Storage, nil
	}
}

func (s *Server) serveExport(nc net.Conn, line []byte) {
	var h struct {
		Package string `json:"package"`
		User    int    `json:"user"`
	}
	if json.Unmarshal(line, &h) != nil || h.Package == "" {
		refuse(nc, proto.CodeBadParams)
		return
	}
	s.mu.Lock()
	e, apks, ok := s.exportOf(h.Package, s.user(h.User))
	s.mu.Unlock()
	if !ok {
		refuse(nc, proto.CodeNotFound)
		return
	}
	head := struct {
		OK bool `json:"ok"`
		proto.PackageExport
	}{true, e}
	if reply(nc, head) != nil {
		return
	}
	w := bufio.NewWriter(nc)
	sums := []string{}
	for _, a := range apks {
		if _, err := w.Write(a.Data); err != nil {
			return
		}
		sum := sha256.Sum256(a.Data)
		sums = append(sums, hex.EncodeToString(sum[:]))
	}
	if w.Flush() != nil {
		return
	}
	_ = reply(nc, map[string]any{"ok": true, "sha256": sums})
}

func (s *Server) closeApp(p proto.AppClose) (any, error) {
	if p.Package == "" || slices.ContainsFunc(p.Watched, func(d int) bool { return d < 0 }) {
		return nil, &proto.Error{Code: proto.CodeBadParams}
	}
	if _, ok := s.installed(p.Package, p.User); !ok && len(s.st.Packages) > 0 {
		return nil, &proto.Error{Code: proto.CodeNotFound}
	}
	if p.Package == "app.popcan.device" || p.Package == "org.chromium.chrome" && p.User == 0 {
		return nil, &proto.Error{Code: proto.CodeRejected}
	}
	out := proto.AppClosed{Package: p.Package, User: p.User}
	name := p.Package
	if p.User != 0 {
		name += "@" + strconv.Itoa(p.User)
	}
	seen := map[int]bool{}
	for _, t := range s.st.Tasks {
		if !seen[t.Display] && t.User == p.User && slices.Contains(p.Watched, t.Display) && (t.Package == p.Package || strings.HasPrefix(t.Top, p.Package+"/")) {
			out.Kept = proto.KeptFront
			return out, nil
		}
		seen[t.Display] = true
	}
	if out.Kept = s.st.Kept[name]; out.Kept != "" {
		return out, nil
	}
	left := slices.DeleteFunc(slices.Clone(s.st.Tasks), func(t proto.Task) bool { return t.Package == p.Package && t.User == p.User })
	out.Closed, out.Tasks = true, len(s.st.Tasks)-len(left)
	s.st.Tasks = left
	return out, nil
}
