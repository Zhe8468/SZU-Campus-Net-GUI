package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	loginURL             = "http://172.30.255.42:801/eportal/portal/login"
	logoutURL            = "http://172.30.255.42:801/eportal/portal/logout"
	callback             = "dr1003"
	logoutUserAccount    = "drcom"
	logoutUserPassword   = "123"
	defaultPortalJSVer   = "4.1.3"
	defaultLoginLang     = "zh-cn"
	defaultLogoutLang    = "zh"
	defaultLoginVersion  = "2747"
	defaultLogoutVersion = "10229"
)

type portalResponse struct {
	Result int    `json:"result"`
	Msg    string `json:"msg"`
}

func detectLocalIP() string {
	conn, err := net.Dial("udp", "8.8.8.8:80")
	if err == nil {
		defer conn.Close()
		if udpAddr, ok := conn.LocalAddr().(*net.UDPAddr); ok {
			return udpAddr.IP.String()
		}
	}

	host, err := os.Hostname()
	if err != nil {
		return ""
	}

	addrs, err := net.LookupIP(host)
	if err != nil {
		return ""
	}

	for _, addr := range addrs {
		if ipv4 := addr.To4(); ipv4 != nil && !ipv4.IsLoopback() {
			return ipv4.String()
		}
	}

	return ""
}

func performPortalLogin(config *AppConfig, password string) LoginResult {
	requestURL := loginURL + "?" + buildPortalPayload(config, password).Encode()
	return performPortalLoginRequest(requestURL)
}

func performPortalLogout(config *AppConfig) LoginResult {
	requestURL := logoutURL + "?" + buildPortalLogoutPayload(config).Encode()
	result := performPortalRequest("注销", requestURL)
	if !result.Success && isPortalLogoutSuccessMessage(result.Message) {
		result.Success = true
	}
	return result
}

func performPortalLoginRequest(requestURL string) LoginResult {
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(requestURL)
	if err != nil {
		return LoginResult{Success: false, Message: formatPortalRequestError("登录", err)}
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return LoginResult{Success: false, Message: fmt.Sprintf("读取登录响应失败: %v", err)}
	}

	return parsePortalLoginResponse(string(body))
}

func performPortalRequest(action string, requestURL string) LoginResult {
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(requestURL)
	if err != nil {
		return LoginResult{Success: false, Message: formatPortalRequestError(action, err)}
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return LoginResult{Success: false, Message: fmt.Sprintf("读取%s响应失败: %v", action, err)}
	}

	success, message := parsePortalResponse(string(body))
	return LoginResult{Success: success, Message: message}
}

func formatPortalRequestError(action string, err error) string {
	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr.Err != nil {
		err = urlErr.Err
	}

	rawMessage := strings.TrimSpace(err.Error())
	lowerMessage := strings.ToLower(rawMessage)

	switch {
	case strings.Contains(lowerMessage, "unreachable network"), strings.Contains(lowerMessage, "no route to host"):
		return "无法连接认证服务器 172.30.255.42:801。请确认当前设备已接入宿舍或校园网。"
	case strings.Contains(lowerMessage, "connection refused"):
		return "认证服务器 172.30.255.42:801 拒绝连接。可能是服务器暂时不可用，或当前网络环境使用的不是这个认证地址。"
	case strings.Contains(lowerMessage, "i/o timeout"), strings.Contains(lowerMessage, "timeout"):
		return "连接认证服务器 172.30.255.42:801 超时。请确认已经接入校园网，并检查这个认证地址在当前网络环境是否仍然有效。"
	default:
		return fmt.Sprintf("%s请求失败: %v", action, rawMessage)
	}
}

func buildPortalPayload(config *AppConfig, password string) url.Values {
	userIP := config.WLANUserIP
	if userIP == "" {
		userIP = detectLocalIP()
	}

	values := url.Values{}
	values.Set("callback", callback)
	values.Set("login_method", "1")
	values.Set("user_account", ",0,"+config.Account)
	values.Set("user_password", password)
	values.Set("wlan_user_ip", userIP)
	values.Set("wlan_user_ipv6", "")
	values.Set("wlan_user_mac", firstNonEmpty(config.WLANUserMAC, "000000000000"))
	values.Set("wlan_ac_ip", "")
	values.Set("wlan_ac_name", "")
	values.Set("jsVersion", defaultPortalJSVer)
	values.Set("terminal_type", "1")
	values.Set("lang", defaultLoginLang)
	values.Set("v", defaultLoginVersion)
	return values
}

