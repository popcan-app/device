package prototest

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"slices"

	"github.com/popcan-app/device/proto"
)

type APK struct {
	Name  string
	Split string
	Data  []byte
}

var permissionLevels = []string{proto.PermissionAllow, proto.PermissionUse, proto.PermissionAsk, proto.PermissionDeny}

func (s *Server) installed(pkg string) (int, bool) {
	i := slices.IndexFunc(s.st.Packages, func(x proto.InstalledPackage) bool { return x.Package == pkg })
	return i, i >= 0
}

func (s *Server) permissionsOf(pkg string) proto.AppPermissions {
	for _, p := range s.st.Permissions {
		if p.Package == pkg {
			out := p
			out.Permissions = slices.Clone(p.Permissions)
			if out.NotRequested == nil {
				out.NotRequested = []string{}
			}
			return out
		}
	}
	return proto.AppPermissions{Package: pkg, Permissions: []proto.PermissionLevel{}, NotRequested: slices.Clone(proto.PermissionGroups)}
}

func (s *Server) accessOf(pkg string) proto.AppAccess {
	for _, a := range s.st.Access {
		if a.Package == pkg {
			out := a
			out.VerifiedDomains = slices.Clone(a.VerifiedDomains)
			if out.VerifiedDomains == nil {
				out.VerifiedDomains = []string{}
			}
			return out
		}
	}
	return proto.AppAccess{Package: pkg, Battery: proto.BatteryOptimized, BackgroundData: true, OpenLinks: true, VerifiedDomains: []string{}}
}

func (s *Server) exportOf(pkg string) (proto.PackageExport, []APK, bool) {
	i, ok := s.installed(pkg)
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
		if _, ok := s.installed(p.Package); !ok {
			return nil, notFound()
		}
		return s.permissionsOf(p.Package), nil
	}
	h["apps.permissions.set"] = func(c *Call) (any, error) {
		var p proto.AppPermissionSet
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		if !slices.Contains(proto.PermissionGroups, p.Group) || !slices.Contains(permissionLevels, p.Level) {
			return nil, bad()
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if _, ok := s.installed(p.Package); !ok {
			return nil, notFound()
		}
		if p.Package == proto.SystemApp {
			return nil, &proto.Error{Code: proto.CodeRejected}
		}
		cur := s.permissionsOf(p.Package)
		i := slices.IndexFunc(cur.Permissions, func(l proto.PermissionLevel) bool { return l.Group == p.Group })
		if i < 0 {
			return nil, notFound()
		}
		l := &cur.Permissions[i]
		if len(l.Levels) > 0 && !slices.Contains(l.Levels, p.Level) {
			return nil, bad()
		}
		if l.Fixed {
			return nil, &proto.Error{Code: proto.CodeRejected}
		}
		l.Level = p.Level
		j := slices.IndexFunc(s.st.Permissions, func(x proto.AppPermissions) bool { return x.Package == p.Package })
		if j < 0 {
			s.st.Permissions = append(s.st.Permissions, cur)
		} else {
			s.st.Permissions[j] = cur
		}
		return s.permissionsOf(p.Package), nil
	}
	h["apps.enabled.set"] = func(c *Call) (any, error) {
		var p struct {
			Package string `json:"package"`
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
		i, ok := s.installed(p.Package)
		if !ok {
			return nil, notFound()
		}
		if !*p.Enabled && (p.Package == proto.SystemApp || slices.Contains(s.st.Core, p.Package)) {
			return nil, &proto.Error{Code: proto.CodeRejected}
		}
		s.st.Packages[i].Enabled = *p.Enabled
		return proto.AppEnabled{Package: p.Package, Enabled: *p.Enabled}, nil
	}
	h["apps.sizes"] = func(c *Call) (any, error) {
		var p proto.AppsSizes
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		out := []proto.AppSize{}
		for _, z := range s.st.Sizes {
			if _, ok := s.installed(z.Package); ok && (p.Packages == nil || slices.Contains(p.Packages, z.Package)) {
				out = append(out, z)
			}
		}
		return proto.AppSizes{Sizes: out}, nil
	}
	h["apps.access"] = func(c *Call) (any, error) {
		var p proto.PackageRef
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if _, ok := s.installed(p.Package); !ok {
			return nil, notFound()
		}
		return s.accessOf(p.Package), nil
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
		if _, ok := s.installed(p.Package); !ok {
			return nil, notFound()
		}
		a := s.accessOf(p.Package)
		if p.Package == proto.SystemApp || (p.Overlay != nil && !a.OverlayRequested) || (p.InstallUnknown != nil && !a.InstallUnknownRequested) {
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
		j := slices.IndexFunc(s.st.Access, func(x proto.AppAccess) bool { return x.Package == p.Package })
		if j < 0 {
			s.st.Access = append(s.st.Access, a)
		} else {
			s.st.Access[j] = a
		}
		return a, nil
	}
	h["packages.export"] = func(c *Call) (any, error) {
		var p proto.PackageRef
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		e, _, ok := s.exportOf(p.Package)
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
	}
	if json.Unmarshal(line, &h) != nil || h.Package == "" {
		refuse(nc, proto.CodeBadParams)
		return
	}
	s.mu.Lock()
	e, apks, ok := s.exportOf(h.Package)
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
