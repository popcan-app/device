package proto

import (
	"encoding/json"
	"slices"
)

const (
	FeatureIME                 = "ime"
	FeatureBiometric           = "biometric"
	FeatureRecents             = "recents"
	FeatureApps                = "apps"
	FeatureContacts            = "contacts"
	FeatureCalendar            = "calendar"
	FeaturePasskeys            = "passkeys"
	FeatureAutofill            = "autofill"
	FeatureNotifications       = "notifications"
	FeatureDisplays            = "displays"
	FeatureInput               = "input"
	FeatureCompose             = "compose"
	FeatureCamera              = "camera"
	FeatureMicrophone          = "microphone"
	FeatureSensors             = "sensors"
	FeatureLocation            = "location"
	FeatureDevice              = "device"
	FeatureUI                  = "ui"
	FeatureBrowser             = "browser"
	FeatureNet                 = "net"
	FeaturePackages            = "packages"
	FeatureNFC                 = "nfc"
	FeatureClipboard           = "clipboard"
	FeatureIsolation           = "isolation"
	FeatureScreenshots         = "screenshots"
	FeatureLaunchURI           = "launchUri"
	FeatureUIWatchDisplays     = "uiWatchDisplays"
	FeatureScreen              = "screen"
	FeatureFiles               = "files"
	FeatureLogs                = "logs"
	FeatureAppData             = "appdata"
	FeatureAppsControl         = "appsControl"
	FeatureAnimations          = "animations"
	FeatureMitmWindows         = "mitmWindows"
	FeatureCACerts             = "caCerts"
	FeatureWeb                 = "web"
	FeaturePeerUID             = "peerUid"
	FeatureIsolationNets       = "isolationSubnets"
	FeatureBrowserClosed       = "browserClosed"
	FeatureReady               = "ready"
	FeatureMgmtNetworks        = "managementNetworks"
	FeatureContactsVisibility  = "contactsVisibility"
	FeatureContactsGuard       = "contactsGuard"
	FeatureDNSSteering         = "dnsSteering"
	FeatureAudioOut            = "audioOut"
	FeatureAppPermissions      = "appPermissions"
	FeatureAppEnabled          = "appEnabled"
	FeatureAppSizes            = "appSizes"
	FeatureAppAccess           = "appAccess"
	FeaturePackageExport       = "packageExport"
	FeaturePackageSigners      = "packageSigners"
	FeatureImeSuppress         = "imeSuppress"
	FeatureDeviceStorage       = "deviceStorage"
	FeaturePendingChoices      = "pendingChoices"
	FeatureGuardedBinds        = "guardedBinds"
	FeatureAppColors           = "appColors"
	FeaturePermissionPolicy    = "permissionPolicy"
	FeatureInputSettle         = "inputSettle"
	FeatureLinkSelection       = "linkSelection"
	FeatureProfiles            = "profiles"
	FeatureAppFreeze           = "appFreeze"
	FeatureServices            = "services"
	FeatureGoogleAccounts      = "googleAccounts"
	FeatureStore               = "store"
	FeaturePackageUsers        = "packageUsers"
	FeatureStorePage           = "storePage"
	FeatureAppUsers            = "appUsers"
	FeatureAppFrozen           = "appFrozen"
	FeatureNetHeld             = "netHeld"
	FeatureDownloadsByApp      = "downloadsByApp"
	FeatureDownloadsRetry      = "downloadsRetry"
	FeatureNetLog              = "netLog"
	FeatureA11yMode            = "a11yMode"
	FeatureUIBridge            = "uiBridge"
	FeatureDexopt              = "dexopt"
	FeatureUIMoving            = "uiMoving"
	FeatureAgentCalls          = "agentCalls"
	FeatureUIBrief             = "uiBrief"
	FeatureReadingModes        = "readingModes"
	FeatureFileExpect          = "fileExpect"
	FeatureCalendarAccounts    = "calendarAccounts"
	FeatureScreenFrames        = "screenFrames"
	FeatureCalendarOccurrences = "calendarOccurrences"
	FeatureProfileLogins       = "profileLogins"
	FeatureNotificationUsers   = "notificationUsers"
	FeatureBrowserSessions     = "browserSessions"
	FeatureWebFetch            = "webFetch"
	FeaturePrint               = "print"
	FeatureFilesSaved          = "filesSaved"
	FeatureFileUsers           = "fileUsers"
	FeatureAutofillSave        = "autofillSave"
	FeatureAppClose            = "appClose"
	FeatureProtectedWindows    = "protectedWindows"
	FeatureAppEnded            = "appEnded"
)

