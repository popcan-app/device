package prototest

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/device/proto"
)

type Store struct {
	Auth     proto.StoreAuth
	Apps     []proto.StoreApp
	Reviews  map[string][]proto.StoreReview
	Action   string
	Failures map[string]string
	Hold     bool
	Installs []proto.StoreInstallState
}

func packageUsers(p proto.InstalledPackage) []int {
	if len(p.Users) == 0 {
		return []int{0}
	}
	return slices.Clone(p.Users)
}

func (s *Server) storeOn() error {
	if !s.st.Hello.Has(proto.FeatureStore) {
		return unsupported()
	}
	if !s.st.Services.Store {
		return &proto.Error{Code: proto.CodeRejected}
	}
	return nil
}

func (s *Server) storeLookup() error {
	if err := s.storeOn(); err != nil {
		return err
	}
	if s.storeAuth().Mode == proto.StoreNone {
		return &proto.Error{Code: proto.CodeModeRequired}
	}
	return nil
}

func (s *Server) storeAuth() proto.StoreAuth {
	a := s.st.Store.Auth
	if a.Mode == "" {
		a.Mode = proto.StoreNone
	}
	if a.SignIn.State == "" {
		a.SignIn.State = proto.SignInIdle
	}
	a.Accounts = []string{}
	if s.st.Services.MicroG {
		for _, g := range s.st.GoogleAccounts {
			a.Accounts = append(a.Accounts, g.Email)
		}
	}
	return a
}

func (s *Server) storeApp(pkg string) (proto.StoreApp, bool) {
	i := slices.IndexFunc(s.st.Store.Apps, func(a proto.StoreApp) bool { return a.Package == pkg })
	if i < 0 {
		return proto.StoreApp{}, false
	}
	return s.st.Store.Apps[i], true
}

func (s *Server) store() {
	locked := func(check func() error, f Handler) Handler {
		return func(c *Call) (any, error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			if err := check(); err != nil {
				return nil, err
			}
			return f(c)
		}
	}
	h := s.handlers
	h["store.auth.status"] = locked(s.storeOn, func(*Call) (any, error) { return s.storeAuth(), nil })
	h["store.auth.select"] = locked(s.storeOn, s.storeSelect)
	h["store.search"] = locked(s.storeLookup, func(c *Call) (any, error) {
		var p proto.StoreSearch
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		if strings.TrimSpace(p.Query) == "" || len([]rune(p.Query)) > proto.MaxStoreQuery {
			return nil, bad()
		}
		out := proto.StoreFound{Apps: []proto.StoreApp{}}
		for _, a := range s.st.Store.Apps {
			if strings.Contains(strings.ToLower(a.Name+" "+a.Package), strings.ToLower(p.Query)) {
				a.CertSHA256, a.Libraries, a.Screenshots, a.Description, a.Changes = nil, nil, nil, "", ""
				downloads, count := a.Downloads, a.DownloadCount
				a = withoutPage(a)
				if s.st.Hello.Has(proto.FeatureStorePage) {
					a.Downloads, a.DownloadCount = downloads, count
				}
				out.Apps = append(out.Apps, a)
			}
		}
		return out, nil
	})
	h["store.details"] = locked(s.storeLookup, func(c *Call) (any, error) {
		var p proto.StorePackages
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		if len(p.Packages) == 0 || len(p.Packages) > proto.MaxStoreDetails {
			return nil, bad()
		}
		out := proto.StoreDetails{Apps: []proto.StoreApp{}, Missing: []string{}}
		for _, pkg := range p.Packages {
			if a, ok := s.storeApp(pkg); ok {
				if len(p.Packages) > 1 {
					downloads, count := a.Downloads, a.DownloadCount
					a = withoutPage(a)
					a.Downloads, a.DownloadCount, a.Screenshots, a.Description, a.Changes = downloads, count, nil, "", ""
				}
				if !s.st.Hello.Has(proto.FeatureStorePage) {
					a = withoutPage(a)
				}
				out.Apps = append(out.Apps, a)
			} else {
				out.Missing = append(out.Missing, pkg)
			}
		}
		return out, nil
	})
	h["store.reviews"] = locked(s.storeLookup, s.storeReviews)
	h["store.updates"] = locked(s.storeLookup, s.storeUpdates)
	h["store.install"] = locked(s.storeOn, s.storeInstall)
	h["store.installs"] = locked(s.storeOn, func(*Call) (any, error) {
		return proto.StoreInstalls{Installs: append([]proto.StoreInstallState{}, s.st.Store.Installs...)}, nil
	})
	h["store.cancel"] = locked(s.storeOn, func(c *Call) (any, error) {
		var p proto.StoreInstallRef
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		i := slices.IndexFunc(s.st.Store.Installs, func(x proto.StoreInstallState) bool { return x.ID == p.ID && x.Stage == proto.StageQueued })
		if i < 0 {
			return nil, notFound()
		}
		x := &s.st.Store.Installs[i]
		x.Stage, x.Code = proto.StageFailed, proto.CodeCancelled
		failed := proto.StoreFailed{ID: x.ID, Package: x.Package, VersionCode: x.VersionCode, Code: x.Code}
		c.After(func() { s.Emit(proto.EventStoreFailed, failed) })
		return p, nil
	})
}