func buildPortalLogoutPayload(config *AppConfig) url.Values {
	userIP := config.WLANUserIP
	if userIP == "" {
		userIP = detectLocalIP()
	}

	values := url.Values{}
	values.Set("callback", callback)
	values.Set("login_method", "1")
	values.Set("user_account", logoutUserAccount)
	values.Set("user_password", logoutUserPassword)
	values.Set("ac_logout", "0")
	values.Set("register_mode", "1")
	values.Set("wlan_user_ip", userIP)
	values.Set("wlan_user_ipv6", "")
	values.Set("wlan_vlan_id", "1")
	values.Set("wlan_user_mac", firstNonEmpty(config.WLANUserMAC, "000000000000"))
	values.Set("wlan_ac_ip", "")
	values.Set("wlan_ac_name", "")
	values.Set("jsVersion", defaultPortalJSVer)
	values.Set("lang", defaultLogoutLang)
	values.Set("v", defaultLogoutVersion)
	return values
}

func parsePortalLoginResponse(body string) LoginResult {
	success, message := parsePortalResponse(body)
	if success {
		return LoginResult{Success: true, Message: message}
	}

	if looksLikeUnifiedAuthFailureBody(body) {
		return LoginResult{Success: false, Message: "统一身份认证失败，请检查账号和密码。"}
	}

	return LoginResult{Success: false, Message: message}
}

func parsePortalResponse(body string) (bool, string) {
	var parsed portalResponse
	if err := parseJSONP(body, callback, &parsed); err != nil {
		return false, fmt.Sprintf("校园网认证失败，解析门户响应失败: %v", err)
	}

	message := strings.TrimSpace(parsed.Msg)
	if message == "" {
		if parsed.Result == 1 {
			message = "校园网认证成功。"
		} else {
			message = "校园网认证失败，请检查账号和密码。"
		}
	}

	return parsed.Result == 1 || isPortalAlreadyOnlineMessage(message), message
}

func parseJSONP(body string, expectedCallback string, target any) error {
	trimmed := strings.TrimSpace(body)
	prefix := expectedCallback + "("
	suffix := ");"
	if !strings.HasPrefix(trimmed, prefix) || !strings.HasSuffix(trimmed, suffix) {
		return errors.New("门户响应格式异常")
	}

	rawJSON := strings.TrimSuffix(strings.TrimPrefix(trimmed, prefix), suffix)
	if err := json.Unmarshal([]byte(rawJSON), target); err != nil {
		return err
	}

	return nil
}

func looksLikeUnifiedAuthFailureBody(body string) bool {
	lowerBody := strings.ToLower(strings.TrimSpace(body))
	if lowerBody == "" {
		return false
	}

	return strings.Contains(lowerBody, "<html") ||
		strings.Contains(lowerBody, "<!doctype html") ||
		strings.Contains(lowerBody, "统一身份认证") ||
		strings.Contains(lowerBody, "cas/login") ||
		strings.Contains(lowerBody, "账号或密码") ||
		strings.Contains(lowerBody, "用户名或密码") ||
		strings.Contains(lowerBody, "密码错误") ||
		strings.Contains(lowerBody, "password error") ||
		strings.Contains(lowerBody, "invalid credentials")
}

func isPortalAlreadyOnlineMessage(message string) bool {
	lowerMessage := strings.ToLower(strings.TrimSpace(message))
	if lowerMessage == "" || portalMessageLooksFailed(lowerMessage) {
		return false
	}

	return strings.Contains(lowerMessage, "already online") ||
		strings.Contains(lowerMessage, "ip already online") ||
		strings.Contains(lowerMessage, "已在线") ||
		strings.Contains(lowerMessage, "已经在线")
}

func isPortalLogoutSuccessMessage(message string) bool {
	lowerMessage := strings.ToLower(strings.TrimSpace(message))
	if lowerMessage == "" || portalMessageLooksFailed(lowerMessage) {
		return false
	}

	return strings.Contains(lowerMessage, "logout") ||
		strings.Contains(lowerMessage, "log out") ||
		strings.Contains(lowerMessage, "not online") ||
		strings.Contains(lowerMessage, "not login") ||
		strings.Contains(lowerMessage, "未在线") ||
		strings.Contains(lowerMessage, "未登录") ||
		strings.Contains(lowerMessage, "已下线") ||
		strings.Contains(lowerMessage, "下线成功") ||
		strings.Contains(lowerMessage, "注销") ||
		strings.Contains(lowerMessage, "退出登录")
}

func portalMessageLooksFailed(lowerMessage string) bool {
	return strings.Contains(lowerMessage, "fail") ||
		strings.Contains(lowerMessage, "error") ||
		strings.Contains(lowerMessage, "invalid") ||
		strings.Contains(lowerMessage, "incorrect") ||
		strings.Contains(lowerMessage, "失败") ||
		strings.Contains(lowerMessage, "错误")
}
