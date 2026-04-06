package main

import "testing"

func TestShouldApplySaveConfigCooldownWrongPassword(t *testing.T) {
	attempt := portalAttempt{
		PortalResult: PortalResult{
			Success: false,
			Message: portalMessageWrongPassword,
		},
	}

	if shouldApplySaveConfigCooldown(attempt) {
		t.Fatal("expected wrong password failure to skip cooldown")
	}
}

func TestShouldApplySaveConfigCooldownNetworkFailure(t *testing.T) {
	attempt := portalAttempt{
		PortalResult: PortalResult{
			Success: false,
			Message: "认证服务暂时不可用（HTTP 503），请稍后重试",
		},
	}

	if !shouldApplySaveConfigCooldown(attempt) {
		t.Fatal("expected network failure to keep cooldown")
	}
}

func TestShouldApplySaveConfigCooldownSuccess(t *testing.T) {
	attempt := portalAttempt{
		PortalResult: PortalResult{
			Success: true,
			Message: "校园网登录成功。",
		},
	}

	if !shouldApplySaveConfigCooldown(attempt) {
		t.Fatal("expected successful save to keep cooldown")
	}
}