func withoutPage(a proto.StoreApp) proto.StoreApp {
	a.Downloads, a.DownloadCount, a.Ads, a.InAppPurchases, a.AgeRating = "", nil, nil, "", nil
	a.Stars, a.Contact, a.PrivacyPolicy, a.Permissions, a.DataSafety = nil, nil, "", nil, nil
	return a
}

const reviewsPerPage = 20

func (s *Server) storeReviews(c *Call) (any, error) {
	var p proto.StoreReviews
	if err := c.Decode(&p); err != nil {
		return nil, err
	}
	if !strings.Contains(p.Package, ".") || !slices.Contains([]string{"", proto.ReviewsHelpful, proto.ReviewsNewest}, p.Sort) {
		return nil, bad()
	}
	if !s.st.Hello.Has(proto.FeatureStorePage) {
		return nil, unsupported()
	}
	all := slices.Clone(s.st.Store.Reviews[p.Package])
	if p.Sort == proto.ReviewsNewest {
		slices.SortStableFunc(all, func(a, b proto.StoreReview) int { return cmp.Compare(b.Time, a.Time) })
	}
	from := 0
	if p.Page != "" {
		n, err := strconv.Atoi(p.Page)
		if err != nil || n < 0 || n > len(all) {
			return nil, bad()
		}
		from = n
	}
	out := proto.StoreReviewed{Package: p.Package, Reviews: append([]proto.StoreReview{}, all[from:min(len(all), from+reviewsPerPage)]...)}
	if from+reviewsPerPage < len(all) {
		out.Next = strconv.Itoa(from + reviewsPerPage)
	}
	return out, nil
}

func (s *Server) storeOff(c *Call) {
	for i := range s.st.Store.Installs {
		x := &s.st.Store.Installs[i]
		if x.Stage != proto.StageQueued {
			continue
		}
		x.Stage, x.Code = proto.StageFailed, proto.CodeRejected
		failed := proto.StoreFailed{ID: x.ID, Package: x.Package, VersionCode: x.VersionCode, Code: x.Code}
		c.After(func() { s.Emit(proto.EventStoreFailed, failed) })
	}
}

func (s *Server) storeSelect(c *Call) (any, error) {
	var p proto.StoreAuthSelect
	if err := c.Decode(&p); err != nil {
		return nil, err
	}
	if !slices.Contains([]string{proto.StoreNone, proto.StoreAnonymous, proto.StoreMicroG, proto.StoreManual}, p.Mode) {
		return nil, bad()
	}
	a := &s.st.Store.Auth
	if p.Mode == proto.StoreMicroG {
		if !s.st.Services.MicroG {
			return nil, &proto.Error{Code: proto.CodeRejected}
		}
		known := s.storeAuth().Accounts
		switch {
		case p.Account == "" && len(known) != 1:
			return nil, &proto.Error{Code: proto.CodeAccountRequired}
		case p.Account == "":
			p.Account = known[0]
		case !slices.Contains(known, p.Account):
			return nil, &proto.Error{Code: proto.CodeAccountUnknown}
		}
	}
	if s.st.Store.Action != "" && (p.Mode == proto.StoreMicroG || p.Mode == proto.StoreManual) {
		action := s.st.Store.Action
		if action == proto.StoreActionSignIn {
			a.SignIn.State = proto.SignInOpen
		}
		return proto.StoreAuthSelected{Action: action, Display: &p.Display, Status: s.storeAuth()}, nil
	}
	a.Mode, a.Account, a.SignIn = p.Mode, p.Account, proto.StoreSignIn{}
	return proto.StoreAuthSelected{Status: s.storeAuth()}, nil
}

func (s *Server) storeUpdates(c *Call) (any, error) {
	var p proto.StorePackages
	if err := c.Decode(&p); err != nil {
		return nil, err
	}
	if len(p.Packages) > proto.MaxStoreUpdates {
		return nil, bad()
	}
	out := proto.StoreUpdates{Updates: []proto.StoreUpdate{}, Missing: []string{}}
	for _, x := range s.st.Packages {
		if x.System || len(p.Packages) > 0 && !slices.Contains(p.Packages, x.Package) {
			continue
		}
		out.Checked++
		a, ok := s.storeApp(x.Package)
		if !ok {
			out.Missing = append(out.Missing, x.Package)
			continue
		}
		if !a.Available || a.VersionCode <= x.VersionCode {
			continue
		}
		out.Updates = append(out.Updates, proto.StoreUpdate{Package: a.Package, Name: a.Name, Icon: a.Icon, VersionCode: a.VersionCode, VersionName: a.VersionName,
			Size: a.Size, Updated: a.Updated, Free: a.Free, CertSHA256: append([]string{}, a.CertSHA256...), Users: packageUsers(x),
			Installed: proto.StoreVersion{VersionCode: x.VersionCode, VersionName: x.VersionName}, SignerMatch: signerMatch(x, a.CertSHA256)})
	}
	return out, nil
}

