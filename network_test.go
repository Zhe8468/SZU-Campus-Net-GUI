package main

import (
	"strings"
	"testing"
)

func TestResolvePortalLoginResponseSuccess(t *testing.T) {
	result := resolvePortalLoginResponse(portalResponse{
		Result: 1,
		Msg:    "Portal协议认证成功。",
	})
	if !result.Success {
		t.Fatal("expected login success")
	}
	if result.Message != "Portal协议认证成功。" {
		t.Fatalf("unexpected message: %s", result.Message)
	}
}

func TestResolvePortalLoginResponseWrongPassword(t *testing.T) {
	result := resolvePortalLoginResponse(portalResponse{
		Result:  0,
		Msg:     "统一身份认证密码错误",
		RetCode: portalRetCodeWrongPass,
	})
	if result.Success {
		t.Fatal("expected login failure")
	}
	if result.Message != "统一身份认证密码错误" {
		t.Fatalf("unexpected message: %s", result.Message)
	}
}

func TestResolvePortalLoginResponseAlreadyOnline(t *testing.T) {
	result := resolvePortalLoginResponse(portalResponse{
		Result:  0,
		Msg:     "IP: 172.29.18.233 已经在线。",
		RetCode: portalRetCodeOnline,
	})
	if !result.Success {
		t.Fatal("expected already-online response to be treated as success")
	}
}

func TestResolvePortalLoginResponseAlreadyOnlineWithoutMessage(t *testing.T) {
	result := resolvePortalLoginResponse(portalResponse{
		Result:  0,
		RetCode: portalRetCodeOnline,
	})
	if !result.Success {
		t.Fatal("expected ret_code=2 to be treated as success")
	}
	if result.Message != "当前 IP 已经在线。" {
		t.Fatalf("unexpected fallback message: %s", result.Message)
	}
}

func TestResolvePortalLogoutResponseSuccess(t *testing.T) {
	result := resolvePortalLogoutResponse(portalResponse{
		Result: 1,
		Msg:    "Portal协议注销成功。",
	})
	if !result.Success {
		t.Fatal("expected logout success")
	}
}

func TestResolvePortalLogoutResponseFailure(t *testing.T) {
	result := resolvePortalLogoutResponse(portalResponse{
		Result: 0,
	})
	if result.Success {
		t.Fatal("expected logout failure")
	}
	if result.Message != "注销当前登录失败。" {
		t.Fatalf("unexpected fallback message: %s", result.Message)
	}
}

func TestParseJSONPMalformed(t *testing.T) {
	var parsed portalResponse
	if err := parseJSONP(`{"result":1}`, callback, &parsed); err == nil {
		t.Fatal("expected malformed JSONP to fail")
	}
}

func TestExplainPortalHTTPFailure503HTML(t *testing.T) {
	err := explainPortalHTTPFailure(503, "<html><body><h1>503 Service Temporarily Unavailable</h1></body></html>")
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "认证服务暂时不可用") {
		t.Fatalf("unexpected error message: %v", err)
	}
}