var Features = []string{
	FeatureIME, FeatureBiometric, FeatureRecents, FeatureApps, FeatureContacts, FeatureCalendar, FeaturePasskeys,
	FeatureNotifications, FeatureDisplays, FeatureInput, FeatureCompose, FeatureCamera, FeatureMicrophone,
	FeatureSensors, FeatureLocation, FeatureDevice, FeatureUI, FeatureBrowser, FeatureNet, FeaturePackages,
	FeatureNFC, FeatureClipboard, FeatureIsolation, FeatureScreenshots,
	FeatureLaunchURI, FeatureUIWatchDisplays, FeatureScreen, FeatureFiles, FeatureLogs, FeatureAppData,
	FeatureAppsControl, FeatureAnimations, FeatureMitmWindows, FeatureCACerts, FeatureWeb,
	FeaturePeerUID, FeatureIsolationNets, FeatureBrowserClosed, FeatureReady, FeatureMgmtNetworks,
	FeatureDNSSteering,
	FeatureContactsVisibility, FeatureContactsGuard,
	FeatureAudioOut,
	FeatureAppPermissions, FeatureAppEnabled, FeatureAppSizes, FeatureAppAccess, FeaturePackageExport, FeaturePackageSigners,
	FeatureImeSuppress, FeatureDeviceStorage,
	FeaturePendingChoices, FeatureGuardedBinds, FeatureAppColors,
	FeaturePermissionPolicy,
	FeatureInputSettle,
	FeatureLinkSelection,
	FeatureProfiles,
	FeatureAppFreeze,
	FeatureServices, FeatureGoogleAccounts, FeatureStore,
	FeaturePackageUsers,
	FeatureStorePage, FeatureAppUsers, FeatureAppFrozen, FeatureNetHeld, FeatureDownloadsByApp, FeatureDownloadsRetry, FeatureNetLog,
	FeatureAutofill,
	FeatureA11yMode, FeatureUIBridge,
	FeatureDexopt,
	FeatureUIMoving,
	FeatureAgentCalls,
	FeatureUIBrief, FeatureFileExpect, FeatureReadingModes,
	FeatureCalendarAccounts, FeatureScreenFrames, FeatureCalendarOccurrences, FeatureProfileLogins, FeatureNotificationUsers,
	FeatureBrowserSessions, FeatureWebFetch,
	FeaturePrint, FeatureFilesSaved, FeatureFileUsers,
	FeatureAutofillSave, FeatureAppClose, FeatureProtectedWindows, FeatureAppEnded,
}

type Image struct {
	Version string `json:"version"`
	Android string `json:"android"`
	SDK     int    `json:"sdk"`
}

type Hello struct {
	Protocol string   `json:"protocol"`
	Version  int      `json:"version"`
	Features []string `json:"features"`
	Image    *Image   `json:"image,omitempty"`
	UID      int      `json:"uid,omitempty"`
	Ready    bool     `json:"ready"`
}

func (h Hello) Has(feature string) bool { return slices.Contains(h.Features, feature) }

func (h Hello) Check() error {
	if h.Protocol != Protocol || h.Version != Version {
		return ErrVersion
	}
	return nil
}

func (h Hello) Require(features ...string) error {
	for _, f := range features {
		if !h.Has(f) {
			return ErrFeature
		}
	}
	return nil
}

func DecodeHello(data json.RawMessage) (Hello, error) {
	var h Hello
	if err := json.Unmarshal(data, &h); err != nil {
		return Hello{}, ErrProtocol
	}
	if len(h.Features) > 256 {
		h.Features = h.Features[:256]
	}
	h.Features = slices.DeleteFunc(slices.Clone(h.Features), func(f string) bool { return !validName(f) })
	if h.Features == nil {
		h.Features = []string{}
	}
	return h, h.Check()
}
