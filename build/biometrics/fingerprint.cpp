#include <aidl/android/hardware/biometrics/common/BnCancellationSignal.h>
#include <aidl/android/hardware/biometrics/fingerprint/BnFingerprint.h>
#include <aidl/android/hardware/biometrics/fingerprint/BnSession.h>
#include <aidl/android/hardware/biometrics/fingerprint/ISessionCallback.h>
#include <android/binder_manager.h>
#include <android/binder_process.h>

#include "bridge.h"

using namespace aidl::android::hardware::biometrics;
using namespace aidl::android::hardware::biometrics::fingerprint;
using aidl::android::hardware::keymaster::HardwareAuthenticatorType;
using aidl::android::hardware::keymaster::HardwareAuthToken;
using ndk::ScopedAStatus;

namespace {

constexpr const char* kInstance = "android.hardware.biometrics.fingerprint.IFingerprint/default";
constexpr int32_t kSensorId = 1;

popcan::Bridge gBridge("fingerprint");

class Cancel : public common::BnCancellationSignal {
  public:
    explicit Cancel(std::function<void()> fn) : fn_(std::move(fn)) {}
    ScopedAStatus cancel() override {
        fn_();
        return ScopedAStatus::ok();
    }

  private:
    std::function<void()> fn_;
};

class Session : public BnSession {
  public:
    Session(int32_t user, std::shared_ptr<ISessionCallback> cb) : user_(user), cb_(std::move(cb)), store_("fingerprint", user) {}

    ScopedAStatus generateChallenge() override {
        cb_->onChallengeGenerated(popcan::random64());
        return ScopedAStatus::ok();
    }
    ScopedAStatus revokeChallenge(int64_t c) override {
        cb_->onChallengeRevoked(c);
        return ScopedAStatus::ok();
    }

    ScopedAStatus enroll(const HardwareAuthToken&, std::shared_ptr<common::ICancellationSignal>* out) override {
        auto cancelled = std::make_shared<std::atomic<bool>>(false);
        *out = ndk::SharedRefBase::make<Cancel>([this, cancelled] {
            if (!cancelled->exchange(true)) cb_->onError(Error::CANCELED, 0);
        });
        std::thread([this, cancelled] {
            int32_t id;
            {
                std::lock_guard<std::mutex> l(mu_);
                id = 0;
                for (int32_t i : store_.ids()) id = std::max(id, i);
                id++;
            }
            for (int remaining = 2; remaining >= 0; remaining--) {
                std::this_thread::sleep_for(std::chrono::milliseconds(150));
                if (*cancelled) return;
                cb_->onAcquired(AcquiredInfo::GOOD, 0);
                if (remaining == 0) {
                    std::lock_guard<std::mutex> l(mu_);
                    id = store_.add();
                }
                cb_->onEnrollmentProgress(id, remaining);
            }
            cancelled->store(true);
            gBridge.announce("enrolled " + std::to_string(user_) + " " + std::to_string(id));
        }).detach();
        return ScopedAStatus::ok();
    }

    ScopedAStatus authenticate(int64_t op, std::shared_ptr<common::ICancellationSignal>* out) override {
        return wait("auth", op, out);
    }
    ScopedAStatus detectInteraction(std::shared_ptr<common::ICancellationSignal>* out) override {
        return wait("detect", 0, out);
    }

    ScopedAStatus enumerateEnrollments() override {
        std::lock_guard<std::mutex> l(mu_);
        cb_->onEnrollmentsEnumerated(store_.ids());
        return ScopedAStatus::ok();
    }
    ScopedAStatus removeEnrollments(const std::vector<int32_t>& ids) override {
        std::lock_guard<std::mutex> l(mu_);
        cb_->onEnrollmentsRemoved(store_.remove(ids));
        return ScopedAStatus::ok();
    }
    ScopedAStatus getAuthenticatorId() override {
        std::lock_guard<std::mutex> l(mu_);
        cb_->onAuthenticatorIdRetrieved(store_.authenticatorId());
        return ScopedAStatus::ok();
    }
    ScopedAStatus invalidateAuthenticatorId() override {
        std::lock_guard<std::mutex> l(mu_);
        cb_->onAuthenticatorIdInvalidated(store_.invalidate());
        return ScopedAStatus::ok();
    }
    ScopedAStatus resetLockout(const HardwareAuthToken&) override {
        cb_->onLockoutCleared();
        return ScopedAStatus::ok();
    }
    ScopedAStatus close() override {
        gBridge.cancel();
        cb_->onSessionClosed();
        return ScopedAStatus::ok();
    }