func signerMatch(x proto.InstalledPackage, certs []string) bool {
	return slices.ContainsFunc(append(slices.Clone(x.Signers), x.SignerLineage...), func(c string) bool { return slices.Contains(certs, c) })
}

func (s *Server) storeInstall(c *Call) (any, error) {
	var p proto.StoreInstall
	if err := c.Decode(&p); err != nil {
		return nil, err
	}
	at := slices.IndexFunc(s.st.Packages, func(x proto.InstalledPackage) bool { return x.Package == p.Package })
	if len(p.Users) == 0 && at >= 0 {
		p.Users = packageUsers(s.st.Packages[at])
	}
	if p.Package == "" || p.VersionCode < 1 || len(p.Users) == 0 {
		return nil, bad()
	}
	for _, u := range p.Users {
		if u != 0 && !slices.ContainsFunc(s.st.Profiles, func(x proto.Profile) bool { return x.User == u }) {
			return nil, notFound()
		}
	}
	if slices.ContainsFunc(s.st.Store.Installs, func(x proto.StoreInstallState) bool {
		return x.Stage == proto.StageQueued && (x.ID == p.ID || x.Package == p.Package)
	}) {
		return nil, &proto.Error{Code: proto.CodeBusy}
	}
	if p.ID == "" {
		s.nextID++
		p.ID = fmt.Sprintf("store-%d", s.nextID)
	}
	st := proto.StoreInstallState{ID: p.ID, Package: p.Package, VersionCode: p.VersionCode, Users: slices.Clone(p.Users), Stage: proto.StageQueued}
	if !s.st.Store.Hold {
		st.Code = s.storeRefusal(p, at)
		st.Stage = proto.StageInstalled
		if st.Code != "" {
			st.Stage = proto.StageFailed
			c.After(func() {
				s.Emit(proto.EventStoreFailed, proto.StoreFailed{ID: p.ID, Package: p.Package, VersionCode: p.VersionCode, Code: st.Code})
			})
		} else {
			done := s.storePut(p, at)
			c.After(func() {
				s.Emit(proto.EventStoreProgress, proto.StoreProgress{ID: p.ID, Package: p.Package, Stage: proto.StageDownloading, Bytes: 1, Total: 1})
				s.Emit(proto.EventStoreInstalled, done)
			})
		}
	}
	s.st.Store.Installs = append(s.st.Store.Installs, st)
	return proto.InstallQueued{ID: p.ID}, nil
}

func (s *Server) storeRefusal(p proto.StoreInstall, at int) string {
	if code := s.st.Store.Failures[p.Package]; code != "" {
		return code
	}
	if s.storeAuth().Mode == proto.StoreNone {
		return proto.CodeModeRequired
	}
	a, ok := s.storeApp(p.Package)
	switch {
	case !ok:
		return proto.CodeNotFound
	case !a.Available:
		return proto.CodeNotSupported
	case a.VersionCode != p.VersionCode:
		return proto.CodeOutdated
	case at >= 0 && s.st.Packages[at].VersionCode > p.VersionCode:
		return proto.CodeDowngrade
	case at >= 0 && !signerMatch(s.st.Packages[at], a.CertSHA256), len(a.CertSHA256) == 0:
		return proto.CodeSignature
	case len(p.ExpectedSigners) > 0 && !slices.ContainsFunc(p.ExpectedSigners, func(c string) bool { return slices.Contains(a.CertSHA256, c) }):
		return proto.CodeSignature
	}
	return ""
}

func (s *Server) storePut(p proto.StoreInstall, at int) proto.StoreInstalled {
	a, _ := s.storeApp(p.Package)
	done := proto.StoreInstalled{ID: p.ID, Package: p.Package, VersionCode: p.VersionCode, VersionName: a.VersionName, Splits: []string{"base"}}
	if at < 0 {
		at = len(s.st.Packages)
		s.st.Packages = append(s.st.Packages, proto.InstalledPackage{Package: p.Package, Splits: []string{}, Enabled: true, Signers: slices.Clone(a.CertSHA256[:1]), Users: p.Users})
	} else {
		if old := s.st.Packages[at].VersionCode; old != p.VersionCode {
			done.Previous = old
		}
	}
	x := &s.st.Packages[at]
	x.VersionCode, x.VersionName, x.Installer = a.VersionCode, a.VersionName, "com.android.vending"
	x.Users = append(packageUsers(*x), p.Users...)
	slices.Sort(x.Users)
	x.Users = slices.Compact(x.Users)
	done.Users = slices.Clone(x.Users)
	return done
}
