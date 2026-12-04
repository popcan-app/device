#include <aidl/android/hardware/biometrics/common/BnCancellationSignal.h>
#include <aidl/android/hardware/biometrics/face/BnFace.h>
#include <aidl/android/hardware/biometrics/face/BnSession.h>
#include <aidl/android/hardware/biometrics/face/ISessionCallback.h>
#include <android/binder_manager.h>
#include <android/binder_process.h>

#include "bridge.h"

using namespace aidl::android::hardware::biometrics;
using namespace aidl::android::hardware::biometrics::face;
using aidl::android::hardware::common::NativeHandle;
using aidl::android::hardware::keymaster::HardwareAuthenticatorType;
using aidl::android::hardware::keymaster::HardwareAuthToken;
using ndk::ScopedAStatus;

namespace {

constexpr const char* kInstance = "android.hardware.biometrics.face.IFace/default";
constexpr int32_t kSensorId = 2;

popcan::Bridge gBridge("face");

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
    Session(int32_t user, std::shared_ptr<ISessionCallback> cb) : user_(user), cb_(std::move(cb)), store_("face", user) {}

    ScopedAStatus generateChallenge() override {
        cb_->onChallengeGenerated(popcan::random64());
        return ScopedAStatus::ok();
    }
    ScopedAStatus revokeChallenge(int64_t c) override {
        cb_->onChallengeRevoked(c);
        return ScopedAStatus::ok();
    }
    ScopedAStatus getEnrollmentConfig(EnrollmentType, std::vector<EnrollmentStageConfig>* out) override {
        *out = {};
        return ScopedAStatus::ok();
    }

    ScopedAStatus enroll(const HardwareAuthToken&, EnrollmentType, const std::vector<Feature>&,
                         const std::optional<NativeHandle>&, std::shared_ptr<common::ICancellationSignal>* out) override {
        auto cancelled = std::make_shared<std::atomic<bool>>(false);
        *out = ndk::SharedRefBase::make<Cancel>([this, cancelled] {
            if (!cancelled->exchange(true)) cb_->onError(Error::CANCELED, 0);
        });
        std::thread([this, cancelled] {
            int32_t id = 0;
            for (int remaining = 2; remaining >= 0; remaining--) {
                std::this_thread::sleep_for(std::chrono::milliseconds(150));
                if (*cancelled) return;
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
    ScopedAStatus getFeatures() override {
        cb_->onFeaturesRetrieved({});
        return ScopedAStatus::ok();
    }
    ScopedAStatus setFeature(const HardwareAuthToken&, Feature f, bool) override {
        cb_->onFeatureSet(f);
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
    ScopedAStatus authenticateWithContext(int64_t op, const common::OperationContext&,
                                          std::shared_ptr<common::ICancellationSignal>* out) override {
        return authenticate(op, out);
    }
    ScopedAStatus enrollWithContext(const HardwareAuthToken& hat, EnrollmentType t, const std::vector<Feature>& f,
                                    const std::optional<NativeHandle>& s, const common::OperationContext&,
                                    std::shared_ptr<common::ICancellationSignal>* out) override {
        return enroll(hat, t, f, s, out);
    }
    ScopedAStatus detectInteractionWithContext(const common::OperationContext&,
                                               std::shared_ptr<common::ICancellationSignal>* out) override {
        return detectInteraction(out);
    }
    ScopedAStatus onContextChanged(const common::OperationContext&) override { return ScopedAStatus::ok(); }

  private:
    ScopedAStatus wait(const char* kind, int64_t op, std::shared_ptr<common::ICancellationSignal>* out) {
        bool detect = std::string(kind) == "detect";
        gBridge.begin(kind, user_, op, [this, op, detect](bool match) {
            if (detect) {
                if (match) cb_->onInteractionDetected();
                return;
            }
            if (!match) {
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

class Face : public BnFace {
  public:
    ScopedAStatus getSensorProps(std::vector<SensorProps>* out) override {
        SensorProps p;
        p.commonProps.sensorId = kSensorId;
        p.commonProps.sensorStrength = common::SensorStrength::STRONG;
        p.commonProps.maxEnrollmentsPerUser = 1;
        common::ComponentInfo info;
        info.componentId = "popcan";
        info.hardwareVersion = "popcan/face";
        info.firmwareVersion = "1";
        info.serialNumber = "00000002";
        info.softwareVersion = "1";
        p.commonProps.componentInfo = {info};
        p.sensorType = FaceSensorType::RGB;
        p.halControlsPreview = true;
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

int main() {
    ABinderProcess_setThreadPoolMaxThreadCount(2);
    ABinderProcess_startThreadPool();
    gBridge.start();
    auto f = ndk::SharedRefBase::make<Face>();
    binder_status_t s = AServiceManager_addService(f->asBinder().get(), kInstance);
    if (s != STATUS_OK) {
        ERR("register %s: %d", kInstance, s);
        return 1;
    }
    LOG("registered %s", kInstance);
    ABinderProcess_joinThreadPool();
    return 0;
}