    ScopedAStatus onPointerDown(int32_t, int32_t, int32_t, float, float) override { return ScopedAStatus::ok(); }
    ScopedAStatus onPointerUp(int32_t) override { return ScopedAStatus::ok(); }
    ScopedAStatus onUiReady() override { return ScopedAStatus::ok(); }
    ScopedAStatus authenticateWithContext(int64_t op, const common::OperationContext&,
                                          std::shared_ptr<common::ICancellationSignal>* out) override {
        return authenticate(op, out);
    }
    ScopedAStatus enrollWithContext(const HardwareAuthToken& hat, const common::OperationContext&,
                                    std::shared_ptr<common::ICancellationSignal>* out) override {
        return enroll(hat, out);
    }
    ScopedAStatus detectInteractionWithContext(const common::OperationContext&,
                                               std::shared_ptr<common::ICancellationSignal>* out) override {
        return detectInteraction(out);
    }
    ScopedAStatus onPointerDownWithContext(const PointerContext&) override { return ScopedAStatus::ok(); }
    ScopedAStatus onPointerUpWithContext(const PointerContext&) override { return ScopedAStatus::ok(); }
    ScopedAStatus onContextChanged(const common::OperationContext&) override { return ScopedAStatus::ok(); }
    ScopedAStatus onPointerCancelWithContext(const PointerContext&) override { return ScopedAStatus::ok(); }
    ScopedAStatus setIgnoreDisplayTouches(bool) override { return ScopedAStatus::ok(); }

  private:
    ScopedAStatus wait(const char* kind, int64_t op, std::shared_ptr<common::ICancellationSignal>* out) {
        bool detect = std::string(kind) == "detect";
        gBridge.begin(kind, user_, op, [this, op, detect](bool match) {
            if (detect) {
                if (match) cb_->onInteractionDetected();
                return;
            }
            if (!match) {
                cb_->onAcquired(AcquiredInfo::GOOD, 0);
                cb_->onAuthenticationFailed();
                return;
            }
            std::vector<int32_t> ids;
            int64_t authId;
            {
                std::lock_guard<std::mutex> l(mu_);
                ids = store_.ids();
                authId = store_.authenticatorId();
            }
            if (ids.empty()) {
                cb_->onAuthenticationFailed();
                return;
            }
            HardwareAuthToken hat;
            hat.challenge = op;
            hat.userId = user_;
            hat.authenticatorId = authId;
            hat.authenticatorType = HardwareAuthenticatorType::FINGERPRINT;
            hat.timestamp.milliSeconds = popcan::uptimeMs();
            hat.mac.assign(32, 0);
            cb_->onAcquired(AcquiredInfo::GOOD, 0);
            cb_->onAuthenticationSucceeded(ids.front(), hat);
        });
        *out = ndk::SharedRefBase::make<Cancel>([this] {
            if (gBridge.cancel()) cb_->onError(Error::CANCELED, 0);
        });
        return ScopedAStatus::ok();
    }

    int32_t user_;
    std::shared_ptr<ISessionCallback> cb_;
    std::mutex mu_;
    popcan::Store store_;
};

class Fingerprint : public BnFingerprint {
  public:
    ScopedAStatus getSensorProps(std::vector<SensorProps>* out) override {
        SensorProps p;
        p.commonProps.sensorId = kSensorId;
        p.commonProps.sensorStrength = common::SensorStrength::STRONG;
        p.commonProps.maxEnrollmentsPerUser = 5;
        common::ComponentInfo info;
        info.componentId = "popcan";
        info.hardwareVersion = "popcan/fingerprint";
        info.firmwareVersion = "1";
        info.serialNumber = "00000001";
        info.softwareVersion = "1";
        p.commonProps.componentInfo = {info};
        p.sensorType = FingerprintSensorType::REAR;
        p.sensorLocations = {SensorLocation{}};
        p.supportsNavigationGestures = false;
        p.supportsDetectInteraction = true;
        *out = {p};
        return ScopedAStatus::ok();
    }

    ScopedAStatus createSession(int32_t sensorId, int32_t user, const std::shared_ptr<ISessionCallback>& cb,
                                std::shared_ptr<ISession>* out) override {
        if (sensorId != kSensorId) return ScopedAStatus::fromExceptionCode(EX_ILLEGAL_ARGUMENT);
        *out = ndk::SharedRefBase::make<Session>(user, cb);
        return ScopedAStatus::ok();
    }
};

}  // namespace

namespace popcan {

bool registerFingerprint() {
    gBridge.start();
    static auto f = ndk::SharedRefBase::make<Fingerprint>();
    binder_status_t s = AServiceManager_addService(f->asBinder().get(), kInstance);
    if (s != STATUS_OK) {
        ERR("register %s: %d", kInstance, s);
        return false;
    }
    LOG("registered %s", kInstance);
    return true;
}

}  // namespace popcan

int main() {
    ABinderProcess_setThreadPoolMaxThreadCount(4);
    ABinderProcess_startThreadPool();
    if (!popcan::registerFingerprint() || !popcan::registerFace()) return 1;
    ABinderProcess_joinThreadPool();
    return 0;
}
