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
	// loginURL 是校园网认证门户的登录接口地址。
	loginURL = "http://172.30.255.42:801/eportal/portal/login"
	// logoutURL 是校园网认证门户的注销接口地址。
	logoutURL = "http://172.30.255.42:801/eportal/portal/logout"
	// callback 是门户 JSONP 响应中约定使用的回调函数名。
	callback = "dr1003"
	// logoutUserAccount 是向门户发起“踢下线”式注销时使用的固定账号参数。
	logoutUserAccount = "drcom"
	// logoutUserPassword 是向门户发起注销时使用的固定密码参数。
	logoutUserPassword = "123"
	// defaultPortalJSVer 是当前门户请求里约定携带的前端脚本版本号。
	defaultPortalJSVer = "4.1.3"
	// defaultLoginLang 是登录接口请求使用的语言参数。
	defaultLoginLang = "zh-cn"
	// defaultLogoutLang 是注销接口请求使用的语言参数。
	defaultLogoutLang = "zh"
	// defaultLoginVersion 是登录接口请求中的版本号参数。
	defaultLoginVersion = "2747"
	// defaultLogoutVersion 是注销接口请求中的版本号参数。
	defaultLogoutVersion = "10229"
	// portalRetCodeWrongPass 表示统一身份认证密码错误的返回码。
	portalRetCodeWrongPass = 1
	// portalRetCodeOnline 表示当前 IP 已经在线的返回码。
	portalRetCodeOnline = 2
	// portalMessageWrongPassword 是门户返回“密码错误”时使用的标准提示文案。
	portalMessageWrongPassword = "统一身份认证密码错误"
)

// portalResponse 表示门户 JSONP 响应体中真正的 JSON 数据结构。
type portalResponse struct {
	// Result 是门户返回的主结果码，通常 1 表示接口动作成功。
	Result int `json:"result"`
	// Msg 是门户返回的人类可读提示信息。
	Msg string `json:"msg"`
	// RetCode 是门户附带的业务返回码，用于区分已在线、密码错误等场景。
	RetCode int `json:"ret_code"`
}

// detectLocalIP 优先通过 UDP 出站探测当前最可能用于认证的本机 IPv4 地址。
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

// performPortalLogin 向认证门户发起登录请求，并把原始响应整理成统一结果。
func performPortalLogin(config *AppConfig, password string) PortalResult {
	requestURL := loginURL + "?" + buildPortalLoginPayload(config, password).Encode()
	parsed, err := performPortalJSONPRequest("登录", requestURL)
	if err != nil {
		return PortalResult{Success: false, Message: fmt.Sprintf("登录请求失败: %v", err)}
	}
	return resolvePortalLoginResponse(parsed)
}

// performPortalLogout 向认证门户发起注销请求，并把原始响应整理成统一结果。
func performPortalLogout(config *AppConfig) PortalResult {
	requestURL := logoutURL + "?" + buildPortalLogoutPayload(config).Encode()
	parsed, err := performPortalJSONPRequest("注销", requestURL)
	if err != nil {
		return PortalResult{Success: false, Message: fmt.Sprintf("注销请求失败: %v", err)}
	}
	return resolvePortalLogoutResponse(parsed)
}

// performPortalJSONPRequest 执行一次门户 GET 请求，并把 JSONP 响应解析成结构化结果。
func performPortalJSONPRequest(action string, requestURL string) (portalResponse, error) {
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(requestURL)
	if err != nil {
		logPortalDebug(action, 0, "", err)
		return portalResponse{}, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		logPortalDebug(action, resp.StatusCode, "", err)
		return portalResponse{}, fmt.Errorf("读取响应失败: %w", err)
	}
	logPortalDebug(action, resp.StatusCode, string(body), nil)

	if resp.StatusCode != http.StatusOK {
		return portalResponse{}, explainPortalHTTPFailure(resp.StatusCode, string(body))
	}

	var parsed portalResponse
	if err := parseJSONP(string(body), callback, &parsed); err != nil {
		return portalResponse{}, fmt.Errorf("解析门户响应失败: %w", err)
	}
	return parsed, nil
}

// logPortalDebug 把门户请求的状态码、响应体或错误打印到标准输出，便于排查问题。
func logPortalDebug(action string, statusCode int, body string, err error) {
	if err != nil {
		fmt.Printf("[portal][%s] error=%v\n", action, err)
		return
	}

	fmt.Printf("[portal][%s] status=%d body=%s\n", action, statusCode, strings.TrimSpace(body))
}

// explainPortalHTTPFailure 根据 HTTP 状态码和响应体生成更适合展示的错误信息。
func explainPortalHTTPFailure(statusCode int, body string) error {
	trimmedBody := strings.TrimSpace(body)
	lowerBody := strings.ToLower(trimmedBody)
	// 出现503错误，是由于操作频率太快导致的
	if statusCode == http.StatusServiceUnavailable {
		if strings.Contains(lowerBody, "<html") || strings.Contains(lowerBody, "<!doctype html") {
			return fmt.Errorf("认证服务暂时不可用（HTTP %d），请稍后重试", statusCode)
		}
		return fmt.Errorf("认证服务暂时不可用（HTTP %d），请稍后重试", statusCode)
	}

	if trimmedBody == "" {
		return fmt.Errorf("门户返回异常状态（HTTP %d）", statusCode)
	}
	return fmt.Errorf("门户返回异常状态（HTTP %d）: %s", statusCode, trimmedBody)
}

// buildPortalLoginPayload 组装登录接口需要的查询参数。
func buildPortalLoginPayload(config *AppConfig, password string) url.Values {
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

// buildPortalLogoutPayload 组装注销接口需要的查询参数。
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

// resolvePortalLoginResponse 把登录接口的原始响应映射成统一的成功标记和提示文案。
func resolvePortalLoginResponse(parsed portalResponse) PortalResult {
	message := strings.TrimSpace(parsed.Msg)
	if message == "" {
		switch {
		case parsed.Result == 1:
			message = "校园网登录成功。"
		// result为0的情况下 按照ret_code来标识结果
		case parsed.RetCode == portalRetCodeWrongPass:
			message = portalMessageWrongPassword
		case parsed.RetCode == portalRetCodeOnline:
			message = "当前 IP 已经在线。"
		default:
			message = "校园网认证失败，请检查账号和密码。"
		}
	}
	// 成功状态标识
	success := parsed.Result == 1 || parsed.RetCode == portalRetCodeOnline
	return PortalResult{Success: success, Message: message}
}

// resolvePortalLogoutResponse 把注销接口的原始响应映射成统一的成功标记和提示文案。
func resolvePortalLogoutResponse(parsed portalResponse) PortalResult {
	message := strings.TrimSpace(parsed.Msg)
	if message == "" {
		if parsed.Result == 1 {
			message = "Portal协议注销成功。"
		} else {
			message = "注销当前登录失败。"
		}
	}

	return PortalResult{
		Success: parsed.Result == 1,
		Message: message,
	}
}

// parseJSONP 校验门户 JSONP 包装格式，并把其中的 JSON 内容反序列化到目标对象。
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
